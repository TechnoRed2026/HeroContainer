package sandbox

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32          = windows.NewLazySystemDLL("kernel32.dll")
	procFindFirstName = kernel32.NewProc("FindFirstFileNameW")
	procFindNextName  = kernel32.NewProc("FindNextFileNameW")
)

// linkNames lists every name one file has.
func linkNames(path string) ([]string, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	if err := procFindFirstName.Find(); err != nil {
		return nil, err
	}
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	h, _, callErr := procFindFirstName.Call(uintptr(unsafe.Pointer(p)), 0,
		uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&buf[0])))
	if windows.Handle(h) == windows.InvalidHandle {
		return nil, fmt.Errorf("list the names of %q: %w", path, callErr)
	}
	defer windows.FindClose(windows.Handle(h))
	var names []string
	for {
		names = append(names, filepath.VolumeName(path)+windows.UTF16ToString(buf))
		n = uint32(len(buf))
		if ok, _, _ := procFindNextName.Call(h, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&buf[0]))); ok == 0 {
			return names, nil
		}
	}
}

// Links finds every link inside root, without following any.
func Links(root string) ([]Link, error) {
	var out []Link
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("cannot check %q: %w", p, err)
		}
		switch {
		case p == root || d.IsDir():
		case d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0:
			l := Link{Path: p, Reparse: true}
			if target, err := os.Readlink(p); err == nil {
				l.Names = []string{target}
			}
			out = append(out, l)
		case d.Type().IsRegular():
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
				names, err := linkNames(p)
				if err != nil {
					return err
				}
				out = append(out, Link{Path: p, Names: names})
			}
		}
		return nil
	})
	return out, err
}
