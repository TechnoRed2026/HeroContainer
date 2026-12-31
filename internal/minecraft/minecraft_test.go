package minecraft

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"herocontainer/internal/fakeweb"
)

func quiet(string, int64, int64) {}

func newInstaller(t *testing.T) (*Installer, *fakeweb.Web) {
	t.Helper()
	w := fakeweb.New()
	w.Minecraft()
	return &Installer{Dir: t.TempDir(), Web: w.Client(), Run: func(context.Context, JavaRun) error {
		return errors.New("nothing should run")
	}}, w
}

func command(t *testing.T, g *Game) []string {
	t.Helper()
	args, err := g.Command(Start{Player: Player{Name: "Alex", Token: "${classpath}", Demo: true}, GameDir: "/game", Natives: "/natives", Memory: 2048})
	if err != nil {
		t.Fatal(err)
	}
	return args
}

func after(args []string, name string) string {
	if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func TestFabric(t *testing.T) {
	in, w := newInstaller(t)
	target := Target{"1.21.4", Fabric, "0.16.10"}
	g, err := in.Install(context.Background(), target, quiet)
	if err != nil {
		t.Fatal(err)
	}
	args := command(t, g)
	cp := after(args, "-cp")
	if !strings.Contains(cp, "fabric-loader-0.16.10.jar") || !strings.Contains(cp, "asm-9.7.jar") ||
		strings.Contains(cp, "asm-9.6.jar") || strings.Contains(cp, "mac-1") || !strings.HasSuffix(cp, "1.21.4.jar") {
		t.Fatal(cp)
	}
	if args[0] != "-Xmx2048M" || !slices.Contains(args, "net.fabricmc.Knot") || !slices.Contains(args, "--demo") || !slices.Contains(args, "-DFabric= x ") {
		t.Fatal(args)
	}
	if after(args, "--accessToken") != "${classpath}" {
		t.Fatal("a value was read as a placeholder")
	}
	if g.Missing() != "" {
		t.Fatal(g.Missing())
	}
	if b, err := os.ReadFile(filepath.Join(g.Natives(), "a.dll")); err != nil || string(b) != "dll" {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(g.Natives(), "META-INF")); err == nil {
		t.Fatal("unpacked an excluded folder")
	}

	// Everything is there now, so it works without internet.
	w.Down = true
	if _, err := in.Install(context.Background(), target, quiet); err != nil {
		t.Fatal(err)
	}
}

func TestNeoForge(t *testing.T) {
	in, _ := newInstaller(t)
	runs, result := 0, "patched"
	in.Run = func(_ context.Context, r JavaRun) error {
		runs++
		out := after(r.Args, "--out")
		if !strings.HasPrefix(out, r.Work) || !strings.HasPrefix(after(r.Args, "--patch"), r.Work) || !slices.Contains(r.Args, "net.neo.Tool") {
			t.Errorf("%+v", r)
		}
		for _, p := range r.ReadOnly {
			if strings.HasPrefix(p, r.Work) || strings.HasPrefix(r.Work, p) {
				t.Errorf("%s and %s overlap", p, r.Work)
			}
		}
		os.Symlink("/etc/passwd", filepath.Join(filepath.Dir(out), "link.jar"))
		return os.WriteFile(out, []byte(result), 0o600)
	}
	target := Target{"1.21.4", NeoForge, "21.4.1"}
	result = "something else"
	if _, err := in.Install(context.Background(), target, quiet); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatal("a wrong result was accepted:", err)
	}
	if _, err := in.Load(target); err == nil {
		t.Fatal("it counts as installed")
	}
	result, runs = "patched", 0
	g, err := in.Install(context.Background(), target, quiet)
	if err != nil || runs != 1 {
		t.Fatal(runs, err)
	}
	made := in.at("libraries", "net", "neo", "client", "1")
	if b, _ := os.ReadFile(filepath.Join(made, "client-1-patched.jar")); string(b) != "patched" {
		t.Fatal("the result is missing")
	}
	if _, err := os.Lstat(filepath.Join(made, "link.jar")); err == nil {
		t.Fatal("a link was taken over")
	}
	if args := command(t, g); !slices.Contains(args, "net.neo.Client") || !slices.Contains(args, "-DlibraryDirectory="+in.at("libraries")) {
		t.Fatal(args)
	}
	if _, err := in.Install(context.Background(), target, quiet); err != nil || runs != 1 {
		t.Fatal("it was set up twice", err)
	}
}

