//go:build !windows

package update

import "os/exec"

func quiet(*exec.Cmd) {}
