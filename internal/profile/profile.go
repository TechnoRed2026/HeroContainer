// Package profile keeps HeroContainer's own instances. The game may change
// everything in its instance folder, so what HeroContainer has to rely on (the
// versions, where each mod came from) is kept next to it, out of its reach.
package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"herocontainer/internal/minecraft"
)

// Item is a file that was installed from Modrinth.
type Item struct {
	Project string `json:"project"`
	Version string `json:"version"`
	Title   string `json:"title"`
	Number  string `json:"number,omitempty"` // the version as people write it
	Icon    string `json:"icon,omitempty"`
	SHA512  string `json:"sha512"`
}

// Profile is one instance.
type Profile struct {
	Name          string    `json:"name"`
	Minecraft     string    `json:"minecraft"`
	Loader        string    `json:"loader"`
	LoaderVersion string    `json:"loader_version,omitempty"`
	Memory        int       `json:"memory,omitempty"` // MB
	Created       time.Time `json:"created"`
	Pack          *Item     `json:"pack,omitempty"`
	Source        string    `json:"source,omitempty"` // the Modrinth App folder it was copied from
	// Items are keyed by "mods/name.jar", without ".disabled".
	Items map[string]Item `json:"items,omitempty"`
}

// DefaultMemory is what a new instance may use, in MB.
const DefaultMemory = 4096

// Target is what the instance runs.
func (p Profile) Target() minecraft.Target {
	return minecraft.Target{Minecraft: p.Minecraft, Loader: p.Loader, LoaderVersion: p.LoaderVersion}
}

// MB is the memory the game may use.
func (p Profile) MB() int {
	if p.Memory < 512 {
		return DefaultMemory
	}
	return p.Memory
}

// Store is where the instances are.
type Store struct {
	Dir string

	mu sync.Mutex
}

// GameDir is the folder the game sees.
func (s *Store) GameDir(name string) string { return filepath.Join(s.Dir, "instances", name) }

func (s *Store) file(name string) string { return filepath.Join(s.Dir, "profiles", name+".json") }

var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)

// CheckName says whether a name can be a folder on Windows.
func CheckName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("give the instance a name")
	case len([]rune(name)) > 60:
		return errors.New("the name is too long (60 characters at most)")
	case strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || strings.ContainsRune(`<>:"/\|?*;`, r) }):
		return errors.New(`a name cannot contain < > : " / \ | ? * ;`)
	case name != strings.TrimSpace(name) || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") || reserved.MatchString(name):
		return fmt.Errorf("Windows does not allow the name %q", name)
	}
	return nil
}

// FreeName turns a title into a name that no instance has yet.
func (s *Store) FreeName(title string) string {
	clean := strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`<>:"/\|?*;`, r) {
			return ' '
		}
		return r
	}, title)
	clean = strings.Join(strings.Fields(clean), " ")
	if r := []rune(clean); len(r) > 50 {
		clean = string(r[:50])
	}
	if clean = strings.Trim(clean, " ."); CheckName(clean) != nil {
		clean = "Instance"
	}
	name := clean
	for n := 2; s.taken(name); n++ {
		name = fmt.Sprintf("%s %d", clean, n)
	}
	return name
}

func (s *Store) taken(name string) bool {
	for _, p := range []string{s.GameDir(name), s.file(name)} {
		if _, err := os.Lstat(p); err == nil {
			return true
		}
	}
	return false
}

// Create adds an instance with an empty folder.
func (s *Store) Create(p Profile) error {
	if err := CheckName(p.Name); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taken(p.Name) {
		return fmt.Errorf("there is already an instance called %q", p.Name)
	}
	if err := os.MkdirAll(s.GameDir(p.Name), 0o700); err != nil {
		return err
	}
	p.Created = time.Now()
	return s.save(p)
}

func (s *Store) save(p Profile) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	file := s.file(p.Name)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), file)
}

// Load reads one instance.
func (s *Store) Load(name string) (Profile, error) {
	if s.Dir == "" || CheckName(name) != nil {
		return Profile{}, fs.ErrNotExist
	}
	data, err := os.ReadFile(s.file(name))
	if err != nil {
		return Profile{}, err
	}
	var p Profile
	if err := json.Unmarshal(data, &p); err != nil {
		return Profile{}, fmt.Errorf("%s: %w", s.file(name), err)
	}
	// The file name is the name, also when someone renamed it by hand.
	p.Name = strings.TrimSuffix(filepath.Base(s.file(name)), ".json")
	return p, nil
}

// List returns every instance, sorted by name. Damaged files are skipped.
func (s *Store) List() ([]Profile, error) {
	if s == nil || s.Dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(filepath.Join(s.Dir, "profiles"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Profile
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".json"); ok {
			if p, err := s.Load(name); err == nil {
				out = append(out, p)
			}
		}
	}
	slices.SortFunc(out, func(a, b Profile) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// Change edits one instance.
func (s *Store) Change(name string, edit func(*Profile) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.Load(name)
	if err != nil {
		return err
	}
	if err := edit(&p); err != nil {
		return err
	}
	return s.save(p)
}

// Delete removes an instance with its worlds. Links in it are removed, never
// what they lead to.
func (s *Store) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.Load(name); err != nil {
		return err
	}
	if err := os.RemoveAll(s.GameDir(name)); err != nil {
		return err
	}
	return os.Remove(s.file(name))
}

// Worlds counts the saved worlds of an instance.
func (s *Store) Worlds(name string) int {
	entries, _ := os.ReadDir(filepath.Join(s.GameDir(name), "saves"))
	n := 0
	for _, e := range entries {
		if e.IsDir() {
			n++
		}
	}
	return n
}
