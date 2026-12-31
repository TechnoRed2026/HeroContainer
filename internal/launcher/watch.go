package launcher

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"herocontainer/internal/modrinth"
	"herocontainer/internal/sandbox"
	"herocontainer/internal/store"
)

// WrapperLine is what goes into Modrinth's "Wrapper" box. exe is
// herocontainerw.exe; forward slashes survive Modrinth's parsing of the line.
func WrapperLine(exe string) string {
	return `"` + strings.ReplaceAll(exe, `\`, "/") + `" wrap`
}

// Wrapper is the line for the herocontainerw.exe next to this program.
func Wrapper() (line string, found bool) {
	self, err := os.Executable()
	if err != nil {
		return "", false
	}
	exe := filepath.Join(filepath.Dir(self), "herocontainerw.exe")
	_, err = os.Stat(exe)
	return WrapperLine(exe), err == nil
}

// Setup explains how to start an instance.
func Setup(name string) string {
	line, found := Wrapper()
	warn := ""
	if !found {
		warn = "\n  WARNING: herocontainerw.exe is not next to this program.\n"
	}
	return fmt.Sprintf(`Modrinth starts the game; HeroContainer takes over from its Wrapper hook.

  1. In Modrinth App: open %s > Settings > Launch hooks.
     Turn on custom launch hooks if there is a switch, and put this in "Wrapper":

       %s
%s
  2. Leave Modrinth's own sandbox OFF for this instance (it refuses wrappers).
  3. Press Play in Modrinth.

If the Wrapper box is empty, Modrinth starts the game WITHOUT any sandbox.
`, name, line, warn)
}

// Describe is the status of one launch as text.
func Describe(r store.Record, running bool, now time.Time) string {
	state, verify := "ended", "NOT confirmed"
	if r.Verified {
		verify = "confirmed inside its sandbox"
	}
	lines := []string{}
	add := func(name, value string) { lines = append(lines, fmt.Sprintf("  %-13s %s", name, value)) }
	switch {
	case running:
		state = "running for " + now.Sub(r.Started).Round(time.Second).String()
		add("state", state)
		add("process", fmt.Sprintf("Java %d, HeroContainer %d", r.JavaPID, r.PID))
	case r.Ended.IsZero():
		add("state", "ended (HeroContainer was stopped from outside; no exit code)")
	default:
		add("state", fmt.Sprintf("ended %s after %s, exit code %d", r.Ended.Format("2 Jan 15:04"),
			r.Ended.Sub(r.Started).Round(time.Second), r.ExitCode))
	}
	add("sandbox", verify)
	add("game", strings.TrimSpace(fmt.Sprintf("Minecraft %s  %s %s", orUnknown(r.Info.Minecraft),
		orUnknown(r.Info.Loader), r.Info.LoaderVersion)))
	add("Java", orUnknown(r.JavaVersion))
	for i, p := range r.Policy {
		name := ""
		if i == 0 {
			name = "permissions"
		}
		add(name, p)
	}
	if r.Problem != "" {
		add("problem", r.Problem)
	}
	return r.Instance + "\n" + strings.Join(lines, "\n") + "\n"
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// State says where a watched launch is.
type State struct {
	Record      *store.Record // the launch being watched, or nil while waiting
	Running     bool
	Unprotected bool // the game wrote its log but never came through HeroContainer
}

// Watcher follows one instance from the moment it is created.
type Watcher struct {
	l     *Launcher
	dir   string
	since time.Time
	seen  time.Time // when the log was first seen to change without a launch
}

// Watch starts following an instance.
func (l *Launcher) Watch(dir string) *Watcher {
	return &Watcher{l: l, dir: dir, since: time.Now()}
}

// Poll looks once.
func (w *Watcher) Poll() (State, error) {
	records, err := w.l.Store.Records()
	if err != nil {
		return State{}, err
	}
	if i := slices.IndexFunc(records, func(r store.Record) bool { return modrinth.Same(r.Dir, w.dir) }); i >= 0 {
		r := records[i]
		running := r.Ended.IsZero() && sandbox.Running(r.Identity)
		// Ended counts too: a game that was already running when watching
		// began writes its log while closing.
		if running || r.Started.After(w.since) || r.Ended.After(w.since) {
			return State{Record: &r, Running: running}, nil
		}
	}
	// Minecraft rewrites latest.log as it starts. A change with no sandboxed
	// launch means the Wrapper box is not set.
	info, err := os.Lstat(filepath.Join(w.dir, "logs", "latest.log"))
	if err == nil && info.ModTime().After(w.since) {
		if w.seen.IsZero() {
			w.seen = time.Now()
		}
		if time.Since(w.seen) > 10*time.Second {
			return State{Unprotected: true}, nil
		}
	}
	return State{}, nil
}

// Follow prints the next launch of an instance until it ends or ctx is done.
func (l *Launcher) Follow(ctx context.Context, dir string, out io.Writer) error {
	w := l.Watch(dir)
	announced := false
	for {
		s, err := w.Poll()
		if err != nil {
			return err
		}
		switch {
		case s.Unprotected:
			return fmt.Errorf("WARNING: this game started WITHOUT HeroContainer. Close it now and check the Wrapper box")
		case s.Record != nil && s.Record.Verified && s.Running && !announced:
			announced = true
			fmt.Fprint(out, Describe(*s.Record, true, time.Now()))
			fmt.Fprintln(out, "Watching. Ctrl+C stops watching, not the game; use: herocontainer stop")
		case s.Record != nil && !s.Running:
			fmt.Fprint(out, Describe(*s.Record, false, time.Now()))
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}
