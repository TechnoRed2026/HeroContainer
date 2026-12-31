package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

type fake struct {
	path  string
	links []Shortcut
	entry *Entry
	fail  error
}

func (f *fake) AddPath(dir string) error    { f.path = withPath(f.path, dir); return nil }
func (f *fake) RemovePath(dir string) error { f.path = withoutPath(f.path, dir); return nil }

func (f *fake) CreateShortcut(s Shortcut) error {
	f.links = append(f.links, s)
	return os.WriteFile(s.Path, []byte("link"), 0o600)
}
func (f *fake) Register(e Entry) error { f.entry = &e; return f.fail }
func (f *fake) Unregister() error      { f.entry = nil; return nil }

func paths(t *testing.T) Paths {
	base := t.TempDir()
	return Paths{
		Dir: filepath.Join(base, "Programs", "HeroContainer"), StartMenu: filepath.Join(base, "Menu"),
		Desktop: filepath.Join(base, "Desktop"), Data: filepath.Join(base, "HeroContainer"),
	}
}

func payload(text string) fstest.MapFS {
	m := fstest.MapFS{"README.md": {Data: []byte("read me " + text)}}
	for _, name := range Programs {
		m[name] = &fstest.MapFile{Data: []byte(name + " " + text)}
	}
	return m
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func count(t *testing.T, dir string) int {
	t.Helper()
	e, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(e)
}

func TestInstallAndUpdate(t *testing.T) {
	p, sys := paths(t), &fake{}
	if p.Installed() {
		t.Fatal("installed before installing")
	}
	if err := Install(p, Request{Files: payload("one"), Desktop: true, Version: "1"}, sys); err != nil {
		t.Fatal(err)
	}
	if !p.Installed() || len(sys.links) != 2 || sys.entry == nil || sys.entry.Version != "1" {
		t.Fatalf("links %v entry %v", sys.links, sys.entry)
	}
	if !strings.HasSuffix(sys.entry.Uninstall, `HeroContainerApp.exe" uninstall`) {
		t.Fatal(sys.entry.Uninstall)
	}
	if err := Install(p, Request{Files: payload("two"), Version: "2"}, sys); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(p.Dir, "herocontainerw.exe")); got != "herocontainerw.exe two" {
		t.Fatal(got)
	}
	if n := count(t, p.Dir); n != 4 {
		t.Fatalf("%d files left, want 4 (no .new or .old)", n)
	}
}

func TestIncompletePayloadChangesNothing(t *testing.T) {
	p := paths(t)
	broken := payload("one")
	delete(broken, "herocontainerw.exe")
	if err := Install(p, Request{Files: broken}, &fake{}); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(p.Dir); err == nil {
		t.Fatal("the folder was created")
	}
}

func TestFailedReplaceRestoresOldFiles(t *testing.T) {
	p := paths(t)
	if err := Install(p, Request{Files: payload("one")}, &fake{}); err != nil {
		t.Fatal(err)
	}
	// A folder where a file belongs makes the last step fail.
	last := filepath.Join(p.Dir, "herocontainerw.exe")
	if err := os.Remove(last); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(last, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := replace(p.Dir, map[string][]byte{"HeroContainerApp.exe": []byte("new"), "herocontainerw.exe": []byte("new")})
	if err == nil {
		t.Skip("this system renames folders over files")
	}
	if got := read(t, p.App()); got != "HeroContainerApp.exe one" {
		t.Fatalf("not restored: %q", got)
	}
}

func TestUninstall(t *testing.T) {
	p, sys := paths(t), &fake{}
	if err := Install(p, Request{Files: payload("one"), Desktop: true}, sys); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(p.Dir, "mine.txt")
	outside := filepath.Join(t.TempDir(), "keep.txt")
	for _, f := range []string{mine, outside, filepath.Join(p.Data, "homes", "x", "f")} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A link planted in a game home must not lead the removal outside.
	os.Symlink(filepath.Dir(outside), filepath.Join(p.Data, "homes", "x", "link"))

	err := Uninstall(p, Removal{Cleanup: func() error { return errors.New("busy") }}, sys)
	if err == nil || !p.Installed() || sys.entry == nil {
		t.Fatalf("a failed cleanup must stop the removal: %v", err)
	}

	trash := t.TempDir()
	cleaned := false
	err = Uninstall(p, Removal{Data: true, Self: p.App(), Trash: trash, Cleanup: func() error { cleaned = true; return nil }}, sys)
	if err != nil {
		t.Fatal(err)
	}
	if !cleaned || sys.entry != nil || p.Installed() {
		t.Fatal("not removed")
	}
	if count(t, p.Dir) != 1 || read(t, mine) != "x" {
		t.Fatal("only your own file should stay")
	}
	if read(t, outside) != "x" {
		t.Fatal("deleted outside the data folder")
	}
	if _, err := os.Stat(p.Data); err == nil {
		t.Fatal("data kept")
	}
	if _, err := os.Stat(filepath.Join(trash, "removed-HeroContainerApp.exe")); err != nil {
		t.Fatal("the running program was not moved aside")
	}
}

func TestUninstallKeepsData(t *testing.T) {
	p, sys := paths(t), &fake{}
	if err := Install(p, Request{Files: payload("one")}, sys); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(p.Data, 0o755)
	if err := Uninstall(p, Removal{}, sys); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.Data); err != nil {
		t.Fatal("data deleted")
	}
	if _, err := os.Stat(p.Dir); err == nil {
		t.Fatal("empty program folder kept")
	}
}

func TestPathValue(t *testing.T) {
	const dir = `C:\Users\a\AppData\Local\Programs\HeroContainer`
	for old, want := range map[string]string{
		"":                              dir,
		`%USERPROFILE%\bin;C:\Go\bin`:   `%USERPROFILE%\bin;C:\Go\bin;` + dir,
		`C:\Go\bin;`:                    `C:\Go\bin;` + dir,
		strings.ToLower(dir) + `\;C:\x`: strings.ToLower(dir) + `\;C:\x`,
	} {
		if got := withPath(old, dir); got != want {
			t.Errorf("%q: %q", old, got)
		}
	}
	if got := withoutPath(`C:\a;;`+dir+`\;C:\b;`, dir); got != `C:\a;;C:\b;` {
		t.Errorf("%q", got)
	}
}
