package sandbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// golang.org/x/sys/windows does not wrap these, so they are declared here.
var (
	userenv                = windows.NewLazySystemDLL("userenv.dll")
	procCreateProfile      = userenv.NewProc("CreateAppContainerProfile")
	procDeleteProfile      = userenv.NewProc("DeleteAppContainerProfile")
	procDeriveContainerSID = userenv.NewProc("DeriveAppContainerSidFromAppContainerName")
)

const (
	attrSecurityCapabilities = 0x00020009 // PROC_THREAD_ATTRIBUTE_SECURITY_CAPABILITIES
	hresultAlreadyExists     = 0x800700B7

	tokenIsAppContainer  = 29
	tokenAppContainerSid = 31

	uiHandles          = 0x01
	uiReadClipboard    = 0x02
	uiWriteClipboard   = 0x04
	uiSystemParameters = 0x08
	uiGlobalAtoms      = 0x20
	uiDesktop          = 0x40
	uiExitWindows      = 0x80

	capInternetClient = "S-1-15-3-1"
	capPrivateNetwork = "S-1-15-3-3"
)

type securityCapabilities struct {
	AppContainerSid *windows.SID
	Capabilities    *windows.SIDAndAttributes
	CapabilityCount uint32
	Reserved        uint32
}

type appContainer struct{}

// New returns this system's sandbox.
func New() Sandbox { return appContainer{} }

type prepared struct {
	plan   Plan
	helper string // copy of HeroContainer that runs as the second stage
	self   string
	home   string
	dir    string
	env    []string
}

func dataDir() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return "", errors.New("LOCALAPPDATA is not set")
	}
	return filepath.Join(base, "HeroContainer"), nil
}

// deriveSID returns the identity for a name without creating anything.
func deriveSID(name string) (*windows.SID, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	if err := procDeriveContainerSID.Find(); err != nil {
		return nil, err
	}
	var sid *windows.SID
	hr, _, _ := procDeriveContainerSID.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&sid)))
	if hr != 0 {
		return nil, fmt.Errorf("derive sandbox identity: HRESULT 0x%08x", uint32(hr))
	}
	defer windows.FreeSid(sid)
	return sid.Copy()
}

func createProfile(name string) (*windows.SID, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	desc, err := windows.UTF16PtrFromString("HeroContainer sandbox")
	if err != nil {
		return nil, err
	}
	if err := procCreateProfile.Find(); err != nil {
		return nil, err
	}
	var sid *windows.SID
	hr, _, _ := procCreateProfile.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(n)),
		uintptr(unsafe.Pointer(desc)), 0, 0, uintptr(unsafe.Pointer(&sid)))
	switch uint32(hr) {
	case 0:
		defer windows.FreeSid(sid)
		return sid.Copy()
	case hresultAlreadyExists:
		return deriveSID(name)
	}
	return nil, fmt.Errorf("create sandbox profile: HRESULT 0x%08x", uint32(hr))
}

// futurePath is where a folder that does not exist yet would really be.
func futurePath(p string) (string, error) {
	var missing []string
	for dir := filepath.Clean(p); ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(dir); err == nil {
			real, err := resolveFolder(dir)
			return filepath.Join(append([]string{real}, missing...)...), err
		} else if !errors.Is(err, os.ErrNotExist) || filepath.Dir(dir) == dir {
			return "", fmt.Errorf("folder %q: %w", p, err)
		}
		missing = append([]string{filepath.Base(dir)}, missing...)
	}
}

