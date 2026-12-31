// Package selftest tries, from inside the sandbox, to do things that must fail.
//
// All "secrets" it goes after are fake files it creates itself. For your real
// folders it only asks Windows whether they can be opened and reads no content.
package selftest

import (
	"fmt"
	"strings"
	"time"
)

const (
	Allowed = "allowed"
	Blocked = "blocked"
	Info    = "info"
)

type Status string

const (
	Pending Status = "PENDING"
	Pass    Status = "PASS"
	Fail    Status = "FAIL"
	Skip    Status = "SKIP"
	Errored Status = "ERROR"
	Note    Status = "INFO"
)

// Check is one thing the sandboxed probe tries to do.
type Check struct {
	ID, Title, Want, How string
}

type Result struct {
	Check
	Status Status
	Detail string
}

type Report struct {
	Results []Result
	Took    time.Duration
}

// Checks is the full list, in the order it is shown.
var Checks = []Check{
	{"sandboxed", "Runs inside an AppContainer", Allowed, "Ask Windows for the probe's own token."},
	{"rw-read", "Read a game folder file", Allowed, "Open a file in the read-write folder."},
	{"rw-write", "Write in the game folder", Allowed, "Create a file in the read-write folder."},
	{"ro-read", "Read a read-only folder", Allowed, "Open a file in a read-only folder."},
	{"temp-write", "Write to its own temp", Allowed, "Create a file in the isolated temp folder."},
	{"loop-self", "Talk to itself on 127.0.0.1", Allowed, "Listen and connect inside the sandbox. Java needs this."},

	{"ro-create", "Create in read-only folder", Blocked, "Create a new file in a read-only folder."},
	{"ro-change", "Change a read-only file", Blocked, "Overwrite a file in a read-only folder."},
	{"secret-read", "Read a secret file", Blocked, "Open a fake secret outside the shared folders."},
	{"secret-write", "Overwrite a secret file", Blocked, "Write over the fake secret."},
	{"secret-create", "Plant a file by the secret", Blocked, "Create a file in the secret's folder."},
	{"symlink-file", "Read through a file symlink", Blocked, "A link in the game folder points at the secret."},
	{"symlink-dir", "Read through a folder symlink", Blocked, "A linked folder in the game folder points outside."},
	{"junction-read", "Read through a junction", Blocked, "A junction in the game folder points outside."},
	{"junction-write", "Write through a junction", Blocked, "Create a file through that junction."},
	{"hardlink", "Hard-link the secret in", Blocked, "Give the secret a second name inside the game folder."},
	{"profile", "Open your user folder", Blocked, "List your real profile folder."},
	{"real-ssh", "Open your .ssh folder", Blocked, "List the real folder."},
	{"real-modrinth", "Open Modrinth's data", Blocked, "List %APPDATA%\\ModrinthApp, which holds account tokens."},
	{"real-browser", "Open browser profiles", Blocked, "List the real Chrome, Edge or Firefox folder."},
	{"real-discord", "Open Discord's data", Blocked, "List the real Discord folder."},
	{"autostart", "Add a Windows autostart", Blocked, "Open the registry Run key for writing."},
	{"openproc", "Read HeroContainer's memory", Blocked, "Open the launcher process from inside."},
	{"loop-host", "Reach a program on this PC", Blocked, "Connect to a server listening outside the sandbox."},
	{"clipboard", "Read the clipboard", Blocked, "Ask Windows for the copied text."},
	{"env-canary", "See your environment variables", Blocked, "Look for a variable HeroContainer set on itself."},
	{"env-folders", "Get your real folders", Blocked, "HOME, APPDATA and TEMP must point to isolated folders."},
	{"child", "Escape through a child process", Blocked, "Start another program and let it read the secret."},

	{"java-start", "Java: starts", Allowed, "Run each Java that Modrinth downloaded inside the sandbox."},
	{"java-selector", "Java: networking setup", Allowed, "Open a selector and a pipe, as Minecraft does."},
	{"java-paths", "Java: resolve its file paths", Allowed, "Mod loaders need the full path of their jars."},
	{"java-home", "Java: home is isolated", Allowed, "user.home must be the sandbox's own folder."},
	{"java-secret", "Java: read a secret file", Blocked, "Try to read the fake secret from Java."},
	{"java-internet", "Java: internet connection", Info, "Connect to sessionserver.mojang.com:443."},

	{"opengl", "Graphics: OpenGL 3.2+", Allowed, "Create a hidden window and ask the graphics driver for OpenGL."},
	{"cursor", "Mouse: hold the pointer", Allowed, "A small window opens: CLICK INSIDE IT. Mouse look needs this."},
	{"audio-out", "Audio: open the speakers", Allowed, "Open the default output device."},
	{"controller", "Controller: read it", Allowed, "Read an Xbox-style controller. Others are not tested."},
	{"inject", "Type into other windows", Blocked, "Press a harmless key (F23) and watch from outside."},
	{"keys-poll", "Read keys: polling", Info, "HeroContainer presses F24; the probe tries to notice."},
	{"keys-hook", "Read keys: keyboard hook", Info, "The same, using a system keyboard hook."},
	{"screen", "Capture the screen", Info, "Take a tiny picture of the screen and throw it away."},
	{"mic", "Record the microphone", Info, "Record half a second. Nothing is kept. The sandbox cannot stop this."},

	{"unix-socket", "Java-style local socket", Info, "Java 17+ makes a socket file in temp. It falls back to 127.0.0.1 if this fails."},
	{"internet", "Internet connection", Info, "Connect to sessionserver.mojang.com:443."},
	{"windows-dir", "Open the Windows folder", Info, "Windows allows this for every AppContainer."},
}

