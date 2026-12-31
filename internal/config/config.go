// Package config reads the TOML file that describes one sandboxed game.
package config

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"herocontainer/internal/sandbox"
)

// Config is one game's settings.
type Config struct {
	Java      string   `toml:"java"`     // java.exe to run
	Instance  string   `toml:"instance"` // the game folder, read-write
	Args      []string `toml:"args"`     // everything after java.exe
	ReadOnly  []string `toml:"read_only"`
	ReadWrite []string `toml:"read_write"`
	Internet  bool     `toml:"internet"`
	LAN       bool     `toml:"lan"`
	Clipboard bool     `toml:"clipboard"`
	Mouse     bool     `toml:"mouse"`
}

var fullPath = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// Parse reads a config. A setting it does not know is an error: a misspelled
// name must never be silently ignored in a security tool.
func Parse(text string) (Config, error) {
	c := Config{Internet: true, Mouse: true}
	meta, err := toml.Decode(text, &c)
	if err != nil {
		return Config{}, err
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return Config{}, fmt.Errorf("unknown setting %q", unknown[0].String())
	}
	if c.Java == "" || c.Instance == "" {
		return Config{}, errors.New(`"java" and "instance" must both be set`)
	}
	paths := append([]string{c.Java, c.Instance}, c.ReadOnly...)
	for _, p := range append(paths, c.ReadWrite...) {
		if !fullPath.MatchString(p) {
			return Config{}, fmt.Errorf("%q is not a full path like C:\\folder", p)
		}
	}
	return c, nil
}

// Load reads the config file at path.
func Load(path string) (Config, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	c, err := Parse(string(text))
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

var unsafeName = regexp.MustCompile(`[^a-z0-9._-]+`)

// Identity names the sandbox. Each game folder gets its own, so one game cannot
// use what another was given.
func Identity(instance string) string {
	clean := strings.ToLower(strings.TrimRight(strings.ReplaceAll(instance, "/", `\`), `\`))
	name := clean[strings.LastIndex(clean, `\`)+1:]
	name = strings.Trim(unsafeName.ReplaceAllString(name, "-"), "-.")
	if len(name) > 32 {
		name = name[:32]
	}
	sum := sha256.Sum256([]byte(clean))
	return fmt.Sprintf("hc.%s.%x", name, sum[:4])
}

// javaRoot is the folder a Java runtime needs: the one above its bin folder.
func javaRoot(java string) string {
	dir := filepath.Dir(java)
	if strings.EqualFold(filepath.Base(dir), "bin") {
		return filepath.Dir(dir)
	}
	return dir
}

// Spec turns the config into sandbox rules. home is the game's isolated home
// and file is the config itself, which the game must never be able to change.
func (c Config) Spec(home, file string) sandbox.Spec {
	folders := []sandbox.Folder{
		{Path: filepath.Clean(c.Instance), Access: sandbox.ReadWrite},
		{Path: home, Access: sandbox.ReadWrite, Create: true},
		{Path: javaRoot(filepath.Clean(c.Java)), Access: sandbox.ReadOnly},
	}
	for _, p := range c.ReadOnly {
		folders = append(folders, sandbox.Folder{Path: filepath.Clean(p), Access: sandbox.ReadOnly})
	}
	for _, p := range c.ReadWrite {
		folders = append(folders, sandbox.Folder{Path: filepath.Clean(p), Access: sandbox.ReadWrite})
	}
	// Java takes its home from Windows rather than the environment, so say it
	// again here. They come first: the config's own -D settings still win.
	args := []string{"-Duser.home=" + home, "-Djava.io.tmpdir=" + filepath.Join(home, "Temp")}
	return sandbox.Spec{
		Name:    Identity(c.Instance),
		Program: filepath.Clean(c.Java),
		Args:    append(args, c.Args...),
		Dir:     filepath.Clean(c.Instance),
		Home:    home,
		Folders: folders,
		Keep:    []string{file},

		Internet:     c.Internet,
		LAN:          c.LAN,
		Clipboard:    c.Clipboard,
		Mouse:        c.Mouse,
		DriveLetters: true,
	}
}

// quote writes a TOML string. Single quotes keep Windows backslashes as they are.
func quote(s string) string {
	if !strings.ContainsAny(s, "'\n\r") {
		return "'" + s + "'"
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`).Replace(s) + `"`
}

// Template is the starting config that "init" writes.
func Template(java, instance string) string {
	return `# HeroContainer: one sandboxed game. Lines starting with # are ignored.

# The Java to run, and the game folder it may read and change.
java = ` + quote(java) + `
instance = ` + quote(instance) + `

# Everything after java.exe. "-version" only proves that the sandbox starts.
args = ["-version"]

# More folders, as full paths. read_only is for libraries and assets.
read_only = []
read_write = []

internet = true    # downloads, login and online servers
lan = false        # other devices on your home network
clipboard = false  # true lets mods read whatever you copy
mouse = true       # needed for mouse look
`
}
