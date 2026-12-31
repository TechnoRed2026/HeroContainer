// Package gui is everything behind HeroContainer's window: what the page may
// ask for and what it is told. The window itself is in package window.
package gui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"herocontainer/internal/account"
	"herocontainer/internal/launcher"
	"herocontainer/internal/modrinth"
	"herocontainer/internal/sandbox"
	"herocontainer/internal/selftest"
	"herocontainer/internal/store"
	"herocontainer/internal/update"
)

// Host is what the window needs from Windows.
type Host interface {
	Copy(text string) error
	OpenModrinth() error
	OpenFolder(dir string) error
	SelfTest(ctx context.Context) (selftest.Report, error)
	// Start runs herocontainer.exe with these arguments and hands over each
	// line it prints. It returns when the program has ended.
	Start(ctx context.Context, args []string, line func([]byte)) error
	// OpenPage opens a website in the browser. Only this program chooses which.
	OpenPage(address string) error
	NewestJava() (string, error)
	// StartUpdate opens a console that gets the newest source, builds it and
	// installs it. The window has to close when it returns without an error.
	StartUpdate() error
}

// App answers the page's requests.
type App struct {
	Version  string
	Launcher *launcher.Launcher
	Host     Host
	Wrapper  func() (line string, found bool)
	Updates  *update.Updater // nil when there is nothing to check with

	mu       sync.Mutex // settings and everything below
	watchers map[string]*launcher.Watcher
	test     testState
	jobs     map[string]*job
	login    loginState
	endLogin context.CancelFunc // ends a sign-in that is waiting
	logins   int                // counts sign-ins, so an old one cannot change a new one
	icons    map[string]string
}

type testState struct {
	Running bool      `json:"running"`
	Results []testRow `json:"results"`
	Summary string    `json:"summary"`
	OK      bool      `json:"ok"`
	Error   string    `json:"error"`
	At      string    `json:"at"`
}

