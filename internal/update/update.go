// Package update keeps HeroContainer up to date. New versions are on the "dist"
// branch of its repository: update.json and the ready-made installer.
//
// They are read over HTTPS when the repository is public. While it is private,
// git gets them with the sign-in git already has; HeroContainer never sees it.
package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"herocontainer/internal/download"
)

const (
	repository = "https://github.com/TechnoRed2026/HeroContainer.git"
	files      = "https://raw.githubusercontent.com/TechnoRed2026/HeroContainer/dist/"
	branch     = "refs/heads/dist"
	installer  = "HeroContainer-Setup.exe"

	// Naming the owner tells git's sign-in helper which account to use when it
	// knows several; without a name it would have to ask.
	named = "https://TechnoRed2026@github.com/TechnoRed2026/HeroContainer.git"
)

// Manifest is update.json.
type Manifest struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
	Arch    string `json:"arch"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
}

var (
	plainVersion = regexp.MustCompile(`^\d{1,4}\.\d{1,4}\.\d{1,4}$`)
	plainHash    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	plainCommit  = regexp.MustCompile(`^[0-9a-f]{40,64}$`)
)

func (m Manifest) check() error {
	if !plainVersion.MatchString(m.Version) || !plainHash.MatchString(m.SHA256) || m.Size <= 0 || m.Size > 500<<20 {
		return errors.New("the update description is damaged")
	}
	return nil
}

// Newer reports whether version a comes after b.
func Newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return m > n
		}
	}
	return false
}

// Status is what is known about updates.
type Status struct {
	Latest  string `json:"latest"`
	Notes   string `json:"notes"`
	Ready   bool   `json:"ready"` // downloaded and checked
	Busy    bool   `json:"busy"`
	Checked string `json:"checked"`
	Error   string `json:"error"`
}

// saved is what is remembered between runs.
type saved struct {
	Manifest Manifest  `json:"manifest"`
	Commit   string    `json:"commit"` // where git found it
	Tried    string    `json:"tried"`  // the version that was started by itself
	Checked  time.Time `json:"checked"`
}

// Updater looks for updates and downloads them.
type Updater struct {
	Dir     string // where the installer waits; no sandbox can write here
	Current string
	Web     *download.Client
	// Git runs git and writes its output to w.
	Git func(ctx context.Context, w io.Writer, args ...string) error

	mu     sync.Mutex
	busy   bool
	failed string
	from   string // the address that worked; only used while busy
}

// New returns the updater for this program.
func New(dir, current string, web *download.Client) *Updater {
	return &Updater{Dir: dir, Current: current, Web: web, Git: runGit}
}

// ErrSignIn means that git could not sign in to GitHub by itself.
var ErrSignIn = errors.New("GitHub needs you to sign in once. Press Check now")

type mayAsk struct{}

// MayAsk allows git to open its sign-in window, for a check the user asked for.
func MayAsk(ctx context.Context) context.Context { return context.WithValue(ctx, mayAsk{}, true) }

func runGit(ctx context.Context, w io.Writer, args ...string) error {
	git, err := exec.LookPath("git")
	if err != nil {
		return errors.New("the repository is private and Git is not installed, so updates cannot be fetched")
	}
	cmd := exec.CommandContext(ctx, git, args...)
	// There is no terminal to type into. The sign-in window may only open when
	// the user is there and asked for it.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if ask, _ := ctx.Value(mayAsk{}).(bool); !ask {
		cmd.Env = append(cmd.Env, "GCM_INTERACTIVE=never")
	}
	quiet(cmd)
	var problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = w, &problem
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		text := strings.TrimSpace(problem.String())
		lines := strings.Split(text, "\n")
		said := strings.TrimSpace(lines[len(lines)-1])
		for _, sign := range []string{"could not read Username", "could not read Password", "Authentication failed", "epository not found", "/' not found", "Cannot prompt"} {
			if strings.Contains(text, sign) {
				return fmt.Errorf("%w (git says: %s)", ErrSignIn, said)
			}
		}
		return fmt.Errorf("git says: %s", said)
	}
	return nil
}

func (u *Updater) stateFile() string { return filepath.Join(u.Dir, "state.json") }
func (u *Updater) setup() string     { return filepath.Join(u.Dir, installer) }

func (u *Updater) load() (s saved) {
	data, err := os.ReadFile(u.stateFile())
	if err != nil || json.Unmarshal(data, &s) != nil || (s.Manifest.Version != "" && s.Manifest.check() != nil) {
		return saved{}
	}
	return s
}

func (u *Updater) save(s saved) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(u.Dir, 0o700); err != nil {
		return err
	}
	tmp := u.stateFile() + ".new"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, u.stateFile())
}

func (u *Updater) ready(m Manifest) bool {
	info, err := os.Stat(u.setup())
	return m.Version != "" && Newer(m.Version, u.Current) && err == nil && info.Size() == m.Size
}

// Status tells how things stand without using the internet.
func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.load()
	out := Status{Busy: u.busy, Error: u.failed, Ready: u.ready(s.Manifest)}
	if Newer(s.Manifest.Version, u.Current) {
		out.Latest, out.Notes = s.Manifest.Version, s.Manifest.Notes
	}
	if !s.Checked.IsZero() {
		out.Checked = s.Checked.Format("2 Jan 15:04")
	}
	return out
}

// Check looks for a newer version and downloads it.
func (u *Updater) Check(ctx context.Context) error {
	u.mu.Lock()
	if u.busy {
		u.mu.Unlock()
		return nil
	}
	u.busy, u.failed = true, ""
	u.mu.Unlock()
	err := u.check(ctx)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.busy = false
	if err != nil {
		u.failed = err.Error()
	}
	return err
}

func (u *Updater) check(ctx context.Context) error {
	s := u.load()
	m, commit, err := u.latest(ctx, s)
	if err != nil {
		return err
	}
	s.Manifest, s.Commit, s.Checked = m, commit, time.Now()
	if !Newer(m.Version, u.Current) {
		os.Remove(u.setup()) // an update that is installed by now
		return u.save(s)
	}
	if m.Arch != runtime.GOARCH {
		return fmt.Errorf("version %s is out, but there is no ready-made installer for this kind of PC; build it from source", m.Version)
	}
	if u.verify(m) == nil {
		return u.save(s)
	}
	if err := os.MkdirAll(u.Dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(u.Dir, "get-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if commit == "" {
		err = u.Web.Stream(ctx, files+installer, tmp)
	} else {
		err = u.fromGit(ctx, commit, installer, tmp)
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return fmt.Errorf("download version %s: %w", m.Version, err)
	}
	if err := verify(tmp.Name(), m); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), u.setup()); err != nil {
		return err
	}
	return u.save(s)
}

// latest reads update.json. commit is "" when it came over HTTPS.
func (u *Updater) latest(ctx context.Context, s saved) (m Manifest, commit string, err error) {
	data, err := u.Web.Bytes(ctx, files+"update.json")
	if download.IsNotFound(err) { // private
		var out bytes.Buffer
		// First without a window, with whatever sign-in works.
		silent := context.WithValue(ctx, mayAsk{}, false)
		for _, u.from = range []string{repository, named} {
			out.Reset()
			if err = u.Git(silent, &out, "ls-remote", u.from, branch); !errors.Is(err, ErrSignIn) {
				break
			}
		}
		if ask, _ := ctx.Value(mayAsk{}).(bool); ask && errors.Is(err, ErrSignIn) {
			out.Reset()
			err = u.Git(ctx, &out, "ls-remote", u.from, branch)
		}
		if err != nil {
			return m, "", err
		}
		commit, _, _ = strings.Cut(strings.TrimSpace(out.String()), "\t")
		if commit == "" {
			return m, "", errors.New("no version has been published yet")
		}
		if !plainCommit.MatchString(commit) {
			return m, "", errors.New("git gave an unexpected answer")
		}
		if commit == s.Commit && s.Manifest.Version != "" {
			return s.Manifest, commit, nil // nothing new since the last look
		}
		var text bytes.Buffer
		err = u.fromGit(ctx, commit, "update.json", &text)
		data = text.Bytes()
	}
	if err != nil {
		return m, "", err
	}
	// Windows tools may put a byte order mark in front.
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &m); err != nil {
		return m, "", errors.New("the update description is damaged")
	}
	return m, commit, m.check()
}

// fromGit writes one file of a published commit to w. The clone is thrown away.
func (u *Updater) fromGit(ctx context.Context, commit, name string, w io.Writer) error {
	if err := os.MkdirAll(u.Dir, 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(u.Dir, "git-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := u.Git(ctx, io.Discard, "init", "--quiet", "--bare", dir); err != nil {
		return err
	}
	// blob:none leaves the installer out until it is asked for.
	if err := u.Git(ctx, io.Discard, "-C", dir, "remote", "add", "origin", u.from); err != nil {
		return err
	}
	if err := u.Git(ctx, io.Discard, "-C", dir, "fetch", "--quiet", "--depth=1", "--no-tags", "--filter=blob:none", "origin", branch); err != nil {
		return err
	}
	return u.Git(ctx, w, "-C", dir, "cat-file", "blob", commit+":"+name)
}

func (u *Updater) verify(m Manifest) error { return verify(u.setup(), m) }

func verify(file string, m Manifest) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	return download.Check(io.Discard, f, download.File{SHA256: m.SHA256, Size: m.Size})
}

// Apply starts the downloaded installer, which replaces this program and opens
// it again. The caller has to close right after. byItself marks an update nobody
// asked for; the same one is not started twice that way.
func (u *Updater) Apply(byItself bool, start func(setup string) error) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.load()
	if !u.ready(s.Manifest) || (byItself && s.Tried == s.Manifest.Version) {
		return errors.New("no update is ready")
	}
	if err := u.verify(s.Manifest); err != nil {
		os.Remove(u.setup())
		return fmt.Errorf("the downloaded update: %w", err)
	}
	if byItself {
		s.Tried = s.Manifest.Version
		if err := u.save(s); err != nil {
			return err
		}
	}
	return start(u.setup())
}
