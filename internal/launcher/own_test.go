package launcher

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"herocontainer/internal/account"
	"herocontainer/internal/config"
	"herocontainer/internal/fakeweb"
	"herocontainer/internal/minecraft"
	"herocontainer/internal/profile"
	"herocontainer/internal/sandbox"
	"herocontainer/internal/store"
)

func newOwn(t *testing.T) (*setup, *fakeweb.Web) {
	t.Helper()
	s := newSetup(t)
	w := fakeweb.New()
	w.Minecraft()
	s.l.Own = &profile.Store{Dir: filepath.Join(s.base, "AppData", "Roaming", "HeroContainer")}
	s.l.Games = &minecraft.Installer{Dir: filepath.Join(s.l.Store.Dir, "meta"), Web: w.Client(), Run: s.l.runHelper}
	s.l.Account = &account.Store{File: filepath.Join(s.l.Store.Dir, "account", "account.bin"), Web: w.Client()}
	if err := s.l.Own.Create(profile.Profile{Name: "Mine", Minecraft: "1.21.4", Loader: minecraft.Fabric, LoaderVersion: "0.16.10", Memory: 3000}); err != nil {
		t.Fatal(err)
	}
	return s, w
}

func TestPlay(t *testing.T) {
	s, w := newOwn(t)
	var stages []string
	started := false
	s.l.Events = func(e Event) {
		if e.Stage != "" && !slices.Contains(stages, e.Stage) {
			stages = append(stages, e.Stage)
		}
		started = started || e.Started
	}
	code, err := s.l.Play(context.Background(), "Mine")
	if err != nil || code != 7 || !started || len(stages) < 5 {
		t.Fatal(code, err, started, stages)
	}
	spec := s.box.spec
	game := s.l.Own.GameDir("Mine")
	if !slices.Contains(spec.Args, "-Xmx3000M") || !slices.Contains(spec.Args, "--demo") || spec.Dir != game ||
		filepath.Base(spec.Program) != "javaw.exe" {
		t.Fatal(spec.Program, spec.Args)
	}
	// Only the instance, its home and the skins may be changed by the game.
	for _, f := range spec.Folders {
		if f.Access == sandbox.ReadWrite && f.Path != game && f.Path != spec.Home && filepath.Base(f.Path) != "skins" {
			t.Errorf("writable: %s", f.Path)
		}
		if f.Path == s.l.Store.Dir || f.Path == s.l.Own.Dir || strings.Contains(f.Path, "account") || strings.Contains(f.Path, "profiles") {
			t.Errorf("shared: %s", f.Path)
		}
	}
	if err := sandbox.CheckFolders(spec.Folders, sandbox.ProtectedPaths(s.base), []string{s.l.Store.Dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(spec.Home, "natives", "java")); err != nil {
		t.Fatal(err)
	}

	entries, err := s.l.Instances()
	if err != nil || len(entries) != 1 || entries[0].Last == nil || entries[0].Java != "21.0.7" {
		t.Fatalf("%+v %v", entries, err)
	}
	w.Down = true // the second time needs no internet
	if _, err := s.l.Play(context.Background(), "Mine"); err != nil {
		t.Fatal(err)
	}
	plan, err := s.l.DryRun(entries[0].Instance, "")
	if err != nil || !strings.Contains(plan, "net.fabricmc.Knot") {
		t.Fatal(plan, err)
	}
}

func TestLinksStopAnOwnInstance(t *testing.T) {
	s, _ := newOwn(t)
	if err := os.Symlink(s.base, filepath.Join(s.l.Own.GameDir("Mine"), "out")); err != nil {
		t.Skip(err)
	}
	if _, err := s.l.Play(context.Background(), "Mine"); err == nil || !strings.Contains(err.Error(), "leads elsewhere") {
		t.Fatal("started with a link that leads out", err)
	}
}

func TestExtraFolderCannotOpenTheAccount(t *testing.T) {
	s, _ := newOwn(t)
	if err := s.l.Store.SaveSettings(store.Settings{Defaults: store.Options{ReadOnly: []string{s.l.Store.Dir}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.l.Play(context.Background(), "Mine"); err == nil || s.box.ran != 0 {
		t.Fatal("shared its own data", err)
	}
	for _, dir := range []string{s.l.Store.Dir, filepath.Dir(s.l.Account.File)} {
		if sandbox.CheckFolders([]sandbox.Folder{{Path: dir}}, sandbox.ProtectedPaths(s.base), nil) == nil {
			t.Errorf("%s can be shared", dir)
		}
	}
}

func TestLoaderSetupIsSandboxed(t *testing.T) {
	s, _ := newOwn(t)
	work := filepath.Join(s.l.Store.Dir, "meta", "work", "x")
	s.box.fail = os.ErrInvalid
	err := s.l.runHelper(context.Background(), minecraft.JavaRun{Java: "/j/bin/java.exe", JavaHome: "/j", Work: work, ReadOnly: []string{"/lib"}})
	if err == nil {
		t.Fatal("ignored a failure")
	}
	for _, f := range s.box.spec.Folders {
		if (f.Access == sandbox.ReadWrite) != (f.Path == work) {
			t.Errorf("%+v", f)
		}
	}
}

func TestRemoveOwn(t *testing.T) {
	s, _ := newOwn(t)
	if _, err := s.l.Play(context.Background(), "Mine"); err != nil {
		t.Fatal(err)
	}
	settings, _ := s.l.Store.Settings()
	if err := settings.Set("Mine", "lan", true); err != nil {
		t.Fatal(err)
	}
	if err := s.l.Store.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(s.l.Store.Dir, "homes", config.Identity(s.l.Own.GameDir("Mine")))
	if err := s.l.Remove("Mine"); err != nil {
		t.Fatal(err)
	}
	records, _ := s.l.Store.Records()
	settings, _ = s.l.Store.Settings()
	if _, err := os.Stat(home); err == nil || len(records) != 0 || len(settings.Instance) != 0 {
		t.Fatal("something of it is left")
	}
}

func TestImport(t *testing.T) {
	s, _ := newOwn(t)
	if _, err := s.l.Wrap(context.Background(), s.command, s.game, Options{}); err != nil {
		t.Fatal(err)
	}
	on := true
	if err := s.l.Store.SaveSettings(store.Settings{Profiles: filepath.Dir(s.game), Modrinth: &on}); err != nil {
		t.Fatal(err)
	}
	name, err := s.l.Import(context.Background(), "My Pack")
	if err != nil || name != "My Pack" {
		t.Fatal(name, err)
	}
	for _, dir := range []string{s.game, s.l.Own.GameDir(name)} {
		if b, _ := os.ReadFile(filepath.Join(dir, "saves", "World", "level.dat")); string(b) != "world" {
			t.Errorf("%s has no world", dir)
		}
	}
	if e, err := s.l.Find("My Pack"); err != nil || e.Own == nil {
		t.Fatal("the own instance should win", err)
	}
}

func TestReadableLog(t *testing.T) {
	in := "<log4j:Event logger=\"x\">\r\n  <log4j:Message><![CDATA[Setting user: A]]></log4j:Message>\n</log4j:Event>\nplain\n" +
		"  <log4j:Throwable><![CDATA[Oops\n\tat x]]></log4j:Throwable>\n(Session ID is token:abc:def)\n"
	want := "Setting user: A\nplain\nOops\n\tat x\n(Session ID is token:REDACTED"
	if got := readable(in); !strings.HasPrefix(got, want) {
		t.Fatalf("%q", got)
	}
}
