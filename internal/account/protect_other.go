//go:build !windows

package account

import "errors"

var errWindowsOnly = errors.New("signing in only works on Windows")

func Protect([]byte) ([]byte, error)   { return nil, errWindowsOnly }
func Unprotect([]byte) ([]byte, error) { return nil, errWindowsOnly }