// prepare validates spec and works out the rules. With apply false it changes
// nothing on disk; otherwise it may create the folders marked Create.
func prepare(spec Spec, apply bool) (*prepared, error) {
	if spec.Name == "" || len(spec.Name) > 64 {
		return nil, errors.New("sandbox name must be 1 to 64 characters")
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if self, err = realPath(self); err != nil {
		return nil, err
	}
	data, err := dataDir()
	if err != nil {
		return nil, err
	}
	profile, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	if real, err := realPath(profile); err == nil {
		profile = real
	}

	folders := slices.Clone(spec.Folders)
	later := map[string]bool{}     // folders that only a real run creates
	planned := map[string]string{} // as asked for, to where they will be
	for i, f := range folders {
		_, missing := os.Lstat(f.Path)
		switch {
		case f.Create && errors.Is(missing, os.ErrNotExist) && !apply:
			if folders[i].Path, err = futurePath(f.Path); err != nil {
				return nil, err
			}
			later[folders[i].Path] = true
			planned[filepath.Clean(f.Path)] = folders[i].Path
			continue
		case f.Create && apply:
			if err := os.MkdirAll(f.Path, 0o700); err != nil {
				return nil, err
			}
		}
		if folders[i].Path, err = resolveFolder(f.Path); err != nil {
			return nil, err
		}
	}
	protected := ProtectedPaths(profile)
	// A protected place may itself be moved elsewhere with a junction.
	for _, p := range slices.Clone(protected) {
		if real, err := realPath(filepath.FromSlash(p.Path)); err == nil && norm(real) != norm(p.Path) {
			protected = append(protected, Protected{Path: real, What: p.What})
		}
	}
	binDir := filepath.Join(data, "bin")
	sum, err := fileHash(self)
	if err != nil {
		return nil, err
	}
	helper := filepath.Join(binDir, "herocontainer-inside-"+sum+".exe")
	own := []string{self, data, helper}
	for _, file := range spec.Keep {
		if real, err := realPath(file); err == nil {
			file = real
		}
		own = append(own, file)
	}
	if err := CheckFolders(folders, protected, own); err != nil {
		return nil, err
	}
	for _, f := range folders {
		if later[f.Path] {
			continue
		}
		var replaced []string
		if !apply {
			replaced = spec.Replaced
		}
		if err := checkHardLinks(f.Path, replaced); err != nil {
			return nil, err
		}
	}

	inside := func(p string, needWrite bool) (string, error) {
		if future, ok := planned[filepath.Clean(p)]; ok {
			return future, nil
		}
		real, err := realPath(p)
		if err != nil {
			return "", fmt.Errorf("folder %q: %w", p, err)
		}
		for _, f := range folders {
			if within(real, f.Path) && (!needWrite || f.Access == ReadWrite) {
				return real, nil
			}
		}
		return "", fmt.Errorf("%q is not inside a shared folder", p)
	}
	home, err := inside(spec.Home, true)
	if err != nil {
		return nil, fmt.Errorf("sandbox home: %w", err)
	}
	dir, err := inside(spec.Dir, false)
	if err != nil {
		return nil, fmt.Errorf("working folder: %w", err)
	}

	sid, err := deriveSID(spec.Name)
	if err != nil {
		return nil, err
	}

	// The first stage gets the real APPDATA because Windows needs it to set the
	// sandbox up. The second stage replaces it before the program starts.
	env := baseEnv(os.Environ())
	for _, name := range []string{"APPDATA", "LOCALAPPDATA"} {
		env = append(env, name+"="+os.Getenv(name))
	}

	p := &prepared{self: self, home: home, dir: dir, env: env, helper: helper}
	p.plan = Plan{
		Identity: spec.Name + " (Windows AppContainer)",
		SID:      sid.String(),
		Folders:  append(folders, Folder{Path: binDir, Access: ReadOnly}),
		Command:  Redact(append([]string{spec.Program}, spec.Args...)),
		JobLimits: []string{
			"every process is closed when HeroContainer exits",
			"no handles to other programs' windows, no desktop switching, no shutdown",
			"no system settings changes, no global atoms",
			"HeroContainer's console is not shared",
		},
		Env: append(baseEnv(os.Environ()), isolatedEnv(home)...),
		Notes: []string{
			"Windows lets every sandbox read most of C:\\Windows and Program Files.",
			"Connections to other programs on this PC (127.0.0.1) are blocked.",
			"NOT blocked: recording your microphone and taking pictures of your screen.",
		},
	}
	for _, pr := range protected {
		p.plan.NeverShared = append(p.plan.NeverShared, filepath.FromSlash(pr.Path)+"  ("+pr.What+")")
	}
	if spec.DriveLetters {
		p.plan.Notes = append(p.plan.Notes, "Each folder above gets a temporary drive letter while the program runs.")
	}
	if spec.Internet {
		p.plan.Capabilities = append(p.plan.Capabilities, "internetClient (outgoing internet)")
	}
	if spec.LAN {
		p.plan.Capabilities = append(p.plan.Capabilities, "privateNetworkClientServer (local network)")
	}
	if spec.Mouse {
		p.plan.Capabilities = append(p.plan.Capabilities,
			"mouse capture (the sandbox can move and trap the pointer; adds one entry to your desktop session's permissions while it runs)")
	}
	if spec.Clipboard {
		p.plan.JobLimits = append(p.plan.JobLimits, "clipboard ALLOWED: mods can read what you copy")
	} else {
		p.plan.JobLimits = append(p.plan.JobLimits, "clipboard blocked")
	}
	return p, nil
}

func (appContainer) Plan(spec Spec) (Plan, error) {
	p, err := prepare(spec, false)
	if err != nil {
		return Plan{}, err
	}
	return p.plan, nil
}

// fileHash is a short fingerprint of a file.
func fileHash(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum[:4]), nil
}

