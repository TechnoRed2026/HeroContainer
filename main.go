// HeroContainer runs Minecraft in a sandbox.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"herocontainer/internal/config"
	"herocontainer/internal/launcher"
	"herocontainer/internal/sandbox"
	"herocontainer/internal/selftest"
	"herocontainer/internal/tui"
	appversion "herocontainer/internal/version"
)

const version = appversion.Number

const usage = `HeroContainer ` + version + `

  herocontainer                          open the window
  herocontainer menu                     open the menu in this terminal
  herocontainer list                     your instances
  herocontainer play --instance <name>   download what is missing and start the game
  herocontainer install --instance <name>  only download what is missing
  herocontainer run --instance <name>    play, or watch a game Modrinth App starts
  herocontainer run --instance <name> --dry-run   show its rules, start nothing
  herocontainer status                   sandboxed games, running and ended
  herocontainer stop [--instance <name>] end a sandboxed game
  herocontainer cleanup                  remove what a killed run left behind
  herocontainer cleanup --all            also remove all sandbox identities and the helper
  herocontainer selftest [--dry-run]     check the sandbox on this PC
  herocontainer version

  --java <javaw.exe or java.exe>         use this Java (selftest, dry-run)

Other programs:
  herocontainer init <folder>            write a config file
  herocontainer run <config> [--dry-run] run what the config names

Games started by Modrinth App (optional):
  herocontainer setup                    how to put them in the sandbox
  herocontainerw wrap [--dry-run] [--java <javaw.exe>] <java> <arguments...>
`

func main() {
	args := os.Args[1:]
	// These run inside the sandbox, or clean up after it.
	if handled, code := sandbox.HandleHelper(args); handled {
		os.Exit(code)
	}
	if handled, code := selftest.HandleProbe(args); handled {
		os.Exit(code)
	}
	// Ctrl+C or closing the window ends the game and takes the permissions back.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(args) > 0 && args[0] == "wrap" {
		os.Exit(wrap(ctx, args[1:]))
	}
	os.Exit(run(ctx, args, os.Stdout, os.Stderr))
}

// wrap handles the command Modrinth builds: our options, then Java's command.
func wrap(ctx context.Context, args []string) int {
	var opt launcher.Options
	for len(args) > 0 && strings.HasPrefix(args[0], "--") {
		switch {
		case args[0] == "--dry-run":
			opt.DryRun = true
		case args[0] == "--java" && len(args) > 1:
			opt.Java, args = args[1], args[1:]
		default:
			return wrapFail(opt, fmt.Errorf("unknown option %q in Modrinth's Wrapper box", args[0]))
		}
		args = args[1:]
	}
	l, err := launcher.New()
	if err != nil {
		return wrapFail(opt, err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return wrapFail(opt, err)
	}
	code, err := l.Wrap(ctx, args, cwd, opt)
	if err != nil {
		return wrapFail(opt, err)
	}
	return code
}

func wrapFail(opt launcher.Options, err error) int {
	fmt.Fprintln(os.Stderr, "[HeroContainer] NOT started:", err)
	if !opt.DryRun {
		showError("The game was not started.\n\n" + err.Error())
	}
	return 1
}

type flags struct {
	words    []string // the command and what it works on
	instance string
	java     string
	dryRun   bool
	all      bool
	json     bool // results and progress for the window
}

func parse(args []string) (f flags, ok bool) {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--java", "--instance":
			i++
			if i == len(args) || args[i] == "" {
				return f, false
			}
			if a == "--java" {
				f.java = args[i]
			} else {
				f.instance = args[i]
			}
		case "--dry-run":
			f.dryRun = true
		case "--all":
			f.all = true
		case "--json":
			f.json = true
		default:
			if strings.HasPrefix(a, "--") {
				return f, false
			}
			f.words = append(f.words, a)
		}
	}
	return f, true
}

// valid rejects any flag the command would otherwise silently ignore.
func (f flags) valid() bool {
	command := ""
	if len(f.words) > 0 {
		command = f.words[0]
	}
	words := 1
	switch command {
	case "":
		words = 0
	case "init":
		words = 2
	case "run":
		if f.instance == "" {
			words = 2
		}
	case "play", "install":
		if f.instance == "" {
			return false
		}
	case "menu", "list", "setup", "status", "stop", "cleanup", "selftest", "version", "help":
	default:
		return false
	}
	switch {
	case len(f.words) != words:
		return false
	case f.instance != "" && !slices.Contains([]string{"run", "play", "install", "stop", "setup"}, command):
		return false
	// --dry-run must never start or change anything, whatever else was typed.
	case f.dryRun && command != "run" && command != "selftest":
		return false
	case f.all && command != "cleanup":
		return false
	case f.json && (f.dryRun || !slices.Contains([]string{"selftest", "play", "install"}, command)):
		return false
	case f.java == "":
		return true
	case command == "run":
		return f.instance != "" && f.dryRun // a real launch gets its Java from Modrinth
	}
	return command == "menu" || command == "selftest" || command == "init"
}

