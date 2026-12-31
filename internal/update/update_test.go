package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"herocontainer/internal/fakeweb"
)

func manifest(version string, setup []byte) []byte {
	sum := sha256.Sum256(setup)
	return fakeweb.JSON(fakeweb.M{"version": version, "arch": runtime.GOARCH, "size": len(setup), "sha256": hex.EncodeToString(sum[:])})
}

func noGit(context.Context, io.Writer, ...string) error { return errors.New("git was used") }

func newUpdater(t *testing.T) (*Updater, *fakeweb.Web) {
	w := fakeweb.New()
	return &Updater{Dir: filepath.Join(t.TempDir(), "update"), Current: "0.9.0", Web: w.Client(), Git: noGit}, w
}

func TestPublicUpdate(t *testing.T) {
	u, w := newUpdater(t)
	ctx, setup := context.Background(), []byte("new program")
	w.Pages[files+"update.json"], w.Pages[files+installer] = manifest("0.10.0", setup), setup
	if err := u.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if s := u.Status(); !s.Ready || s.Latest != "0.10.0" || s.Checked == "" {
		t.Fatalf("%+v", s)
	}
	if err := u.Check(ctx); err != nil || w.Count(files+installer) != 1 {
		t.Fatal("downloaded twice", err)
	}
	started := 0
	start := func(string) error { started++; return nil }
	if err := u.Apply(true, start); err != nil {
		t.Fatal(err)
	}
	if u.Apply(true, start) == nil || started != 1 {
		t.Fatal("an update that did not work would be started over and over")
	}
	if err := u.Apply(false, start); err != nil || started != 2 {
		t.Fatal("asked for, it may be tried again", err)
	}
	// Someone changes the file while it waits.
	if err := os.WriteFile(u.setup(), []byte("bad program"), 0o600); err != nil {
		t.Fatal(err)
	}
	if u.Apply(false, start) == nil || started != 2 {
		t.Fatal("started a changed installer")
	}
}

func TestRefused(t *testing.T) {
	for what, m := range map[string][]byte{
		"same":     manifest("0.9.0", []byte("new")),
		"older":    manifest("0.8.9", []byte("new")),
		"checksum": manifest("1.0.0", []byte("bad")),
		"version":  manifest("1.0.0;x", []byte("new")),
		"nonsense": []byte("<html>"),
	} {
		u, w := newUpdater(t)
		w.Pages[files+"update.json"], w.Pages[files+installer] = m, []byte("new")
		u.Check(context.Background())
		if _, err := os.Stat(u.setup()); err == nil || u.Status().Ready {
			t.Errorf("%s accepted", what)
		}
	}
}

// The private way, with a real git and a local repository.
func TestPrivateUpdate(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip(err)
	}
	repo, setup := t.TempDir(), bytes.Repeat([]byte("new program\r\n\x00"), 1000)
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=a", "-c", "user.email=a@b", "-c", "core.autocrlf=false"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	publish := func(version string) {
		t.Helper()
		for name, b := range map[string][]byte{"update.json": manifest(version, setup), installer: setup} {
			if err := os.WriteFile(filepath.Join(repo, name), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		git("add", "-A")
		git("commit", "-q", "-m", version)
	}
	git("init", "-q", "-b", "dist")
	git("config", "uploadpack.allowFilter", "true")
	git("config", "uploadpack.allowAnySHA1InWant", "true")
	publish("0.9.0")

	u, _ := newUpdater(t)
	calls := 0
	u.Git = func(ctx context.Context, w io.Writer, args ...string) error {
		calls++
		for i, a := range args {
			if a == repository {
				args[i] = "file://" + filepath.ToSlash(repo)
			}
		}
		return runGit(ctx, w, args...)
	}
	ctx := context.Background()
	if err := u.Check(ctx); err != nil || u.Status().Ready {
		t.Fatal(err)
	}
	calls = 0
	if err := u.Check(ctx); err != nil || calls != 1 {
		t.Fatal("nothing new should be one short question", calls, err)
	}
	publish("0.9.1")
	if err := u.Check(ctx); err != nil || !u.Status().Ready {
		t.Fatal(err, u.Status())
	}
	if b, _ := os.ReadFile(u.setup()); !bytes.Equal(b, setup) {
		t.Fatal("the installer was changed on the way")
	}
	if left, _ := filepath.Glob(filepath.Join(u.Dir, "git-*")); len(left) != 0 {
		t.Fatal("clones left behind")
	}
	u.Git = func(context.Context, io.Writer, ...string) error { return errors.New("not signed in") }
	if u.Check(ctx) == nil || !strings.Contains(u.Status().Error, "not signed in") || !u.Status().Ready {
		t.Fatal("a failed look keeps the waiting update and says why")
	}
}

func TestSignIn(t *testing.T) {
	u, _ := newUpdater(t)
	var asked []string
	windows, signedIn := 0, false
	u.Git = func(ctx context.Context, w io.Writer, args ...string) error {
		asked = append(asked, args[1])
		if ask, _ := ctx.Value(mayAsk{}).(bool); ask {
			windows++
			signedIn = true
		}
		if !signedIn {
			return ErrSignIn
		}
		return nil // signed in, and no dist branch yet
	}
	if err := u.Check(context.Background()); !errors.Is(err, ErrSignIn) || windows != 0 {
		t.Fatal("the background check must not open a window", err, windows)
	}
	if len(asked) != 2 || asked[0] != repository || asked[1] != named {
		t.Fatal(asked)
	}
	if err := u.Check(MayAsk(context.Background())); err == nil || !strings.Contains(err.Error(), "published") || windows != 1 {
		t.Fatal(err, windows)
	}
}

func TestGitMessages(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip(err)
	}
	err := runGit(context.Background(), io.Discard, "ls-remote", "file:///nowhere/at/all")
	if err == nil || errors.Is(err, ErrSignIn) {
		t.Fatal("any problem was called a sign-in problem:", err)
	}
}
