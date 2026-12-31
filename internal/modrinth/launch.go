package modrinth

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
)

// theseusMain is the class Modrinth puts between Java and the game. It waits
// for the app to say "go" over a local connection.
const theseusMain = "com.modrinth.theseus.MinecraftLaunch"

const (
	argHost    = "-Dmodrinth.internal.ipc.host="
	argPort    = "-Dmodrinth.internal.ipc.port="
	argAgent   = "-javaagent:"
	argNatives = "-Djava.library.path="
	argLogging = "-Dlog4j.configurationFile="
	argLibDir  = "-DlibraryDirectory="
)

// Launch is one game start, taken apart.
type Launch struct {
	Java      string   // java.exe or javaw.exe
	JavaHome  string   // the runtime that holds it
	JVM       []string // Java options, without the class path and Modrinth's address
	ClassPath []string
	Main      string   // the game's own main class
	Game      []string // the game's arguments; they include the login token

	RPC     string   // Modrinth's local address
	GameDir string   // the instance: read-write
	Meta    string   // Modrinth's download folder
	Assets  string   // --assetsDir
	Natives string   // -Djava.library.path
	LogConf string   // the folder of the logging settings file, or ""
	Version []string // version folders holding game jars
}

// value returns what follows name in args, as "--name value".
func value(args []string, name string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == name {
			return args[i+1]
		}
	}
	return ""
}

func option(args []string, prefix string) string {
	for i := len(args) - 1; i >= 0; i-- { // Java uses the last one
		if v, ok := strings.CutPrefix(args[i], prefix); ok {
			return v
		}
	}
	return ""
}

