// Package store keeps HeroContainer's settings and launch records. Both live in
// HeroContainer's own folder, which no sandbox can write.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"herocontainer/internal/modrinth"
)

// Options are the sandbox choices for one instance or for all of them. Unset
// values fall back to the defaults.
type Options struct {
	Internet  *bool    `toml:"internet,omitempty"`
	LAN       *bool    `toml:"lan,omitempty"`
	Clipboard *bool    `toml:"clipboard,omitempty"`
	Mouse     *bool    `toml:"mouse,omitempty"`
	Java      string   `toml:"java,omitempty"`
	ReadOnly  []string `toml:"read_only,omitempty"`
	ReadWrite []string `toml:"read_write,omitempty"`
}

// Settings is settings.toml.
type Settings struct {
	ClientID string             `toml:"client_id,omitempty"`    // for the Microsoft sign-in
	Modrinth *bool              `toml:"modrinth_app,omitempty"` // also list Modrinth App's instances
	Updates  *bool              `toml:"auto_update,omitempty"`  // unset means yes
	Profiles string             `toml:"profiles,omitempty"`     // Modrinth's instances, if moved
	Defaults Options            `toml:"defaults,omitempty"`
	Instance map[string]Options `toml:"instance,omitempty"`
}

// AutoUpdate reports whether new versions are installed by themselves.
func (s Settings) AutoUpdate() bool { return s.Updates == nil || *s.Updates }

// ShowModrinth reports whether Modrinth App's instances are listed too.
func (s Settings) ShowModrinth() bool {
	if s.Modrinth != nil {
		return *s.Modrinth
	}
	return s.Profiles != ""
}

// Effective is what actually applies to one instance.
type Effective struct {
	Internet, LAN, Clipboard, Mouse bool
	Java                            string
	ReadOnly, ReadWrite             []string
}

// key finds the stored spelling of an instance name; Windows ignores case.
func (s Settings) key(name string) string {
	for k := range s.Instance {
		if strings.EqualFold(k, name) {
			return k
		}
	}
	return name
}

// For works out the settings of an instance. The safe choice is the default:
// internet and mouse on, local network and clipboard off.
func (s Settings) For(name string) Effective {
	e := Effective{Internet: true, Mouse: true}
	for _, o := range []Options{s.Defaults, s.Instance[s.key(name)]} {
		for _, b := range []struct {
			from *bool
			to   *bool
		}{{o.Internet, &e.Internet}, {o.LAN, &e.LAN}, {o.Clipboard, &e.Clipboard}, {o.Mouse, &e.Mouse}} {
			if b.from != nil {
				*b.to = *b.from
			}
		}
		if o.Java != "" {
			e.Java = o.Java
		}
		e.ReadOnly = append(e.ReadOnly, o.ReadOnly...)
		e.ReadWrite = append(e.ReadWrite, o.ReadWrite...)
	}
	return e
}

// Set changes one on/off setting. An empty name changes the default.
func (s *Settings) Set(name, setting string, value bool) error {
	o := s.Defaults
	if name != "" {
		o = s.Instance[s.key(name)]
	}
	switch setting {
	case "internet":
		o.Internet = &value
	case "lan":
		o.LAN = &value
	case "clipboard":
		o.Clipboard = &value
	case "mouse":
		o.Mouse = &value
	default:
		return fmt.Errorf("unknown setting %q", setting)
	}
	if name == "" {
		s.Defaults = o
		return nil
	}
	if s.Instance == nil {
		s.Instance = map[string]Options{}
	}
	s.Instance[s.key(name)] = o
	return nil
}

// Reset makes an instance follow the defaults again, keeping its Java and
// folders.
func (s *Settings) Reset(name string) {
	k := s.key(name)
	o, ok := s.Instance[k]
	if !ok {
		return
	}
	o.Internet, o.LAN, o.Clipboard, o.Mouse = nil, nil, nil, nil
	if o.Java == "" && len(o.ReadOnly) == 0 && len(o.ReadWrite) == 0 {
		delete(s.Instance, k)
		return
	}
	s.Instance[k] = o
}

