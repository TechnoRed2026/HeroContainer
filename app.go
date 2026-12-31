package main

import (
	"os"
	"os/exec"
	"path/filepath"
)

// windowProgram finds HeroContainer's window: next to this program, or where it
// is installed. A plain "go build" makes only this program, so there the
// installed one is used.
func windowProgram() string {
	var dirs []string
	if self, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(self))
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		dirs = append(dirs, filepath.Join(local, "Programs", "HeroContainer"))
	}
	for _, dir := range dirs {
		exe := filepath.Join(dir, "HeroContainerApp.exe")
		if info, err := os.Stat(exe); err == nil && info.Mode().IsRegular() {
			return exe
		}
	}
	return ""
}

// openWindow starts the window and does not wait for it.
func openWindow(exe string) error {
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
