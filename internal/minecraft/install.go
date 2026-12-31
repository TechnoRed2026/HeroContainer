package minecraft

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"herocontainer/internal/download"
)

// Target is what an instance runs.
type Target struct {
	Minecraft     string
	Loader        string
	LoaderVersion string // "" only for Vanilla
}

func (t Target) check() error {
	if err := checkVersion(t.Minecraft); err != nil {
		return err
	}
	if t.Loader == Vanilla {
		return nil
	}
	if !slices.Contains(Loaders, t.Loader) {
		return fmt.Errorf("unknown mod loader %q", t.Loader)
	}
	return checkVersion(t.LoaderVersion)
}

// JavaRun is a helper program of a mod loader that has to run once.
type JavaRun struct {
	Java     string   // java.exe
	JavaHome string   // read only
	Args     []string // everything after java.exe
	Work     string   // the only folder it may change
	ReadOnly []string
}

// Report tells what is being done. total is 0 when there is nothing to count.
type Report func(stage string, done, total int64)

// Installer keeps the shared downloads in one folder.
type Installer struct {
	Dir string
	Web *download.Client
	// Run runs a loader's helper program. It must be sandboxed.
	Run func(ctx context.Context, r JavaRun) error
	// Downloads are folders where the user may have put a Forge installer.
	Downloads []string
	// Others are the shared folders of other launchers on this PC.
	Others []string
}

// Game is an installed version, ready to be turned into a command.
type Game struct {
	Target  Target
	Dir     string // the Installer's folder
	version *Version
}

func (in *Installer) at(parts ...string) string {
	return filepath.Join(append([]string{in.Dir}, parts...)...)
}

func (in *Installer) baseFile(mc string) string { return in.at("versions", mc, mc+".json") }

func (in *Installer) loaderFile(t Target) string {
	return in.at("loaders", strings.ToLower(t.Loader)+"-"+t.Minecraft+"-"+t.LoaderVersion+".json")
}

func readVersion(file string) (*Version, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var v Version
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return &v, nil
}

// Load reads an installed version without using the internet.
func (in *Installer) Load(t Target) (*Game, error) {
	if err := t.check(); err != nil {
		return nil, err
	}
	v, err := readVersion(in.baseFile(t.Minecraft))
	if err != nil {
		return nil, err
	}
	if t.Loader != Vanilla {
		add, err := readVersion(in.loaderFile(t))
		if err != nil {
			return nil, err
		}
		if v = merge(v, add); v.MainClass == "" {
			return nil, fmt.Errorf("%s %s has no start class", t.Loader, t.LoaderVersion)
		}
	}
	return &Game{Target: t, Dir: in.Dir, version: v}, nil
}

