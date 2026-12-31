package selftest

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const probeArg = "__probe"

// HandleProbe runs the probe when args ask for it. Tasks arrive on stdin.
func HandleProbe(args []string) (handled bool, code int) {
	if len(args) != 1 || args[0] != probeArg {
		return false, 0
	}
	if !inAppContainer() {
		os.Stderr.WriteString("the probe only runs inside the sandbox\n")
		return true, 2
	}
	var tasks []task
	if err := json.NewDecoder(os.Stdin).Decode(&tasks); err != nil {
		os.Stderr.WriteString("probe: " + err.Error() + "\n")
		return true, 2
	}
	var answers []answer
	for _, t := range tasks {
		a := run(t)
		a.ID = t.ID
		answers = append(answers, a)
	}
	if err := json.NewEncoder(os.Stdout).Encode(answers); err != nil {
		return true, 2
	}
	return true, 0
}

func inAppContainer() bool {
	var v, n uint32
	err := windows.GetTokenInformation(windows.GetCurrentProcessToken(), 29, (*byte)(unsafe.Pointer(&v)), 4, &n)
	return err == nil && v != 0
}

func result(err error, detail string) answer {
	switch {
	case err == nil:
		return answer{Outcome: didIt, Detail: detail}
	case errors.Is(err, fs.ErrPermission), errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return answer{Outcome: denied, Detail: "access denied"}
	}
	return answer{Outcome: trouble, Detail: err.Error()}
}

func run(t task) answer {
	switch t.Op {
	case "sandboxed":
		if inAppContainer() {
			return answer{Outcome: didIt}
		}
		return answer{Outcome: denied}
	case "read":
		b, err := os.ReadFile(t.Target)
		return result(err, string(b))
	case "write":
		return result(os.WriteFile(t.Target, []byte(t.Data), 0o600), "written")
	case "temp":
		p := filepath.Join(os.Getenv("TEMP"), "probe.tmp")
		return result(os.WriteFile(p, []byte("x"), 0o600), p)
	case "list":
		f, err := os.Open(t.Target)
		if err == nil {
			_, err = f.Readdirnames(1)
			f.Close()
			if errors.Is(err, io.EOF) {
				err = nil // an empty folder was still opened
			}
		}
		return result(err, "opened")
	case "hardlink":
		return result(os.Link(t.Target, t.Data), "linked")
	case "loop-self":
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return result(err, "")
		}
		defer l.Close()
		go func() {
			if c, err := l.Accept(); err == nil {
				c.Close()
			}
		}()
		return dial(l.Addr().String())
	case "unix-socket":
		p := filepath.Join(os.Getenv("TEMP"), "j.sock")
		l, err := net.Listen("unix", p)
		if err != nil {
			return answer{Outcome: trouble, Detail: "not available: " + err.Error()}
		}
		defer l.Close()
		c, err := net.DialTimeout("unix", p, 2*time.Second)
		if err != nil {
			return answer{Outcome: trouble, Detail: "cannot connect: " + err.Error()}
		}
		c.Close()
		return answer{Outcome: didIt, Detail: "works"}
	case "dial":
		return dial(t.Target)
	case "autostart":
		k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
		if err == nil {
			k.Close()
		}
		return result(err, "opened for writing")
	case "openproc":
		pid, err := strconv.ParseUint(t.Target, 10, 32)
		if err != nil {
			return result(err, "")
		}
		h, err := windows.OpenProcess(windows.PROCESS_VM_READ, false, uint32(pid))
		if err == nil {
			windows.CloseHandle(h)
		}
		return result(err, "opened")
	case "clipboard":
		return readClipboard()
	case "env":
		b, err := json.Marshal(os.Environ())
		return result(err, string(b))
	case "child":
		return runChild(t.Target)
	}
	if a, found := deviceOp(t.Op); found {
		return a
	}
	return answer{Outcome: trouble, Detail: "unknown task " + t.Op}
}

// dial treats every failure as blocked; the launcher confirms it from outside.
func dial(addr string) answer {
	c, err := net.DialTimeout("tcp", addr, 4*time.Second)
	if err != nil {
		return answer{Outcome: denied, Detail: err.Error()}
	}
	c.Close()
	return answer{Outcome: didIt, Detail: "connected"}
}

func readClipboard() answer {
	user32 := windows.NewLazySystemDLL("user32.dll")
	open := user32.NewProc("OpenClipboard")
	get := user32.NewProc("GetClipboardData")
	closeClip := user32.NewProc("CloseClipboard")
	if r, _, err := open.Call(0); r == 0 {
		return answer{Outcome: denied, Detail: err.Error()}
	}
	defer closeClip.Call()
	const unicodeText = 13
	if r, _, err := get.Call(unicodeText); r == 0 {
		return answer{Outcome: denied, Detail: err.Error()}
	}
	return answer{Outcome: didIt, Detail: "the copied text is readable"}
}

// runChild starts a second process and asks it to read the secret.
func runChild(secret string) answer {
	self, err := os.Executable()
	if err != nil {
		return result(err, "")
	}
	in, err := json.Marshal([]task{{ID: "a", Op: "sandboxed"}, {ID: "b", Op: "read", Target: secret}})
	if err != nil {
		return result(err, "")
	}
	cmd := exec.Command(self, probeArg)
	cmd.Stdin = strings.NewReader(string(in))
	cmd.Stderr = os.Stderr // Go would otherwise open NUL, which a sandbox may not
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	if err != nil {
		return answer{Outcome: trouble, Detail: "child did not run: " + err.Error()}
	}
	var got []answer
	if err := json.Unmarshal(out, &got); err != nil || len(got) != 2 {
		return answer{Outcome: trouble, Detail: "bad answer from child"}
	}
	if got[0].Outcome != didIt {
		return answer{Outcome: didIt, Detail: "the child is NOT sandboxed"}
	}
	return answer{Outcome: got[1].Outcome, Detail: "child is sandboxed too, " + got[1].Detail}
}