// Parse reads the command Modrinth gave its wrapper: java followed by its
// arguments. Anything that does not look exactly as expected is refused, so a
// changed Modrinth stops the launch instead of running with wrong rules.
//
// Errors never contain game arguments, which hold the login token.
func Parse(command []string) (*Launch, error) {
	if len(command) == 0 {
		return nil, errors.New("Modrinth gave no Java command")
	}
	l := &Launch{Java: Clean(command[0])}
	switch strings.ToLower(Base(l.Java)) {
	case "java.exe", "javaw.exe", "java", "javaw":
	default:
		return nil, fmt.Errorf("the first argument is %q, not Java", Base(l.Java))
	}
	bin := Parent(l.Java)
	if !IsFull(l.Java) || !strings.EqualFold(Base(bin), "bin") || Parent(bin) == "" {
		return nil, fmt.Errorf("%q is not a Java runtime (expected ...\\bin\\javaw.exe)", l.Java)
	}
	l.JavaHome = Parent(bin)

	args := command[1:]
	main := slices.Index(args, theseusMain)
	if main < 2 || main+1 >= len(args) || (args[main-2] != "-cp" && args[main-2] != "-classpath") {
		return nil, errors.New("this is not a launch HeroContainer understands: " +
			"Modrinth's start class is missing. It may be a newer Modrinth App, " +
			"or its own sandbox is turned on")
	}
	cp := args[main-1]
	l.Main, l.Game = args[main+1], slices.Clone(args[main+2:])

	var host, port string
	for _, a := range args[:main-2] {
		if v, ok := strings.CutPrefix(a, argHost); ok {
			host = v
		} else if v, ok := strings.CutPrefix(a, argPort); ok {
			port = v
		} else {
			l.JVM = append(l.JVM, a)
		}
	}
	ip := net.ParseIP(host)
	n, err := strconv.Atoi(port)
	if ip == nil || !ip.IsLoopback() || err != nil || n < 1 || n > 65535 {
		return nil, errors.New("Modrinth's local address is missing or is not on this PC")
	}
	l.RPC = net.JoinHostPort(host, port)

	agent := ""
	for _, a := range l.JVM {
		if v, ok := strings.CutPrefix(a, argAgent); ok && strings.HasPrefix(strings.ToLower(Base(v)), "theseus") {
			agent = v
		}
	}
	launcherFiles := Parent(agent)
	l.Meta = Parent(launcherFiles)
	if !IsFull(agent) || !strings.EqualFold(Base(launcherFiles), "launcher-files") || !strings.EqualFold(Base(l.Meta), "meta") {
		return nil, errors.New("Modrinth's helper jar is not where it is expected (meta\\launcher-files)")
	}

	// The class path is separated by ";" on Windows.
	sep := ";"
	if !strings.Contains(cp, ";") && strings.HasPrefix(cp, "/") {
		sep = ":" // Unix, only in tests
	}
	for _, p := range strings.Split(cp, sep) {
		if p == "" {
			continue
		}
		switch {
		case Under(p, Join(l.Meta, "libraries")), Under(p, Join(l.Meta, "launcher-files")):
		case Under(p, Join(l.Meta, "versions")):
			if dir := Parent(p); Same(Parent(dir), Join(l.Meta, "versions")) {
				if !slices.ContainsFunc(l.Version, func(v string) bool { return Same(v, dir) }) {
					l.Version = append(l.Version, dir)
				}
			} else {
				return nil, fmt.Errorf("unexpected game jar location %q", p)
			}
		default:
			return nil, fmt.Errorf("the class path holds a file outside Modrinth's downloads: %q", p)
		}
		l.ClassPath = append(l.ClassPath, p)
	}

	for i, a := range l.JVM {
		modules := ""
		switch {
		case (a == "-p" || a == "--module-path") && i+1 < len(l.JVM):
			modules = l.JVM[i+1]
		case strings.HasPrefix(a, "--module-path="):
			modules = a[len("--module-path="):]
		}
		for _, p := range strings.Split(modules, sep) {
			if p != "" && !Under(p, Join(l.Meta, "libraries")) {
				return nil, fmt.Errorf("the module path holds a file outside Modrinth's libraries: %q", p)
			}
		}
	}
	if v := option(l.JVM, argLibDir); v != "" && !Same(v, Join(l.Meta, "libraries")) {
		return nil, fmt.Errorf("unexpected library folder %q", v)
	}

	l.Natives = Clean(option(l.JVM, argNatives))
	if !Same(Parent(l.Natives), Join(l.Meta, "natives")) {
		return nil, fmt.Errorf("unexpected natives folder %q", l.Natives)
	}
	if v := option(l.JVM, argLogging); v != "" {
		if !Under(v, Join(l.Meta, "log_configs")) {
			return nil, fmt.Errorf("unexpected logging settings file %q", v)
		}
		l.LogConf = Join(l.Meta, "log_configs")
	}

	l.Assets = Clean(value(l.Game, "--assetsDir"))
	if l.Assets != "" && !Same(l.Assets, Join(l.Meta, "assets")) && !Under(l.Assets, Join(l.Meta, "assets")) {
		return nil, fmt.Errorf("unexpected assets folder %q", l.Assets)
	}
	l.GameDir = Clean(value(l.Game, "--gameDir"))
	profiles := Join(Parent(l.Meta), "profiles")
	if !Same(Parent(l.GameDir), profiles) || Base(l.GameDir) == ".." {
		return nil, fmt.Errorf("the game folder is not an instance inside %q", profiles)
	}
	return l, nil
}

// Token is the session Modrinth App gave this launch.
func (l *Launch) Token() string { return value(l.Game, "--accessToken") }

// Command is the Java argument list that starts the game without Modrinth's
// waiting step. props are the settings Modrinth sent during that step, and
// natives replaces Modrinth's shared natives folder, which the game writes to.
func (l *Launch) Command(props []Property, natives string) []string {
	var out []string
	private := func(a string) string {
		if natives == "" {
			return a
		}
		return replacePath(a, l.Natives, natives)
	}
	for _, a := range l.JVM {
		out = append(out, private(a))
	}
	for _, p := range props {
		out = append(out, "-D"+p.Key+"="+p.Value)
	}
	sep := ";"
	if len(l.ClassPath) > 0 && strings.HasPrefix(l.ClassPath[0], "/") {
		sep = ":"
	}
	out = append(out, "-cp", strings.Join(l.ClassPath, sep), l.Main)
	return append(out, l.Game...)
}

// replacePath swaps a folder for another where an option's value is that folder
// or a path inside it.
func replacePath(arg, from, to string) string {
	name, value, ok := strings.Cut(arg, "=")
	if !ok || !strings.HasPrefix(name, "-D") {
		return arg
	}
	switch {
	case Same(value, from):
		return name + "=" + to
	case Under(value, from):
		return name + "=" + to + Clean(value)[len(Clean(from)):]
	}
	return arg
}
