package launcher

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"herocontainer/internal/modrinth"
	"herocontainer/internal/sandbox"
	"herocontainer/internal/store"
)

// fake stands in for Windows: it remembers what it was asked to run.
type fake struct {
	spec    sandbox.Spec
	removed []string
	planned int
	ran     int
	fail    error
}

func (f *fake) Plan(s sandbox.Spec) (sandbox.Plan, error) {
	f.planned++
	f.spec = s
	return sandbox.Plan{Identity: s.Name, Folders: s.Folders, Command: sandbox.Redact(append([]string{s.Program}, s.Args...))}, nil
}

func (f *fake) Run(_ context.Context, s sandbox.Spec) (int, error) {
	f.spec = s
	if f.fail != nil {
		return -1, f.fail
	}
	f.ran++
	if err := s.BeforeStart(); err != nil {
		return -1, err
	}
	s.Started(4242)
	return 7, nil
}

func (f *fake) Remove(name string) error {
	f.removed = append(f.removed, name)
	return nil
}

type setup struct {
	l       *Launcher
	box     *fake
	base    string // made-up user profile
	root    string // made-up ModrinthApp folder
	game    string
	command []string
	output  bytes.Buffer
	dialled int
}

const secret = "SECRET-TOKEN-VALUE"

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	base := t.TempDir()
	s := &setup{box: &fake{}, base: base, root: filepath.Join(base, "AppData", "Roaming", "ModrinthApp")}
	meta := filepath.Join(s.root, "meta")
	s.game = filepath.Join(s.root, "profiles", "My Pack")
	java := filepath.Join(meta, "java_versions", "zulu21", "bin", "javaw")
	write(t, java, "")
	write(t, filepath.Join(meta, "java_versions", "zulu21", "release"), "JAVA_VERSION=\"21.0.11\"\n")
	write(t, filepath.Join(meta, "natives", "1.21.4", "x.dll"), "native")
	write(t, filepath.Join(s.game, "saves", "World", "level.dat"), "world")
	cp := filepath.Join(meta, "launcher-files", "theseus.jar") + ":" + filepath.Join(meta, "versions", "1.21.4", "1.21.4.jar")
	s.command = []string{java,
		"-Djava.library.path=" + filepath.Join(meta, "natives", "1.21.4"),
		"-Dmodrinth.internal.ipc.host=127.0.0.1", "-Dmodrinth.internal.ipc.port=1234",
		"-javaagent:" + filepath.Join(meta, "launcher-files", "theseus.jar"),
		"-cp", cp, "com.modrinth.theseus.MinecraftLaunch", "net.minecraft.client.main.Main",
		"--version", "1.21.4", "--gameDir", s.game, "--assetsDir", filepath.Join(meta, "assets"),
		"--accessToken", secret}
	s.l = &Launcher{
		Store:   store.Store{Dir: filepath.Join(base, "AppData", "Local", "HeroContainer")},
		Sandbox: s.box,
		Links:   sandbox.Links,
		Stdout:  &s.output, Stderr: &s.output,
		Dial: func(string) (net.Conn, error) {
			s.dialled++
			ours, theirs := net.Pipe()
			go func() {
				defer theirs.Close()
				r := bufio.NewReader(theirs)
				for _, line := range []string{
					`{"id":"a","method":"set_system_property","args":["modrinth.profile.name","My Pack"]}`,
					`{"id":"b","method":"launch","args":[]}`} {
					theirs.Write([]byte(line + "\n"))
					r.ReadString('\n')
				}
			}()
			return ours, nil
		},
	}
	return s
}

// files lists everything under dir with sizes, to show what changed.
func files(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil {
			info, _ := d.Info()
			out = append(out, p+" "+info.Mode().String())
		}
		return nil
	})
	return out
}

