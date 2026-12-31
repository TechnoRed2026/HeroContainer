package sandbox

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/windows"
)

// realPath follows every link and junction.
func realPath(p string) (string, error) {
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(name, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 32768)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return "", err
	}
	s := windows.UTF16ToString(buf[:n])
	if rest, ok := strings.CutPrefix(s, `\\?\UNC\`); ok {
		return `\\` + rest, nil
	}
	return strings.TrimPrefix(s, `\\?\`), nil
}

// longPath expands short names such as PROGRA~1 without following links.
func longPath(p string) (string, error) {
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, 32768)
	n, err := windows.GetLongPathName(name, &buf[0], uint32(len(buf)))
	if err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:n]), nil
}

// RealPath is realPath for callers that build folder lists.
func RealPath(p string) (string, error) { return realPath(p) }

// resolveFolder checks one folder on disk and returns the path to grant.
//
// A folder reached through a link is refused: the game can turn a folder it may
// write into a junction, which would make the next launch share the target.
func resolveFolder(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	long, err := longPath(abs)
	if err != nil {
		return "", fmt.Errorf("folder %q: %w", p, err)
	}
	real, err := realPath(long)
	if err != nil {
		return "", fmt.Errorf("folder %q: %w", p, err)
	}
	if !strings.EqualFold(filepath.Clean(long), filepath.Clean(real)) {
		return "", fmt.Errorf("refusing %q: it goes through a link or junction to %q; use the real folder", p, real)
	}
	name, err := windows.UTF16PtrFromString(real)
	if err != nil {
		return "", err
	}
	attrs, err := windows.GetFileAttributes(name)
	if err != nil {
		return "", fmt.Errorf("folder %q: %w", p, err)
	}
	if attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return "", fmt.Errorf("refusing %q: not a folder", p)
	}
	return real, checkVolume(real)
}

// checkVolume refuses drives that cannot enforce permissions (FAT, exFAT, network).
func checkVolume(p string) error {
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return err
	}
	root := make([]uint16, 32768)
	if err := windows.GetVolumePathName(name, &root[0], uint32(len(root))); err != nil {
		return fmt.Errorf("drive of %q: %w", p, err)
	}
	if windows.GetDriveType(&root[0]) == windows.DRIVE_REMOTE {
		return fmt.Errorf("refusing %q: network drive", p)
	}
	var flags uint32
	if err := windows.GetVolumeInformation(&root[0], nil, 0, nil, nil, &flags, nil, 0); err != nil {
		return fmt.Errorf("drive of %q: %w", p, err)
	}
	if flags&windows.FILE_PERSISTENT_ACLS == 0 {
		return fmt.Errorf("refusing %q: this drive has no file permissions (FAT or exFAT)", p)
	}
	return nil
}

// checkHardLinks refuses files that also exist under another name. Sharing such a
// file would share it everywhere, possibly including a private one.
func checkHardLinks(root string, replaced []string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("cannot check %q: %w", p, err)
		}
		if !d.Type().IsRegular() || slices.ContainsFunc(replaced, func(r string) bool { return norm(r) == norm(p) }) {
			return nil
		}
		name, err := windows.UTF16PtrFromString(p)
		if err != nil {
			return err
		}
		h, err := windows.CreateFile(name, 0,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if err != nil {
			return fmt.Errorf("cannot check %q: %w", p, err)
		}
		defer windows.CloseHandle(h)
		var info windows.ByHandleFileInformation
		if err := windows.GetFileInformationByHandle(h, &info); err != nil {
			return fmt.Errorf("cannot check %q: %w", p, err)
		}
		if info.NumberOfLinks > 1 {
			return fmt.Errorf("refusing %q: it is a hard link to a file that may be elsewhere", p)
		}
		return nil
	})
}
