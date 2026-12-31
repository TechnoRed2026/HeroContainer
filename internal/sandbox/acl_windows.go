package sandbox

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

const fileDeleteChild = 0x40

func rights(a Access) uint32 {
	r := uint32(windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE)
	if a == ReadWrite {
		// No WRITE_DAC or WRITE_OWNER: the game cannot change permissions.
		r |= windows.FILE_GENERIC_WRITE | windows.DELETE | fileDeleteChild
	}
	return r
}

// setRule adds or removes the sandbox's own permission entry on a folder.
// Entries for other users and programs are left as they are.
func setRule(folder string, sid *windows.SID, mode windows.ACCESS_MODE, mask uint32) error {
	sd, err := windows.GetNamedSecurityInfo(folder, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read permissions of %q: %w", folder, err)
	}
	old, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("read permissions of %q: %w", folder, err)
	}
	if old == nil {
		return errors.New(folder + " has no permission list, refusing to replace it")
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.ACCESS_MASK(mask),
		AccessMode:        mode,
		Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_UNKNOWN,
			TrusteeValue: windows.TrusteeValueFromSID(sid),
		},
	}}, old)
	if err != nil {
		return fmt.Errorf("build permissions for %q: %w", folder, err)
	}
	if err := windows.SetNamedSecurityInfo(folder, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return fmt.Errorf("set permissions on %q: %w", folder, err)
	}
	return nil
}

// readableByAll is true inside Program Files.
func readableByAll(p string) bool {
	for _, name := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if base := os.Getenv(name); base != "" && within(p, base) {
			return true
		}
	}
	return false
}
