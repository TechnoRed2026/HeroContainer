package install

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"herocontainer/internal/launcher"
	"herocontainer/internal/window"
)

const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\HeroContainer`

// ThisPC is where HeroContainer goes for the current Windows user.
func ThisPC() (Paths, error) {
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return Paths{}, err
	}
	menu, err := windows.KnownFolderPath(windows.FOLDERID_Programs, 0)
	if err != nil {
		return Paths{}, err
	}
	// The desktop may be moved, for example into OneDrive; Windows knows where.
	desktop, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil {
		return Paths{}, err
	}
	data, err := launcher.DataDir()
	if err != nil {
		return Paths{}, err
	}
	return Paths{Dir: filepath.Join(local, "Programs", "HeroContainer"), StartMenu: menu, Desktop: desktop, Data: data}, nil
}

type windowsSystem struct{}

func (windowsSystem) Register(e Entry) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for name, value := range map[string]string{
		"DisplayName": "HeroContainer", "DisplayVersion": e.Version, "Publisher": "TechnoRed2026",
		"InstallLocation": e.Dir, "DisplayIcon": e.Icon, "UninstallString": e.Uninstall,
	} {
		if err := k.SetStringValue(name, value); err != nil {
			return err
		}
	}
	for name, value := range map[string]uint32{"NoModify": 1, "NoRepair": 1, "EstimatedSize": e.SizeKB} {
		if err := k.SetDWordValue(name, value); err != nil {
			return err
		}
	}
	return nil
}

func (windowsSystem) Unregister() error {
	err := registry.DeleteKey(registry.CURRENT_USER, uninstallKey)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

// editPath changes the current user's PATH. The kind of value is kept, because
// others may use %variables% in it.
func editPath(edit func(string) string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	old, kind, err := k.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		kind = registry.EXPAND_SZ
	} else if err != nil {
		return err // never overwrite what could not be read
	}
	value := edit(old)
	if value == old {
		return nil
	}
	if kind == registry.EXPAND_SZ {
		err = k.SetExpandStringValue("Path", value)
	} else {
		err = k.SetStringValue("Path", value)
	}
	if err != nil {
		return err
	}
	// Tell Explorer, so that new terminals see it.
	name, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return err
	}
	const broadcast, settingChange, abortIfHung = 0xffff, 0x001a, 0x0002
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		broadcast, settingChange, 0, uintptr(unsafe.Pointer(name)), abortIfHung, 2000, 0)
	return nil
}

func (windowsSystem) AddPath(dir string) error {
	return editPath(func(v string) string { return withPath(v, dir) })
}

func (windowsSystem) RemovePath(dir string) error {
	return editPath(func(v string) string { return withoutPath(v, dir) })
}

// installedVersion is the version that is installed now, or "".
func installedVersion() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, uninstallKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue("DisplayVersion")
	if err != nil {
		return ""
	}
	return v
}

// CreateShortcut writes a .lnk through the Windows shell's own COM object.
func (windowsSystem) CreateShortcut(s Shortcut) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// S_FALSE (already set up) comes back as an error and still needs undoing.
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	const sFalse = syscall.Errno(1)
	if err == nil || errors.Is(err, sFalse) {
		defer windows.CoUninitialize()
	}

	clsid := windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLink := windows.GUID{Data1: 0x000214F9, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile := windows.GUID{Data1: 0x0000010B, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}

	var link *comObject
	const clsctxInprocServer = 1
	hr, _, _ := windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance").Call(
		uintptr(unsafe.Pointer(&clsid)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidShellLink)), uintptr(unsafe.Pointer(&link)))
	if int32(hr) < 0 {
		return fmt.Errorf("CoCreateInstance: 0x%08x", uint32(hr))
	}
	defer link.call(2) // Release

	text := func(method int, value string) error {
		p, err := windows.UTF16PtrFromString(value)
		if err != nil {
			return err
		}
		err = link.call(method, uintptr(unsafe.Pointer(p)))
		runtime.KeepAlive(p)
		return err
	}
	// Positions in IShellLinkW: SetDescription 7, SetWorkingDirectory 9, SetPath 20.
	if err := errors.Join(text(20, s.Target), text(9, s.Dir), text(7, s.Description)); err != nil {
		return err
	}
	var file *comObject
	if err := link.call(0, uintptr(unsafe.Pointer(&iidPersistFile)), uintptr(unsafe.Pointer(&file))); err != nil {
		return err
	}
	defer file.call(2)
	p, err := windows.UTF16PtrFromString(s.Path)
	if err != nil {
		return err
	}
	err = file.call(6, uintptr(unsafe.Pointer(p)), 1) // IPersistFile.Save
	runtime.KeepAlive(p)
	return err
}

type comObject struct{ vtable *[32]uintptr }

func (o *comObject) call(method int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(o.vtable[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(hr) < 0 {
		return fmt.Errorf("Windows error 0x%08x", uint32(hr))
	}
	return nil
}

// gamesRunning stops an install or removal under a game that is being played.
func gamesRunning() error {
	l, err := launcher.New()
	if err != nil {
		return err
	}
	running, err := l.Running()
	if err != nil {
		return err
	}
	if len(running) > 0 {
		return fmt.Errorf("close Minecraft first: %s is running in the sandbox", running[0].Instance)
	}
	return nil
}

// hidden runs one of the installed programs without a console window.
func hidden(exe string, args ...string) *exec.Cmd {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

// Uninstaller answers the uninstall page.
type Uninstaller struct{ paths Paths }

func NewUninstaller() (*Uninstaller, error) {
	p, err := ThisPC()
	return &Uninstaller{p}, err
}

func (u *Uninstaller) Call(method, args string) (any, error) {
	r, err := parse(args)
	if err != nil {
		return nil, err
	}
	if method != "uninstall" {
		return nil, errUnknown
	}
	return nil, u.run(r.Value)
}

// Ask uninstalls with message boxes, for a PC that cannot show the window.
func (u *Uninstaller) Ask() error {
	if !window.Message("Uninstall HeroContainer", "Remove HeroContainer? Your worlds are not touched.", true) {
		return nil
	}
	if err := u.run(false); err != nil {
		return err
	}
	window.Message("Uninstall HeroContainer", "Removed. If you put HeroContainer into Modrinth App's Wrapper hook, clear it there, or its games will not start.", false)
	return nil
}

func (u *Uninstaller) run(data bool) error {
	if err := gamesRunning(); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return Uninstall(u.paths, Removal{
		Data: data, Self: self, Trash: os.TempDir(),
		Cleanup: func() error {
			cli := filepath.Join(u.paths.Dir, "herocontainer.exe")
			if _, err := os.Stat(cli); errors.Is(err, os.ErrNotExist) {
				return nil
			}
			out, err := hidden(cli, "cleanup", "--all").CombinedOutput()
			if err != nil {
				return fmt.Errorf("%w: %s", err, out)
			}
			return nil
		},
	}, windowsSystem{})
}
