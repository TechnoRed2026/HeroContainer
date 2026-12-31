// Package minecraft downloads Minecraft, a mod loader and the right Java, and
// works out the command that starts them. It never starts anything itself.
package minecraft

import (
	"encoding/json"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Version is Mojang's description of one Minecraft version, or a mod loader's
// addition to it.
type Version struct {
	ID         string `json:"id"`
	Inherits   string `json:"inheritsFrom"`
	Type       string `json:"type"`
	MainClass  string `json:"mainClass"`
	Arguments  *Args  `json:"arguments"`
	OldArgs    string `json:"minecraftArguments"` // before 1.13
	Assets     string `json:"assets"`
	AssetIndex struct {
		ID, SHA1, URL string
		Size          int64
	} `json:"assetIndex"`
	Downloads map[string]Artifact `json:"downloads"`
	Java      struct {
		Component string `json:"component"`
		Major     int    `json:"majorVersion"`
	} `json:"javaVersion"`
	Libraries []Library `json:"libraries"`
	Logging   struct {
		Client struct {
			Argument string `json:"argument"`
			File     struct {
				ID, SHA1, URL string
				Size          int64
			} `json:"file"`
		} `json:"client"`
	} `json:"logging"`
}

// Artifact is one downloadable file.
type Artifact struct {
	Path string `json:"path"`
	SHA1 string `json:"sha1"`
	Size int64  `json:"size"`
	URL  string `json:"url"`
}

// Library is one jar the game needs.
type Library struct {
	Name      string `json:"name"`
	URL       string `json:"url"` // a Maven server, when there are no downloads
	SHA1      string `json:"sha1"`
	Size      int64  `json:"size"`
	Downloads *struct {
		Artifact    *Artifact           `json:"artifact"`
		Classifiers map[string]Artifact `json:"classifiers"`
	} `json:"downloads"`
	Rules   []Rule            `json:"rules"`
	Natives map[string]string `json:"natives"`
	Extract struct {
		Exclude []string `json:"exclude"`
	} `json:"extract"`
}

// Rule allows or forbids something on some systems.
type Rule struct {
	Action   string          `json:"action"`
	Features map[string]bool `json:"features"`
	OS       struct {
		Name    string `json:"name"`
		Arch    string `json:"arch"`
		Version string `json:"version"`
	} `json:"os"`
}

// Args are the arguments since 1.13.
type Args struct {
	Game []Arg `json:"game"`
	JVM  []Arg `json:"jvm"`
}

// Arg is a plain argument, or some that depend on rules.
type Arg struct {
	Rules  []Rule
	Values []string
}

func (a *Arg) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		a.Values = make([]string, 1)
		return json.Unmarshal(b, &a.Values[0])
	}
	var full struct {
		Rules []Rule          `json:"rules"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(b, &full); err != nil {
		return err
	}
	a.Rules = full.Rules
	if len(full.Value) > 0 && full.Value[0] == '"' {
		a.Values = make([]string, 1)
		return json.Unmarshal(full.Value, &a.Values[0])
	}
	return json.Unmarshal(full.Value, &a.Values)
}

// allowed applies the rules for 64-bit Windows, the only system there is a
// sandbox for. The last rule that fits decides.
func allowed(rules []Rule, features map[string]bool) bool {
	if len(rules) == 0 {
		return true
	}
	ok := false
	for _, r := range rules {
		fits := (r.OS.Name == "" || r.OS.Name == "windows") && r.OS.Arch != "x86"
		if r.OS.Version != "" { // "^10\\." means Windows 10 and later
			re, err := regexp.Compile(r.OS.Version)
			fits = fits && err == nil && re.MatchString("10.0")
		}
		for name, want := range r.Features {
			fits = fits && features[name] == want
		}
		if fits {
			ok = r.Action == "allow"
		}
	}
	return ok
}

func values(args []Arg, features map[string]bool) []string {
	var out []string
	for _, a := range args {
		if allowed(a.Rules, features) {
			out = append(out, a.Values...)
		}
	}
	return out
}

// coordinate is a Maven name: group:artifact:version[:classifier][@extension].
type coordinate struct{ group, artifact, version, classifier, ext string }

var safePart = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+~-]*$`)

func parseCoordinate(name string) (coordinate, error) {
	c := coordinate{ext: "jar"}
	base, ext, ok := strings.Cut(name, "@")
	if ok {
		c.ext = ext
	}
	parts := strings.Split(base, ":")
	if len(parts) < 3 || len(parts) > 4 {
		return c, fmt.Errorf("bad library name %q", name)
	}
	for _, p := range append(slices.Clone(parts), c.ext) {
		if !safePart.MatchString(p) || strings.Contains(p, "..") {
			return c, fmt.Errorf("bad library name %q", name)
		}
	}
	c.group, c.artifact, c.version = parts[0], parts[1], parts[2]
	if len(parts) == 4 {
		c.classifier = parts[3]
	}
	return c, nil
}

// path is where the file is on a Maven server, with forward slashes.
func (c coordinate) path() string {
	file := c.artifact + "-" + c.version
	if c.classifier != "" {
		file += "-" + c.classifier
	}
	return strings.ReplaceAll(c.group, ".", "/") + "/" + c.artifact + "/" + c.version + "/" + file + "." + c.ext
}

// key names the library without its version.
func (c coordinate) key() string { return c.group + ":" + c.artifact + ":" + c.classifier }

// merge adds a mod loader to a Minecraft version. Where both bring the same
// library, the loader's is used.
func merge(base, add *Version) *Version {
	v := *base
	if add == nil {
		return &v
	}
	v.MainClass = add.MainClass
	theirs := map[string]bool{}
	for _, l := range add.Libraries {
		if c, err := parseCoordinate(l.Name); err == nil {
			theirs[c.key()] = true
		}
	}
	v.Libraries = slices.Clone(add.Libraries)
	for _, l := range base.Libraries {
		if c, err := parseCoordinate(l.Name); err == nil && theirs[c.key()] && len(l.Natives) == 0 {
			continue
		}
		v.Libraries = append(v.Libraries, l)
	}
	if add.OldArgs != "" {
		v.OldArgs = add.OldArgs // these replace the game's
	}
	if add.Arguments != nil {
		var a Args
		if base.Arguments != nil {
			a = *base.Arguments
		}
		a.Game = append(slices.Clone(a.Game), add.Arguments.Game...)
		a.JVM = append(slices.Clone(a.JVM), add.Arguments.JVM...)
		v.Arguments = &a
	}
	return &v
}

// Release is one entry of Mojang's list.
type Release struct {
	ID       string    `json:"id"`
	Type     string    `json:"type"` // release, snapshot, old_beta, old_alpha
	URL      string    `json:"url"`
	SHA1     string    `json:"sha1"`
	Released time.Time `json:"releaseTime"`
}

// javaPlatform is Mojang's name for this PC's kind of Java.
func javaPlatforms() []string {
	if runtime.GOARCH == "arm64" {
		return []string{"windows-arm64", "windows-x64"} // old Java exists for x64 only
	}
	return []string{"windows-x64"}
}
