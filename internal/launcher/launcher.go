// Package launcher starts games in the sandbox: HeroContainer's own instances, and
// those Modrinth App starts through its Wrapper hook.
package launcher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"herocontainer/internal/account"
	"herocontainer/internal/config"
	"herocontainer/internal/content"
	"herocontainer/internal/download"
	"herocontainer/internal/minecraft"
	"herocontainer/internal/modrinth"
	"herocontainer/internal/profile"
	"herocontainer/internal/sandbox"
	"herocontainer/internal/store"
)

// Launcher has everything a launch needs from the system, so tests can replace it.
type Launcher struct {
	Store   store.Store
	Sandbox sandbox.Sandbox
	Links   func(root string) ([]sandbox.Link, error)
	Dial    func(address string) (net.Conn, error)
	Stdout  io.Writer
	Stderr  io.Writer
	Janitor bool

	// The rest is for HeroContainer's own instances.
	Own     *profile.Store
	Games   *minecraft.Installer
	Content *content.Manager
	Account *account.Store
	Events  func(Event) // what a launch is doing; may be nil
}

// DataDir is HeroContainer's own folder.
func DataDir() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return "", errors.New("LOCALAPPDATA is not set")
	}
	return filepath.Join(base, "HeroContainer"), nil
}

// New returns the launcher for this PC.
func New() (*Launcher, error) {
	data, err := DataDir()
	if err != nil {
		return nil, err
	}
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return nil, errors.New("APPDATA is not set")
	}
	// The instances are not in the data folder, because uninstalling may delete that.
	own := &profile.Store{Dir: filepath.Join(appData, "HeroContainer")}
	web := download.New()
	l := &Launcher{
		Store:   store.Store{Dir: data},
		Own:     own,
		Games:   &minecraft.Installer{Dir: filepath.Join(data, "meta"), Web: web},
		Content: &content.Manager{Service: content.Service{Web: web}, Profiles: own, Cache: filepath.Join(data, "cache")},
		Account: &account.Store{File: filepath.Join(data, "account", "account.bin"), Web: web, Protect: account.Protect, Open: account.Unprotect},
		Sandbox: sandbox.New(),
		Links:   sandbox.Links,
		Dial: func(address string) (net.Conn, error) {
			return net.DialTimeout("tcp", address, 10*time.Second)
		},
		Stdout: os.Stdout, Stderr: os.Stderr,
		Janitor: true,
	}
	if home, err := os.UserHomeDir(); err == nil {
		l.Games.Downloads = []string{filepath.Join(home, "Downloads")}
	}
	l.Games.Run = l.runHelper
	return l, nil
}

// Options are what the wrapper line itself asks for.
type Options struct {
	DryRun bool
	Java   string // use this Java instead of the one Modrinth picked
}

func (l *Launcher) say(format string, args ...any) {
	fmt.Fprintf(l.Stderr, "[HeroContainer] "+format+"\n", args...)
}

// spec works out the sandbox rules for a launch.
func (l *Launcher) spec(s store.Saved, gameDir string, set store.Effective, args []string) (sandbox.Spec, string, error) {
	identity := config.Identity(gameDir)
	home := filepath.Join(l.Store.Dir, "homes", identity)

	javaHome, java := s.JavaHome, s.Java
	if set.Java != "" {
		java = modrinth.Clean(set.Java)
		bin := modrinth.Parent(java)
		if !modrinth.IsFull(java) || !strings.EqualFold(modrinth.Base(bin), "bin") || modrinth.Parent(bin) == "" {
			return sandbox.Spec{}, "", fmt.Errorf("the Java setting %q is not ...\\bin\\javaw.exe", set.Java)
		}
		javaHome = modrinth.Parent(bin)
		if _, err := os.Stat(java); err != nil {
			return sandbox.Spec{}, "", fmt.Errorf("Java from your settings is missing: %w", err)
		}
	}

	folders := []sandbox.Folder{
		{Path: gameDir, Access: sandbox.ReadWrite},
		{Path: home, Access: sandbox.ReadWrite, Create: true},
		{Path: javaHome, Access: sandbox.ReadOnly},
		{Path: modrinth.Join(s.Meta, "libraries"), Access: sandbox.ReadOnly},
	}
	if !s.Own {
		folders = append(folders, sandbox.Folder{Path: modrinth.Join(s.Meta, "launcher-files"), Access: sandbox.ReadOnly})
	}
	for _, v := range s.Versions {
		folders = append(folders, sandbox.Folder{Path: v, Access: sandbox.ReadOnly})
	}
	if s.LogConf != "" {
		folders = append(folders, sandbox.Folder{Path: s.LogConf, Access: sandbox.ReadOnly})
	}
	if s.Assets != "" {
		folders = append(folders,
			sandbox.Folder{Path: s.Assets, Access: sandbox.ReadOnly},
			// The game saves other players' skins here.
			sandbox.Folder{Path: modrinth.Join(modrinth.Join(s.Meta, "assets"), "skins"), Access: sandbox.ReadWrite, Create: true})
	}
	// Your extra folders may not open up the launcher itself, where the login is.
	modrinthDir := modrinth.Parent(s.Meta)
	for _, extra := range []struct {
		paths  []string
		access sandbox.Access
	}{{set.ReadOnly, sandbox.ReadOnly}, {set.ReadWrite, sandbox.ReadWrite}} {
		for _, p := range extra.paths {
			p = modrinth.Clean(p)
			if !modrinth.IsFull(p) {
				return sandbox.Spec{}, "", fmt.Errorf("extra folder %q is not a full path", p)
			}
			if modrinth.Same(p, modrinthDir) || modrinth.Under(modrinthDir, p) || modrinth.Under(p, modrinthDir) {
				return sandbox.Spec{}, "", fmt.Errorf("refusing extra folder %q: it opens up the launcher's own data", p)
			}
			folders = append(folders, sandbox.Folder{Path: p, Access: extra.access})
		}
	}

	// Java takes these from Windows rather than the environment.
	full := []string{"-Duser.home=" + home, "-Djava.io.tmpdir=" + filepath.Join(home, "Temp")}
	return sandbox.Spec{
		Name:    identity,
		Program: java,
		Args:    append(full, args...),
		Dir:     gameDir,
		Home:    home,
		Folders: folders,
		Keep:    []string{l.Store.SettingsFile()},

		Internet:     set.Internet,
		LAN:          set.LAN,
		Clipboard:    set.Clipboard,
		Mouse:        set.Mouse,
		DriveLetters: true,
		Janitor:      l.Janitor,
	}, identity, nil
}

