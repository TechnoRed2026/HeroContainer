package sandbox

// Java asks Windows for the true spelling of every folder on the way to a file,
// which needs permission to list each parent: your user folder, AppData and so
// on. Instead of granting that, each shared folder gets its own temporary drive
// letter, so there are no parents to look at.

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

const (
	removeDefinition = 0x2 // DDD_REMOVE_DEFINITION
	exactMatchOnly   = 0x4 // DDD_EXACT_MATCH_ON_REMOVE
)

// mapDrive gives folder an unused drive letter, counting down from Z. The
// drive is written in the identity's record first, so it can always be removed.
func mapDrive(name, folder string) (letter string, err error) {
	used, err := windows.GetLogicalDrives()
	if err != nil {
		return "", fmt.Errorf("list drive letters: %w", err)
	}
	target, err := windows.UTF16PtrFromString(folder)
	if err != nil {
		return "", err
	}
	for c := 'Z'; c >= 'D'; c-- {
		if used&(1<<(c-'A')) != 0 {
			continue
		}
		letter = string(c) + ":"
		device, err := windows.UTF16PtrFromString(letter)
		if err != nil {
			return "", err
		}
		if err := note(name, "drive\t"+letter+"\t"+folder); err != nil {
			return "", err
		}
		if err := windows.DefineDosDevice(0, device, target); err != nil {
			return "", fmt.Errorf("create drive %s: %w", letter, err)
		}
		return letter, nil
	}
	return "", errors.New("no free drive letter")
}

// unmapDrive removes a drive only if it still leads to folder.
func unmapDrive(letter, folder string) error {
	device, err := windows.UTF16PtrFromString(letter)
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(folder)
	if err != nil {
		return err
	}
	err = windows.DefineDosDevice(removeDefinition|exactMatchOnly, device, target)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return nil
	}
	return err
}
