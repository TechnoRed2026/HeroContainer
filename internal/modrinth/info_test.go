package modrinth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListAndFind(t *testing.T) {
	profiles := t.TempDir()
	write := func(path, text string) {
		full := filepath.Join(profiles, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("Fabric 1.21.4/mods/a.jar", "")
	write("Fabric 1.21.4/mods/b.jar.disabled", "")
	write("Fabric 1.21.4/logs/latest.log", "[main/INFO]: Loading Minecraft 1.21.4 with Fabric Loader 0.16.10\n")
	write("Fabric 26.2/logs/latest.log", "Loading Minecraft \x1b[31m with Fabric Loader ../../x\n")
	write("Vanilla — ünïcode/options.txt", "")
	write("notes.txt", "")

	all, err := List(profiles)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("got %d instances", len(all))
	}
	f, err := Find(all, "fabric 1.21.4")
	if err != nil || f.Mods != 1 || f.Disabled != 1 || f.Guess != (Info{"1.21.4", "Fabric", "0.16.10"}) {
		t.Errorf("%+v %v", f, err)
	}
	if g := all[1].Guess; g.Minecraft != "" || g.LoaderVersion != "" {
		t.Errorf("odd text from a log was shown: %q", g)
	}
	if v, err := Find(all, "VANILLA — ÜNÏCODE"); err != nil || v.Name != "Vanilla — ünïcode" {
		t.Errorf("%+v %v", v, err)
	}
	if _, err := Find(all, "Fabric"); err == nil || !strings.Contains(err.Error(), "did you mean") {
		t.Errorf("a partial name must not be guessed: %v", err)
	}
	if _, err := Find(all, ""); err == nil {
		t.Error("an empty name matched")
	}
}
