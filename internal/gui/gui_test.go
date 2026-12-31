package gui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herocontainer/internal/account"
	"herocontainer/internal/content"
	"herocontainer/internal/fakeweb"
	"herocontainer/internal/launcher"
	"herocontainer/internal/minecraft"
	"herocontainer/internal/profile"
	"herocontainer/internal/sandbox"
	"herocontainer/internal/selftest"
	"herocontainer/internal/store"
)

type box struct{}

func (box) Plan(s sandbox.Spec) (sandbox.Plan, error)      { return sandbox.Plan{Identity: s.Name}, nil }
func (box) Run(context.Context, sandbox.Spec) (int, error) { return 0, nil }
func (box) Remove(string) error                            { return nil }

type host struct {
	copied string
	opened []string
	report selftest.Report
	fail   error
	start  func([]string, func([]byte)) error
}

func (h *host) Copy(s string) error { h.copied = s; return nil }
func (h *host) OpenModrinth() error { return nil }
func (h *host) StartUpdate() error {
	h.opened = append(h.opened, "update")
	return nil
}
func (h *host) OpenFolder(d string) error { h.opened = append(h.opened, d); return nil }
func (h *host) NewestJava() (string, error) {
	return "", errors.New("no Java yet")
}
func (h *host) OpenPage(p string) error { h.opened = append(h.opened, p); return nil }
func (h *host) Start(_ context.Context, args []string, line func([]byte)) error {
	if h.start == nil {
		return errors.New("no program")
	}
	return h.start(args, line)
}
func (h *host) SelfTest(context.Context) (selftest.Report, error) { return h.report, h.fail }

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newApp(t *testing.T) (*App, *host) {
	t.Helper()
	base := t.TempDir()
	profiles := filepath.Join(base, "profiles")
	write(t, filepath.Join(profiles, "My Pack", "mods", "a.jar"), "")
	write(t, filepath.Join(profiles, "Other", "mods", "b.jar.disabled"), "")
	st := store.Store{Dir: filepath.Join(base, "data")}
	if err := st.SaveSettings(store.Settings{Profiles: profiles}); err != nil {
		t.Fatal(err)
	}
	h := &host{}
	l := &launcher.Launcher{Store: st, Sandbox: box{}, Links: sandbox.Links}
	return &App{Version: "test", Launcher: l, Host: h, Wrapper: func() (string, bool) { return `"C:/x/herocontainerw.exe" wrap`, true }}, h
}

func call(t *testing.T, a *App, method string, args any) any {
	t.Helper()
	b, _ := json.Marshal(args)
	out, err := a.Call(method, string(b))
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return out
}

func TestStateAndSettings(t *testing.T) {
	a, _ := newApp(t)
	s := a.State()
	if s.Problem != "" || len(s.Instances) != 2 || s.Instances[0].Name != "My Pack" || s.Instances[0].Mods != 1 {
		t.Fatalf("%+v", s)
	}
	first := s.Instances[0]
	if first.Own || !first.Choices.Internet || first.Choices.LAN {
		t.Fatalf("defaults: %+v", first.Choices)
	}

	call(t, a, "set", map[string]any{"instance": "My Pack", "key": "internet", "value": false})
	s = a.State()
	if !s.Instances[0].Own || s.Instances[0].Choices.Internet || !s.Instances[1].Choices.Internet || !s.Defaults.Internet {
		t.Fatalf("one instance only: %+v", s.Instances)
	}
	call(t, a, "reset", map[string]any{"instance": "My Pack"})
	if s = a.State(); s.Instances[0].Own || !s.Instances[0].Choices.Internet {
		t.Fatalf("reset: %+v", s.Instances[0])
	}
	if _, err := a.Call("set", `{"key":"nonsense","value":true}`); err == nil {
		t.Fatal("unknown setting accepted")
	}
}

