package launcher

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"herocontainer/internal/modrinth"
	"herocontainer/internal/sandbox"
)

// sharedSettings is where Modrinth keeps the settings files it can share between
// instances. With that feature on, it links them into each instance.
func sharedSettings(meta string) string {
	return modrinth.Join(modrinth.Parent(meta), "synced-options")
}

// linksToReplace decides what to do with the links inside an instance. Modrinth's
// shared settings files become private copies for this instance. Any other link
// stops the launch: the game could have made it to get HeroContainer to follow it.
func linksToReplace(links []sandbox.Link, shared string) ([]string, error) {
	var replace []string
	for _, l := range links {
		ok := false
		for _, n := range l.Names {
			ok = ok || modrinth.Under(n, shared)
		}
		if ok && l.Reparse {
			info, err := os.Stat(l.Path)
			switch {
			case errors.Is(err, os.ErrNotExist):
			case err != nil:
				return nil, err
			case info.IsDir():
				return nil, fmt.Errorf("%q is a folder shared between instances; turn that sharing off in Modrinth for this instance", l.Path)
			}
		}
		if !ok {
			what := "a hard link to a file kept elsewhere"
			if l.Reparse {
				what = "a link that leads elsewhere"
			}
			return nil, fmt.Errorf("%q is %s; replace it with a normal file or folder, or delete it", l.Path, what)
		}
		replace = append(replace, l.Path)
	}
	return replace, nil
}

// detach swaps a link for a private copy with the same content. The file it led
// to is not changed.
func detach(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return os.Remove(path) // a link to nothing
	}
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".hc-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already after the rename
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// copyTree copies the plain files of a folder into a new one.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o700)
		case !d.Type().IsRegular():
			return nil
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		return errors.Join(err, out.Close())
	})
}

// freshWorkspace clears what an earlier run left in the folders that may hold
// programs or throwaway files, and gives the game its own copy of the natives.
func freshWorkspace(home, natives, from string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	// RemoveAll removes a link the game may have made, never what it leads to.
	for _, dir := range []string{natives, filepath.Join(home, "Temp")} {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("clear %q: %w", dir, err)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	if from == "" {
		return nil
	}
	if _, err := os.Stat(from); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return copyTree(from, natives)
}
