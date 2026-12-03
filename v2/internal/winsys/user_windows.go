//go:build windows

package winsys

import (
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	netapi32             = windows.NewLazySystemDLL("netapi32.dll")
	procNetUserDel       = netapi32.NewProc("NetUserDel")
	procNetUserGetInfo   = netapi32.NewProc("NetUserGetInfo")
	procNetApiBufferFree = netapi32.NewProc("NetApiBufferFree")
)

func stripLocalPrefix(account string) string {
	return strings.TrimPrefix(account, `.\`)
}

// UserExists reports whether a local Windows user exists.
func UserExists(account string) (bool, error) {
	namePtr, err := windows.UTF16PtrFromString(stripLocalPrefix(account))
	if err != nil {
		return false, err
	}
	var buf unsafe.Pointer
	r1, _, _ := procNetUserGetInfo.Call(0, uintptr(unsafe.Pointer(namePtr)), 0, uintptr(unsafe.Pointer(&buf)))
	if buf != nil {
		_, _, _ = procNetApiBufferFree.Call(uintptr(buf))
	}
	if r1 == 0 {
		return true, nil
	}
	if r1 == 2221 { // NERR_UserNotFound
		return false, nil
	}
	return false, fmt.Errorf("NetUserGetInfo error %d", r1)
}

// DeleteLocalUser deletes a local Windows user (returns nil if not found).
func DeleteLocalUser(account string) error {
	namePtr, _ := windows.UTF16PtrFromString(stripLocalPrefix(account))
	r1, _, _ := procNetUserDel.Call(0, uintptr(unsafe.Pointer(namePtr)))
	if r1 == 0 || r1 == 2221 {
		return nil
	}
	return fmt.Errorf("NetUserDel error %d", r1)
}