func TestProfilesFolderMustExist(t *testing.T) {
	a, _ := newApp(t)
	for _, bad := range []string{"relative/folder", filepath.Join(t.TempDir(), "missing")} {
		b, _ := json.Marshal(map[string]string{"text": bad})
		if _, err := a.Call("profiles", string(b)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	other := t.TempDir()
	call(t, a, "profiles", map[string]string{"text": `"` + other + `"`}) // as Explorer copies it
	if s := a.State(); s.Profiles != other || len(s.Instances) != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestOnlyKnownTargets(t *testing.T) {
	a, h := newApp(t)
	for method, args := range map[string]string{
		"openInstance": `{"instance":"..\\..\\Windows"}`,
		"dryrun":       `{"instance":"/etc"}`,
		"stop":         `{"identity":"herocontainer.someone-else"}`,
		"run":          `{}`,
	} {
		if _, err := a.Call(method, args); err == nil {
			t.Errorf("%s %s accepted", method, args)
		}
	}
	if len(h.opened) != 0 {
		t.Fatal("opened something")
	}
	call(t, a, "openInstance", map[string]string{"instance": "My Pack"})
	if len(h.opened) != 1 || filepath.Base(h.opened[0]) != "My Pack" {
		t.Fatal(h.opened)
	}
}

func TestLaunchesAndUnprotectedGame(t *testing.T) {
	a, _ := newApp(t)
	dir := a.State().Instances[0].Name
	settings, _ := a.Launcher.Store.Settings()
	game := filepath.Join(settings.Profiles, dir)
	err := a.Launcher.Store.SaveRecord(store.Record{
		Instance: dir, Dir: game, Identity: "herocontainer.abc", Verified: true,
		Started: time.Now().Add(-time.Hour), Ended: time.Now().Add(-time.Minute), ExitCode: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := a.State()
	if len(s.Launches) != 1 || s.Launches[0].ExitCode == nil || s.Instances[0].Last == nil || len(s.Unprotected) != 0 {
		t.Fatalf("%+v", s)
	}

	// The other instance writes its log without ever coming through HeroContainer.
	log := filepath.Join(settings.Profiles, "Other", "logs", "latest.log")
	write(t, log, "x")
	future := time.Now().Add(time.Minute)
	if err := os.Chtimes(log, future, future); err != nil {
		t.Fatal(err)
	}
	a.State()
	time.Sleep(10*time.Second + 100*time.Millisecond)
	if s = a.State(); len(s.Unprotected) != 1 || s.Unprotected[0] != "Other" {
		t.Fatalf("not noticed: %v", s.Unprotected)
	}
}

func TestSelfTest(t *testing.T) {
	a, h := newApp(t)
	h.report = selftest.Report{Results: []selftest.Result{{Check: selftest.Check{Title: "Read a secret file", Want: "blocked"}, Status: selftest.Fail, Detail: "it opened"}}}
	call(t, a, "selftest", nil)
	deadline := time.Now().Add(5 * time.Second)
	for a.State().Test.Running {
		if time.Now().After(deadline) {
			t.Fatal("never finished")
		}
		time.Sleep(time.Millisecond)
	}
	got := a.State().Test
	if got.OK || len(got.Results) != 1 || got.Summary == "" {
		t.Fatalf("%+v", got)
	}
	text := a.Diagnostics()
	if !strings.Contains(text, "FAIL  Read a secret file") {
		t.Fatal(text)
	}
}

func TestPage(t *testing.T) {
	for _, mode := range []string{"app", "setup", "uninstall"} {
		html, err := Page(mode)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(html, "{{") {
			t.Fatal("a placeholder was left in the page")
		}
		if !strings.Contains(html, "default-src 'none'") || !strings.Contains(html, `data-page="`+mode+`"`) {
			t.Fatal(mode)
		}
		// Nothing may come from a network. (xmlns in the inline icons is a name.)
		for _, bad := range []string{`src="http`, `url(http`, "innerHTML", "eval("} {
			if strings.Contains(html, bad) {
				t.Errorf("page contains %q", bad)
			}
		}
	}
}

// newLauncher is an app with its own instances and a made-up internet.
func newLauncher(t *testing.T) (*App, *host) {
	t.Helper()
	a, h := newApp(t)
	w := fakeweb.New()
	w.Minecraft()
	w.Modrinth()
	l := a.Launcher
	l.Own = &profile.Store{Dir: filepath.Join(l.Store.Dir, "..", "own")}
	l.Games = &minecraft.Installer{Dir: filepath.Join(l.Store.Dir, "meta"), Web: w.Client()}
	l.Content = &content.Manager{Service: content.Service{Web: w.Client()}, Profiles: l.Own, Cache: filepath.Join(l.Store.Dir, "cache")}
	l.Account = &account.Store{File: filepath.Join(l.Store.Dir, "account", "a"), Web: w.Client()}
	return a, h
}

func settle(t *testing.T, a *App, name string) *job {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		for _, i := range a.State().Instances {
			if i.Name == name && (i.Job == nil || i.Job.Error != "") {
				return i.Job
			}
		}
	}
	t.Fatal("never finished")
	return nil
}

func TestCreateAddAndPlay(t *testing.T) {
	a, h := newLauncher(t)
	var asked [][]string
	h.start = func(args []string, line func([]byte)) error {
		asked = append(asked, args)
		line([]byte(`{"stage":"Downloading Java","done":1,"total":4}`))
		if args[0] == "play" {
			line([]byte(`{"error":"no luck"}`))
			return errors.New("exit status 1")
		}
		return nil
	}
	name := call(t, a, "create", map[string]string{"text": "", "minecraft": "1.21.4", "loader": "Fabric", "loaderVersion": "0.16.10"})
	if name != "Fabric 1.21.4" {
		t.Fatal(name)
	}
	if j := settle(t, a, "Fabric 1.21.4"); j != nil {
		t.Fatal(j.Error)
	}
	in := map[string]any{"instance": name, "kind": "mod", "project": "MAP"}
	if r := call(t, a, "add", in).(addResult); len(r.Added) != 2 {
		t.Fatal(r)
	}
	if list := call(t, a, "content", in).([]itemInfo); len(list) != 2 || list[0].Title != "Big Map" {
		t.Fatal(list)
	}
	call(t, a, "play", in)
	if j := settle(t, a, "Fabric 1.21.4"); j == nil || j.Error != "no luck" {
		t.Fatal("the reason is not shown", j)
	}
	call(t, a, "cancel", in)
	if j := settle(t, a, "Fabric 1.21.4"); j != nil {
		t.Fatal("the message stays")
	}
	if len(asked) != 2 || strings.Join(asked[1], " ") != "play --instance Fabric 1.21.4 --json" {
		t.Fatal(asked)
	}
	call(t, a, "delete", in)
	if len(a.State().Instances) != 2 {
		t.Fatal("not deleted")
	}
}

func TestLauncherRefuses(t *testing.T) {
	a, h := newLauncher(t)
	for method, args := range map[string]string{
		"create":      `{"text":"..\\x","minecraft":"1.21.4","loader":"Vanilla"}`,
		"play":        `{"instance":"My Pack"}`, // Modrinth App's
		"delete":      `{"instance":"My Pack"}`,
		"content":     `{"instance":"../own"}`,
		"icon":        `{"text":"https://evil.example/x.png"}`,
		"page":        `{"kind":"https://evil.example"}`,
		"clientId":    `{"text":"nonsense"}`,
		"openContent": `{"instance":"My Pack","kind":"mod"}`,
	} {
		if _, err := a.Call(method, args); err == nil {
			t.Errorf("%s %s accepted", method, args)
		}
	}
	if len(h.opened) != 0 {
		t.Fatal(h.opened)
	}
}

func TestUpdateWaitsForDownloads(t *testing.T) {
	a, h := newLauncher(t)
	a.jobs = map[string]*job{"x": {}}
	if _, err := a.Call("applyUpdate", ""); err == nil {
		t.Fatal("updated in the middle of a download")
	}
	a.jobs = nil
	call(t, a, "applyUpdate", nil)
	if len(h.opened) != 1 || h.opened[0] != "update" {
		t.Fatal(h.opened)
	}
}
