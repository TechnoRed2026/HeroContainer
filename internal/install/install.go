// Package install puts HeroContainer on a PC and takes it off again, for one
// Windows user and without administrator rights.
package install

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Programs are the files that must be in an install.
var Programs = []string{"herocontainer.exe", "herocontainerw.exe", "HeroContainerApp.exe"}

// documents are installed when the payload has them.
var documents = []string{"README.md", "inter-LICENSE.txt"}

// Paths are the places an install touches.
type Paths struct {
	Dir       string // the programs
	StartMenu string // the Start menu's Programs folder
	Desktop   string
	Data      string // settings, launch records and private game homes
}

// Shortcut is a link to the window.
type Shortcut struct {
	Path, Target, Dir, Description string
}

// Entry is what Windows shows under "Installed apps".
type Entry struct {
	Version, Dir, Icon, Uninstall string
	SizeKB                        uint32
}

// System is what an install needs from Windows, so tests can replace it.
type System interface {
	CreateShortcut(Shortcut) error
	// AddPath makes the programs in a folder work as commands in a terminal.
	AddPath(dir string) error
	RemovePath(dir string) error
	Register(Entry) error
	Unregister() error
}

// App is the installed window program.
func (p Paths) App() string { return filepath.Join(p.Dir, "HeroContainerApp.exe") }

func (p Paths) shortcuts() (menu, desktop string) {
	return filepath.Join(p.StartMenu, "HeroContainer.lnk"), filepath.Join(p.Desktop, "HeroContainer.lnk")
}

// Installed reports whether there is already an install.
func (p Paths) Installed() bool {
	_, err := os.Stat(p.App())
	return err == nil
}

// Request is what to install.
type Request struct {
	Files   fs.FS // the payload
	Desktop bool
	Command bool // herocontainer as a command in a terminal
	Version string
}

// Install copies the programs, adds the shortcuts and registers the app. It
// also updates an older install. Settings and game homes are left alone.
func Install(p Paths, r Request, sys System) error {
	content := map[string][]byte{}
	for _, name := range Programs {
		b, err := fs.ReadFile(r.Files, name)
		if err != nil || len(b) == 0 {
			return fmt.Errorf("this installer is incomplete: %s is missing", name)
		}
		content[name] = b
	}
	for _, name := range documents {
		if b, err := fs.ReadFile(r.Files, name); err == nil {
			content[name] = b
		}
	}
	if err := os.MkdirAll(p.Dir, 0o755); err != nil {
		return err
	}
	if err := replace(p.Dir, content); err != nil {
		return err
	}
	var size int
	for _, b := range content {
		size += len(b)
	}
	menu, desktop := p.shortcuts()
	links := []string{menu}
	if r.Desktop {
		links = append(links, desktop)
	}
	for _, link := range links {
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			return err
		}
		err := sys.CreateShortcut(Shortcut{Path: link, Target: p.App(), Dir: p.Dir, Description: "Play Minecraft inside a sandbox"})
		if err != nil {
			return fmt.Errorf("creating the shortcut %s: %w", link, err)
		}
	}
	if r.Command {
		if err := sys.AddPath(p.Dir); err != nil {
			return fmt.Errorf("adding the herocontainer command: %w", err)
		}
	}
	return sys.Register(Entry{
		Version: r.Version, Dir: p.Dir, Icon: p.App(), Uninstall: `"` + p.App() + `" uninstall`, SizeKB: uint32(size / 1024),
	})
}

const oldMark = ".old-"

// replace writes every file, or leaves the folder as it was. A program that is
// running cannot be overwritten on Windows but can be renamed, so old files are
// moved aside first.
func replace(dir string, content map[string][]byte) (err error) {
	removeOld(dir)
	names := make([]string, 0, len(content))
	for name := range content {
		names = append(names, name)
	}
	slices.Sort(names)

	var staged []string
	defer func() {
		for _, s := range staged {
			os.Remove(s)
		}
	}()
	for _, name := range names {
		f, err := os.CreateTemp(dir, name+".new-*")
		if err != nil {
			return err
		}
		staged = append(staged, f.Name())
		_, werr := f.Write(content[name])
		if err := errors.Join(werr, f.Chmod(0o755), f.Close()); err != nil {
			return err
		}
	}

	type move struct{ target, old string }
	var done []move
	defer func() {
		if err == nil {
			removeOld(dir)
			return
		}
		for _, m := range done {
			os.Remove(m.target)
			if m.old != "" {
				os.Rename(m.old, m.target)
			}
		}
	}()
	for i, name := range names {
		m := move{target: filepath.Join(dir, name)}
		if _, err := os.Lstat(m.target); err == nil {
			m.old = staged[i] + oldMark + "file"
			if err := os.Rename(m.target, m.old); err != nil {
				return fmt.Errorf("replacing %s: %w", name, err)
			}
		}
		done = append(done, m)
		if err := os.Rename(staged[i], m.target); err != nil {
			return fmt.Errorf("installing %s: %w", name, err)
		}
	}
	return nil
}

// removeOld deletes files moved aside earlier. One that is still running stays
// until the next time.
func removeOld(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), oldMark) && !e.IsDir() {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// Removal is how to uninstall.
type Removal struct {
	Data bool // also delete settings and game homes
	// Cleanup removes the sandbox permissions and identities. It runs first,
	// while the program that does it is still there.
	Cleanup func() error
	// Self is the running program; it is moved to Trash instead of deleted.
	Self, Trash string
}

// Uninstall removes what Install added. Only known files are deleted, so
// anything else you put in the folder stays.
func Uninstall(p Paths, r Removal, sys System) error {
	if r.Cleanup != nil {
		if err := r.Cleanup(); err != nil {
			return fmt.Errorf("sandbox permissions could not be removed, so nothing was uninstalled: %w", err)
		}
	}
	menu, desktop := p.shortcuts()
	for _, link := range []string{menu, desktop} {
		if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	removeOld(p.Dir)
	for _, name := range append(slices.Clone(Programs), documents...) {
		file := filepath.Join(p.Dir, name)
		if r.Self != "" && strings.EqualFold(filepath.Base(r.Self), name) && sameFile(r.Self, file) {
			if err := os.Rename(file, filepath.Join(r.Trash, "removed-"+name)); err == nil {
				continue
			}
		}
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w (close every HeroContainer window and try again)", err)
		}
	}
	os.Remove(p.Dir) // only when empty
	if err := sys.RemovePath(p.Dir); err != nil {
		return err
	}
	if r.Data {
		// RemoveAll deletes links and junctions themselves, never what they
		// point at, so a game cannot steer it elsewhere.
		if err := os.RemoveAll(p.Data); err != nil {
			return fmt.Errorf("deleting %s: %w", p.Data, err)
		}
	}
	return sys.Unregister()
}

func samePath(a, b string) bool {
	clean := func(s string) string { return strings.TrimRight(strings.Trim(strings.TrimSpace(s), `"`), `\/`) }
	return strings.EqualFold(clean(a), clean(b))
}

// withPath adds a folder to the end of a PATH value, unless it is there already.
func withPath(value, dir string) string {
	for _, p := range strings.Split(value, ";") {
		if samePath(p, dir) {
			return value
		}
	}
	if value == "" || strings.HasSuffix(value, ";") {
		return value + dir
	}
	return value + ";" + dir
}

// withoutPath takes a folder out of a PATH value and changes nothing else.
func withoutPath(value, dir string) string {
	return strings.Join(slices.DeleteFunc(strings.Split(value, ";"), func(p string) bool { return samePath(p, dir) }), ";")
}

func sameFile(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}
