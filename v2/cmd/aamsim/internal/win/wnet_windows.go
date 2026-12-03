//go:build sim && windows

package win

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	mpr                      = windows.NewLazySystemDLL("mpr.dll")
	procWNetAddConnection2   = mpr.NewProc("WNetAddConnection2W")
	procWNetCancelConnection = mpr.NewProc("WNetCancelConnection2W")
)

type netResource struct {
	Scope, Type, DisplayType, Usage uint32
	LocalName, RemoteName           *uint16
	Comment, Provider               *uint16
}

// WNetUser connects to a share without a drive letter as user, with flags 0, the call the product makes
// (winsys.WNetAddConnection), so the stand-in is warmed the way the product will log on. It runs in the
// caller's logon session.
type WNetUser struct {
	User, Password string
}

// Connect logs on to unc; the error names the Win32 code ("Win32 86").
func (w WNetUser) Connect(unc string) error {
	remote, err := windows.UTF16PtrFromString(unc)
	if err != nil {
		return err
	}
	user, err := windows.UTF16PtrFromString(w.User)
	if err != nil {
		return err
	}
	pw, err := windows.UTF16PtrFromString(w.Password)
	if err != nil {
		return err
	}
	nr := netResource{Type: 1 /* RESOURCETYPE_DISK */, RemoteName: remote}
	r, _, _ := procWNetAddConnection2.Call(uintptr(unsafe.Pointer(&nr)), uintptr(unsafe.Pointer(pw)), uintptr(unsafe.Pointer(user)), 0)
	if r != 0 {
		return fmt.Errorf("Win32 %d (%s)", r, syscall.Errno(r).Error())
	}
	return nil
}

// Disconnect drops the connection to unc (forced).
func (w WNetUser) Disconnect(unc string) error {
	remote, err := windows.UTF16PtrFromString(unc)
	if err != nil {
		return err
	}
	r, _, _ := procWNetCancelConnection.Call(uintptr(unsafe.Pointer(remote)), 0, 1)
	if r != 0 {
		return fmt.Errorf("Win32 %d (%s)", r, syscall.Errno(r).Error())
	}
	return nil
}
