//go:build windows

package winsys

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const resourceTypeDisk = 0x00000001 // RESOURCETYPE_DISK

var (
	mpr                        = windows.NewLazySystemDLL("mpr.dll")
	procWNetAddConnection2W    = mpr.NewProc("WNetAddConnection2W")
	procWNetCancelConnection2W = mpr.NewProc("WNetCancelConnection2W")
)

// netResourceW mirrors NETRESOURCEW (winnetwk.h); only RemoteName is set.
type netResourceW struct {
	Scope       uint32
	Type        uint32
	DisplayType uint32
	Usage       uint32
	LocalName   *uint16
	RemoteName  *uint16
	Comment     *uint16
	Provider    *uint16
}

// WNetAddConnection connects remote (\host\share) as a disk resource with flags 0, so nothing
// is persisted across logons. With explicit false the calling identity is used; with explicit
// true, user and password are passed. The password buffer is zeroed after the call and never
// appears in the returned error, which is the bare Win32 errno (ErrnoOf reads it).
func WNetAddConnection(remote, user, password string, explicit bool) error {
	if err := procWNetAddConnection2W.Find(); err != nil {
		return err
	}
	remoteW, err := windows.UTF16PtrFromString(remote)
	if err != nil {
		return err
	}
	nr := netResourceW{Type: resourceTypeDisk, RemoteName: remoteW}

	var userPtr, passPtr uintptr
	if explicit {
		userW, err := windows.UTF16PtrFromString(user)
		if err != nil {
			return err
		}
		passW, err := windows.UTF16FromString(password)
		if err != nil {
			return err
		}
		defer func() {
			for i := range passW {
				passW[i] = 0
			}
		}()
		userPtr = uintptr(unsafe.Pointer(userW))
		passPtr = uintptr(unsafe.Pointer(&passW[0]))
	}
	r1, _, _ := procWNetAddConnection2W.Call(uintptr(unsafe.Pointer(&nr)), passPtr, userPtr, 0)
	return wnetAddResult(uint32(r1))
}

// WNetCancelConnection disconnects remote with WNetCancelConnection2W. force discards open files.
func WNetCancelConnection(remote string, force bool) error {
	if err := procWNetCancelConnection2W.Find(); err != nil {
		return err
	}
	remoteW, err := windows.UTF16PtrFromString(remote)
	if err != nil {
		return err
	}
	var forceFlag uintptr
	if force {
		forceFlag = 1
	}
	r1, _, _ := procWNetCancelConnection2W.Call(uintptr(unsafe.Pointer(remoteW)), 0, forceFlag)
	return wnetCancelResult(uint32(r1))
}