// installHelper copies this program to a folder the sandbox can only read.
func installHelper(self, dst string) error {
	want, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	if have, err := os.ReadFile(dst); err == nil && sha256.Sum256(have) == sha256.Sum256(want) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	return os.WriteFile(dst, want, 0o700)
}

func (appContainer) Remove(name string) error {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	if err := procDeleteProfile.Find(); err != nil {
		return err
	}
	if err := Recover(name); err != nil {
		return err
	}
	if hr, _, _ := procDeleteProfile.Call(uintptr(unsafe.Pointer(n))); hr != 0 {
		return fmt.Errorf("delete sandbox profile: HRESULT 0x%08x", uint32(hr))
	}
	data, err := dataDir()
	if err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(data, "bin")) // game homes stay
}

// lock stops two runs with one identity: the first to end would take the
// permissions away from the other.
func lock(name string) (unlock func(), err error) {
	n, err := windows.UTF16PtrFromString(`Local\HeroContainer-` + name)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateMutex(nil, false, n)
	if err != nil {
		if h != 0 {
			windows.CloseHandle(h)
		}
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return nil, ErrRunning
		}
		return nil, fmt.Errorf("lock sandbox: %w", err)
	}
	return func() { windows.CloseHandle(h) }, nil
}

func (a appContainer) Run(ctx context.Context, spec Spec) (code int, err error) {
	unlock, err := lock(spec.Name)
	if err != nil {
		return -1, err
	}
	defer unlock()
	ctx, stopped, err := watchStop(ctx, spec.Name)
	if err != nil {
		return -1, err
	}
	defer stopped()
	if spec.Janitor {
		if err := startJanitor(spec.Name); err != nil {
			return -1, fmt.Errorf("start cleanup watcher: %w", err)
		}
	}
	if spec.BeforeStart != nil {
		if err := spec.BeforeStart(); err != nil {
			return -1, err
		}
	}
	p, err := prepare(spec, true)
	if err != nil {
		return -1, err
	}
	if err := installHelper(p.self, p.helper); err != nil {
		return -1, fmt.Errorf("install sandbox helper: %w", err)
	}
	sid, err := createProfile(spec.Name)
	if err != nil {
		return -1, err
	}
	// Undo what a killed run left behind before adding anything.
	if err := recoverLocked(spec.Name); err != nil {
		return -1, fmt.Errorf("clean up after an earlier run: %w", err)
	}
	// Everything added from here on is written down first, so it can be removed
	// even if this process is killed.
	defer func() {
		if rerr := recoverLocked(spec.Name); rerr != nil {
			err = errors.Join(err, fmt.Errorf("remove sandbox rules: %w", rerr))
		}
	}()
	if err := addRules(spec.Name, p.plan.Folders, sid); err != nil {
		return -1, err
	}
	var extra []*windows.SID
	if spec.Mouse {
		if err := note(spec.Name, "mouse"); err != nil {
			return -1, err
		}
		mouse, merr := allowMouse(spec.Name)
		if merr != nil {
			return -1, fmt.Errorf("allow mouse capture: %w", merr)
		}
		extra = append(extra, mouse)
	}
	if spec.DriveLetters {
		var drives []drive
		for i, f := range spec.Folders {
			real := p.plan.Folders[i].Path // the same folder, fully resolved
			if nested(i, p.plan.Folders[:len(spec.Folders)]) {
				continue // reached through the drive of the folder around it
			}
			letter, merr := mapDrive(spec.Name, real)
			if merr != nil {
				return -1, merr
			}
			drives = append(drives, drive{filepath.Clean(f.Path), letter}, drive{real, letter})
		}
		spec.Program = useDrives(spec.Program, drives)
		spec.Args = slices.Clone(spec.Args)
		for i := range spec.Args {
			spec.Args[i] = useDrives(spec.Args[i], drives)
		}
		p.home, p.dir = useDrives(p.home, drives), useDrives(p.dir, drives)
	}
	return launch(ctx, spec, p, sid, extra)
}

