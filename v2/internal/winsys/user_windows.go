//go:build windows

package winsys

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	netapi32             = windows.NewLazySystemDLL("netapi32.dll")
	procNetUserAdd       = netapi32.NewProc("NetUserAdd")
	procNetUserDel       = netapi32.NewProc("NetUserDel")
	procNetUserGetInfo   = netapi32.NewProc("NetUserGetInfo")
	procNetUserSetInfo        = netapi32.NewProc("NetUserSetInfo")
	procNetApiBufferFree      = netapi32.NewProc("NetApiBufferFree")
	advapi32LSA               = windows.NewLazySystemDLL("advapi32.dll")
	procLsaAddAccountRights   = advapi32LSA.NewProc("LsaAddAccountRights")
	procLsaNtStatusToWinError = advapi32LSA.NewProc("LsaNtStatusToWinError")
)

type userInfo1 struct {
	Name        *uint16
	Password    *uint16
	PasswordAge uint32
	Priv        uint32
	HomeDir     *uint16
	Comment     *uint16
	Flags       uint32
	ScriptPath  *uint16
}

type userInfo1003 struct {
	Password *uint16
}

const (
	ufScript             = 0x0001
	ufDontExpirePassword = 0x10000
	ufPasswdCantChange   = 0x0040
	userPrivUser         = 1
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

// CreateLocalUser creates a local Windows user with non-expiring password.
func CreateLocalUser(account, password, comment string) error {
	namePtr, _ := windows.UTF16PtrFromString(stripLocalPrefix(account))
	pwPtr, _ := windows.UTF16PtrFromString(password)
	cmtPtr, _ := windows.UTF16PtrFromString(comment)

	ui := userInfo1{
		Name:     namePtr,
		Password: pwPtr,
		Priv:     userPrivUser,
		Comment:  cmtPtr,
		Flags:    ufScript | ufDontExpirePassword | ufPasswdCantChange,
	}
	var parmErr uint32
	r1, _, _ := procNetUserAdd.Call(0, 1, uintptr(unsafe.Pointer(&ui)), uintptr(unsafe.Pointer(&parmErr)))
	if r1 != 0 {
		return fmt.Errorf("NetUserAdd error %d (parm %d)", r1, parmErr)
	}
	return nil
}

// SetLocalPassword resets the password of an existing local Windows user.
func SetLocalPassword(account, password string) error {
	namePtr, _ := windows.UTF16PtrFromString(stripLocalPrefix(account))
	pwPtr, _ := windows.UTF16PtrFromString(password)
	ui := userInfo1003{Password: pwPtr}
	var parmErr uint32
	r1, _, _ := procNetUserSetInfo.Call(0, uintptr(unsafe.Pointer(namePtr)), 1003, uintptr(unsafe.Pointer(&ui)), uintptr(unsafe.Pointer(&parmErr)))
	if r1 != 0 {
		return fmt.Errorf("NetUserSetInfo error %d (parm %d)", r1, parmErr)
	}
	return nil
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

// AddAccountRight grants an allow-listed LSA right to account via LsaAddAccountRights.
func AddAccountRight(account, right string) error {
	if !AllowedRight(right) {
		return ErrRightNotAllowed
	}
	sid, _, _, err := windows.LookupSID("", stripLocalPrefix(account))
	if err != nil {
		return fmt.Errorf("LookupSID(%q): %w", account, err)
	}
	const policyLookupNames = 0x0800
	const policyCreateAccount = 0x0010
	var oa lsaObjectAttributes
	oa.Length = uint32(unsafe.Sizeof(oa))
	var policy windows.Handle
	st, _, _ := procLsaOpenPolicy.Call(0, uintptr(unsafe.Pointer(&oa)), policyLookupNames|policyCreateAccount, uintptr(unsafe.Pointer(&policy)))
	if st != 0 {
		winErr, _, _ := procLsaNtStatusToWinError.Call(st)
		return fmt.Errorf("LsaOpenPolicy: %w", windows.Errno(winErr))
	}
	defer procLsaClose.Call(uintptr(policy))

	u16, err := windows.UTF16FromString(right)
	if err != nil {
		return err
	}
	byteLen := uint16((len(u16) - 1) * 2)
	ls := lsaUnicodeString{
		Length:        byteLen,
		MaximumLength: byteLen + 2,
		Buffer:        &u16[0],
	}
	st, _, _ = procLsaAddAccountRights.Call(uintptr(policy), uintptr(unsafe.Pointer(sid)), uintptr(unsafe.Pointer(&ls)), 1)
	if st != 0 {
		winErr, _, _ := procLsaNtStatusToWinError.Call(st)
		return fmt.Errorf("LsaAddAccountRights(%q, %q): %w", account, right, windows.Errno(winErr))
	}
	return nil
}

// VerifyLogon verifies service logon credentials via LogonUserW (never logs password).
func VerifyLogon(account, password string) error {
	advapi32 := windows.NewLazySystemDLL("advapi32.dll")
	procLogonUserW := advapi32.NewProc("LogonUserW")

	user := stripLocalPrefix(account)
	userPtr, _ := windows.UTF16PtrFromString(user)
	domPtr, _ := windows.UTF16PtrFromString(".")
	pwPtr, _ := windows.UTF16PtrFromString(password)

	var tok windows.Handle
	r1, _, err := procLogonUserW.Call(
		uintptr(unsafe.Pointer(userPtr)),
		uintptr(unsafe.Pointer(domPtr)),
		uintptr(unsafe.Pointer(pwPtr)),
		5, // LOGON32_LOGON_SERVICE
		0, // LOGON32_PROVIDER_DEFAULT
		uintptr(unsafe.Pointer(&tok)),
	)
	if r1 == 0 {
		var errno syscall.Errno
		if err != nil {
			return fmt.Errorf("LogonUserW failed: %w", err)
		}
		return fmt.Errorf("LogonUserW failed: %v", errno)
	}
	_ = windows.CloseHandle(tok)
	return nil
}
