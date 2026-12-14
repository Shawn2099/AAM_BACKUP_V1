//go:build windows

package winsys

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	bootOnce sync.Once
	bootTime time.Time

	kernel32        = windows.NewLazySystemDLL("kernel32.dll")
	procGetTick64   = kernel32.NewProc("GetTickCount64")
)

// BootTime computes the OS boot timestamp once per process.
func BootTime() (time.Time, error) {
	bootOnce.Do(func() {
		r1, _, _ := procGetTick64.Call()
		uptime := time.Duration(uint64(r1)) * time.Millisecond
		bootTime = bootTimeAt(time.Now(), uptime)
	})
	return bootTime, nil
}

// BootID returns BootTime formatted as RFC3339 (minute resolution, R3-11).
func BootID() string {
	bt, _ := BootTime()
	return formatBootID(bt)
}

// IsElevated reports whether the current process has an elevated Administrators token.
func IsElevated() bool {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return false
	}
	defer func() { _ = token.Close() }()
	return token.IsElevated()
}

// CurrentUser returns the current user in SAM-compatible form or os.Getenv("USERNAME").
func CurrentUser() string {
	buf := make([]uint16, 256)
	n := uint32(len(buf))
	if err := windows.GetUserNameEx(windows.NameSamCompatible, &buf[0], &n); err == nil {
		return syscall.UTF16ToString(buf[:n])
	}
	return os.Getenv("USERNAME")
}

// ComputerNames returns the NetBIOS computer name and optional DNS FQDN.
func ComputerNames() (computer, fqdn string, err error) {
	computer, err = os.Hostname()
	var n uint32
	_ = windows.GetComputerNameEx(windows.ComputerNameDnsFullyQualified, nil, &n)
	if n > 0 {
		buf := make([]uint16, n)
		if e := windows.GetComputerNameEx(windows.ComputerNameDnsFullyQualified, &buf[0], &n); e == nil {
			fqdn = syscall.UTF16ToString(buf[:n])
		}
	}
	return computer, fqdn, err
}

// DNSHostName returns the full DNS host name of this computer (the FQDN when it is joined to a domain, the
// DNS host name otherwise). os.Hostname returns the NetBIOS name, which Windows cuts to 15 characters. When
// Windows gives no DNS name, it returns os.Hostname.
func DNSHostName() string {
	computer, fqdn, _ := ComputerNames()
	return PickDNSName(computer, fqdn)
}

// EnablePrivilege enables an allow-listed privilege on the current process token.
func EnablePrivilege(name string) error {
	if !AllowedRight(name) {
		return ErrRightNotAllowed
	}
	var luid windows.LUID
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	if err := windows.LookupPrivilegeValue(nil, namePtr, &luid); err != nil {
		return err
	}
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer func() { _ = token.Close() }()

	tp := windows.Tokenprivileges{
		PrivilegeCount: 1,
		Privileges: [1]windows.LUIDAndAttributes{
			{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED},
		},
	}
	return windows.AdjustTokenPrivileges(token, false, &tp, uint32(unsafe.Sizeof(tp)), nil, nil)
}

// TerminateProcess forcefully terminates pid with exit code 1.
func TerminateProcess(pid int) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	return windows.TerminateProcess(h, 1)
}

// ReadHidden reads a secret from the console without echo (or one line from a pipe/file).
func ReadHidden(prompt string, in *os.File, out io.Writer) (string, error) {
	if out != nil && prompt != "" {
		_, _ = fmt.Fprint(out, prompt)
	}
	var mode uint32
	if err := windows.GetConsoleMode(windows.Handle(in.Fd()), &mode); err == nil {
		_ = windows.SetConsoleMode(windows.Handle(in.Fd()), mode&^windows.ENABLE_ECHO_INPUT)
		defer func() {
			_ = windows.SetConsoleMode(windows.Handle(in.Fd()), mode)
			if out != nil {
				_, _ = fmt.Fprintln(out)
			}
		}()
	}
	reader := bufio.NewReader(in)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// LocalIPv4s returns non-loopback local IPv4 addresses.
func LocalIPv4s() ([]net.IP, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var ips []net.IP
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok {
				if v4 := ipnet.IP.To4(); v4 != nil && !v4.IsLoopback() && !v4.IsLinkLocalUnicast() {
					ips = append(ips, v4)
				}
			}
		}
	}
	return ips, nil
}
