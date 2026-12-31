package minecraft

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"herocontainer/internal/download"
)

// installProfile is what a Forge or NeoForge installer says it would do.
type installProfile struct {
	Spec      int       `json:"spec"`
	Minecraft string    `json:"minecraft"`
	JSON      string    `json:"json"`
	Libraries []Library `json:"libraries"`
	Data      map[string]struct {
		Client string `json:"client"`
	} `json:"data"`
	Processors []struct {
		Sides     []string          `json:"sides"`
		Jar       string            `json:"jar"`
		Classpath []string          `json:"classpath"`
		Args      []string          `json:"args"`
		Outputs   map[string]string `json:"outputs"`
	} `json:"processors"`
}

// NeedInstaller means that the user has to download Forge's installer. Forge
// asks launchers not to do that for them, because its download page pays for it.
type NeedInstaller struct{ File, Page string }

func (e *NeedInstaller) Error() string {
	return "Forge has to be downloaded by you: get " + e.File + " from " + e.Page +
		", leave it in your Downloads folder and try again. You do not need to open it."
}

// forgeFile is the installer's name on Forge's site.
func forgeFile(t Target) string {
	return "forge-" + t.Minecraft + "-" + t.LoaderVersion + "-installer.jar"
}

// ForgePage is where the user gets the installer.
func ForgePage(mc string) string {
	return "https://files.minecraftforge.net/net/minecraftforge/forge/index_" + url.PathEscape(mc) + ".html"
}

func (in *Installer) installerJar(ctx context.Context, t Target, report Report) (string, error) {
	if t.Loader == NeoForge {
		name := "neoforge-" + t.LoaderVersion + "-installer.jar"
		f := download.File{URL: neoMaven + t.LoaderVersion + "/" + name, Path: in.at("installers", name)}
		if f.Have() {
			return f.Path, nil
		}
		var err error
		if f.SHA1, err = in.sidecar(ctx, f.URL); err != nil {
			return "", err
		}
		report("Downloading NeoForge", 0, 0)
		return f.Path, in.Web.All(ctx, []download.File{f}, nil)
	}
	name := forgeFile(t)
	for _, dir := range append([]string{in.at("installers")}, in.Downloads...) {
		file := filepath.Join(dir, name)
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
			return file, nil
		}
	}
	return "", &NeedInstaller{File: name, Page: ForgePage(t.Minecraft)}
}

func readZip(z *zip.Reader, name string) ([]byte, error) {
	f, err := z.Open(strings.TrimPrefix(name, "/"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxNative))
}

var sha1Text = regexp.MustCompile(`^[0-9a-f]{40}$`)

