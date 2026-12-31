package sandbox

// Every rule HeroContainer adds is written in a record first, one per identity,
// in a folder the sandbox cannot write. Whoever cleans up (the run itself, its
// janitor, the next run or "herocontainer cleanup") works from that record.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sys/windows"
)

func recordDir() (string, error) {
	data, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(data, "grants"), nil
}

func recordFile(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, `\/:`) {
		return "", fmt.Errorf("bad sandbox name %q", name)
	}
	dir, err := recordDir()
	return filepath.Join(dir, name+".txt"), err
}

// note adds one line to the record.
func note(name, line string) error {
	file, err := recordFile(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line + "\n")
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// withRuleLock keeps two HeroContainers from editing a shared folder's
// permission list at the same moment, which could drop one of the changes.
func withRuleLock(do func() error) error {
	n, err := windows.UTF16PtrFromString(`Local\HeroContainer-rules`)
	if err != nil {
		return err
	}
	// A Windows mutex belongs to a thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h, err := windows.CreateMutex(nil, false, n)
	if h == 0 {
		return fmt.Errorf("lock permission changes: %w", err)
	}
	defer windows.CloseHandle(h)
	switch r, err := windows.WaitForSingleObject(h, 2*60*1000); r {
	case windows.WAIT_OBJECT_0, windows.WAIT_ABANDONED:
	default:
		return fmt.Errorf("lock permission changes: another HeroContainer is stuck (%v)", err)
	}
	defer windows.ReleaseMutex(h)
	return do()
}

// addRules gives the sandbox its folders.
func addRules(name string, folders []Folder, sid *windows.SID) error {
	for _, f := range folders {
		// Every sandbox can already read Program Files, and no entry can be added.
		if f.Access == ReadOnly && readableByAll(f.Path) {
			continue
		}
		if err := note(name, "folder\t"+f.Path); err != nil {
			return err
		}
		err := withRuleLock(func() error { return setRule(f.Path, sid, windows.GRANT_ACCESS, rights(f.Access)) })
		if err != nil {
			return err
		}
	}
	return nil
}

// recoverLocked removes everything in the record. The caller holds the lock of
// this identity. A line that cannot be undone stays for the next attempt.
func recoverLocked(name string) error {
	file, err := recordFile(name)
	if err != nil {
		return err
	}
	text, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	sid, err := deriveSID(name)
	if err != nil {
		return err
	}
	lines := strings.Split(string(text), "\n")
	var keep []string
	var errs []error
	for i := len(lines) - 1; i >= 0; i-- { // inner folders first
		part := strings.Split(strings.TrimRight(lines[i], "\r"), "\t")
		var err error
		if len(part) == 1 && filepath.IsAbs(part[0]) {
			part = []string{"folder", part[0]} // written by HeroContainer 0.4
		}
		switch {
		case part[0] == "folder" && len(part) == 2:
			if _, statErr := os.Lstat(part[1]); errors.Is(statErr, os.ErrNotExist) {
				continue
			}
			err = withRuleLock(func() error { return setRule(part[1], sid, windows.REVOKE_ACCESS, 0) })
		case part[0] == "drive" && len(part) == 3:
			err = unmapDrive(part[1], part[2])
		case part[0] == "mouse":
			err = removeMouse(name)
		}
		if err != nil {
			keep = append(keep, lines[i])
			errs = append(errs, err)
		}
	}
	if len(keep) == 0 {
		return os.Remove(file)
	}
	return errors.Join(append(errs, os.WriteFile(file, []byte(strings.Join(keep, "\n")+"\n"), 0o600))...)
}

// Recover removes whatever a run that was killed left behind. It returns
// ErrRunning, and changes nothing, while the game is still running.
func Recover(name string) error {
	unlock, err := lock(name)
	if err != nil {
		return err
	}
	defer unlock()
	return recoverLocked(name)
}

// Leftovers names the identities that have rules recorded and are not running.
func Leftovers() ([]string, error) {
	dir, err := recordDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".txt"); ok && !Running(name) {
			out = append(out, name)
		}
	}
	return out, nil
}
