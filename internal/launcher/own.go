package launcher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"herocontainer/internal/account"
	"herocontainer/internal/config"
	"herocontainer/internal/minecraft"
	"herocontainer/internal/modrinth"
	"herocontainer/internal/profile"
	"herocontainer/internal/sandbox"
	"herocontainer/internal/store"
)

// Event is one line about a launch, for the window.
type Event struct {
	Stage   string `json:"stage,omitempty"`
	Done    int64  `json:"done,omitempty"`
	Total   int64  `json:"total,omitempty"`
	Started bool   `json:"started,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (l *Launcher) tell(e Event) {
	if l.Events != nil {
		l.Events(e)
	}
}

func (l *Launcher) report(stage string, done, total int64) {
	l.tell(Event{Stage: stage, Done: done, Total: total})
}

func (l *Launcher) isOwn(in modrinth.Instance) bool {
	return l.Own != nil && in.Dir == l.Own.GameDir(in.Name)
}

// ownInstances lists HeroContainer's own instances.
func (l *Launcher) ownInstances() ([]Entry, error) {
	all, err := l.Own.List()
	if err != nil {
		return nil, err
	}
	records, err := l.Store.Records()
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, p := range all {
		in := modrinth.Look(p.Name, l.Own.GameDir(p.Name))
		e := Entry{Instance: in, Own: &p, Info: info(p), Verified: true}
		for _, r := range records {
			if modrinth.Same(r.Dir, in.Dir) {
				e.Last, e.Java = &r, r.JavaVersion
				e.Running = r.Ended.IsZero() && sandbox.Running(r.Identity)
				break
			}
		}
		out = append(out, e)
	}
	return out, nil
}

func info(p profile.Profile) modrinth.Info {
	return modrinth.Info{Minecraft: p.Minecraft, Loader: p.Loader, LoaderVersion: p.LoaderVersion}
}

// runHelper runs a mod loader's setup program in a sandbox of its own, which can
// write to its work folder only.
func (l *Launcher) runHelper(ctx context.Context, r minecraft.JavaRun) error {
	home := filepath.Join(r.Work, "home")
	folders := []sandbox.Folder{
		{Path: r.Work, Access: sandbox.ReadWrite},
		{Path: r.JavaHome, Access: sandbox.ReadOnly},
	}
	for _, p := range r.ReadOnly {
		folders = append(folders, sandbox.Folder{Path: p, Access: sandbox.ReadOnly})
	}
	if err := os.MkdirAll(filepath.Join(home, "Temp"), 0o700); err != nil {
		return err
	}
	identity := config.Identity(filepath.Join(l.Store.Dir, "loader-setup"))
	// Cleaning up removes every identity that has a home.
	if err := os.MkdirAll(filepath.Join(l.Store.Dir, "homes", identity), 0o700); err != nil {
		return err
	}
	out := &tail{max: 4 << 10}
	code, err := l.Sandbox.Run(ctx, sandbox.Spec{
		Name: identity, Program: r.Java,
		Args: append([]string{"-Duser.home=" + home, "-Djava.io.tmpdir=" + filepath.Join(home, "Temp")}, r.Args...),
		Dir:  r.Work, Home: home, Folders: folders, Keep: []string{l.Store.SettingsFile()},
		Internet: true, DriveLetters: true, Janitor: l.Janitor, Stdout: out, Stderr: out,
	})
	if errors.Is(err, sandbox.ErrRunning) {
		return errors.New("another instance is being set up; wait until it is done")
	}
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("its setup program ended with code %d:\n%s", code, out)
	}
	return nil
}

// tail keeps the end of what a program printed.
type tail struct {
	mu  sync.Mutex
	max int
	b   []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = append([]byte(nil), t.b[len(t.b)-t.max:]...)
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.b))
}

// Prepare downloads everything an own instance needs and does not have.
func (l *Launcher) Prepare(ctx context.Context, name string) (*minecraft.Game, error) {
	p, err := l.Own.Load(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("HeroContainer has no instance called %q", name)
	}
	if err != nil {
		return nil, err
	}
	l.Games.Others = l.otherLaunchers()
	return l.Games.Install(ctx, p.Target(), l.report)
}

// otherLaunchers are the folders where Modrinth App and Minecraft's own launcher
// keep the files that every launcher needs.
func (l *Launcher) otherLaunchers() (out []string) {
	if profiles, err := l.Profiles(); err == nil {
		out = append(out, filepath.Join(filepath.Dir(profiles), "meta"))
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		out = append(out, filepath.Join(appData, "ModrinthApp", "meta"), filepath.Join(appData, ".minecraft"))
	}
	return out
}

// errNotOwner is why nothing is started before ownership is known.
var errNotOwner = errors.New("add your Microsoft account first, or confirm that you own Minecraft by pressing Play once in Modrinth App (see Accounts)")

// mayPlay is the account that plays, when the user is known to own Minecraft.
func (l *Launcher) mayPlay() (account.Entry, error) {
	current, err := l.Account.Current()
	if errors.Is(err, account.ErrSignedOut) || (err == nil && current.Kind == account.Offline && !l.Account.Owns()) {
		return account.Entry{}, errNotOwner
	}
	return current, err
}

// Play starts one of HeroContainer's own instances in the sandbox and waits for it.
func (l *Launcher) Play(ctx context.Context, name string) (int, error) {
	// Asked first, so that nothing is downloaded for a game that cannot start.
	if _, err := l.mayPlay(); err != nil {
		return -1, err
	}
	installed, err := l.Prepare(ctx, name)
	if err != nil {
		return -1, err
	}
	p, err := l.Own.Load(name)
	if err != nil {
		return -1, err
	}
	l.report("Checking your account", 0, 0)
	player, err := l.player(ctx)
	if err != nil {
		return -1, err
	}
	settings, err := l.Store.Settings()
	if err != nil {
		return -1, err
	}
	l.report("Starting the sandbox", 0, 0)
	return l.start(ctx, l.ownGame(p, installed, player, settings.For(p.Name)), false)
}

// player is who plays: the selected account.
func (l *Launcher) player(ctx context.Context) (minecraft.Player, error) {
	current, err := l.mayPlay()
	if err != nil {
		return minecraft.Player{}, err
	}
	if current.Kind != account.Microsoft {
		l.say("playing offline as %s: online servers will not let you in", current.Name)
		return minecraft.Player{Name: current.Name, UUID: current.UUID, Token: "0"}, nil
	}
	a, offline, err := l.Account.Fresh(ctx)
	if err != nil {
		return minecraft.Player{}, err
	}
	if offline {
		l.say("no connection to Microsoft: online servers will not let you in")
	}
	return minecraft.Player{Name: a.Name, UUID: a.UUID, Token: a.Token, XUID: a.XUID, ClientID: a.ClientID}, nil
}

// confirmOwner uses a launch by Modrinth App, which is signed in, to learn that
// the user owns Minecraft. After that the full game also starts offline from
// here. It runs beside the launch and never holds it up; the result waits for it.
func (l *Launcher) confirmOwner(token string) (wait func()) {
	if l.Account == nil || len(token) < 20 {
		return func() {}
	}
	if o, err := l.Account.Owner(); err == nil && time.Since(o.Checked) < 7*24*time.Hour {
		return func() {}
	}
	type answer struct {
		owner account.Owner
		err   error
	}
	done := make(chan answer, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	go func() {
		o, err := l.Account.Confirm(ctx, token)
		done <- answer{o, err}
	}()
	// Said at the end, because the game is writing to the same log until then.
	return func() {
		defer cancel()
		if a := <-done; a.err != nil {
			l.say("could not confirm that you own Minecraft: %v", a.err)
		} else {
			l.say("confirmed: %s owns Minecraft", a.owner.Name)
		}
	}
}

// preview stands in for a player where nothing is started.
var preview = minecraft.Player{Name: "Player", UUID: "00000000000000000000000000000000", Token: "0"}

func (l *Launcher) ownGame(p profile.Profile, m *minecraft.Game, player minecraft.Player, set store.Effective) game {
	dir := l.Own.GameDir(p.Name)
	var args []string
	return game{
		name: p.Name, dir: dir, set: set, info: info(p),
		saved: store.Saved{
			Own: true, Java: m.Java(), JavaHome: m.JavaHome(), Meta: m.Dir, Assets: m.Assets(),
			Natives: m.Natives(), LogConf: m.LogConfigs(), Versions: []string{m.VersionDir()},
		},
		args: func(natives string) (_ []string, err error) {
			args, err = m.Command(minecraft.Start{Player: player, GameDir: dir, Natives: natives, Memory: p.MB()})
			return args, err
		},
		ready: func(natives string) error {
			// Some versions want their own folders below natives.
			for _, a := range args {
				_, v, _ := strings.Cut(a, "=")
				if v = filepath.Clean(filepath.FromSlash(v)); strings.HasPrefix(v, natives+string(filepath.Separator)) {
					if err := os.MkdirAll(v, 0o700); err != nil {
						return err
					}
				}
			}
			if from, ok := m.OldResources(); ok {
				return copyInto(dir, "resources", from)
			}
			return nil
		},
	}
}

// copyInto copies files into an instance without following any link there.
func copyInto(dir, sub, from string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		to := filepath.Join(sub, rel)
		if d.IsDir() {
			return root.MkdirAll(to, 0o700)
		}
		if _, err := root.Lstat(to); err == nil {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return root.WriteFile(to, data, 0o600)
	})
}

func (l *Launcher) ownDryRun(in modrinth.Instance, java string) (string, error) {
	p, err := l.Own.Load(in.Name)
	if err != nil {
		return "", err
	}
	settings, err := l.Store.Settings()
	if err != nil {
		return "", err
	}
	set := settings.For(p.Name)
	if java != "" {
		set.Java = java
	}
	m, err := l.Games.Load(p.Target())
	if errors.Is(err, fs.ErrNotExist) || (err == nil && m.Missing() != "") {
		return "", errors.New("this instance is not downloaded yet; press Play or Download once first")
	}
	if err != nil {
		return "", err
	}
	links, err := l.Links(in.Dir)
	if err != nil {
		return "", err
	}
	if _, err := linksToReplace(links, ""); err != nil {
		return "", err
	}
	g := l.ownGame(p, m, preview, set)
	spec, _, err := l.spec(g.saved, g.dir, set, nil)
	if err != nil {
		return "", err
	}
	args, err := g.args(nativesDir(spec))
	if err != nil {
		return "", err
	}
	spec.Args = append(spec.Args, args...)
	plan, err := l.Sandbox.Plan(spec)
	if err != nil {
		return "", err
	}
	return "What the next launch would do.\n\n" + plan.String(), nil
}

// Remove deletes one of HeroContainer's own instances, with its worlds and its
// private home.
func (l *Launcher) Remove(name string) error {
	e, err := l.Find(name)
	if err != nil {
		return err
	}
	if e.Own == nil {
		return errors.New("that instance belongs to Modrinth App; delete it there")
	}
	if e.Running {
		return errors.New("close the game first")
	}
	identity := config.Identity(e.Dir)
	if err := l.Own.Delete(e.Own.Name); err != nil {
		return err
	}
	if err := l.Store.Forget(identity, e.Own.Name); err != nil {
		return err
	}
	return errors.Join(os.RemoveAll(filepath.Join(l.Store.Dir, "homes", identity)), os.RemoveAll(l.LogFile(e.Own.Name)))
}

// LogFile is where the output of an own instance's last launch is kept.
func (l *Launcher) LogFile(name string) string {
	return filepath.Join(l.Store.Dir, "logs", config.Identity(l.Own.GameDir(name))+".log")
}

const maxLog = 8 << 20

// capped stops writing at a limit, so that a mod cannot fill the disk.
type capped struct {
	mu   sync.Mutex
	w    io.WriteCloser
	left int
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := min(len(p), c.left)
	c.left -= n
	if _, err := c.w.Write(p[:n]); err != nil {
		c.left = 0
	}
	return len(p), nil // the game must never notice
}

func (c *capped) Close() error { return c.w.Close() }

// OpenLog starts a new log for an own instance.
func (l *Launcher) OpenLog(name string) (io.WriteCloser, error) {
	file := l.LogFile(name)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	return &capped{w: f, left: maxLog}, nil
}

// Log reads the end of an instance's last log as plain text, without tokens.
func (l *Launcher) Log(name string) (string, error) {
	f, err := os.Open(l.LogFile(name))
	if errors.Is(err, fs.ErrNotExist) {
		return "", errors.New("there is no log yet")
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	const keep = 256 << 10
	if size, err := f.Seek(0, io.SeekEnd); err != nil {
		return "", err
	} else if _, err = f.Seek(max(0, size-keep), io.SeekStart); err != nil {
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(f, keep))
	if err != nil {
		return "", err
	}
	return readable(string(data)), nil
}

// readable takes the messages out of the XML that Minecraft's own logging
// settings write.
func readable(text string) string {
	var out []string
	inside := false
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		t := strings.TrimSpace(line)
		if !inside {
			if i := strings.Index(t, "<![CDATA["); i >= 0 && strings.HasPrefix(t, "<log4j:") {
				inside, line = true, t[i+len("<![CDATA["):]
			} else if strings.HasPrefix(t, "<log4j:") || strings.HasPrefix(t, "</log4j:") || t == "" {
				continue
			}
		}
		if inside {
			if i := strings.Index(line, "]]>"); i >= 0 {
				inside, line = false, line[:i]
			}
		}
		out = append(out, sandbox.Redact([]string{strings.TrimRight(line, " \t")})[0])
	}
	return strings.Join(out, "\n")
}
