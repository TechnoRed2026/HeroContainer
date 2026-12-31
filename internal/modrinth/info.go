package modrinth

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Info is what is known about an instance. Empty means unknown.
type Info struct {
	Minecraft     string `json:"minecraft,omitempty"`
	Loader        string `json:"loader,omitempty"` // Vanilla, Fabric, Quilt, Forge, NeoForge
	LoaderVersion string `json:"loader_version,omitempty"`
}

// Version strings come from files the game can write, so only plain ones pass.
var plain = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,39}$`)

func clean(v string) string {
	if plain.MatchString(v) {
		return v
	}
	return ""
}

// libraryVersion finds the version folder of a library on the class path, such
// as .../net/fabricmc/fabric-loader/0.16.10/fabric-loader-0.16.10.jar.
func libraryVersion(paths []string, library string) (string, bool) {
	marker := "/" + library + "/"
	for _, p := range paths {
		s := slashed(p)
		if i := strings.Index(strings.ToLower(s), marker); i >= 0 {
			v, _, _ := strings.Cut(s[i+len(marker):], "/")
			return clean(v), true
		}
	}
	return "", false
}

// Info reads the versions from the launch itself, which is what really runs.
func (l *Launch) Info() Info {
	i := Info{Minecraft: clean(value(l.Game, "--fml.mcVersion"))}
	if i.Minecraft == "" {
		i.Minecraft = clean(value(l.Game, "--version"))
	}
	paths := slices.Clone(l.ClassPath)
	for n, a := range l.JVM {
		if (a == "-p" || a == "--module-path") && n+1 < len(l.JVM) {
			paths = append(paths, strings.Split(l.JVM[n+1], ";")...)
		}
	}
	if v, ok := libraryVersion(paths, "org/quiltmc/quilt-loader"); ok {
		i.Loader, i.LoaderVersion = "Quilt", v
	} else if v, ok := libraryVersion(paths, "net/fabricmc/fabric-loader"); ok {
		i.Loader, i.LoaderVersion = "Fabric", v
	} else if v := value(l.Game, "--fml.neoForgeVersion"); v != "" {
		i.Loader, i.LoaderVersion = "NeoForge", clean(v)
	} else if v := value(l.Game, "--fml.forgeVersion"); v != "" {
		i.Loader, i.LoaderVersion = "Forge", clean(v)
	} else if v, ok := libraryVersion(paths, "net/neoforged/neoforge"); ok {
		i.Loader, i.LoaderVersion = "NeoForge", v
	} else if v, ok := libraryVersion(paths, "net/minecraftforge/forge"); ok {
		if _, after, found := strings.Cut(v, "-"); found {
			v = after // 1.12.2-14.23.5.2860
		}
		i.Loader, i.LoaderVersion = "Forge", v
	} else if l.Main == "net.minecraft.client.main.Main" || l.Main == "net.minecraft.launchwrapper.Launch" {
		i.Loader = "Vanilla"
	}
	return i
}

var (
	logFabric = regexp.MustCompile(`Loading Minecraft (\S+) with (Fabric|Quilt) Loader (\S+)`)
	logFML    = regexp.MustCompile(`--fml\.mcVersion, ([^,\]\s]+)`)
	logNeo    = regexp.MustCompile(`--fml\.neoForgeVersion, ([^,\]\s]+)`)
	logForge  = regexp.MustCompile(`--fml\.forgeVersion, ([^,\]\s]+)`)
)

// infoFromLog is a guess for instances HeroContainer has not started yet. The
// game writes the log itself, so it is only shown as unverified.
func infoFromLog(r io.Reader) Info {
	var i Info
	s := bufio.NewScanner(io.LimitReader(r, 256<<10))
	s.Buffer(make([]byte, 4096), 256<<10)
	for s.Scan() {
		line := s.Text()
		if m := logFabric.FindStringSubmatch(line); m != nil {
			return Info{Minecraft: clean(m[1]), Loader: m[2], LoaderVersion: clean(m[3])}
		}
		if m := logFML.FindStringSubmatch(line); m != nil {
			i.Minecraft = clean(m[1])
		}
		if m := logNeo.FindStringSubmatch(line); m != nil {
			i.Loader, i.LoaderVersion = "NeoForge", clean(m[1])
		}
		if m := logForge.FindStringSubmatch(line); m != nil {
			i.Loader, i.LoaderVersion = "Forge", clean(m[1])
		}
	}
	return i
}

// Instance is one folder under Modrinth's profiles.
type Instance struct {
	Name     string
	Dir      string
	Mods     int
	Disabled int
	Guess    Info // from the last log; unverified
}

// Look counts what is in one instance folder.
func Look(name, dir string) Instance {
	in := Instance{Name: name, Dir: dir}
	if mods, err := os.ReadDir(filepath.Join(in.Dir, "mods")); err == nil {
		for _, m := range mods {
			switch file := strings.ToLower(m.Name()); {
			case m.IsDir():
			case strings.HasSuffix(file, ".jar"):
				in.Mods++
			case strings.HasSuffix(file, ".jar.disabled"):
				in.Disabled++
			}
		}
	}
	return in
}

// guess reads the versions from the last log.
func (in *Instance) guess() {
	logFile := filepath.Join(in.Dir, "logs", "latest.log")
	if info, err := os.Lstat(logFile); err == nil && info.Mode().IsRegular() {
		if f, err := os.Open(logFile); err == nil {
			in.Guess = infoFromLog(f)
			f.Close()
		}
	}
}

// List returns the instances in a profiles folder, sorted by name.
func List(profiles string) ([]Instance, error) {
	entries, err := os.ReadDir(profiles)
	if err != nil {
		return nil, err
	}
	var out []Instance
	for _, e := range entries {
		if !e.IsDir() {
			continue // links and junctions are not instances
		}
		in := Look(e.Name(), filepath.Join(profiles, e.Name()))
		in.guess()
		out = append(out, in)
	}
	slices.SortFunc(out, func(a, b Instance) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

// Find picks the instance called name. It never guesses: a name that fits no
// instance exactly is an error that lists the likely ones.
func Find(all []Instance, name string) (Instance, error) {
	var exact []Instance
	var near []string
	for _, in := range all {
		if strings.EqualFold(in.Name, name) {
			exact = append(exact, in)
		} else if name != "" && strings.Contains(strings.ToLower(in.Name), strings.ToLower(name)) {
			near = append(near, `"`+in.Name+`"`)
		}
	}
	switch {
	case len(exact) == 1:
		return exact[0], nil
	case len(exact) > 1:
		return Instance{}, errorString("more than one instance is called " + name)
	case len(near) > 0:
		return Instance{}, errorString("no instance is called \"" + name + "\"; did you mean " + strings.Join(near, " or ") + "?")
	}
	return Instance{}, errorString("no instance is called \"" + name + "\" (see: herocontainer list)")
}

type errorString string

func (e errorString) Error() string { return string(e) }

// JavaVersion reads the version a Java runtime states about itself.
func JavaVersion(javaHome string) string {
	data, err := os.ReadFile(filepath.Join(javaHome, "release"))
	if err != nil || len(data) > 64<<10 {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "JAVA_VERSION="); ok {
			return clean(strings.Trim(v, `"`))
		}
	}
	return ""
}