// Policy describes the choices in a few words each.
func Policy(set store.Effective) []string {
	onOff := func(on bool, yes, no string) string {
		if on {
			return yes
		}
		return no
	}
	return []string{
		onOff(set.Internet, "internet: allowed", "internet: blocked"),
		onOff(set.LAN, "local network: allowed", "local network: blocked"),
		onOff(set.Clipboard, "clipboard: allowed", "clipboard: blocked"),
		onOff(set.Mouse, "mouse capture: allowed", "mouse capture: blocked"),
		"microphone and screen capture: NOT blocked (Windows cannot)",
	}
}

func nativesDir(spec sandbox.Spec) string { return filepath.Join(spec.Home, "natives") }

func saved(launch *modrinth.Launch) store.Saved {
	return store.Saved{
		Java: launch.Java, JavaHome: launch.JavaHome, Meta: launch.Meta, Assets: launch.Assets,
		Natives: launch.Natives, LogConf: launch.LogConf, Versions: launch.Version,
	}
}

// Wrap is what Modrinth's "Wrapper" hook runs: command is Java and everything
// Modrinth wanted to pass to it. Nothing is ever started outside the sandbox.
func (l *Launcher) Wrap(ctx context.Context, command []string, cwd string, opt Options) (int, error) {
	launch, err := modrinth.Parse(command)
	if err != nil {
		return -1, err
	}
	if cwd != "" && !modrinth.Same(cwd, launch.GameDir) {
		return -1, fmt.Errorf("Modrinth's working folder %q is not the game folder %q", cwd, launch.GameDir)
	}
	name := modrinth.Base(launch.GameDir)
	settings, err := l.Store.Settings()
	if err != nil {
		return -1, err
	}
	set := settings.For(name)
	if opt.Java != "" {
		set.Java = opt.Java
	}

	links, err := l.Links(launch.GameDir)
	if err != nil {
		return -1, err
	}
	replace, err := linksToReplace(links, sharedSettings(launch.Meta))
	if err != nil {
		return -1, err
	}

	// Answer Modrinth first: it gives up if this takes long, and setting the
	// sandbox up can take a while the first time.
	var props []modrinth.Property
	if !opt.DryRun {
		conn, err := l.Dial(launch.RPC)
		if err != nil {
			return -1, fmt.Errorf("reach Modrinth: %w", err)
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
			return -1, err
		}
		if props, err = modrinth.Handshake(conn); err != nil {
			return -1, err
		}
		// The connection stays open, unused, until the game ends.
		defer l.confirmOwner(launch.Token())()
	}

	return l.start(ctx, game{
		name: name, dir: launch.GameDir, saved: saved(launch), set: set, info: launch.Info(),
		shared: sharedSettings(launch.Meta), replace: replace,
		args: func(natives string) ([]string, error) { return launch.Command(props, natives), nil },
	}, opt.DryRun)
}

// game is one launch, whoever asked for it.
type game struct {
	name, dir string
	saved     store.Saved
	set       store.Effective
	info      modrinth.Info
	shared    string   // where links in the instance may lead, or ""
	replace   []string // links that become private copies
	// args are Java's arguments, for a private folder of native files.
	args func(natives string) ([]string, error)
	// ready, when set, runs just before the start, with the instance locked.
	ready func(natives string) error
}