// nested reports whether folder i lies inside another of the folders.
func nested(i int, folders []Folder) bool {
	for j, f := range folders {
		if j != i && within(folders[i].Path, f.Path) && norm(folders[i].Path) != norm(f.Path) {
			return true
		}
	}
	return false
}

func newJob(clipboard bool) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create job object: %w", err)
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		windows.CloseHandle(job)
		return 0, fmt.Errorf("set job limits: %w", err)
	}
	ui := windows.JOBOBJECT_BASIC_UI_RESTRICTIONS{UIRestrictionsClass: uiHandles | uiSystemParameters |
		uiGlobalAtoms | uiDesktop | uiExitWindows}
	if !clipboard {
		ui.UIRestrictionsClass |= uiReadClipboard | uiWriteClipboard
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectBasicUIRestrictions,
		uintptr(unsafe.Pointer(&ui)), uint32(unsafe.Sizeof(ui))); err != nil {
		windows.CloseHandle(job)
		return 0, fmt.Errorf("set window limits: %w", err)
	}
	return job, nil
}

// stdio holds the pipes between HeroContainer and the sandboxed program.
type stdio struct {
	child   [3]*os.File
	parent  []*os.File
	copying sync.WaitGroup
}

func newStdio(spec Spec) (*stdio, error) {
	s := &stdio{}
	if spec.Stdin == nil {
		spec.Stdin = bytes.NewReader(nil)
	}
	if spec.Stdout == nil {
		spec.Stdout = io.Discard
	}
	if spec.Stderr == nil {
		spec.Stderr = io.Discard
	}
	for i := range 3 {
		r, w, err := os.Pipe()
		if err != nil {
			s.close()
			return nil, err
		}
		child, parent := w, r
		if i == 0 {
			child, parent = r, w
		}
		s.child[i] = child
		s.parent = append(s.parent, parent)
		if err := windows.SetHandleInformation(windows.Handle(child.Fd()),
			windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			s.close()
			return nil, err
		}
	}
	go func() { // ends when the program stops reading or the pipe is closed
		io.Copy(s.parent[0], spec.Stdin)
		s.parent[0].Close()
	}()
	for i, out := range []io.Writer{spec.Stdout, spec.Stderr} {
		src := s.parent[i+1]
		s.copying.Add(1)
		go func() {
			defer s.copying.Done()
			io.Copy(out, src)
		}()
	}
	return s, nil
}

func (s *stdio) closeChild() {
	for i, f := range s.child {
		if f != nil {
			f.Close()
			s.child[i] = nil
		}
	}
}

func (s *stdio) close() {
	s.closeChild()
	for _, f := range s.parent {
		f.Close()
	}
}

func envBlock(env []string) (*uint16, error) {
	env = slices.Clone(env)
	slices.SortFunc(env, func(a, b string) int { return strings.Compare(strings.ToUpper(a), strings.ToUpper(b)) })
	var block []uint16
	for _, kv := range env {
		u, err := windows.UTF16FromString(kv)
		if err != nil {
			return nil, err
		}
		block = append(block, u...)
	}
	block = append(block, 0)
	return &block[0], nil
}

func isAppContainer(token windows.Token) (bool, error) {
	var v, n uint32
	if err := windows.GetTokenInformation(token, tokenIsAppContainer, (*byte)(unsafe.Pointer(&v)), 4, &n); err != nil {
		return false, fmt.Errorf("check sandbox token: %w", err)
	}
	return v != 0, nil
}

// verify makes sure the still-suspended process really has the expected sandbox.
func verify(process windows.Handle, want *windows.SID) error {
	var token windows.Token
	if err := windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		return fmt.Errorf("check sandbox token: %w", err)
	}
	defer token.Close()
	ok, err := isAppContainer(token)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("Windows did not put the process in a sandbox")
	}
	buf := make([]uint64, 32) // TOKEN_APPCONTAINER_INFORMATION followed by the SID
	var n uint32
	if err := windows.GetTokenInformation(token, tokenAppContainerSid,
		(*byte)(unsafe.Pointer(&buf[0])), uint32(len(buf)*8), &n); err != nil {
		return fmt.Errorf("check sandbox identity: %w", err)
	}
	got := *(**windows.SID)(unsafe.Pointer(&buf[0]))
	if got == nil || !got.Equals(want) {
		return errors.New("process has the wrong sandbox identity")
	}
	runtime.KeepAlive(buf)
	return nil
}