type testRow struct {
	Title  string `json:"title"`
	Want   string `json:"want"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type choices struct {
	Internet  bool `json:"internet"`
	LAN       bool `json:"lan"`
	Clipboard bool `json:"clipboard"`
	Mouse     bool `json:"mouse"`
}

type launchInfo struct {
	Instance string `json:"instance"`
	Identity string `json:"identity"`
	Started  string `json:"started"`
	Length   string `json:"length"`
	Running  bool   `json:"running"`
	Verified bool   `json:"verified"`
	ExitCode *int   `json:"exit"` // nil while running or when nobody saw it end
	Problem  string `json:"problem"`
	JavaPID  uint32 `json:"javaPid"`
}

type instanceInfo struct {
	Name          string      `json:"name"`
	Minecraft     string      `json:"minecraft"`
	Loader        string      `json:"loader"`
	LoaderVersion string      `json:"loaderVersion"`
	Java          string      `json:"java"`
	JavaSetting   string      `json:"javaSetting"`
	Verified      bool        `json:"verified"`
	Mods          int         `json:"mods"`
	Disabled      int         `json:"disabled"`
	Running       bool        `json:"running"`
	Choices       choices     `json:"choices"`
	Own           bool        `json:"own"`      // has permissions of its own
	Modrinth      bool        `json:"modrinth"` // belongs to Modrinth App
	Memory        int         `json:"memory"`
	Worlds        int         `json:"worlds"`
	Icon          string      `json:"icon"`
	Pack          string      `json:"pack"`
	Job           *job        `json:"job"`
	Last          *launchInfo `json:"last"`
}

// State is everything the page shows.
type State struct {
	Version      string          `json:"version"`
	WrapperLine  string          `json:"wrapperLine"`
	WrapperFound bool            `json:"wrapperFound"`
	Profiles     string          `json:"profiles"`
	ProfilesSet  string          `json:"profilesSet"`
	DataDir      string          `json:"dataDir"`
	Problem      string          `json:"problem"`
	Instances    []instanceInfo  `json:"instances"`
	Launches     []launchInfo    `json:"launches"`
	Unprotected  []string        `json:"unprotected"`
	Defaults     choices         `json:"defaults"`
	Leftovers    int             `json:"leftovers"`
	Test         testState       `json:"test"`
	Account      string          `json:"account"`     // the player's name, or ""
	AccountKind  string          `json:"accountKind"` // microsoft, owner or offline
	Accounts     []account.Entry `json:"accounts"`
	Owns         bool            `json:"owns"` // offline names get the full game
	ClientID     string          `json:"clientId"`
	Login        loginState      `json:"login"`
	ShowModrinth bool            `json:"showModrinth"`
	Adding       []job           `json:"adding"` // modpacks being installed
	Update       *update.Status  `json:"update"`
}

func effective(e store.Effective) choices {
	return choices{e.Internet, e.LAN, e.Clipboard, e.Mouse}
}

func describe(r store.Record, now time.Time) launchInfo {
	l := launchInfo{
		Instance: r.Instance, Identity: r.Identity, Verified: r.Verified, Problem: r.Problem, JavaPID: r.JavaPID,
		Started: r.Started.Format("2 Jan 15:04"), Running: r.Ended.IsZero() && sandbox.Running(r.Identity),
	}
	switch {
	case l.Running:
		l.Length = now.Sub(r.Started).Round(time.Second).String()
	case !r.Ended.IsZero():
		l.Length = r.Ended.Sub(r.Started).Round(time.Second).String()
		code := r.ExitCode
		l.ExitCode = &code
	}
	return l
}

// State gathers what the page shows. A problem is reported in it, so the rest of
// the page still works.
func (a *App) State() State {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := State{Version: a.Version, DataDir: a.Launcher.Store.Dir, Test: a.test,
		Instances: []instanceInfo{}, Launches: []launchInfo{}, Unprotected: []string{}, Adding: []job{}, Login: a.login}
	s.WrapperLine, s.WrapperFound = a.Wrapper()
	problem := func(err error) {
		if err != nil && s.Problem == "" {
			s.Problem = err.Error()
		}
	}
	if a.Updates != nil {
		u := a.Updates.Status()
		s.Update = &u
	}
	settings, err := a.Launcher.Store.Settings()
	problem(err)
	s.Defaults, s.ProfilesSet = effective(settings.For("")), settings.Profiles
	s.ClientID, s.ShowModrinth = settings.ClientID, settings.ShowModrinth()
	if s.ShowModrinth {
		s.Profiles, err = a.Launcher.Profiles()
		problem(err)
	}
	var current account.Entry
	s.Accounts, current, s.Owns = a.accounts(problem)
	s.Account, s.AccountKind = current.Name, current.Kind
	for name, j := range a.jobs {
		if j.Pack {
			j := *j
			j.Name = name
			s.Adding = append(s.Adding, j)
		}
	}
	slices.SortFunc(s.Adding, func(x, y job) int { return strings.Compare(x.Title, y.Title) })
	entries, err := a.Launcher.Instances()
	if errors.Is(err, os.ErrNotExist) {
		err = errors.New("Modrinth App's instances were not found. Turn them off in Settings, or set their folder there")
	}
	problem(err)
	now := time.Now()
	for _, e := range entries {
		set := settings.For(e.Name)
		i := instanceInfo{
			Name: e.Name, Minecraft: e.Info.Minecraft, Loader: e.Info.Loader, LoaderVersion: e.Info.LoaderVersion,
			Java: e.Java, JavaSetting: set.Java, Verified: e.Verified, Mods: e.Mods, Disabled: e.Disabled,
			Running: e.Running, Choices: effective(set), Own: settings.Own(e.Name), Modrinth: e.Own == nil,
		}
		if e.Own != nil {
			i.Memory, i.Worlds = e.Own.MB(), a.Launcher.Own.Worlds(e.Name)
			if e.Own.Pack != nil {
				i.Icon, i.Pack = e.Own.Pack.Icon, strings.TrimSpace(e.Own.Pack.Title+" "+e.Own.Pack.Number)
			}
			if j := a.jobs[e.Name]; j != nil && !j.Pack {
				j := *j
				i.Job = &j
			}
		}
		if e.Last != nil {
			l := describe(*e.Last, now)
			i.Last = &l
		}
		s.Instances = append(s.Instances, i)

		if e.Own != nil {
			continue // HeroContainer starts these itself
		}
		// Watch Modrinth App's instances, so a game that starts without the
		// sandbox is noticed while the window is open.
		if a.watchers == nil {
			a.watchers = map[string]*launcher.Watcher{}
		}
		w := a.watchers[e.Dir]
		if w == nil {
			a.watchers[e.Dir] = a.Launcher.Watch(e.Dir)
		} else if st, err := w.Poll(); err == nil && st.Unprotected {
			s.Unprotected = append(s.Unprotected, e.Name)
		}
	}
	records, err := a.Launcher.Store.Records()
	problem(err)
	for _, r := range records {
		s.Launches = append(s.Launches, describe(r, now))
	}
	if left, err := sandbox.Leftovers(); err == nil {
		s.Leftovers = len(left)
	}
	return s
}

// request holds the arguments of every method; each uses a few of them.
type request struct {
	Instance string `json:"instance"`
	Key      string `json:"key"`
	Value    bool   `json:"value"`
	Text     string `json:"text"`
	Identity string `json:"identity"`

	Minecraft     string `json:"minecraft"`
	Loader        string `json:"loader"`
	LoaderVersion string `json:"loaderVersion"`
	Kind          string `json:"kind"`
	Project       string `json:"project"`
	Sort          string `json:"sort"`
	Offset        int    `json:"offset"`
	Number        int    `json:"number"`

	Import []importInfo `json:"import"`
}

// Call runs one request of the page. The page can only name instances and
// identities HeroContainer knows; it never hands over a path to open.
func (a *App) Call(method string, args string) (any, error) {
	var r request
	if args != "" {
		if err := json.Unmarshal([]byte(args), &r); err != nil {
			return nil, err
		}
	}
	switch method {
	case "state":
		return a.State(), nil
	case "set":
		return nil, a.change(func(s *store.Settings) error { return s.Set(r.Instance, r.Key, r.Value) })
	case "reset":
		return nil, a.change(func(s *store.Settings) error { s.Reset(r.Instance); return nil })
	case "profiles":
		path := strings.Trim(strings.TrimSpace(r.Text), `"`)
		if path != "" {
			if info, err := os.Stat(path); err != nil || !info.IsDir() || !filepath.IsAbs(path) {
				return nil, fmt.Errorf("%q is not a folder", path)
			}
		}
		return nil, a.change(func(s *store.Settings) error { s.Profiles = path; a.watchers = nil; return nil })
	case "dryrun":
		return a.dryRun(r.Instance)
	case "stop":
		return nil, a.stop(r.Identity)
	case "cleanup":
		done, err := a.Launcher.Cleanup()
		return len(done), err
	case "diagnostics":
		return a.Diagnostics(), nil
	case "selftest":
		a.startTest()
		return nil, nil
	case "copy":
		return nil, a.Host.Copy(r.Text)
	case "checkUpdate":
		if a.Updates == nil {
			return nil, errors.New("this copy cannot check for updates")
		}
		ctx, stop := context.WithTimeout(context.Background(), time.Minute)
		defer stop()
		return nil, a.Updates.Check(ctx)
	case "applyUpdate":
		return nil, a.applyUpdate()
	case "openModrinth":
		return nil, a.Host.OpenModrinth()
	case "openData":
		if err := os.MkdirAll(a.Launcher.Store.Dir, 0o700); err != nil {
			return nil, err
		}
		return nil, a.Host.OpenFolder(a.Launcher.Store.Dir)
	case "openInstance":
		e, err := a.Launcher.Find(r.Instance)
		if err != nil {
			return nil, err
		}
		return nil, a.Host.OpenFolder(e.Dir)
	}
	return a.launcherCall(method, r)
}