func run(ctx context.Context, args []string, out, errOut io.Writer) int {
	f, ok := parse(args)
	if !ok || !f.valid() {
		fmt.Fprint(errOut, usage)
		return 2
	}
	if err := execute(ctx, f, out, errOut); err != nil {
		var code exitCode
		if errors.As(err, &code) {
			return int(code)
		}
		fmt.Fprintln(errOut, "herocontainer:", err)
		return 1
	}
	return 0
}

type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit code %d", int(e)) }

func execute(ctx context.Context, f flags, out, errOut io.Writer) error {
	command := ""
	if len(f.words) > 0 {
		command = f.words[0]
	}
	switch command {
	case "version":
		fmt.Fprintln(out, version)
		return nil
	case "":
		if exe := windowProgram(); exe != "" {
			return openWindow(exe)
		}
		fmt.Fprintln(errOut, "The window (HeroContainerApp.exe) is not installed, so this is the terminal menu.")
		command = "menu"
	case "help":
		fmt.Fprint(out, usage)
		return nil
	case "setup":
		name := "your instance"
		if f.instance != "" {
			name = `"` + f.instance + `"`
		}
		fmt.Fprint(out, launcher.Setup(name))
		return nil
	case "selftest":
		selftest.JavaPath = f.java
		return runSelftest(ctx, f.dryRun, f.json, out)
	case "init":
		selftest.JavaPath = f.java
		file, err := writeConfig(f.words[1])
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "wrote %s\n\nCheck it, then try:\n  herocontainer run \"%s\" --dry-run\n", file, file)
		return nil
	case "run":
		if f.instance == "" {
			return runConfig(ctx, f.words[1], f.dryRun, out, errOut)
		}
	}

	l, err := launcher.New()
	if err != nil {
		return err
	}
	switch command {
	case "menu":
		selftest.JavaPath = f.java
		return tui.Run(version, l)
	case "play", "install":
		return play(ctx, l, f.instance, command == "play", f.json, out, errOut)
	case "list":
		entries, err := l.Instances()
		if err != nil {
			return err
		}
		fmt.Fprint(out, table(entries))
	case "run":
		entry, err := l.Find(f.instance)
		if err != nil {
			return err
		}
		if f.dryRun {
			plan, err := l.DryRun(entry.Instance, f.java)
			if err != nil {
				return err
			}
			fmt.Fprint(out, plan)
			return nil
		}
		if entry.Own != nil {
			return play(ctx, l, entry.Name, true, false, out, errOut)
		}
		fmt.Fprintf(out, "HeroContainer cannot press Play for you: Modrinth has no safe way to be told to.\n\n%s\nWaiting for %q to start (Ctrl+C to stop waiting)...\n", launcher.Setup(`"`+entry.Name+`"`), entry.Name)
		return l.Follow(ctx, entry.Dir, out)
	case "status":
		records, err := l.Store.Records()
		if err != nil {
			return err
		}
		if len(records) == 0 {
			fmt.Fprintln(out, "No game has been started in HeroContainer yet.")
		}
		for _, r := range records {
			running := r.Ended.IsZero() && sandbox.Running(r.Identity)
			fmt.Fprintln(out, launcher.Describe(r, running, time.Now()))
		}
	case "stop":
		running, err := l.Running()
		if err != nil {
			return err
		}
		var names []string
		for _, r := range running {
			if f.instance == "" || strings.EqualFold(r.Instance, f.instance) {
				names = append(names, r.Instance)
			}
		}
		switch {
		case len(names) == 0:
			return errors.New("no such game is running in HeroContainer")
		case len(names) > 1:
			return fmt.Errorf("several games are running, name one with --instance: %s", strings.Join(names, ", "))
		}
		for _, r := range running {
			if r.Instance == names[0] {
				if err := sandbox.Stop(r.Identity); err != nil {
					return err
				}
				fmt.Fprintf(out, "told %q to stop\n", r.Instance)
			}
		}
	case "cleanup":
		done, err := l.Cleanup()
		for _, n := range done {
			fmt.Fprintln(out, "removed leftover rules of", n)
		}
		if err != nil {
			return err
		}
		if f.all {
			n, err := l.RemoveProfiles()
			if err != nil {
				return err
			}
			if n > 0 {
				fmt.Fprintf(out, "removed the sandbox identity of %d game(s)\n", n)
			}
			if err := selftest.Cleanup(); err != nil {
				return err
			}
			fmt.Fprintln(out, "removed the self-test sandbox and helper files")
		} else if len(done) == 0 {
			fmt.Fprintln(out, "nothing was left behind")
		}
	}
	return nil
}

