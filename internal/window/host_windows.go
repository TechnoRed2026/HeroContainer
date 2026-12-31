package window

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"herocontainer/internal/selftest"
	"herocontainer/internal/update"
)

// Host does for the page what only Windows can.
type Host struct {
	Dir string // where herocontainer.exe is
}

// Copy puts text on the clipboard.
func (Host) Copy(text string) error {
	u, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	alloc, lock, unlock, free := kernel32.NewProc("GlobalAlloc"), kernel32.NewProc("GlobalLock"), kernel32.NewProc("GlobalUnlock"), kernel32.NewProc("GlobalFree")
	const gmemMoveable, cfUnicodeText = 0x0002, 13
	h, _, err := alloc.Call(gmemMoveable, uintptr(len(u)*2))
	if h == 0 {
		return err
	}
	p, _, err := lock.Call(h)
	if p == 0 {
		free.Call(h)
		return err
	}
	// p is memory Windows owns, so it does not move under the garbage collector.
	copy(unsafe.Slice(*(**uint16)(unsafe.Pointer(&p)), len(u)), u)
	unlock.Call(h)
	if ok, _, err := user32.NewProc("OpenClipboard").Call(0); ok == 0 {
		free.Call(h)
		return fmt.Errorf("the clipboard is busy: %w", err)
	}
	defer user32.NewProc("CloseClipboard").Call()
	user32.NewProc("EmptyClipboard").Call()
	if r, _, err := user32.NewProc("SetClipboardData").Call(cfUnicodeText, h); r == 0 {
		free.Call(h)
		return err
	}
	return nil
}

// ModrinthExe is where Modrinth App is installed, or "".
func ModrinthExe() string {
	for _, base := range []string{os.Getenv("LOCALAPPDATA"), os.Getenv("ProgramFiles")} {
		if base == "" {
			continue
		}
		p := filepath.Join(base, "Modrinth App", "Modrinth App.exe")
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

// OpenModrinth starts Modrinth App, or brings it up if it is running.
func (Host) OpenModrinth() error {
	target := ModrinthExe()
	if target == "" {
		target = "modrinth://" // Modrinth registers this address wherever it is installed
	}
	if err := shellExecute("open", target); err != nil {
		return errors.New("Modrinth App could not be opened; start it from the Start menu")
	}
	return nil
}

// OpenFolder shows a folder in Explorer.
func (Host) OpenFolder(dir string) error {
	// "explore" only ever opens folders, so this cannot start a program.
	return shellExecute("explore", dir)
}

// OpenPage opens a website in the default browser.
func (Host) OpenPage(address string) error {
	if !strings.HasPrefix(address, "https://") {
		return errors.New("not a website")
	}
	return shellExecute("open", address)
}

// StartUpdate opens a console that brings the source up to date, builds it and
// installs it. It needs git and Go, like the first install.
func (Host) StartUpdate() error {
	for _, tool := range []string{"git", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("%s was not found; install it, sign out of Windows and in again, and retry", tool)
		}
	}
	src := os.Getenv("HEROCONTAINER_SRC")
	if src == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			return errors.New("LOCALAPPDATA is not set")
		}
		src = filepath.Join(local, "HeroContainer", "src")
	}
	_, err := os.Stat(filepath.Join(src, ".git"))
	line, err2 := update.Command(src, err == nil)
	if err2 != nil {
		return err2
	}
	if err := os.MkdirAll(filepath.Dir(src), 0o700); err != nil {
		return err
	}
	// The console closes by itself on success; the scripts must not wait for a key.
	os.Setenv("HEROCONTAINER_NOPAUSE", "1")
	// ShellExecute gives the console real input and output, which exec does not
	// from a program without a console of its own.
	verb, _ := windows.UTF16PtrFromString("open")
	file, _ := windows.UTF16PtrFromString(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"))
	args, err := windows.UTF16PtrFromString(line)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, args, nil, windows.SW_SHOWNORMAL)
}

// Start runs herocontainer.exe, which does the installing and the launching. It
// goes on when this window is closed, so a game is not interrupted.
func (h Host) Start(ctx context.Context, args []string, line func([]byte)) error {
	cmd := exec.CommandContext(ctx, filepath.Join(h.Dir, "herocontainer.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	lines := bufio.NewScanner(out)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		line(lines.Bytes())
	}
	return cmd.Wait()
}

func shellExecute(verb, target string) error {
	v, err := windows.UTF16PtrFromString(verb)
	if err != nil {
		return err
	}
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, v, t, nil, nil, windows.SW_SHOWNORMAL)
}

// NewestJava is the newest Java that Modrinth downloaded.
func (Host) NewestJava() (string, error) { return selftest.NewestJava() }

// SelfTest runs the command-line program's self-test, so what is tested is the
// same program that launches games, without the window's code in it.
func (h Host) SelfTest(ctx context.Context) (selftest.Report, error) {
	cmd := exec.CommandContext(ctx, filepath.Join(h.Dir, "herocontainer.exe"), "selftest", "--json")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	// A failed check ends with exit code 1 and still prints the report.
	for _, line := range bytes.Split(out.Bytes(), []byte("\n")) {
		var report selftest.Report
		if bytes.HasPrefix(line, []byte("{")) && json.Unmarshal(line, &report) == nil {
			return report, nil
		}
	}
	if msg := bytes.TrimSpace(errOut.Bytes()); len(msg) > 0 {
		return selftest.Report{}, errors.New(string(msg))
	}
	if err == nil {
		err = errors.New("the self-test printed no result")
	}
	return selftest.Report{}, err
}