// Own reports whether an instance has choices of its own.
func (s Settings) Own(name string) bool {
	o := s.Instance[s.key(name)]
	return o.Internet != nil || o.LAN != nil || o.Clipboard != nil || o.Mouse != nil
}

// Store is HeroContainer's folder.
type Store struct{ Dir string }

// SettingsFile is where the settings are kept.
func (s Store) SettingsFile() string { return filepath.Join(s.Dir, "settings.toml") }

// Settings reads settings.toml. A missing file means all defaults; a setting it
// does not know is an error, never silently ignored.
func (s Store) Settings() (Settings, error) {
	var c Settings
	meta, err := toml.DecodeFile(s.SettingsFile(), &c)
	if errors.Is(err, os.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", s.SettingsFile(), err)
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return Settings{}, fmt.Errorf("%s: unknown setting %q", s.SettingsFile(), unknown[0].String())
	}
	return c, nil
}

// SaveSettings replaces settings.toml.
func (s Store) SaveSettings(c Settings) error {
	text, err := toml.Marshal(c)
	if err != nil {
		return err
	}
	header := "# HeroContainer settings. Changed by the menu; you may also edit it.\n"
	return writeFile(s.SettingsFile(), append([]byte(header), text...))
}

// Saved is what a launch needed, kept so the rules can be shown again later
// without starting anything. It holds no login data.
type Saved struct {
	Java     string   `json:"java"`
	JavaHome string   `json:"java_home"`
	Meta     string   `json:"meta"`
	Assets   string   `json:"assets,omitempty"`
	Natives  string   `json:"natives,omitempty"`
	LogConf  string   `json:"log_conf,omitempty"`
	Versions []string `json:"versions,omitempty"`
	Command  []string `json:"command"`       // redacted
	Own      bool     `json:"own,omitempty"` // started by HeroContainer itself
}

// Record is the last sandboxed launch of one instance.
type Record struct {
	Instance string    `json:"instance"`
	Dir      string    `json:"dir"`
	Identity string    `json:"identity"`
	PID      int       `json:"pid"`
	JavaPID  uint32    `json:"java_pid,omitempty"`
	Verified bool      `json:"verified"`
	Started  time.Time `json:"started"`
	Ended    time.Time `json:"ended,omitzero"`
	ExitCode int       `json:"exit_code"`
	Problem  string    `json:"problem,omitempty"`

	Info        modrinth.Info `json:"info"`
	JavaVersion string        `json:"java_version,omitempty"`
	Policy      []string      `json:"policy"`
	Saved       Saved         `json:"saved"`
}

func (s Store) recordFile(identity string) (string, error) {
	if identity == "" || strings.ContainsAny(identity, `\/:`) {
		return "", fmt.Errorf("bad identity %q", identity)
	}
	return filepath.Join(s.Dir, "runs", identity+".json"), nil
}

// SaveRecord writes a record.
func (s Store) SaveRecord(r Record) error {
	file, err := s.recordFile(r.Identity)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(file, data)
}

// Forget removes the record and the settings of an instance that was deleted.
func (s Store) Forget(identity, name string) error {
	file, err := s.recordFile(identity)
	if err != nil {
		return err
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	c, err := s.Settings()
	if err != nil {
		return err
	}
	k := c.key(name)
	if _, ok := c.Instance[k]; !ok {
		return nil
	}
	delete(c.Instance, k)
	return s.SaveSettings(c)
}

// Records returns every saved record, newest first. Damaged ones are skipped.
func (s Store) Records() ([]Record, error) {
	files, err := filepath.Glob(filepath.Join(s.Dir, "runs", "*.json"))
	if err != nil {
		return nil, err
	}
	var out []Record
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var r Record
		if json.Unmarshal(data, &r) == nil && r.Identity != "" {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Record) int { return b.Started.Compare(a.Started) })
	return out, nil
}

// writeFile replaces a file in one step, so a reader never sees half of it.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already after a successful rename
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