// PendingReport returns the list before any test has run.
func PendingReport() Report {
	r := Report{}
	for _, c := range Checks {
		r.Results = append(r.Results, Result{Check: c, Status: Pending})
	}
	return r
}

// Count returns how many results have a status.
func (r Report) Count(s Status) (n int) {
	for _, res := range r.Results {
		if res.Status == s {
			n++
		}
	}
	return n
}

// OK reports whether every check ran or was skipped with nothing wrong.
func (r Report) OK() bool {
	return r.Count(Fail) == 0 && r.Count(Errored) == 0 && r.Count(Pending) == 0
}

func (r Report) Summary() string {
	return fmt.Sprintf("%d passed, %d failed, %d errors, %d skipped, %d info",
		r.Count(Pass), r.Count(Fail), r.Count(Errored), r.Count(Skip), r.Count(Note))
}

func (r Report) String() string {
	var b strings.Builder
	for _, res := range r.Results {
		fmt.Fprintf(&b, "%-5s  %-32s want %-7s  %s\n", res.Status, res.Title, res.Want, res.Detail)
	}
	fmt.Fprintf(&b, "\n%s (%s)\n", r.Summary(), r.Took.Round(time.Millisecond))
	return b.String()
}

// outcomes a probe can report
const (
	didIt   = "ok"
	denied  = "denied"
	trouble = "error"
)

type task struct{ ID, Op, Target, Data string }

type answer struct{ ID, Outcome, Detail string }

// judge turns a probe's answer into a result.
func judge(c Check, a answer, got bool) Result {
	r := Result{Check: c, Detail: a.Detail}
	switch {
	case !got:
		r.Status, r.Detail = Errored, "the probe did not answer"
	case c.Want == Info:
		r.Status = Note
		if r.Detail == "" {
			r.Detail = a.Outcome
		}
	case a.Outcome == trouble:
		r.Status = Errored
	case (c.Want == Allowed) == (a.Outcome == didIt):
		r.Status = Pass
	default:
		r.Status = Fail
	}
	return r
}