// play installs and starts one of HeroContainer's own instances.
func play(ctx context.Context, l *launcher.Launcher, name string, start, asJSON bool, out, errOut io.Writer) error {
	last := ""
	l.Events = func(e launcher.Event) {
		if e.Stage != "" && e.Stage != last {
			last = e.Stage
			fmt.Fprintln(errOut, e.Stage)
		}
	}
	if asJSON {
		lines := json.NewEncoder(out)
		l.Events = func(e launcher.Event) { lines.Encode(e) } // the window may be gone; the game goes on
	}
	fail := func(err error) error {
		if asJSON {
			l.Events(launcher.Event{Error: err.Error()})
			return exitCode(1)
		}
		return err
	}
	if !start {
		if _, err := l.Prepare(ctx, name); err != nil {
			return fail(err)
		}
		return nil
	}
	log, err := l.OpenLog(name)
	if err != nil {
		return fail(err)
	}
	defer log.Close()
	l.Stdout, l.Stderr = log, log
	if !asJSON {
		l.Stderr = io.MultiWriter(log, errOut)
	}
	code, err := l.Play(ctx, name)
	if err != nil {
		// herocontainerw.exe has no console to print to.
		if self, _ := os.Executable(); strings.EqualFold(filepath.Base(self), "herocontainerw.exe") {
			showError("The game was not started.\n\n" + err.Error())
		}
		return fail(err)
	}
	if code != 0 {
		return exitCode(code)
	}
	return nil
}

func table(entries []launcher.Entry) string {
	if len(entries) == 0 {
		return "No instances yet. Create one in the HeroContainer window.\n"
	}
	var b strings.Builder
	for _, e := range entries {
		mark := ""
		if !e.Verified && (e.Info.Minecraft != "" || e.Info.Loader != "") {
			mark = "  (from the game's log, unverified)"
		}
		or := func(s string) string {
			if s == "" {
				return "unknown"
			}
			return s
		}
		state := ""
		if e.Running {
			state = "  [RUNNING]"
		}
		fmt.Fprintf(&b, "%s%s\n    Minecraft %s · %s %s · Java %s · %d mods%s\n", e.Name, state,
			or(e.Info.Minecraft), or(e.Info.Loader), e.Info.LoaderVersion, or(e.Java), e.Mods, mark)
	}
	return b.String()
}

func runSelftest(ctx context.Context, dryRun, asJSON bool, out io.Writer) error {
	if dryRun {
		plan, err := selftest.DryRun()
		if err != nil {
			return err
		}
		fmt.Fprint(out, plan)
		return nil
	}
	report, err := selftest.Run(ctx)
	if err != nil {
		return err
	}
	if asJSON {
		if err := json.NewEncoder(out).Encode(report); err != nil {
			return err
		}
	} else {
		fmt.Fprint(out, report)
	}
	if !report.OK() {
		return exitCode(1)
	}
	return nil
}

func runConfig(ctx context.Context, file string, dryRun bool, out, errOut io.Writer) error {
	spec, err := gameSpec(file)
	if err != nil {
		return err
	}
	if dryRun {
		plan, err := sandbox.New().Plan(spec)
		if err != nil {
			return err
		}
		fmt.Fprint(out, plan)
		return nil
	}
	spec.Stdout, spec.Stderr, spec.Janitor = out, errOut, true
	fmt.Fprintln(errOut, "herocontainer: starting in the sandbox (Ctrl+C stops it)")
	code, err := sandbox.New().Run(ctx, spec)
	if errors.Is(err, context.Canceled) {
		return errors.New("stopped")
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(errOut, "herocontainer: ended with code %d, permissions removed\n", code)
	if code != 0 {
		return exitCode(code)
	}
	return nil
}

// gameSpec loads a config and gives the game its isolated home.
func gameSpec(file string) (sandbox.Spec, error) {
	c, err := config.Load(file)
	if err != nil {
		return sandbox.Spec{}, err
	}
	if file, err = filepath.Abs(file); err != nil {
		return sandbox.Spec{}, err
	}
	data, err := launcher.DataDir()
	if err != nil {
		return sandbox.Spec{}, err
	}
	return c.Spec(filepath.Join(data, "homes", config.Identity(c.Instance)), file), nil
}

// writeConfig starts a config for game, a folder or a Modrinth profile name.
func writeConfig(game string) (string, error) {
	folder, err := filepath.Abs(game)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		folder = filepath.Join(os.Getenv("APPDATA"), "ModrinthApp", "profiles", game)
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			return "", fmt.Errorf("%q is not a folder or a Modrinth profile", game)
		}
	}
	java := selftest.JavaPath
	if java == "" {
		if java, err = selftest.NewestJava(); err != nil {
			return "", err
		}
	}
	if java, err = filepath.Abs(java); err != nil {
		return "", err
	}
	file := filepath.Base(folder) + ".toml"
	// O_EXCL: never overwrite a config someone has edited.
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(config.Template(java, folder))
	return file, errors.Join(err, f.Close())
}