func TestWrap(t *testing.T) {
	s := newSetup(t)
	write(t, filepath.Join(s.l.Store.Dir, "homes", "leftover"), "")
	code, err := s.l.Wrap(context.Background(), s.command, s.game, Options{})
	if err != nil || code != 7 {
		t.Fatalf("code %d, %v\n%s", code, err, s.output.String())
	}
	spec := s.box.spec
	access := map[string]sandbox.Access{}
	for _, f := range spec.Folders {
		from := filepath.Dir(s.root)
		if modrinth.Under(f.Path, s.l.Store.Dir) {
			from = filepath.Dir(s.l.Store.Dir)
		}
		rel, err := filepath.Rel(from, f.Path)
		if err != nil {
			t.Fatal(err)
		}
		access[filepath.ToSlash(rel)] = f.Access
		// Nothing that holds Modrinth's login may be granted.
		if modrinth.Same(f.Path, s.root) || modrinth.Same(f.Path, filepath.Join(s.root, "meta")) ||
			modrinth.Same(f.Path, filepath.Join(s.root, "profiles")) {
			t.Errorf("far too broad: %s", f.Path)
		}
	}
	// The real sandbox's refusal rules must accept a normal Modrinth layout,
	// with the made-up folder as the user profile that holds private places.
	own := []string{s.l.Store.Dir, filepath.Join(s.l.Store.Dir, "bin", "helper.exe"), s.l.Store.SettingsFile()}
	if err := sandbox.CheckFolders(spec.Folders, sandbox.ProtectedPaths(s.base), own); err != nil {
		t.Errorf("a normal launch would be refused: %v", err)
	}
	identity := spec.Name
	for path, want := range map[string]sandbox.Access{
		"ModrinthApp/profiles/My Pack":          sandbox.ReadWrite,
		"HeroContainer/homes/" + identity:       sandbox.ReadWrite,
		"ModrinthApp/meta/assets/skins":         sandbox.ReadWrite,
		"ModrinthApp/meta/assets":               sandbox.ReadOnly,
		"ModrinthApp/meta/libraries":            sandbox.ReadOnly,
		"ModrinthApp/meta/launcher-files":       sandbox.ReadOnly,
		"ModrinthApp/meta/versions/1.21.4":      sandbox.ReadOnly,
		"ModrinthApp/meta/java_versions/zulu21": sandbox.ReadOnly,
	} {
		if got, ok := access[path]; !ok || got != want {
			t.Errorf("%s: %v (present %v), want %v", path, got, ok, want)
		}
	}
	if len(access) != 8 {
		t.Errorf("unexpected folders: %v", access)
	}
	if !spec.Internet || spec.LAN || spec.Clipboard || !spec.Mouse || !spec.DriveLetters {
		t.Errorf("wrong defaults: %+v", spec)
	}
	natives := filepath.Join(s.l.Store.Dir, "homes", identity, "natives")
	if data, err := os.ReadFile(filepath.Join(natives, "x.dll")); err != nil || string(data) != "native" {
		t.Errorf("private natives: %q %v", data, err)
	}
	if !slices.Contains(spec.Args, "-Djava.library.path="+natives) || !slices.Contains(spec.Args, "-Dmodrinth.profile.name=My Pack") {
		t.Errorf("args: %q", spec.Args)
	}

	// The token reaches the game and nowhere else.
	if !slices.Contains(spec.Args, secret) {
		t.Error("the game did not get its token")
	}
	if strings.Contains(s.output.String(), secret) {
		t.Error("the token was printed")
	}
	filepath.WalkDir(s.l.Store.Dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if data, _ := os.ReadFile(p); strings.Contains(string(data), secret) {
				t.Errorf("the token was saved in %s", p)
			}
		}
		return nil
	})
	records, err := s.l.Store.Records()
	if err != nil || len(records) != 1 {
		t.Fatal(records, err)
	}
	r := records[0]
	if !r.Verified || r.JavaPID != 4242 || r.ExitCode != 7 || r.Ended.IsZero() || r.JavaVersion != "21.0.11" ||
		r.Info.Minecraft != "1.21.4" || r.Info.Loader != "Vanilla" {
		t.Errorf("record %+v", r)
	}

	// A dry run afterwards shows the same rules and changes nothing.
	before := files(t, s.base)
	plan, err := s.l.DryRun(modrinth.Instance{Name: "My Pack", Dir: s.game}, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plan, secret) || !strings.Contains(plan, "launcher-files") {
		t.Errorf("plan:\n%s", plan)
	}
	if after := files(t, s.base); !slices.Equal(before, after) {
		t.Error("the dry run changed files")
	}
}

