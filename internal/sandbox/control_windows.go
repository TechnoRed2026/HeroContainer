package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func objectName(kind, name string) (*uint16, error) {
	return windows.UTF16PtrFromString(`Local\HeroContainer-` + kind + name)
}

// Running reports whether a HeroContainer currently holds this identity.
func Running(name string) bool {
	n, err := objectName("", name)
	if err != nil {
		return false
	}
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, n)
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

// watchStop makes the run listen for "herocontainer stop". The event lives in
// your session's namespace, which the sandbox cannot see.
func watchStop(ctx context.Context, name string) (context.Context, func(), error) {
	n, err := objectName("stop-", name)
	if err != nil {
		return nil, nil, err
	}
	event, err := windows.CreateEvent(nil, 1, 0, n)
	if event == 0 {
		return nil, nil, fmt.Errorf("create stop signal: %w", err)
	}
	windows.ResetEvent(event)
	ctx, cancel := context.WithCancel(ctx)
	var done sync.WaitGroup
	done.Add(1)
	go func() {
		defer done.Done()
		for ctx.Err() == nil {
			if r, _ := windows.WaitForSingleObject(event, 250); r == windows.WAIT_OBJECT_0 {
				cancel()
			}
		}
	}()
	return ctx, func() {
		cancel()
		done.Wait()
		windows.CloseHandle(event)
	}, nil
}

// Stop asks a running game to end. Its HeroContainer closes every process of
// the sandbox and removes the rules.
func Stop(name string) error {
	n, err := objectName("stop-", name)
	if err != nil {
		return err
	}
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, n)
	if err != nil {
		return fmt.Errorf("that game is not running in HeroContainer (%w)", err)
	}
	defer windows.CloseHandle(h)
	return windows.SetEvent(h)
}

const janitorArg = "__janitor"

// startJanitor starts a detached copy of HeroContainer that waits for this
// process to end, then removes anything it left. Stop in Modrinth ends the
// wrapper abruptly, so the run itself gets no chance to.
func startJanitor(name string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, janitorArg, strconv.Itoa(os.Getpid()), name)
	cmd.Dir = filepath.Dir(self)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func runJanitor(pid, name string) int {
	id, err := strconv.ParseUint(pid, 10, 32)
	if err != nil {
		return 2
	}
	if h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(id)); err == nil {
		windows.WaitForSingleObject(h, windows.INFINITE)
		windows.CloseHandle(h)
	}
	time.Sleep(time.Second)
	if err := Recover(name); err != nil && !errors.Is(err, ErrRunning) {
		return 1
	}
	return 0
}

// processPath is the program file of a process.
func processPath(h windows.Handle) string {
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// windowsOwn is true for the console host Windows may start for a program.
func windowsOwn(path string) bool {
	root := os.Getenv("SystemRoot")
	return root != "" && strings.EqualFold(path, filepath.Join(root, "System32", "conhost.exe"))
}

type jobProcesses struct {
	assigned, listed uint32
	ids              [256]uintptr
}

// guardJob keeps checking that every process of the run is inside the expected
// sandbox. One that is not ends the whole job. started is told about the first
// process after the helper that passes. The returned function stops the guard
// and reports what it found; it may be called twice.
func guardJob(job windows.Handle, sid *windows.SID, helper uint32, started func(uint32)) func() error {
	quit := make(chan struct{})
	done := make(chan struct{})
	var failure error
	go func() {
		defer close(done)
		seen := map[uint32]bool{helper: true}
		for {
			var list jobProcesses
			err := windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList,
				uintptr(unsafe.Pointer(&list)), uint32(unsafe.Sizeof(list)), nil)
			if err == nil || errors.Is(err, windows.ERROR_MORE_DATA) {
				for _, raw := range list.ids[:min(list.listed, uint32(len(list.ids)))] {
					pid := uint32(raw)
					if seen[pid] {
						continue
					}
					h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
					if err != nil {
						continue // gone already
					}
					var code uint32
					windows.GetExitCodeProcess(h, &code)
					const stillActive = 259
					if code == stillActive && !windowsOwn(processPath(h)) {
						if err := verify(h, sid); err != nil {
							failure = fmt.Errorf("process %d is not properly sandboxed, everything was stopped: %w", pid, err)
							windows.TerminateJobObject(job, 1)
							windows.CloseHandle(h)
							return
						}
						if started != nil {
							started(pid)
							started = nil
						}
					}
					windows.CloseHandle(h)
					seen[pid] = true
				}
			}
			select {
			case <-quit:
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	}()
	var once sync.Once
	return func() error {
		once.Do(func() { close(quit) })
		<-done
		return failure
	}
}