func (a *App) change(edit func(*store.Settings) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	// Read again, so a change made in the file meanwhile is not lost.
	s, err := a.Launcher.Store.Settings()
	if err != nil {
		return err
	}
	if err := edit(&s); err != nil {
		return err
	}
	return a.Launcher.Store.SaveSettings(s)
}

func (a *App) dryRun(name string) (string, error) {
	e, err := a.Launcher.Find(name)
	if err != nil {
		return "", err
	}
	java := ""
	if e.Last == nil {
		// Not launched yet: show an estimate with the newest Java there is.
		if java, err = a.Host.NewestJava(); err != nil {
			return "", err
		}
	}
	return a.Launcher.DryRun(modrinth.Instance{Name: e.Name, Dir: e.Dir}, java)
}

func (a *App) stop(identity string) error {
	running, err := a.Launcher.Running()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(running, func(r store.Record) bool { return r.Identity == identity }) {
		return errors.New("that game is not running")
	}
	return sandbox.Stop(identity)
}

func (a *App) startTest() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.test.Running {
		return
	}
	a.test = testState{Running: true}
	go func() {
		report, err := a.Host.SelfTest(context.Background())
		a.mu.Lock()
		defer a.mu.Unlock()
		a.test = testResult(report, err)
	}()
}

func testResult(report selftest.Report, err error) testState {
	t := testState{At: time.Now().Format("2 Jan 15:04"), Results: []testRow{}}
	if err != nil {
		t.Error = err.Error()
		return t
	}
	for _, r := range report.Results {
		t.Results = append(t.Results, testRow{r.Title, r.Want, string(r.Status), r.Detail})
	}
	t.Summary, t.OK = report.Summary(), report.OK()
	return t
}