func TestWrapDryRun(t *testing.T) {
	s := newSetup(t)
	before := files(t, s.base)
	if _, err := s.l.Wrap(context.Background(), s.command, s.game, Options{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if s.dialled != 0 || s.box.ran != 0 || s.box.planned != 1 {
		t.Errorf("dry run dialled %d, ran %d", s.dialled, s.box.ran)
	}
	if after := files(t, s.base); !slices.Equal(before, after) {
		t.Error("the dry run changed files")
	}
	if strings.Contains(s.output.String(), secret) {
		t.Error("the token was printed")
	}
}

// When the sandbox cannot be made, the launch fails. Nothing else is tried.
func TestWrapFailsClosed(t *testing.T) {
	s := newSetup(t)
	s.box.fail = errors.New("no AppContainer")
	if _, err := s.l.Wrap(context.Background(), s.command, s.game, Options{}); err == nil || s.box.ran != 0 {
		t.Errorf("ran %d, error %v", s.box.ran, err)
	}
	// The real sandbox on a system without one refuses too.
	s = newSetup(t)
	s.l.Sandbox = sandbox.New()
	if _, planErr := sandbox.New().Plan(sandbox.Spec{}); planErr != nil && strings.Contains(planErr.Error(), "operating system") {
		if _, err := s.l.Wrap(context.Background(), s.command, s.game, Options{}); err == nil {
			t.Error("launched without a sandbox")
		}
	}
}

func TestWrapRefusesBadSettings(t *testing.T) {
	for name, settings := range map[string]string{
		"unknown key":          "[defaults]\nnetwork = true\n",
		"extra opens Modrinth": "[defaults]\nread_only = ['@ROOT@']\n",
		"extra above Modrinth": "[defaults]\nread_write = ['@ABOVE@']\n",
		"missing java":         "[defaults]\njava = '/nowhere/bin/javaw'\n",
	} {
		s := newSetup(t)
		text := strings.NewReplacer("@ROOT@", s.root, "@ABOVE@", filepath.Dir(s.root)).Replace(settings)
		write(t, s.l.Store.SettingsFile(), text)
		if _, err := s.l.Wrap(context.Background(), s.command, s.game, Options{}); err == nil || s.box.ran != 0 {
			t.Errorf("%s: ran %d, error %v", name, s.box.ran, err)
		}
	}
}

func TestWrapRefusesOtherWorkingFolder(t *testing.T) {
	s := newSetup(t)
	if _, err := s.l.Wrap(context.Background(), s.command, s.root, Options{}); err == nil || s.box.ran != 0 {
		t.Error("accepted a game folder that is not where Modrinth started us")
	}
}

func TestLinksInInstance(t *testing.T) {
	s := newSetup(t)
	shared := filepath.Join(s.root, "synced-options", "options.txt")
	write(t, shared, "lang:en")
	link := filepath.Join(s.game, "options.txt")
	if err := os.Symlink(shared, link); err != nil {
		t.Skip("cannot make links here:", err)
	}
	if _, err := s.l.Wrap(context.Background(), s.command, s.game, Options{}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("still a link: %v %v", info, err)
	}
	write(t, link, "changed by the game")
	if data, _ := os.ReadFile(shared); string(data) != "lang:en" {
		t.Errorf("the shared file changed: %q", data)
	}

	// A link to anywhere else stops the launch and is left alone.
	s = newSetup(t)
	private := filepath.Join(t.TempDir(), "id_rsa")
	write(t, private, "PRIVATE KEY")
	trap := filepath.Join(s.game, "config", "trap.txt")
	if err := os.MkdirAll(filepath.Dir(trap), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(private, trap); err != nil {
		t.Fatal(err)
	}
	if _, err := s.l.Wrap(context.Background(), s.command, s.game, Options{}); err == nil || s.box.ran != 0 || s.dialled != 0 {
		t.Errorf("ran %d, error %v", s.box.ran, err)
	}
	if info, err := os.Lstat(trap); err != nil || info.Mode()&fs.ModeSymlink == 0 {
		t.Error("the link was touched")
	}
}

func TestSharedHardLink(t *testing.T) {
	shared := `C:\m\synced-options`
	got, err := linksToReplace([]sandbox.Link{{Path: `C:\m\profiles\a\servers.dat`,
		Names: []string{`C:\m\profiles\b\servers.dat`, `C:\m\synced-options\servers.dat`}}}, shared)
	if err != nil || len(got) != 1 {
		t.Error(got, err)
	}
	if _, err := linksToReplace([]sandbox.Link{{Path: `C:\m\profiles\a\x`, Names: []string{`C:\Users\me\secret`}}}, shared); err == nil {
		t.Error("a hard link to elsewhere was accepted")
	}
}

// A planted link in the home must not lead the cleanup outside it.
func TestWorkspaceDoesNotFollowLinks(t *testing.T) {
	outside := t.TempDir()
	write(t, filepath.Join(outside, "keep.txt"), "mine")
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(filepath.Join(home, "Temp"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home, "natives")); err != nil {
		t.Skip("cannot make links here:", err)
	}
	if err := os.Symlink(outside, filepath.Join(home, "Temp", "deep")); err != nil {
		t.Fatal(err)
	}
	if err := freshWorkspace(home, filepath.Join(home, "natives"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(outside, "keep.txt")); err != nil {
		t.Error("a file outside was removed:", err)
	}
}

func TestWatch(t *testing.T) {
	s := newSetup(t)
	log := filepath.Join(s.game, "logs", "latest.log")
	w := s.l.Watch(s.game)
	if st, err := w.Poll(); err != nil || st.Record != nil || st.Unprotected {
		t.Fatalf("%+v %v", st, err)
	}
	// The game writes its log but never comes through the wrapper.
	write(t, log, "started")
	later := time.Now().Add(time.Second)
	os.Chtimes(log, later, later)
	if st, _ := w.Poll(); st.Unprotected {
		t.Error("warned before giving the launch time to show up")
	}
	w.seen = time.Now().Add(-time.Minute)
	if st, _ := w.Poll(); !st.Unprotected {
		t.Error("an unsandboxed start went unnoticed")
	}
}

func TestSetupLine(t *testing.T) {
	if got := WrapperLine(`C:\Hero Container\herocontainerw.exe`); got != `"C:/Hero Container/herocontainerw.exe" wrap` {
		t.Error(got)
	}
}

func TestRemoveProfiles(t *testing.T) {
	s := newSetup(t)
	write(t, filepath.Join(s.l.Store.Dir, "homes", "hc.a", "keep.txt"), "settings")
	write(t, filepath.Join(s.l.Store.Dir, "homes", "hc.b", "keep.txt"), "settings")
	n, err := s.l.RemoveProfiles()
	if err != nil || n != 2 || !slices.Equal(s.box.removed, []string{"hc.a", "hc.b"}) {
		t.Fatal(n, s.box.removed, err)
	}
	if _, err := os.Stat(filepath.Join(s.l.Store.Dir, "homes", "hc.a", "keep.txt")); err != nil {
		t.Error("a home was deleted:", err)
	}
}