func TestForgeIsLeftToTheUser(t *testing.T) {
	in, w := newInstaller(t)
	_, err := in.Install(context.Background(), Target{"1.21.4", Forge, "54.0.26"}, quiet)
	var need *NeedInstaller
	if !errors.As(err, &need) || need.File != "forge-1.21.4-54.0.26-installer.jar" {
		t.Fatal(err)
	}
	for _, a := range w.Asked {
		if strings.Contains(a, "minecraftforge") {
			t.Fatal("asked", a)
		}
	}
}

func TestWrongChecksum(t *testing.T) {
	in, w := newInstaller(t)
	w.Pages["https://piston-data.mojang.com/client.jar"] = []byte("something bad")
	if _, err := in.Install(context.Background(), Target{"1.21.4", Vanilla, ""}, quiet); err == nil {
		t.Fatal("accepted")
	}
	if _, err := os.Stat(in.jar("1.21.4")); err == nil {
		t.Fatal("kept")
	}
}

func TestVersions(t *testing.T) {
	in, _ := newInstaller(t)
	for loader, want := range map[string]string{Fabric: "0.16.10 0.16.9 0.17.0-beta.1", NeoForge: "21.4.1 21.4.10-beta 21.4.0-beta"} {
		got, err := in.LoaderVersions(context.Background(), loader, "1.21.4")
		if err != nil || strings.Join(got, " ") != want {
			t.Errorf("%s: %v %v", loader, got, err)
		}
	}
	for mc, want := range map[string]string{"1.21.4": "21.4.", "1.21": "21.0.", "26.1": "26.1.0.", "26.1.2": "26.1.2."} {
		if got := neoPrefix(mc); got != want {
			t.Errorf("%s: %s", mc, got)
		}
	}
	for _, bad := range []Target{{"../x", Vanilla, ""}, {"1.21.4", "Other", "1"}, {"1.21.4", Fabric, ""}, {"1.21.4", Fabric, "a/b"}} {
		if bad.check() == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	for _, bad := range []string{"a:b", "a:b:../c", "a:b:c:d:e", `a\b:c:d`, "a:b:c@../x"} {
		if _, err := parseCoordinate(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestTakesFilesFromOtherLaunchers(t *testing.T) {
	in, w := newInstaller(t)
	other := t.TempDir()
	put := func(name, text string) {
		t.Helper()
		if err := writeFile(filepath.Join(other, filepath.FromSlash(name)), []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	page := func(address string) string { return string(w.Pages[address]) }
	sound := fakeweb.SHA1([]byte("a sound"))
	put("assets/objects/"+sound[:2]+"/"+sound, "a sound")
	put("versions/1.21.4-0.16.10/1.21.4-0.16.10.jar", page("https://piston-data.mojang.com/client.jar"))
	put("libraries/a/dll/1/dll-1-natives-windows.jar", strings.Repeat("x", len(page("https://libraries.minecraft.net/dll.jar")))) // changed by someone
	for name, text := range map[string]string{"release": "IMPLEMENTOR=\"x\"\nJAVA_VERSION=\"21.0.9\"\n", "bin/java.exe": "j", "bin/javaw.exe": "jw", "lib/modules": "m"} {
		put("java_versions/zulu21/"+name, text)
		put("java_versions/zulu17/"+name, strings.Replace(text, "21.0.9", "17.0.1", 1))
	}
	in.Others = []string{filepath.Join(other, "missing"), other}
	stages := map[string]bool{}
	g, err := in.Install(context.Background(), Target{"1.21.4", Vanilla, ""}, func(s string, _, _ int64) { stages[s] = true })
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range w.Asked {
		if strings.Contains(a, "resources.download") || strings.HasSuffix(a, "client.jar") || strings.Contains(a, "java") {
			t.Error("downloaded again:", a)
		}
	}
	if w.Count("https://libraries.minecraft.net/dll.jar") != 1 {
		t.Error("a changed file was taken over")
	}
	if b, _ := os.ReadFile(filepath.Join(g.JavaHome(), "release")); !strings.Contains(string(b), "21.0.9") || !stages["Copying Java"] {
		t.Errorf("wrong Java: %s %v", b, stages)
	}
	if g.Missing() != "" {
		t.Error(g.Missing())
	}
}