// installerLoader does what a Forge or NeoForge installer does for a client. The
// installer itself is never run; its helper programs run in the sandbox and can
// only write to a work folder, from which their results are taken.
func (in *Installer) installerLoader(ctx context.Context, t Target, javaHome string, report Report) error {
	done := in.loaderFile(t)
	if _, err := readVersion(done); err == nil {
		return nil // it is written last, when everything worked
	}
	jar, err := in.installerJar(ctx, t, report)
	if err != nil {
		return err
	}
	z, err := zip.OpenReader(jar)
	if err != nil {
		return fmt.Errorf("%s cannot be read; delete it and download it again: %w", filepath.Base(jar), err)
	}
	defer z.Close()
	var p installProfile
	data, err := readZip(&z.Reader, "install_profile.json")
	if err == nil {
		err = json.Unmarshal(data, &p)
	}
	if err != nil {
		return fmt.Errorf("%s is not an installer: %w", filepath.Base(jar), err)
	}
	if p.JSON == "" {
		return fmt.Errorf("%s %s uses an old kind of installer that is not supported; choose a newer version", t.Loader, t.LoaderVersion)
	}
	if p.Minecraft != t.Minecraft || p.Spec > 1 {
		return fmt.Errorf("%s does not fit Minecraft %s", filepath.Base(jar), t.Minecraft)
	}
	versionJSON, err := readZip(&z.Reader, p.JSON)
	if err != nil {
		return err
	}
	var v Version
	if err := json.Unmarshal(versionJSON, &v); err != nil {
		return err
	}
	if v.Inherits != t.Minecraft || v.MainClass == "" {
		return fmt.Errorf("%s does not fit Minecraft %s", filepath.Base(jar), t.Minecraft)
	}

	work := in.at("work", strings.ToLower(t.Loader)+"-"+t.Minecraft+"-"+t.LoaderVersion)
	if err := os.RemoveAll(work); err != nil {
		return err
	}
	made := filepath.Join(work, "libraries")
	for _, dir := range []string{made, in.at("libraries")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	defer os.RemoveAll(work)

	// Some libraries are inside the installer.
	if err := unzip(jar, in.at(), func(name string) string {
		if rest, ok := strings.CutPrefix(name, "maven/"); ok {
			return "libraries/" + rest
		}
		return ""
	}); err != nil {
		return err
	}
	files, err := in.libraries(ctx, p.Libraries)
	if err != nil {
		return err
	}
	if err := in.Web.All(ctx, files, func(d, total int64) { report("Downloading "+t.Loader, d, total) }); err != nil {
		return err
	}

	// find is where a library is, or where it is to be made.
	find := func(name string) (string, error) {
		c, err := parseCoordinate(name)
		if err != nil {
			return "", err
		}
		rel, err := libraryPath(c.path())
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(in.at(rel)); err == nil {
			return in.at(rel), nil
		}
		return filepath.Join(work, rel), nil
	}
	vars := map[string]string{
		"SIDE": "client", "MINECRAFT_JAR": in.jar(t.Minecraft), "MINECRAFT_VERSION": t.Minecraft,
		"ROOT": work, "INSTALLER": filepath.Join(work, "installer.jar"), "LIBRARY_DIR": made,
	}
	value := func(s string) (string, error) {
		switch {
		case strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]"):
			return find(s[1 : len(s)-1])
		case strings.HasPrefix(s, "'") && strings.HasSuffix(s, "'") && len(s) > 1:
			return s[1 : len(s)-1], nil
		}
		for k, v := range vars {
			s = strings.ReplaceAll(s, "{"+k+"}", v)
		}
		return s, nil
	}
	for name, d := range p.Data {
		if strings.HasPrefix(d.Client, "/") {
			b, err := readZip(&z.Reader, d.Client)
			if err != nil {
				return err
			}
			local := filepath.FromSlash(strings.TrimPrefix(d.Client, "/"))
			if strings.ContainsAny(d.Client, `\:`) || !filepath.IsLocal(local) {
				return fmt.Errorf("bad file name %q in the installer", d.Client)
			}
			vars[name] = filepath.Join(work, "installer", local)
			if err := writeFile(vars[name], b); err != nil {
				return err
			}
			continue
		}
		if vars[name], err = value(d.Client); err != nil {
			return err
		}
	}

	client := func(sides []string) bool {
		if len(sides) == 0 {
			return true
		}
		for _, s := range sides {
			if s == "client" {
				return true
			}
		}
		return false
	}
	steps := 0
	for _, step := range p.Processors {
		if client(step.Sides) {
			steps++
		}
	}
	n := 0
	for _, step := range p.Processors {
		if !client(step.Sides) {
			continue
		}
		report("Setting up "+t.Loader, int64(n), int64(steps))
		n++
		program, err := find(step.Jar)
		if err != nil {
			return err
		}
		main, err := mainClass(program)
		if err != nil {
			return err
		}
		cp := []string{program}
		for _, c := range step.Classpath {
			f, err := find(c)
			if err != nil {
				return err
			}
			cp = append(cp, f)
		}
		args := []string{"-cp", strings.Join(cp, string(os.PathListSeparator)), main}
		for _, a := range step.Args {
			if strings.Contains(a, "{INSTALLER}") {
				if err := copyFile(jar, vars["INSTALLER"]); err != nil {
					return err
				}
			}
			if a, err = value(a); err != nil {
				return err
			}
			args = append(args, a)
		}
		// Results go to folders the program expects to be there.
		for _, a := range args {
			if strings.HasPrefix(a, made+string(filepath.Separator)) {
				if err := os.MkdirAll(filepath.Dir(a), 0o700); err != nil {
					return err
				}
			}
		}
		if err := in.Run(ctx, JavaRun{Java: filepath.Join(javaHome, "bin", "java.exe"), JavaHome: javaHome, Args: args, Work: work,
			ReadOnly: []string{in.at("libraries"), in.at("versions", t.Minecraft)}}); err != nil {
			return fmt.Errorf("setting up %s failed: %w", t.Loader, err)
		}
		for file, sum := range step.Outputs {
			if file, err = value(file); err != nil {
				return err
			}
			if sum, err = value(sum); err != nil {
				return err
			}
			if !sha1Text.MatchString(sum) {
				return fmt.Errorf("the installer gives no checksum for %s", filepath.Base(file))
			}
			if err := checkFile(file, sum); err != nil {
				return fmt.Errorf("setting up %s made a wrong %s: %w", t.Loader, filepath.Base(file), err)
			}
		}
	}
	report("Setting up "+t.Loader, int64(steps), int64(steps))
	if err := takeResults(made, in.at("libraries")); err != nil {
		return err
	}
	return writeFile(done, versionJSON)
}

// takeResults copies the plain files of the work folder into the libraries.
// Nothing that is already there is replaced and no link is followed.
func takeResults(from, to string) error {
	root, err := os.OpenRoot(from)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		target := filepath.Join(to, filepath.FromSlash(name))
		if _, err := os.Stat(target); err == nil {
			return nil
		}
		in, err := root.Open(filepath.FromSlash(name))
		if err != nil {
			return err
		}
		defer in.Close()
		return store(in, target)
	})
}

func copyFile(from, to string) error {
	if _, err := os.Stat(to); err == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	return store(in, to)
}

func store(from io.Reader, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(to), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, from)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), to)
}

func checkFile(file, sum string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	return download.Check(io.Discard, f, download.File{SHA1: sum})
}

// mainClass reads which class a jar starts with.
func mainClass(jar string) (string, error) {
	z, err := zip.OpenReader(jar)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", filepath.Base(jar), err)
	}
	defer z.Close()
	data, err := readZip(&z.Reader, "META-INF/MANIFEST.MF")
	if err != nil {
		return "", err
	}
	s := bufio.NewScanner(strings.NewReader(string(data)))
	class := ""
	for s.Scan() {
		line := s.Text()
		if class != "" {
			more, ok := strings.CutPrefix(line, " ") // a long line goes on
			if !ok {
				break
			}
			class += more
		} else if v, ok := strings.CutPrefix(line, "Main-Class:"); ok {
			class = strings.TrimSpace(v)
		}
	}
	if class == "" {
		return "", fmt.Errorf("%s has no start class", filepath.Base(jar))
	}
	return class, nil
}
