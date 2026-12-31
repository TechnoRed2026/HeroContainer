// Package sandbox runs a program with access to only the folders it is given.
//
// There is deliberately no "run without a sandbox" path anywhere in this package:
// every failure is returned as an error and nothing is started.
package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Access is what the sandboxed program may do with a folder.
type Access int

const (
	ReadOnly Access = iota
	ReadWrite
)

func (a Access) String() string {
	if a == ReadWrite {
		return "read-write"
	}
	return "read-only "
}

// Folder is one folder the sandbox may use. Everything inside it is included.
type Folder struct {
	Path   string
	Access Access
	Create bool // make the folder when running; --dry-run only names it
}

// Spec describes one sandboxed run.
type Spec struct {
	Name    string   // sandbox identity; the same name always gets the same identity
	Program string   // program to run inside the sandbox
	Args    []string // its arguments
	Dir     string   // working directory, inside one of Folders
	Home    string   // isolated home, AppData and temp live here; inside a read-write folder
	Folders []Folder

	Internet  bool // outgoing internet connections
	LAN       bool // devices on the local network
	Clipboard bool // read and write the clipboard
	Mouse     bool // move and hold the pointer, which games need for mouse look

	// DriveLetters shows the program each folder as a drive of its own, and
	// rewrites Program, Args, Dir and Home to match. Java needs this.
	DriveLetters bool

	Keep []string // files the program must never be able to change

	// BeforeStart, when set, runs once this identity is locked and before the
	// folders are checked, to get the workspace ready.
	BeforeStart func() error
	// Replaced lists hard-linked files that BeforeStart turns into copies, so a
	// Plan made earlier does not refuse them.
	Replaced []string
	// Started, when set, is called once a process of the program itself has
	// been confirmed to be inside the sandbox.
	Started func(pid uint32)
	// Janitor starts a small second process that removes the folder rules and
	// drive letters if HeroContainer is killed. Only set it from the real
	// program: it starts the current executable again.
	Janitor bool

	Stdin          io.Reader
	Stdout, Stderr io.Writer
}

// Link is a file or folder in a tree that also leads somewhere else.
type Link struct {
	Path    string
	Reparse bool     // a symbolic link or junction; otherwise a hard link
	Names   []string // where a link points, or the other names of a hard link
}

// ErrRunning means the identity is in use by another HeroContainer.
var ErrRunning = errors.New("this game is already running in HeroContainer")

// Plan is the exact set of rules a Spec turns into. Printing it is --dry-run.
type Plan struct {
	Identity     string
	SID          string
	Folders      []Folder
	Capabilities []string
	Env          []string
	NeverShared  []string // refused even when asked for through a parent folder
	JobLimits    []string
	Command      []string
	Notes        []string
}

func (p Plan) String() string {
	var b strings.Builder
	section := func(title string, lines []string) {
		fmt.Fprintf(&b, "%s\n", title)
		if len(lines) == 0 {
			b.WriteString("  (none)\n")
		}
		for _, l := range lines {
			fmt.Fprintf(&b, "  %s\n", l)
		}
		b.WriteByte('\n')
	}
	section("IDENTITY", []string{p.Identity, p.SID})
	var folders []string
	for _, f := range p.Folders {
		folders = append(folders, f.Access.String()+"  "+f.Path)
	}
	section("FOLDERS (everything else in your profile is denied)", folders)
	section("NEVER SHARED (a folder holding any of these is refused)", p.NeverShared)
	section("CAPABILITIES", p.Capabilities)
	section("LIMITS", p.JobLimits)
	section("ENVIRONMENT", p.Env)
	section("COMMAND", p.Command)
	section("NOTES", p.Notes)
	return b.String()
}

// Sandbox is implemented once per operating system.
type Sandbox interface {
	// Plan checks spec and returns the rules it would apply. It changes nothing.
	Plan(spec Spec) (Plan, error)
	// Run starts spec.Program sandboxed and waits for it to exit.
	Run(ctx context.Context, spec Spec) (exitCode int, err error)
	// Remove deletes the sandbox identity and HeroContainer's own helper files.
	Remove(name string) error
}
