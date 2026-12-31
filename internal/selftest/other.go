//go:build !windows

package selftest

import (
	"context"
	"errors"

	"herocontainer/internal/sandbox"
)

var errWindowsOnly = errors.New("the sandbox works on Windows only for now, so nothing was started")

func HandleProbe([]string) (bool, int)    { return false, 0 }
func Run(context.Context) (Report, error) { return PendingReport(), errWindowsOnly }
func DryRun() (sandbox.Plan, error)       { return sandbox.Plan{}, errWindowsOnly }
func Cleanup() error                      { return errWindowsOnly }
func NewestJava() (string, error)         { return "", errWindowsOnly }
