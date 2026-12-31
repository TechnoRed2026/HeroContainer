package launcher

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"herocontainer/internal/modrinth"
	"herocontainer/internal/profile"
	"herocontainer/internal/sandbox"
	"herocontainer/internal/store"
)

// Profiles is the folder that holds Modrinth's instances.
func (l *Launcher) Profiles() (string, error) {
	settings, err := l.Store.Settings()
	if err != nil {
		return "", err
	}
	if settings.Profiles != "" {
		return settings.Profiles, nil
	}
	// A launch shows where they really are, even if you moved Modrinth's folder.
	records, err := l.Store.Records()
	if err != nil {
		return "", err
	}
	if i := slices.IndexFunc(records, func(r store.Record) bool { return !r.Saved.Own }); i >= 0 {
		dir := filepath.Dir(records[i].Dir)
		if _, err := os.Stat(dir); err == nil {
			return dir, nil
		}
	}
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return "", errors.New("APPDATA is not set")
	}
	return filepath.Join(appData, "ModrinthApp", "profiles"), nil
}

// Entry is one instance with everything known about it.
type Entry struct {
	modrinth.Instance
	Own      *profile.Profile // nil for an instance of Modrinth App
	Info     modrinth.Info
	Verified bool          // Info comes from a launch, not from the game's log
	Java     string        // version, "" when unknown
	Last     *store.Record // the last sandboxed launch, or nil
	Running  bool
}

// Instances lists HeroContainer's own instances, then those of Modrinth App when
// they are wanted.
func (l *Launcher) Instances() ([]Entry, error) {
	own, err := l.ownInstances()
	if err != nil {
		return nil, err
	}
	settings, err := l.Store.Settings()
	if err != nil {
		return nil, err
	}
	var all []modrinth.Instance
	if settings.ShowModrinth() {
		profiles, err := l.Profiles()
		if err != nil {
			return nil, err
		}
		if all, err = modrinth.List(profiles); err != nil {
			return own, err
		}
	}
	records, err := l.Store.Records()
	if err != nil {
		return nil, err
	}
	out := own
	for _, in := range all {
		e := Entry{Instance: in, Info: in.Guess}
		if i := slices.IndexFunc(records, func(r store.Record) bool { return modrinth.Same(r.Dir, in.Dir) }); i >= 0 {
			r := records[i]
			e.Last, e.Info, e.Verified, e.Java = &r, r.Info, true, r.JavaVersion
			e.Running = r.Ended.IsZero() && sandbox.Running(r.Identity)
		}
		out = append(out, e)
	}
	return out, nil
}

// Find returns the one instance called name.
func (l *Launcher) Find(name string) (Entry, error) {
	entries, err := l.Instances()
	if err != nil && len(entries) == 0 {
		return Entry{}, err
	}
	// An own instance wins over one of Modrinth App with the same name.
	if i := slices.IndexFunc(entries, func(e Entry) bool { return e.Own != nil && strings.EqualFold(e.Name, name) }); i >= 0 {
		return entries[i], nil
	}
	plain := make([]modrinth.Instance, len(entries))
	for i, e := range entries {
		plain[i] = e.Instance
	}
	in, err := modrinth.Find(plain, name)
	if err != nil {
		return Entry{}, err
	}
	return entries[slices.IndexFunc(entries, func(e Entry) bool { return e.Name == in.Name })], nil
}

// Running lists the sandboxed games that are running now.
func (l *Launcher) Running() ([]store.Record, error) {
	records, err := l.Store.Records()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(records, func(r store.Record) bool {
		return !r.Ended.IsZero() || !sandbox.Running(r.Identity)
	}), nil
}

// Cleanup removes what killed runs left behind. It returns the identities it
// cleaned; games that are running are left alone.
func (l *Launcher) Cleanup() ([]string, error) {
	names, err := sandbox.Leftovers()
	if err != nil {
		return nil, err
	}
	var done []string
	var errs []error
	for _, n := range names {
		switch err := sandbox.Recover(n); {
		case err == nil:
			done = append(done, n)
		case !errors.Is(err, sandbox.ErrRunning):
			errs = append(errs, err)
		}
	}
	return done, errors.Join(errs...)
}

// RemoveProfiles takes away the Windows sandbox identity of every game that has
// a private home here. The homes themselves stay. It returns how many it removed.
func (l *Launcher) RemoveProfiles() (int, error) {
	homes, err := os.ReadDir(filepath.Join(l.Store.Dir, "homes"))
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	done := 0
	var errs []error
	for _, h := range homes {
		if !h.IsDir() {
			continue
		}
		if err := l.Sandbox.Remove(h.Name()); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", h.Name(), err))
			continue
		}
		done++
	}
	return done, errors.Join(errs...)
}
