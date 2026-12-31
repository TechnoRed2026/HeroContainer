package modrinth

import (
	"slices"
	"strings"
	"testing"
)

const root = `C:\Users\Test User\AppData\Roaming\ModrinthApp`

// command builds what Modrinth 0.25 gives a wrapper, with made-up values.
func command(game string, jvm []string, classpath []string, gameArgs ...string) []string {
	meta := root + `\meta`
	out := []string{meta + `\java_versions\zulu21\bin\javaw.exe`,
		`-Djava.library.path=` + meta + `\natives\1.21.4-0.16.10`}
	out = append(out, jvm...)
	cp := []string{meta + `\launcher-files\theseus-abc.jar`, meta + `\versions\1.21.4-0.16.10\1.21.4-0.16.10.jar`}
	cp = append(cp, classpath...)
	out = append(out,
		"-Xmx2048M",
		"-Dmodrinth.internal.ipc.host=127.0.0.1", "-Dmodrinth.internal.ipc.port=50555",
		`-javaagent:`+meta+`\launcher-files\theseus-abc.jar`,
		`-Dlog4j.configurationFile=`+meta+`\log_configs\client-1.12.xml`,
		"-cp", strings.Join(cp, ";"), theseusMain)
	out = append(out, gameArgs...)
	return out
}

func gameArgs(dir string) []string {
	return []string{"--username", "TestPlayer", "--version", "1.21.4", "--gameDir", dir,
		"--assetsDir", root + `\meta\assets`, "--accessToken", "SECRET-TOKEN-VALUE"}
}

func fabric(dir string) []string {
	return command(dir, nil,
		[]string{root + `\meta\libraries\net\fabricmc\fabric-loader\0.16.10\fabric-loader-0.16.10.jar`},
		append([]string{"net.fabricmc.loader.impl.launch.knot.KnotClient"}, gameArgs(dir)...)...)
}

func TestParseFabric(t *testing.T) {
	dir := root + `\profiles\Fabric 1.21.4 — 日本`
	l, err := Parse(fabric(dir))
	if err != nil {
		t.Fatal(err)
	}
	if l.GameDir != dir || l.RPC != "127.0.0.1:50555" || l.Meta != root+`\meta` ||
		l.JavaHome != root+`\meta\java_versions\zulu21` || l.Natives != root+`\meta\natives\1.21.4-0.16.10` {
		t.Errorf("parsed wrong: %+v", *l)
	}
	if got, want := l.Info(), (Info{"1.21.4", "Fabric", "0.16.10"}); got != want {
		t.Errorf("info %+v, want %+v", got, want)
	}

	private := `C:\Users\Test User\AppData\Local\HeroContainer\homes\x\natives`
	out := l.Command([]Property{{"modrinth.profile.name", "Fabric"}}, private)
	text := strings.Join(out, "\x00")
	for _, gone := range []string{theseusMain, "modrinth.internal.ipc", `\meta\natives`} {
		if strings.Contains(text, gone) {
			t.Errorf("%q should not be in the command", gone)
		}
	}
	for _, kept := range []string{"-Djava.library.path=" + private, "-Dmodrinth.profile.name=Fabric", "-Xmx2048M", "SECRET-TOKEN-VALUE"} {
		if !strings.Contains(text, kept) {
			t.Errorf("%q is missing from the command", kept)
		}
	}
	main := slices.Index(out, "net.fabricmc.loader.impl.launch.knot.KnotClient")
	if main < 2 || out[main-2] != "-cp" || !slices.Equal(out[main+1:], gameArgs(dir)) {
		t.Errorf("main class or game arguments moved: %q", out)
	}
}

