package launcher

import (
	"os"
	"os/exec"
	"path/filepath"
)

// Spawn starts an own instance in a separate program, for the terminal menu. It
// shows a message box when something goes wrong.
func Spawn(name string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(filepath.Dir(self), "herocontainerw.exe"), "play", "--instance", name)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