// Install makes sure everything a version needs is there. What is already there
// is not downloaded again, and with everything there it works offline.
func (in *Installer) Install(ctx context.Context, t Target, report Report) (*Game, error) {
	if err := t.check(); err != nil {
		return nil, err
	}
	report("Reading version details", 0, 0)
	base, err := in.base(ctx, t.Minecraft)
	if err != nil {
		return nil, err
	}
	javaHome, err := in.java(ctx, base.Java.Component, base.Java.Major, report)
	if err != nil {
		return nil, err
	}
	client, ok := base.Downloads["client"]
	if !ok {
		return nil, fmt.Errorf("Minecraft %s has no client to download", t.Minecraft)
	}
	jar := download.File{URL: client.URL, Path: in.jar(t.Minecraft), SHA1: client.SHA1, Size: client.Size}
	if err := in.fetch(ctx, []download.File{jar}, "Minecraft", report); err != nil {
		return nil, err
	}

	switch t.Loader {
	case Fabric, Quilt:
		err = in.profileLoader(ctx, t)
	case NeoForge, Forge:
		err = in.installerLoader(ctx, t, javaHome, report)
	}
	if err != nil {
		return nil, err
	}
	g, err := in.Load(t)
	if err != nil {
		return nil, err
	}

	files, err := in.libraries(ctx, g.version.Libraries)
	if err != nil {
		return nil, err
	}
	if err := in.fetch(ctx, files, "libraries", report); err != nil {
		return nil, err
	}
	if err := in.natives(g); err != nil {
		return nil, err
	}
	if f := g.version.Logging.Client.File; f.URL != "" {
		if err := plainName(f.ID); err != nil {
			return nil, err
		}
		file := download.File{URL: f.URL, Path: in.at("log_configs", f.ID), SHA1: f.SHA1, Size: f.Size}
		if err := in.fetch(ctx, []download.File{file}, "log settings", report); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(in.at("log_configs"), 0o700); err != nil {
		return nil, err
	}
	return g, in.assets(ctx, g, report)
}

func plainName(name string) error {
	if name == "" || strings.ContainsAny(name, `\/:`) || strings.HasPrefix(name, ".") {
		return fmt.Errorf("bad file name %q", name)
	}
	return nil
}

func (in *Installer) jar(mc string) string { return in.at("versions", mc, mc+".jar") }

func (in *Installer) base(ctx context.Context, mc string) (*Version, error) {
	file := in.baseFile(mc)
	if v, err := readVersion(file); err == nil {
		return v, nil
	}
	all, err := in.Releases(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all, func(r Release) bool { return r.ID == mc })
	if i < 0 {
		return nil, fmt.Errorf("there is no Minecraft %s", mc)
	}
	err = in.Web.All(ctx, []download.File{{URL: all[i].URL, Path: file, SHA1: all[i].SHA1}}, nil)
	if err != nil {
		return nil, err
	}
	return readVersion(file)
}

// profileLoader gets Fabric or Quilt, which are only a list of libraries.
func (in *Installer) profileLoader(ctx context.Context, t Target) error {
	file := in.loaderFile(t)
	if _, err := readVersion(file); err == nil {
		return nil
	}
	address := fabricMeta
	if t.Loader == Quilt {
		address = quiltMeta
	}
	data, err := in.Web.Bytes(ctx, address+t.Minecraft+"/"+t.LoaderVersion+"/profile/json")
	if download.IsNotFound(err) {
		return fmt.Errorf("%s %s does not exist for Minecraft %s", t.Loader, t.LoaderVersion, t.Minecraft)
	}
	if err != nil {
		return err
	}
	var v Version
	if err := json.Unmarshal(data, &v); err != nil || v.MainClass == "" || len(v.Libraries) == 0 {
		return fmt.Errorf("the description of %s %s cannot be read", t.Loader, t.LoaderVersion)
	}
	return writeFile(file, data)
}

func writeFile(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// libraryPath turns a path from a description into one inside libraries.
func libraryPath(p string) (string, error) {
	local := filepath.FromSlash(p)
	if p == "" || strings.ContainsAny(p, `\:`) || !filepath.IsLocal(local) {
		return "", fmt.Errorf("bad library path %q", p)
	}
	return filepath.Join("libraries", local), nil
}

// native returns the classifier with a library's Windows files, or "".
func (l Library) native() string {
	return strings.ReplaceAll(l.Natives["windows"], "${arch}", "64")
}

// jarPath is where a library's jar goes; ok is false when it has none.
func (l Library) jarPath() (rel string, ok bool, err error) {
	p := ""
	switch {
	case l.Downloads != nil && l.Downloads.Artifact != nil && l.Downloads.Artifact.Path != "":
		p = l.Downloads.Artifact.Path
	case l.Downloads != nil && l.Downloads.Artifact == nil:
		return "", false, nil // natives only
	case l.Downloads == nil && len(l.Natives) > 0:
		return "", false, nil
	default:
		c, err := parseCoordinate(l.Name)
		if err != nil {
			return "", false, err
		}
		p = c.path()
	}
	rel, err = libraryPath(p)
	return rel, err == nil, err
}

func (in *Installer) libraries(ctx context.Context, libs []Library) ([]download.File, error) {
	var out []download.File
	for _, l := range libs {
		if !allowed(l.Rules, nil) {
			continue
		}
		rel, ok, err := l.jarPath()
		if err != nil {
			return nil, err
		}
		if ok {
			f := download.File{Path: in.at(rel), SHA1: l.SHA1, Size: l.Size}
			if l.Downloads != nil {
				a := l.Downloads.Artifact
				f.URL, f.SHA1, f.Size = a.URL, a.SHA1, a.Size
			} else if l.URL != "" {
				f.URL = strings.TrimSuffix(l.URL, "/") + "/" + filepath.ToSlash(strings.TrimPrefix(rel, "libraries"+string(filepath.Separator)))
			} else {
				f.URL = "https://libraries.minecraft.net/" + filepath.ToSlash(strings.TrimPrefix(rel, "libraries"+string(filepath.Separator)))
			}
			switch {
			case f.Have():
			case f.URL == "":
				// The loader's installer was meant to make this one.
				return nil, fmt.Errorf("%s was not created by the mod loader's installer", filepath.Base(rel))
			default:
				if f.SHA1 == "" {
					if sum, err := in.sidecar(ctx, f.URL); err != nil {
						return nil, err
					} else {
						f.SHA1 = sum
					}
				}
				out = append(out, f)
			}
		}
		if name := l.native(); name != "" && l.Downloads != nil {
			a, found := l.Downloads.Classifiers[name]
			if !found {
				continue
			}
			rel, err := libraryPath(a.Path)
			if err != nil {
				return nil, err
			}
			out = append(out, download.File{URL: a.URL, Path: in.at(rel), SHA1: a.SHA1, Size: a.Size})
		}
	}
	return out, nil
}

// sidecar reads the checksum a Maven server keeps next to each file.
func (in *Installer) sidecar(ctx context.Context, address string) (string, error) {
	data, err := in.Web.Bytes(ctx, address+".sha1")
	if download.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	sum := strings.ToLower(strings.TrimSpace(string(data)))
	sum, _, _ = strings.Cut(sum, " ")
	if len(sum) != 40 {
		return "", nil
	}
	return sum, nil
}

// Natives is the folder with an old version's DLLs. Newer versions unpack theirs
// themselves and leave it empty.
func (g *Game) Natives() string { return filepath.Join(g.Dir, "natives", g.Target.Minecraft) }

const maxNative = 256 << 20

func (in *Installer) natives(g *Game) error {
	dir := g.Natives()
	if _, err := os.Stat(dir); err == nil {
		return nil
	}
	tmp := dir + ".part"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	for _, l := range g.version.Libraries {
		name := l.native()
		if name == "" || l.Downloads == nil || !allowed(l.Rules, nil) {
			continue
		}
		a, ok := l.Downloads.Classifiers[name]
		if !ok {
			continue
		}
		rel, err := libraryPath(a.Path)
		if err != nil {
			return err
		}
		if err := unzip(in.at(rel), tmp, func(name string) string {
			if slices.ContainsFunc(l.Extract.Exclude, func(x string) bool { return strings.HasPrefix(name, x) }) {
				return ""
			}
			return name
		}); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dir)
}

// unzip unpacks the files of an archive that rename gives a name to.
func unzip(archive, dir string, rename func(name string) string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("open %s: %w", filepath.Base(archive), err)
	}
	defer z.Close()
	var size int64
	for _, f := range z.File {
		name := rename(f.Name)
		if name == "" || strings.HasSuffix(f.Name, "/") || !f.Mode().IsRegular() {
			continue
		}
		local := filepath.FromSlash(path.Clean(name))
		if strings.ContainsAny(name, `\:`) || !filepath.IsLocal(local) {
			return fmt.Errorf("%s holds a file with a bad name", filepath.Base(archive))
		}
		if size += int64(f.UncompressedSize64); size > maxNative {
			return fmt.Errorf("%s is far too large", filepath.Base(archive))
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(r, maxNative))
		if err = errors.Join(err, r.Close()); err != nil {
			return err
		}
		if err := writeFile(filepath.Join(dir, local), data); err != nil {
			return err
		}
	}
	return nil
}

type assetIndex struct {
	Virtual   bool `json:"virtual"`
	Resources bool `json:"map_to_resources"`
	Objects   map[string]struct {
		Hash string `json:"hash"`
		Size int64  `json:"size"`
	} `json:"objects"`
}

func isHash(s string) bool {
	return len(s) == 40 && strings.Trim(s, "0123456789abcdef") == ""
}

func (in *Installer) assets(ctx context.Context, g *Game, report Report) error {
	ref := g.version.AssetIndex
	if err := checkVersion(ref.ID); err != nil {
		return err
	}
	file := in.at("assets", "indexes", ref.ID+".json")
	if err := in.fetch(ctx, []download.File{{URL: ref.URL, Path: file, SHA1: ref.SHA1, Size: ref.Size}}, "the list of sounds", report); err != nil {
		return err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var index assetIndex
	if err := json.Unmarshal(data, &index); err != nil {
		return err
	}
	var files []download.File
	for name, o := range index.Objects {
		if !isHash(o.Hash) {
			return fmt.Errorf("the list of sounds and textures is damaged at %q", name)
		}
		files = append(files, download.File{URL: "https://resources.download.minecraft.net/" + o.Hash[:2] + "/" + o.Hash,
			Path: in.at("assets", "objects", o.Hash[:2], o.Hash), SHA1: o.Hash, Size: o.Size})
	}
	if err := in.fetch(ctx, files, "sounds and languages", report); err != nil {
		return err
	}
	if !index.Virtual && !index.Resources {
		return nil
	}
	// Versions before 1.7.3 read these by name.
	for name, o := range index.Objects {
		local := filepath.FromSlash(name)
		if strings.ContainsAny(name, `\:`) || !filepath.IsLocal(local) {
			return fmt.Errorf("bad asset name %q", name)
		}
		to := filepath.Join(g.virtualAssets(), local)
		if (download.File{Path: to, Size: o.Size}).Have() {
			continue
		}
		b, err := os.ReadFile(in.at("assets", "objects", o.Hash[:2], o.Hash))
		if err != nil {
			return err
		}
		if err := writeFile(to, b); err != nil {
			return err
		}
	}
	return nil
}

func (g *Game) virtualAssets() string {
	return filepath.Join(g.Dir, "assets", "virtual", g.version.AssetIndex.ID)
}

const javaList = "https://launchermeta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json"

// JavaHome is where the Java a version needs is, whether downloaded yet or not.
func (g *Game) JavaHome() string {
	return filepath.Join(g.Dir, "java", javaComponent(g.version.Java.Component))
}

func javaComponent(name string) string {
	if name == "" {
		return "jre-legacy"
	}
	return name
}

// java downloads the runtime Mojang made for a version.
func (in *Installer) java(ctx context.Context, component string, major int, report Report) (string, error) {
	component = javaComponent(component)
	if err := checkVersion(component); err != nil {
		return "", err
	}
	home := in.at("java", component)
	mark := filepath.Join(home, ".complete")
	if _, err := os.Stat(mark); err == nil {
		return home, nil
	}
	if in.copyJava(ctx, major, home, func(done, total int64) { report("Copying Java", done, total) }) {
		return home, writeFile(mark, []byte("copied\n"))
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	type runtimes map[string][]struct {
		Manifest Artifact `json:"manifest"`
	}
	var all map[string]runtimes
	if err := in.Web.JSON(ctx, javaList, &all); err != nil {
		return "", fmt.Errorf("find Java: %w", err)
	}
	var ref Artifact
	for _, p := range javaPlatforms() {
		if builds := all[p][component]; len(builds) > 0 {
			ref = builds[0].Manifest
			break
		}
	}
	if ref.URL == "" {
		return "", fmt.Errorf("Mojang has no Java (%s) for this kind of PC", component)
	}
	list := in.at("java", component+".json")
	os.Remove(list) // an earlier try may have seen an older build
	if err := in.Web.All(ctx, []download.File{{URL: ref.URL, Path: list, SHA1: ref.SHA1, Size: ref.Size}}, nil); err != nil {
		return "", err
	}
	data, err := os.ReadFile(list)
	if err != nil {
		return "", err
	}
	var manifest struct {
		Files map[string]struct {
			Type      string `json:"type"`
			Downloads struct {
				Raw Artifact `json:"raw"`
			} `json:"downloads"`
		} `json:"files"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", err
	}
	var files []download.File
	for name, f := range manifest.Files {
		local := filepath.FromSlash(name)
		if strings.ContainsAny(name, `\:`) || !filepath.IsLocal(local) {
			return "", fmt.Errorf("bad Java file name %q", name)
		}
		if f.Type == "file" {
			files = append(files, download.File{URL: f.Downloads.Raw.URL, Path: filepath.Join(home, local),
				SHA1: f.Downloads.Raw.SHA1, Size: f.Downloads.Raw.Size})
		}
	}
	if err := in.fetch(ctx, files, "Java", report); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(home, "bin", "javaw.exe")); err != nil {
		return "", fmt.Errorf("the downloaded Java is incomplete: %w", err)
	}
	return home, writeFile(mark, []byte(ref.SHA1+"\n"))
}
