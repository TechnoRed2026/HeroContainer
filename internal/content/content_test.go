package content

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herocontainer/internal/fakeweb"
	"herocontainer/internal/minecraft"
	"herocontainer/internal/profile"
)

func newManager(t *testing.T) (*Manager, *fakeweb.Web, string) {
	t.Helper()
	w := fakeweb.New()
	w.Modrinth()
	dir := t.TempDir()
	m := &Manager{Service: Service{Web: w.Client()}, Profiles: &profile.Store{Dir: filepath.Join(dir, "own")}, Cache: filepath.Join(dir, "cache")}
	if err := m.Profiles.Create(profile.Profile{Name: "A", Minecraft: "1.21.4", Loader: minecraft.Fabric, LoaderVersion: "0.16.10"}); err != nil {
		t.Fatal(err)
	}
	return m, w, m.Profiles.GameDir("A")
}

func names(t *testing.T, m *Manager) string {
	t.Helper()
	all, err := m.List("A")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range all {
		s := e.File
		if !e.Enabled {
			s += " off"
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func TestInstallUpdateRemove(t *testing.T) {
	m, _, _ := newManager(t)
	ctx := context.Background()
	added, note, err := m.Install(ctx, "A", "mod", "MAP")
	if err != nil || note != "" || strings.Join(added, ",") != "Big Map,Library" {
		t.Fatal(added, note, err)
	}
	// The finished 1.0, not the newer beta.
	if got := names(t, m); got != "bigmap-1.0.jar, library-3.0.jar" {
		t.Fatal(got)
	}
	if err := m.Enable("A", "mods/bigmap-1.0.jar", false); err != nil {
		t.Fatal(err)
	}
	up, err := m.Updates(ctx, "A")
	if err != nil || len(up) != 1 || up["mods/bigmap-1.0.jar"] != "2.0" {
		t.Fatal(up, err)
	}
	if _, err := m.Update(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	if got := names(t, m); got != "bigmap-2.0.jar off, library-3.0.jar" {
		t.Fatal("an update replaces the old file and leaves it switched off:", got)
	}
	if err := m.Remove("A", "mods/bigmap-2.0.jar"); err != nil {
		t.Fatal(err)
	}
	if got := names(t, m); got != "library-3.0.jar" {
		t.Fatal(got)
	}
	if left, _ := os.ReadDir(m.Cache); len(left) != 0 {
		t.Fatal("downloads left behind")
	}
}

func TestNothingLeavesTheInstance(t *testing.T) {
	m, _, game := newManager(t)
	outside := t.TempDir()
	// What a mod could leave behind to catch the next install.
	if err := os.Symlink(outside, filepath.Join(game, "mods")); err != nil {
		t.Skip(err)
	}
	if _, _, err := m.Install(context.Background(), "A", "mod", "MAP"); err == nil {
		t.Fatal("followed a link out of the instance")
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Fatal("wrote outside")
	}
	for _, key := range []string{"mods/../../x.jar", "../x.jar", "saves/x.jar", "mods/a/b.jar", "mods/x.exe", `mods/..\x.jar`} {
		if m.Remove("A", key) == nil || m.Enable("A", key, false) == nil {
			t.Errorf("%s accepted", key)
		}
	}
}

func TestVanillaTakesNoMods(t *testing.T) {
	m, _, _ := newManager(t)
	if err := m.Profiles.Create(profile.Profile{Name: "V", Minecraft: "1.21.4", Loader: minecraft.Vanilla}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Install(context.Background(), "V", "mod", "MAP"); !errors.Is(err, ErrNoLoader) {
		t.Fatal(err)
	}
}

func quiet(string, int64, int64) {}

func TestPack(t *testing.T) {
	m, _, _ := newManager(t)
	name, err := m.InstallPack(context.Background(), "PACK", quiet)
	if err != nil || name != "Test Pack" {
		t.Fatal(name, err)
	}
	p, err := m.Profiles.Load(name)
	if err != nil || p.Loader != minecraft.Fabric || p.LoaderVersion != "0.16.10" || p.Items["mods/bigmap-1.0.jar"].Title != "Big Map" {
		t.Fatalf("%+v %v", p, err)
	}
	dir := m.Profiles.GameDir(name)
	if b, _ := os.ReadFile(filepath.Join(dir, "config", "a.txt")); string(b) != "client" {
		t.Fatalf("%q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "mods", "server.jar")); err == nil {
		t.Fatal("a server-only mod was added")
	}
	if name, err = m.InstallPack(context.Background(), "PACK", quiet); err != nil || name != "Test Pack 2" {
		t.Fatal(name, err)
	}
}

func TestBadPacks(t *testing.T) {
	m, _, _ := newManager(t)
	needs := `"dependencies":{"minecraft":"1.21.4"}`
	head := `{"formatVersion":1,"game":"minecraft","name":"P",` + needs + `,"files":[`
	hash := fakeweb.SHA512([]byte("map one"))
	for what, files := range map[string][]string{
		"path":     {"modrinth.index.json", head + `{"path":"../../x.jar","hashes":{"sha512":"` + hash + `"},"downloads":["https://cdn.modrinth.com/bigmap-1.0.jar"]}]}`},
		"host":     {"modrinth.index.json", head + `{"path":"mods/x.jar","hashes":{"sha512":"` + hash + `"},"downloads":["https://evil.example/x.jar"]}]}`},
		"http":     {"modrinth.index.json", head + `{"path":"mods/x.jar","hashes":{"sha512":"` + hash + `"},"downloads":["http://cdn.modrinth.com/bigmap-1.0.jar"]}]}`},
		"hash":     {"modrinth.index.json", head + `{"path":"mods/x.jar","hashes":{"sha512":"00"},"downloads":["https://cdn.modrinth.com/bigmap-1.0.jar"]}]}`},
		"override": {"modrinth.index.json", head + `]}`, "overrides/../../x", "bad"},
		"loader":   {"modrinth.index.json", strings.Replace(head, `"minecraft":"1.21.4"`, `"minecraft":"1.21.4","other":"1"`, 1) + `]}`},
	} {
		pack := filepath.Join(t.TempDir(), "p.mrpack")
		if err := os.WriteFile(pack, fakeweb.Zip(files...), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := m.unpack(context.Background(), pack, t.TempDir(), profile.Item{}, quiet); err == nil {
			t.Errorf("%s accepted", what)
		}
	}
	if all, _ := m.Profiles.List(); len(all) != 1 {
		t.Fatal("a failed modpack left an instance")
	}
}
