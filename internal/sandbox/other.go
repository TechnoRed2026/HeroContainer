//go:build !windows

package sandbox

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

var errUnsupported = errors.New("no sandbox for this operating system yet, so nothing is started")

type unsupported struct{}

// New returns this system's sandbox.
func New() Sandbox { return unsupported{} }

func (unsupported) Plan(Spec) (Plan, error)                { return Plan{}, errUnsupported }
func (unsupported) Run(context.Context, Spec) (int, error) { return -1, errUnsupported }
func (unsupported) Remove(string) error                    { return errUnsupported }

// HandleHelper handles the internal helper command; only Windows has one.
func HandleHelper([]string) (handled bool, code int) { return false, 0 }

// RealPath follows links; there is nothing to sandbox here yet.
func RealPath(p string) (string, error) { return p, nil }

// Running, Stop, Recover and Leftovers have nothing to act on without a sandbox.
func Running(string) bool          { return false }
func Stop(string) error            { return errUnsupported }
func Recover(string) error         { return nil }
func Leftovers() ([]string, error) { return nil, nil }

// Links finds symbolic links; hard links are only looked for on Windows.
func Links(root string) ([]Link, error) {
	var out []Link
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			target, _ := os.Readlink(p)
			out = append(out, Link{Path: p, Reparse: true, Names: []string{target}})
		}
		return nil
	})
	return out, err
}
