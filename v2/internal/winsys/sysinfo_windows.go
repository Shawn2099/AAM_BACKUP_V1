//go:build windows

package winsys

import (
	"errors"
	"fmt"
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// lsaUnicodeString mirrors LSA_UNICODE_STRING (lengths in bytes).
type lsaUnicodeString struct {
	Length        uint16
	MaximumLength uint16
	Buffer        *uint16
}

// lsaObjectAttributes mirrors LSA_OBJECT_ATTRIBUTES; only Length is set, the rest is zero.
type lsaObjectAttributes struct {
	Length                   uint32
	RootDirectory            uintptr
	ObjectName               uintptr
	Attributes               uint32
	SecurityDescriptor       uintptr
	SecurityQualityOfService uintptr
}

const (
	policyLookupNames        = 0x00000800 // POLICY_LOOKUP_NAMES
	policyViewLocalInfo      = 0x00000001 // POLICY_VIEW_LOCAL_INFORMATION, needed to enumerate rights
	statusSuccess            = 0x00000000
	statusObjectNameNotFound = 0xC0000034 // account holds no user rights
)

var (
	advapi32                      = windows.NewLazySystemDLL("advapi32.dll")
	procLsaOpenPolicy             = advapi32.NewProc("LsaOpenPolicy")
	procLsaEnumerateAccountRights = advapi32.NewProc("LsaEnumerateAccountRights")
	procLsaFreeMemory             = advapi32.NewProc("LsaFreeMemory")
	procLsaClose                  = advapi32.NewProc("LsaClose")
)

// AccountRights returns the user rights (for example SeBackupPrivilege) held directly by account, via LSA.
// An account that holds no rights yields an empty list, not an error.
func AccountRights(account string) ([]string, error) {
	sid, _, _, err := windows.LookupSID("", account)
	if err != nil {
		return nil, fmt.Errorf("winsys: resolve %s: %w", account, err)
	}

	attrs := lsaObjectAttributes{Length: uint32(unsafe.Sizeof(lsaObjectAttributes{}))}
	var policy uintptr
	if st, _, _ := procLsaOpenPolicy.Call(0, uintptr(unsafe.Pointer(&attrs)), policyLookupNames|policyViewLocalInfo,
		uintptr(unsafe.Pointer(&policy))); uint32(st) != statusSuccess {
		return nil, fmt.Errorf("winsys: LsaOpenPolicy status 0x%08x", uint32(st))
	}
	defer procLsaClose.Call(policy)

	var rights *lsaUnicodeString
	var count uint32
	st, _, _ := procLsaEnumerateAccountRights.Call(policy, uintptr(unsafe.Pointer(sid)),
		uintptr(unsafe.Pointer(&rights)), uintptr(unsafe.Pointer(&count)))
	switch uint32(st) {
	case statusSuccess:
	case statusObjectNameNotFound:
		return nil, nil
	default:
		return nil, fmt.Errorf("winsys: LsaEnumerateAccountRights status 0x%08x", uint32(st))
	}
	defer procLsaFreeMemory.Call(uintptr(unsafe.Pointer(rights)))

	out := make([]string, 0, count)
	for _, u := range unsafe.Slice(rights, count) {
		if u.Buffer == nil || u.Length == 0 {
			continue
		}
		out = append(out, windows.UTF16ToString(unsafe.Slice(u.Buffer, int(u.Length)/2)))
	}
	return out, nil
}

// DiskFreeBytes returns the bytes free to the calling user on the volume holding path.
func DiskFreeBytes(path string) (int64, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, nil, nil); err != nil {
		return 0, fmt.Errorf("winsys: free space of %s: %w", path, err)
	}
	return int64(free), nil
}

// EventSourceRegistered reports whether the Application Event Log source name is registered in the registry.
func EventSourceRegistered(source string) (bool, error) {
	key, err := EventSourceKey(source)
	if err != nil {
		return false, err
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("winsys: open %s: %w", key, err)
	}
	_ = k.Close()
	return true, nil
}

// DHCPEnabled reports whether the interface that holds ip has EnableDHCP set.
// An ip that no interface holds is an error, so the caller reports the row as unread.
func DHCPEnabled(ip net.IP) (bool, error) {
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, tcpipInterfacesKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return false, fmt.Errorf("winsys: open interfaces: %w", err)
	}
	defer func() { _ = root.Close() }()
	names, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return false, fmt.Errorf("winsys: list interfaces: %w", err)
	}
	for _, name := range names {
		ifKey, err := registry.OpenKey(root, name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		addrs, _, err := ifKey.GetStringsValue("IPAddress")
		if err != nil {
			addrs = nil
		}
		// A DHCP-configured adapter keeps its leased address in DhcpIPAddress and leaves IPAddress empty.
		if dhcpAddr, _, derr := ifKey.GetStringValue("DhcpIPAddress"); derr == nil {
			addrs = append(addrs, dhcpAddr)
		}
		if !IPListContains(addrs, ip) {
			_ = ifKey.Close()
			continue
		}
		enable, _, err := ifKey.GetIntegerValue("EnableDHCP")
		_ = ifKey.Close()
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("winsys: read EnableDHCP of %s: %w", name, err)
		}
		return enable == 1, nil
	}
	return false, fmt.Errorf("winsys: no interface holds %s", ip)
}

// OSVersion returns the Windows edition-family and version numbers, e.g. "Windows 11 10.0.26300".
// It returns a placeholder only if RtlGetVersion yields nothing usable.
func OSVersion() string {
	info := windows.RtlGetVersion()
	if info == nil {
		return "Windows (version not read)"
	}
	return FormatOSVersion(info.MajorVersion, info.MinorVersion, info.BuildNumber)
}