// start runs a game in the sandbox and waits for it to end.
func (l *Launcher) start(ctx context.Context, g game, dryRun bool) (int, error) {
	s, name := g.saved, g.name
	spec, identity, err := l.spec(s, g.dir, g.set, nil)
	if err != nil {
		return -1, err
	}
	natives := nativesDir(spec)
	javaArgs, err := g.args(natives)
	if err != nil {
		return -1, err
	}
	spec.Args = append(spec.Args, javaArgs...)
	spec.Replaced = g.replace
	s.Command = sandbox.Redact(javaArgs)
	javaVersion := modrinth.JavaVersion(modrinth.Parent(modrinth.Parent(spec.Program)))

	if dryRun {
		plan, err := l.Sandbox.Plan(spec)
		if err != nil {
			return -1, err
		}
		fmt.Fprint(l.Stderr, plan.String())
		for _, p := range g.replace {
			l.say("a real launch replaces this shared link with a private copy: %s", p)
		}
		l.say("dry run: nothing was started")
		return 0, nil
	}

	record := store.Record{
		Instance: name, Dir: g.dir, Identity: identity, PID: os.Getpid(),
		Started: time.Now(), Info: g.info, JavaVersion: javaVersion, Policy: Policy(g.set), Saved: s,
	}
	// A record must not be overwritten by a second launch of a running game.
	running := false
	spec.BeforeStart = func() error {
		running = true // the identity is ours now
		if err := l.Store.SaveRecord(record); err != nil {
			return err
		}
		// Look again now that nothing else can be changing the instance.
		links, err := l.Links(g.dir)
		if err != nil {
			return err
		}
		replace, err := linksToReplace(links, g.shared)
		if err != nil {
			return err
		}
		for _, p := range replace {
			l.say("made a private copy of the shared file %s", p)
			if err := detach(p); err != nil {
				return fmt.Errorf("make a private copy of %q: %w", p, err)
			}
		}
		if err := freshWorkspace(spec.Home, natives, s.Natives); err != nil {
			return err
		}
		if g.ready != nil {
			return g.ready(natives)
		}
		return nil
	}
	spec.Started = func(pid uint32) {
		record.JavaPID, record.Verified = pid, true
		if err := l.Store.SaveRecord(record); err != nil {
			l.say("could not save the status: %v", err)
		}
		l.say("verified: Java (process %d) is inside the sandbox %s", pid, identity)
		l.tell(Event{Started: true})
	}
	spec.Stdout, spec.Stderr = l.Stdout, l.Stderr

	l.say("starting %q in the sandbox (%s)", name, strings.Join(record.Policy[:3], ", "))
	code, err := l.Sandbox.Run(ctx, spec)
	record.Ended, record.ExitCode = time.Now(), code
	switch {
	case errors.Is(err, context.Canceled):
		err, code = nil, 0
		record.ExitCode, record.Problem = 0, "stopped by you"
		l.say("stopped")
	case err != nil:
		record.Problem = err.Error()
	default:
		l.say("the game ended with code %d", code)
	}
	if running {
		if serr := l.Store.SaveRecord(record); serr != nil {
			l.say("could not save the status: %v", serr)
		}
	}
	return code, err
}

// DryRun shows the rules for an instance without starting or changing anything.
// Before its first launch some details are only known to Modrinth; the second
// result says whether this is such an estimate.
func (l *Launcher) DryRun(in modrinth.Instance, java string) (string, error) {
	if l.isOwn(in) {
		return l.ownDryRun(in, java)
	}
	settings, err := l.Store.Settings()
	if err != nil {
		return "", err
	}
	set := settings.For(in.Name)
	if java != "" {
		set.Java = java
	}
	records, err := l.Store.Records()
	if err != nil {
		return "", err
	}
	var s store.Saved
	note := ""
	i := slices.IndexFunc(records, func(r store.Record) bool { return modrinth.Same(r.Dir, in.Dir) })
	if i >= 0 {
		s = records[i].Saved
		note = "From the last launch on " + records[i].Started.Format("2 Jan 15:04") +
			". Modrinth may choose different files after an update.\n"
	} else {
		meta := modrinth.Join(modrinth.Parent(modrinth.Parent(in.Dir)), "meta")
		if set.Java == "" {
			return "", errors.New("this instance has not been launched through HeroContainer yet, so its Java is unknown; add --java <javaw.exe> to see an estimate")
		}
		s = store.Saved{Java: set.Java, JavaHome: modrinth.Parent(modrinth.Parent(set.Java)), Meta: meta,
			Assets: modrinth.Join(meta, "assets"), LogConf: modrinth.Join(meta, "log_configs")}
		note = "ESTIMATE: not launched through HeroContainer yet. The version folder and the\n" +
			"Java command are only known when Modrinth starts the game.\n"
	}
	spec, _, err := l.spec(s, in.Dir, set, s.Command)
	if err != nil {
		return "", err
	}
	// The saved arguments name the private natives folder of this instance.
	links, err := l.Links(in.Dir)
	if err != nil {
		return "", err
	}
	if spec.Replaced, err = linksToReplace(links, sharedSettings(s.Meta)); err != nil {
		return "", err
	}
	plan, err := l.Sandbox.Plan(spec)
	if err != nil {
		return "", err
	}
	return note + "\n" + plan.String(), nil
}
