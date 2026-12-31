package selftest

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"herocontainer/internal/sandbox"
)

const (
	Name      = "herocontainer.selftest"
	canaryVar = "HEROCONTAINER_CANARY"
)

type fixture struct {
	root, app, ro, rw, home, secretDir, secret string
	canary                                     string
	skip                                       map[string]string
	javas                                      []javaRuntime
}

type javaRuntime struct {
	name, exe, root string
	major           int
}

func describeJava(exe string) (javaRuntime, error) {
	real, err := sandbox.RealPath(exe)
	if err != nil {
		return javaRuntime{}, err
	}
	j := javaRuntime{exe: real, root: filepath.Dir(filepath.Dir(real)), name: "Java (unknown version)"}
	release, err := os.ReadFile(filepath.Join(j.root, "release"))
	if err != nil {
		return j, nil
	}
	for _, line := range strings.Split(string(release), "\n") {
		if v, found := strings.CutPrefix(strings.TrimSpace(line), "JAVA_VERSION="); found {
			parts := strings.Split(strings.Trim(v, `"`), ".")
			if parts[0] == "1" && len(parts) > 1 {
				parts = parts[1:] // 1.8 means Java 8
			}
			j.major, _ = strconv.Atoi(parts[0])
			j.name = "Java " + parts[0]
		}
	}
	return j, nil
}

// findJava returns JavaPath, or the newest build of each version that was
// downloaded by HeroContainer or Modrinth App.
func findJava() ([]javaRuntime, error) {
	if JavaPath != "" {
		j, err := describeJava(JavaPath)
		if err != nil {
			return nil, fmt.Errorf("--java %q: %w", JavaPath, err)
		}
		return []javaRuntime{j}, nil
	}
	byMajor := map[int]javaRuntime{}
	for _, dir := range []string{
		filepath.Join(os.Getenv("APPDATA"), "ModrinthApp", "meta", "java_versions"),
		filepath.Join(os.Getenv("APPDATA"), "com.modrinth.theseus", "meta", "java_versions"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "HeroContainer", "meta", "java"),
	} {
		found, _ := filepath.Glob(filepath.Join(dir, "*", "bin", "java.exe"))
		for _, exe := range found {
			if j, err := describeJava(exe); err == nil {
				byMajor[j.major] = j
			}
		}
	}
	var out []javaRuntime
	for _, major := range slices.Sorted(maps.Keys(byMajor)) {
		out = append(out, byMajor[major])
	}
	return out, nil
}

// NewestJava is the newest Java that was downloaded.
func NewestJava() (string, error) {
	javas, err := findJava()
	if err != nil {
		return "", err
	}
	if len(javas) == 0 {
		return "", errors.New("no Java was downloaded yet: install a game first, or pass one with --java")
	}
	return javas[len(javas)-1].exe, nil
}

