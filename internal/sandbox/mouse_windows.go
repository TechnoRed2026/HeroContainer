package sandbox

// Windows only lets a program move or trap the pointer if it has one specific
// right on the desktop session ("winsta0"), which sandboxes lack. A capability
// of our own is given that right and nothing else. Modrinth App does the same.

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	mouseCapability       = "herocontainer.mouseCapture_q7Xf2LmPz9"
	winstaWriteAttributes = 0x10
)

func capabilitySID(name string) (*windows.SID, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	derive := windows.NewLazySystemDLL("kernelbase.dll").NewProc("DeriveCapabilitySidsFromName")
	if err := derive.Find(); err != nil {
		return nil, err
	}
	var groups, caps **windows.SID
	var groupCount, capCount uint32
	r, _, callErr := derive.Call(uintptr(unsafe.Pointer(n)),
		uintptr(unsafe.Pointer(&groups)), uintptr(unsafe.Pointer(&groupCount)),
		uintptr(unsafe.Pointer(&caps)), uintptr(unsafe.Pointer(&capCount)))
	if r == 0 {
		return nil, fmt.Errorf("derive capability: %w", callErr)
	}
	free := func(list **windows.SID, count uint32) {
		if list == nil {
			return
		}
		for _, sid := range unsafe.Slice(list, count) {
			windows.LocalFree(windows.Handle(unsafe.Pointer(sid)))
		}
		windows.LocalFree(windows.Handle(unsafe.Pointer(list)))
	}
	defer free(groups, groupCount)
	defer free(caps, capCount)
	if caps == nil || capCount == 0 {
		return nil, errors.New("derive capability: Windows returned nothing")
	}
	return (*caps).Copy()
}

func setWinstaRule(winsta windows.Handle, sid *windows.SID, mode windows.ACCESS_MODE) error {
	sd, err := windows.GetSecurityInfo(winsta, windows.SE_WINDOW_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	old, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if old == nil {
		return errors.New("the desktop session has no permission list, refusing to replace it")
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: winstaWriteAttributes,
		AccessMode:        mode,
		Inheritance:       windows.NO_INHERITANCE,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_UNKNOWN,
			TrusteeValue: windows.TrusteeValueFromSID(sid),
		},
	}}, old)
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(winsta, windows.SE_WINDOW_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

// allowMouse returns the capability to give the sandbox.
func allowMouse(sandboxName string) (*windows.SID, error) {
	return setMouse(sandboxName, windows.GRANT_ACCESS)
}

// removeMouse takes the right back. It is safe to call when none was given.
func removeMouse(sandboxName string) error {
	_, err := setMouse(sandboxName, windows.REVOKE_ACCESS)
	return err
}

func setMouse(sandboxName string, mode windows.ACCESS_MODE) (*windows.SID, error) {
	// One per sandbox, so one game ending does not take the mouse from another.
	sid, err := capabilitySID(mouseCapability + "." + sandboxName)
	if err != nil {
		return nil, err
	}
	user32 := windows.NewLazySystemDLL("user32.dll")
	name, err := windows.UTF16PtrFromString("winsta0")
	if err != nil {
		return nil, err
	}
	const readAndChangePermissions = 0x00020000 | 0x00040000
	h, _, callErr := user32.NewProc("OpenWindowStationW").Call(uintptr(unsafe.Pointer(name)), 0, readAndChangePermissions)
	if h == 0 {
		return nil, fmt.Errorf("open desktop session: %w", callErr)
	}
	defer user32.NewProc("CloseWindowStation").Call(h)
	return sid, withRuleLock(func() error { return setWinstaRule(windows.Handle(h), sid, mode) })
}