func launch(ctx context.Context, spec Spec, p *prepared, sid *windows.SID, extra []*windows.SID) (int, error) {
	var names []string
	if spec.Internet {
		names = append(names, capInternetClient)
	}
	if spec.LAN {
		names = append(names, capPrivateNetwork)
	}
	var caps []windows.SIDAndAttributes
	for _, name := range names {
		c, err := windows.StringToSid(name)
		if err != nil {
			return -1, err
		}
		caps = append(caps, windows.SIDAndAttributes{Sid: c, Attributes: windows.SE_GROUP_ENABLED})
	}
	for _, c := range extra {
		caps = append(caps, windows.SIDAndAttributes{Sid: c, Attributes: windows.SE_GROUP_ENABLED})
	}
	sc := securityCapabilities{AppContainerSid: sid, CapabilityCount: uint32(len(caps))}
	if len(caps) > 0 {
		sc.Capabilities = &caps[0]
	}

	pipes, err := newStdio(spec)
	if err != nil {
		return -1, fmt.Errorf("create pipes: %w", err)
	}
	defer pipes.close()
	handles := []windows.Handle{
		windows.Handle(pipes.child[0].Fd()),
		windows.Handle(pipes.child[1].Fd()),
		windows.Handle(pipes.child[2].Fd()),
	}

	attrs, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return -1, err
	}
	defer attrs.Delete()
	if err := attrs.Update(attrSecurityCapabilities, unsafe.Pointer(&sc), unsafe.Sizeof(sc)); err != nil {
		return -1, fmt.Errorf("set sandbox attribute: %w", err)
	}
	// Only these three handles cross into the sandbox.
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]),
		uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
		return -1, fmt.Errorf("set handle list: %w", err)
	}

	job, err := newJob(spec.Clipboard)
	if err != nil {
		return -1, err
	}
	defer windows.CloseHandle(job) // also ends anything still running

	args := append([]string{p.helper, helperArg, p.home, "--", spec.Program}, spec.Args...)
	app, err := windows.UTF16PtrFromString(p.helper)
	if err != nil {
		return -1, err
	}
	line := windows.ComposeCommandLine(args)
	if n := len(utf16.Encode([]rune(line))); n > 32766 {
		return -1, fmt.Errorf("the command to start Java is %d characters long and Windows allows 32766; "+
			"remove some mods with many libraries or shorten your Java arguments", n)
	}
	cmdline, err := windows.UTF16PtrFromString(line)
	if err != nil {
		return -1, err
	}
	dir, err := windows.UTF16PtrFromString(p.dir)
	if err != nil {
		return -1, err
	}
	env, err := envBlock(p.env)
	if err != nil {
		return -1, err
	}

	si := &windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(*si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = handles[0], handles[1], handles[2]
	var pi windows.ProcessInformation
	err = windows.CreateProcess(app, cmdline, nil, nil, true,
		windows.CREATE_SUSPENDED|windows.DETACHED_PROCESS|windows.CREATE_UNICODE_ENVIRONMENT|windows.EXTENDED_STARTUPINFO_PRESENT,
		env, dir, &si.StartupInfo, &pi)
	runtime.KeepAlive(caps)
	runtime.KeepAlive(&sc)
	pipes.closeChild()
	if err != nil {
		return -1, fmt.Errorf("start sandboxed process: %w", err)
	}
	defer windows.CloseHandle(pi.Process)
	defer windows.CloseHandle(pi.Thread)

	abort := func(err error) (int, error) {
		windows.TerminateProcess(pi.Process, 1)
		return -1, err
	}
	if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		// Windows does not allow window limits on a job nested inside another one.
		return abort(fmt.Errorf("put process in job (if your terminal or IDE already uses one, "+
			"start herocontainer.exe from Command Prompt or by double-click): %w", err))
	}
	if err := verify(pi.Process, sid); err != nil {
		return abort(err)
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		return abort(fmt.Errorf("resume process: %w", err))
	}

	stop := context.AfterFunc(ctx, func() { windows.TerminateJobObject(job, 1) })
	defer stop()
	stopGuard := guardJob(job, sid, pi.ProcessId, spec.Started)
	defer stopGuard()
	if _, err := windows.WaitForSingleObject(pi.Process, windows.INFINITE); err != nil {
		return abort(err)
	}
	if err := stopGuard(); err != nil {
		return -1, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(pi.Process, &code); err != nil {
		return -1, err
	}
	// Close leftover processes so the output pipes reach their end.
	windows.TerminateJobObject(job, 1)
	pipes.copying.Wait()
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	return int(code), nil
}