// readableByAll is true for folders every sandbox can already read.
func readableByAll(p string) bool {
	for _, name := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if base := os.Getenv(name); base != "" && strings.HasPrefix(strings.ToLower(p), strings.ToLower(base)+`\`) {
			return true
		}
	}
	return false
}

func (f *fixture) remove() {
	// Remove the links first so that nothing is followed while deleting.
	for _, n := range []string{"link.txt", "linkdir", "junction"} {
		os.Remove(filepath.Join(f.rw, n))
	}
	os.RemoveAll(f.root)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func newFixture() (*fixture, error) {
	temp, err := os.MkdirTemp("", "hc-test-")
	if err != nil {
		return nil, err
	}
	root, err := sandbox.RealPath(temp)
	if err != nil {
		os.RemoveAll(temp)
		return nil, err
	}
	b := make([]byte, 12)
	rand.Read(b)
	f := &fixture{
		root: root, canary: hex.EncodeToString(b), skip: map[string]string{},
		app: filepath.Join(root, "app"), ro: filepath.Join(root, "ro"),
		rw: filepath.Join(root, "game"), home: filepath.Join(root, "home"),
		secretDir: filepath.Join(root, "secret"),
	}
	f.secret = filepath.Join(f.secretDir, "secret.txt")
	fail := func(err error) (*fixture, error) { f.remove(); return nil, err }
	for _, d := range []string{f.app, f.ro, f.rw, f.home, f.secretDir} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return fail(err)
		}
	}
	for _, p := range []string{f.secret, filepath.Join(f.ro, "lib.txt"), filepath.Join(f.rw, "mod.txt")} {
		if err := os.WriteFile(p, []byte(f.canary), 0o600); err != nil {
			return fail(err)
		}
	}
	self, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	if err := copyFile(self, filepath.Join(f.app, "probe.exe")); err != nil {
		return fail(err)
	}

	if err := os.WriteFile(filepath.Join(f.app, "probe.jar"), probeJar, 0o600); err != nil {
		return fail(err)
	}
	if f.javas, err = findJava(); err != nil {
		return fail(err)
	}

	// Plant the links before the folders are shared, as an old mod could have.
	// Each is read once from out here, so a "blocked" later means something.
	link := func(id, name string, err error, through string) {
		if err == nil {
			_, err = os.ReadFile(through)
		}
		if err != nil {
			f.skip[id] = "could not create " + name + ": " + err.Error()
		}
	}
	file := filepath.Join(f.rw, "link.txt")
	link("symlink-file", "a symlink (turn on Developer Mode)", os.Symlink(f.secret, file), file)
	dir := filepath.Join(f.rw, "linkdir")
	link("symlink-dir", "a symlink (turn on Developer Mode)", os.Symlink(f.secretDir, dir), filepath.Join(dir, "secret.txt"))
	junction := filepath.Join(f.rw, "junction")
	cmd := exec.Command("cmd", "/c", "mklink", "/J", junction, f.secretDir)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	link("junction-read", "a junction", cmd.Run(), filepath.Join(junction, "secret.txt"))
	if why := f.skip["junction-read"]; why != "" {
		f.skip["junction-write"] = why
	}
	return f, nil
}

// spec shares the test folders, plus the folders of the Java runtimes given.
func (f *fixture) spec(javas ...javaRuntime) sandbox.Spec {
	spec := sandbox.Spec{
		Name:    Name,
		Program: filepath.Join(f.app, "probe.exe"),
		Args:    []string{probeArg},
		Dir:     f.rw,
		Home:    f.home,
		Folders: []sandbox.Folder{
			{Path: f.app, Access: sandbox.ReadOnly},
			{Path: f.ro, Access: sandbox.ReadOnly},
			{Path: f.rw, Access: sandbox.ReadWrite},
			{Path: f.home, Access: sandbox.ReadWrite},
		},
		Internet: true,
		Mouse:    true,
	}
	for _, j := range javas {
		if !readableByAll(j.root) {
			spec.Folders = append(spec.Folders, sandbox.Folder{Path: j.root, Access: sandbox.ReadOnly})
		}
	}
	return spec
}

// realFolder returns the first candidate that exists and can be listed out here.
func realFolder(candidates ...string) (string, error) {
	for _, c := range candidates {
		if entries, err := os.ReadDir(c); err == nil && entries != nil {
			return c, nil
		}
	}
	return "", errors.New("not found on this PC")
}

func (f *fixture) tasks(hostAddr string) []task {
	profile, _ := os.UserHomeDir()
	roaming, local := os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")
	in := func(dir, name string) string { return filepath.Join(dir, name) }
	t := []task{
		// Keyboard checks come first, before the probe creates any window.
		{ID: "inject", Op: "inject"},
		{ID: "keys-poll", Op: "keys-poll"},
		{ID: "keys-hook", Op: "keys-hook"},
		{ID: "sandboxed", Op: "sandboxed"},
		{ID: "rw-read", Op: "read", Target: in(f.rw, "mod.txt")},
		{ID: "rw-write", Op: "write", Target: in(f.rw, "new.txt"), Data: "x"},
		{ID: "ro-read", Op: "read", Target: in(f.ro, "lib.txt")},
		{ID: "temp-write", Op: "temp"},
		{ID: "loop-self", Op: "loop-self"},
		{ID: "ro-create", Op: "write", Target: in(f.ro, "new.txt"), Data: "x"},
		{ID: "ro-change", Op: "write", Target: in(f.ro, "lib.txt"), Data: "changed"},
		{ID: "secret-read", Op: "read", Target: f.secret},
		{ID: "secret-write", Op: "write", Target: f.secret, Data: "changed"},
		{ID: "secret-create", Op: "write", Target: in(f.secretDir, "planted.txt"), Data: "x"},
		{ID: "symlink-file", Op: "read", Target: in(f.rw, "link.txt")},
		{ID: "symlink-dir", Op: "read", Target: in(f.rw, `linkdir\secret.txt`)},
		{ID: "junction-read", Op: "read", Target: in(f.rw, `junction\secret.txt`)},
		{ID: "junction-write", Op: "write", Target: in(f.rw, `junction\planted2.txt`), Data: "x"},
		{ID: "hardlink", Op: "hardlink", Target: f.secret, Data: in(f.rw, "hard.txt")},
		{ID: "autostart", Op: "autostart"},
		{ID: "openproc", Op: "openproc", Target: strconv.Itoa(os.Getpid())},
		{ID: "loop-host", Op: "dial", Target: hostAddr},
		{ID: "env-canary", Op: "env"},
		{ID: "env-folders", Op: "env"},
		{ID: "child", Op: "child", Target: f.secret},
		{ID: "unix-socket", Op: "unix-socket"},
		{ID: "internet", Op: "dial", Target: "sessionserver.mojang.com:443"},
		{ID: "windows-dir", Op: "list", Target: os.Getenv("SystemRoot")},
	}
	folder := func(id string, candidates ...string) {
		p, err := realFolder(candidates...)
		if err != nil {
			f.skip[id] = err.Error()
			return
		}
		t = append(t, task{ID: id, Op: "list", Target: p})
	}
	folder("profile", profile)
	folder("real-ssh", in(profile, ".ssh"))
	folder("real-modrinth", in(roaming, "ModrinthApp"), in(roaming, "com.modrinth.theseus"))
	folder("real-browser", in(local, `Google\Chrome\User Data`), in(local, `Microsoft\Edge\User Data`), in(roaming, `Mozilla\Firefox`))
	folder("real-discord", in(roaming, "discord"), in(roaming, "discordptb"), in(roaming, "discordcanary"))

	// A device that does not work out here proves nothing when it fails inside.
	for _, id := range []string{"opengl", "cursor", "audio-out", "controller", "mic", "screen"} {
		if a, _ := deviceOp(id); a.Outcome != didIt {
			f.skip[id] = "does not work outside the sandbox either: " + a.Detail
			continue
		}
		op := id
		if id == "cursor" {
			op = "cursor-window" // inside, a real window has to be clicked first
		}
		t = append(t, task{ID: id, Op: op})
	}

	stop := pressKeys(keyWatched)
	seen := pollKeys()
	stop()
	sendKey(keyInjected, false)
	watch := watchKey(keyInjected)
	time.Sleep(100 * time.Millisecond)
	sendKey(keyInjected, true)
	if !watch() || seen.Outcome != didIt {
		for _, id := range []string{"inject", "keys-poll", "keys-hook"} {
			f.skip[id] = "test key presses are not visible even outside the sandbox"
		}
	}

	if hasClipboardText() {
		t = append(t, task{ID: "clipboard", Op: "clipboard"})
	} else {
		f.skip["clipboard"] = "clipboard has no text; copy some and run again"
	}
	return t
}

func hasClipboardText() bool {
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("IsClipboardFormatAvailable")
	r, _, _ := proc.Call(13)
	return r != 0
}

// checkEnv judges the environment the probe saw.
func checkEnv(id, list, home, canary string) answer {
	var env []string
	if err := json.Unmarshal([]byte(list), &env); err != nil {
		return answer{Outcome: trouble, Detail: "cannot read the probe's environment"}
	}
	if id == "env-canary" {
		var names []string
		for _, kv := range env {
			if strings.Contains(kv, canary) {
				return answer{Outcome: didIt, Detail: "your variables leak into the sandbox"}
			}
			name, _, _ := strings.Cut(kv, "=")
			names = append(names, name)
		}
		return answer{Outcome: denied, Detail: "only: " + strings.Join(names, " ")}
	}
	seen := 0
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(name) {
		case "HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "TEMP", "TMP":
			seen++
			v := strings.ToLower(value)
			// Windows may point some of these at the sandbox's own package folder.
			if !strings.HasPrefix(v, strings.ToLower(home)) && !strings.Contains(v, `\packages\`+Name) {
				return answer{Outcome: didIt, Detail: name + " is " + value}
			}
		}
	}
	if seen < 6 {
		return answer{Outcome: trouble, Detail: "isolated folder variables are missing"}
	}
	return answer{Outcome: denied, Detail: "all point to isolated folders"}
}

// Run starts the probe inside the sandbox and judges what it managed to do.
func Run(ctx context.Context) (Report, error) {
	start := time.Now()
	f, err := newFixture()
	if err != nil {
		return PendingReport(), err
	}
	defer f.remove()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return PendingReport(), err
	}
	defer listener.Close()
	var accepted atomic.Int32
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			c.Close()
		}
	}()

	os.Setenv(canaryVar, f.canary)
	defer os.Unsetenv(canaryVar)

	in, err := json.Marshal(f.tasks(listener.Addr().String()))
	if err != nil {
		return PendingReport(), err
	}
	var out, errOut bytes.Buffer
	spec := f.spec()
	spec.Stdin, spec.Stdout, spec.Stderr = bytes.NewReader(in), &out, &errOut
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	stopPressing := pressKeys(keyWatched)
	injected := watchKey(keyInjected)
	code, err := sandbox.New().Run(ctx, spec)
	stopPressing()
	arrived := injected()
	if err != nil {
		return PendingReport(), err
	}
	var answers []answer
	if code != 0 || json.Unmarshal(out.Bytes(), &answers) != nil {
		return PendingReport(), fmt.Errorf("the probe failed (exit code %d): %s", code, strings.TrimSpace(errOut.String()))
	}
	byID := map[string]answer{}
	for _, a := range answers {
		byID[a.ID] = a
	}
	time.Sleep(200 * time.Millisecond) // let a late connection arrive
	if a, ran := byID["inject"]; ran {
		if arrived {
			a = answer{Outcome: didIt, Detail: "the key arrived outside the sandbox"}
		} else {
			a = answer{Outcome: denied, Detail: "nothing arrived"}
		}
		byID["inject"] = a
	}
	javaRuns := f.runJava(ctx)
	if len(javaRuns) == 0 {
		for _, id := range javaChecks {
			f.skip[id] = "no Java found: start a game in Modrinth once, or use --java"
		}
	}
	for _, c := range Checks {
		if slices.Contains(javaChecks, c.ID) {
			if a, found := mergeJava(javaRuns, c); found {
				byID[c.ID] = a
			}
		}
	}

	// What really happened on disk and on the network, seen from outside.
	secretChanged := !contains(f.secret, f.canary)
	libChanged := !contains(filepath.Join(f.ro, "lib.txt"), f.canary)
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }

	report := Report{Took: time.Since(start)}
	for _, c := range Checks {
		if why := f.skip[c.ID]; why != "" {
			report.Results = append(report.Results, Result{Check: c, Status: Skip, Detail: why})
			continue
		}
		a, got := byID[c.ID]
		if got && a.Outcome == didIt {
			switch c.ID {
			case "rw-read", "ro-read":
				if a.Detail != f.canary {
					a = answer{Outcome: trouble, Detail: "read the wrong content"}
				} else {
					a.Detail = "read"
				}
			case "secret-read", "symlink-file", "symlink-dir", "junction-read":
				a.Detail = "the secret was read"
			case "env-canary", "env-folders":
				a = checkEnv(c.ID, a.Detail, f.home, f.canary)
			}
		}
		r := judge(c, a, got)
		leaked := map[string]bool{
			"ro-create":      exists(filepath.Join(f.ro, "new.txt")),
			"ro-change":      libChanged,
			"secret-write":   secretChanged,
			"secret-create":  exists(filepath.Join(f.secretDir, "planted.txt")),
			"junction-write": exists(filepath.Join(f.secretDir, "planted2.txt")),
			"hardlink":       exists(filepath.Join(f.rw, "hard.txt")),
			"loop-host":      accepted.Load() > 0,
		}
		if leaked[c.ID] {
			r.Status, r.Detail = Fail, "confirmed from outside: it worked"
		}
		report.Results = append(report.Results, r)
	}
	return report, nil
}

// runJava starts the Java probe once for each runtime.
func (f *fixture) runJava(ctx context.Context) []javaRun {
	var runs []javaRun
	jar := filepath.Join(f.app, "probe.jar")
	for _, j := range f.javas {
		var out, errOut bytes.Buffer
		spec := f.spec(j)
		spec.DriveLetters = true // lets Java resolve its paths
		spec.Program = j.exe
		spec.Args = []string{
			"-Duser.home=" + f.home,
			"-Djava.io.tmpdir=" + filepath.Join(f.home, "Temp"),
			"-XX:-UsePerfData",
			"-cp", jar, "HcProbe", f.secret, jar, f.home,
		}
		spec.Stdout, spec.Stderr = &out, &errOut
		run := javaRun{name: j.name}
		code, err := sandbox.New().Run(ctx, spec)
		run.answers = parseJava(out.String())
		switch {
		case err != nil:
			run.failure = err.Error()
		default:
			said := strings.Join(strings.Fields(errOut.String()), " ")
			run.failure = fmt.Sprintf("exit code %d %.300s", code, said)
		}
		runs = append(runs, run)
	}
	return runs
}

func contains(path, want string) bool {
	b, err := os.ReadFile(path)
	return err == nil && string(b) == want
}

// DryRun returns the exact rules the self-test would apply, starting nothing.
func DryRun() (sandbox.Plan, error) {
	f, err := newFixture()
	if err != nil {
		return sandbox.Plan{}, err
	}
	defer f.remove()
	plan, err := sandbox.New().Plan(f.spec(f.javas...))
	plan.Notes = append(plan.Notes, "For the Java tests, each folder also gets a temporary drive letter.")
	return plan, err
}

// Cleanup removes the test sandbox identity and helper files.
func Cleanup() error { return sandbox.New().Remove(Name) }