func TestParseRefuses(t *testing.T) {
	dir := root + `\profiles\A`
	change := func(old, new string) []string {
		c := fabric(dir)
		for i := range c {
			c[i] = strings.ReplaceAll(c[i], old, new)
		}
		return c
	}
	cases := map[string][]string{
		"nothing":                nil,
		"not java":               append([]string{`C:\x\bin\cmd.exe`}, fabric(dir)[1:]...),
		"no theseus class":       change(theseusMain, "other.Main"),
		"remote address":         change("host=127.0.0.1", "host=203.0.113.5"),
		"no port":                change("ipc.port=50555", "ipc.port=0"),
		"game outside profiles":  change(`\profiles\A`, `\Documents`),
		"game is profiles":       change(`\profiles\A`, `\profiles`),
		"game climbs out":        change(`\profiles\A`, `\profiles\..`),
		"class path outside":     change(`\meta\libraries\net`, `\Downloads\net`),
		"class path climbs out":  change(`\meta\libraries\net`, `\meta\libraries\..\..\..\net`),
		"natives elsewhere":      change(`\meta\natives\`, `\natives\`),
		"assets elsewhere":       change(`ModrinthApp\meta\assets`, `ModrinthApp`),
		"logging elsewhere":      change(`\meta\log_configs\`, `\`),
		"agent elsewhere":        change(`\meta\launcher-files\theseus`, `\tmp\theseus`),
		"module path outside":    append(fabric(dir)[:2], append([]string{"-p", `C:\secret\a.jar`}, fabric(dir)[2:]...)...),
		"library folder outside": append(fabric(dir)[:2], append([]string{`-DlibraryDirectory=C:\Users`}, fabric(dir)[2:]...)...),
	}
	for name, c := range cases {
		_, err := Parse(c)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "TestPlayer") {
			t.Errorf("%s: the error shows game arguments: %v", name, err)
		}
	}
}

func TestLoaders(t *testing.T) {
	dir := root + `\profiles\A`
	lib := root + `\meta\libraries\`
	for name, c := range map[string]struct {
		cp   []string
		jvm  []string
		args []string
		main string
		want Info
	}{
		"vanilla": {main: "net.minecraft.client.main.Main", want: Info{"1.21.4", "Vanilla", ""}},
		"quilt": {cp: []string{lib + `org\quiltmc\quilt-loader\0.27.1\q.jar`}, main: "org.quiltmc.loader.impl.launch.knot.KnotClient",
			want: Info{"1.21.4", "Quilt", "0.27.1"}},
		"neoforge": {jvm: []string{"-DlibraryDirectory=" + root + `\meta\libraries`, "-p", lib + `a.jar;` + lib + `b.jar`},
			args: []string{"--fml.neoForgeVersion", "21.4.100", "--fml.mcVersion", "1.21.4"}, main: "cpw.mods.bootstraplauncher.BootstrapLauncher",
			want: Info{"1.21.4", "NeoForge", "21.4.100"}},
		"forge": {args: []string{"--fml.forgeVersion", "54.0.1", "--fml.mcVersion", "1.21.4"}, main: "net.minecraftforge.bootstrap.ForgeBootstrap",
			want: Info{"1.21.4", "Forge", "54.0.1"}},
		"old forge": {cp: []string{lib + `net\minecraftforge\forge\1.12.2-14.23.5.2860\f.jar`}, main: "net.minecraft.launchwrapper.Launch",
			want: Info{"1.21.4", "Forge", "14.23.5.2860"}},
	} {
		l, err := Parse(command(dir, c.jvm, c.cp, append(append([]string{c.main}, gameArgs(dir)...), c.args...)...))
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if got := l.Info(); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestPaths(t *testing.T) {
	if !Same(`\\?\C:\a\B\`, `c:/A/b`) {
		t.Error("spellings of one path differ")
	}
	if Under(`C:\a\..\b`, `C:\a`) || Under(`C:\ab`, `C:\a`) || !Under(`C:\A\x`, `c:\a`) {
		t.Error("Under is wrong")
	}
	if Parent(`C:\a\b`) != `C:\a` || Base(`C:\a\b\`) != "b" || Join(`C:\a`, "b", "c") != `C:\a\b\c` {
		t.Error("path helpers are wrong")
	}
}