// Diagnostics is text that is safe to send to someone who helps: it holds no
// tokens or account names, but does show folder paths.
func (a *App) Diagnostics() string {
	var b strings.Builder
	line := func(name, value string) { fmt.Fprintf(&b, "%-16s %s\n", name, value) }
	s := a.State()
	line("HeroContainer", s.Version+" on "+runtime.GOOS+"/"+runtime.GOARCH)
	line("data folder", s.DataDir)
	line("instances", fmt.Sprintf("%d in %s", len(s.Instances), s.Profiles))
	line("wrapper line", s.WrapperLine)
	if !s.WrapperFound {
		line("", "PROBLEM: herocontainerw.exe is missing")
	}
	line("leftover rules", fmt.Sprintf("%d game(s)", s.Leftovers))
	if s.Problem != "" {
		line("problem", s.Problem)
	}
	records, err := a.Launcher.Store.Records()
	if err != nil {
		line("launches", "PROBLEM: "+err.Error())
	}
	b.WriteString("\nLAST LAUNCHES\n")
	if len(records) == 0 {
		b.WriteString("  none yet\n")
	}
	for _, r := range records {
		b.WriteString("\n" + launcher.Describe(r, r.Ended.IsZero() && sandbox.Running(r.Identity), time.Now()))
	}
	if t := s.Test; t.Summary != "" {
		b.WriteString("\nSELF-TEST " + t.At + ": " + t.Summary + "\n")
		for _, r := range t.Results {
			if r.Status != string(selftest.Pass) {
				fmt.Fprintf(&b, "  %-5s %s: %s\n", r.Status, r.Title, r.Detail)
			}
		}
	}
	return b.String()
}

// applyUpdate starts the update, unless that would cut something off.
func (a *App) applyUpdate() error {
	running, err := a.Launcher.Running()
	if err != nil {
		return err
	}
	if len(running) > 0 {
		return fmt.Errorf("close Minecraft first: %s is running", running[0].Instance)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, j := range a.jobs {
		if j.Error == "" {
			return errors.New("wait until the download has finished")
		}
	}
	return a.Host.StartUpdate()
}
