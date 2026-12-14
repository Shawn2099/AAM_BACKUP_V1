//go:build !windows

package winsys

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"syscall"
	"time"
)

const fakeDPAPIMagic = "AAM_FAKE_DPAPI:"

// Protect provides a reversible non-Windows fake for DPAPI.
func Protect(plain []byte) ([]byte, error) {
	out := make([]byte, len(fakeDPAPIMagic)+len(plain))
	copy(out, fakeDPAPIMagic)
	copy(out[len(fakeDPAPIMagic):], plain)
	return out, nil
}

// Unprotect reverses the non-Windows fake Protect blob.
func Unprotect(blob []byte) ([]byte, error) {
	if !bytes.HasPrefix(blob, []byte(fakeDPAPIMagic)) {
		return nil, fmt.Errorf("%w: invalid blob", ErrDPAPI)
	}
	out := make([]byte, len(blob)-len(fakeDPAPIMagic))
	copy(out, blob[len(fakeDPAPIMagic):])
	return out, nil
}

type fakeJob struct {
	mu     sync.Mutex
	procs  []*os.Process
	closed bool
}

// NewKillOnCloseJob returns a process-tracking fallback Job on non-Windows platforms.
func NewKillOnCloseJob() (Job, error) {
	return &fakeJob{}, nil
}

func (j *fakeJob) Assign(p *os.Process) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if p != nil {
		j.procs = append(j.procs, p)
	}
	return nil
}

func (j *fakeJob) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return nil
	}
	j.closed = true
	for _, p := range j.procs {
		_ = p.Kill()
	}
	return nil
}

// HideWindowAttr returns nil on non-Windows platforms.
func HideWindowAttr() *syscall.SysProcAttr {
	return nil
}

// RunService is a no-op stub on non-Windows.
func RunService(string, func([]string, <-chan ChangeRequest, chan<- Status) (bool, uint32)) error {
	return fmt.Errorf("winsys: RunService only supported on Windows")
}

// IsWindowsService returns false on non-Windows.
func IsWindowsService() (bool, error) { return false, nil }

// RunSystemTool returns an error on non-Windows.
func RunSystemTool(context.Context, string, []string, time.Duration) ToolResult {
	return ToolResult{Exit: -1, SpawnErr: fmt.Errorf("winsys: RunSystemTool only supported on Windows")}
}

// RunProgramVersion returns an error on non-Windows.
func RunProgramVersion(context.Context, string, time.Duration) (string, error) {
	return "", fmt.Errorf("winsys: RunProgramVersion only supported on Windows")
}

func BootTime() (time.Time, error)    { return time.Now().Round(time.Second), nil }
func BootID() string                  { return formatBootID(time.Now().Round(time.Minute)) }
func IsElevated() bool                { return os.Geteuid() == 0 }
func ConsoleOwnedByThisProcess() bool { return false }
func CurrentUser() string             { return os.Getenv("USER") }
func ComputerNames() (string, string, error) {
	h, err := os.Hostname()
	return h, "", err
}
func DNSHostName() string {
	h, fqdn, _ := ComputerNames()
	return PickDNSName(h, fqdn)
}
func EnablePrivilege(string) error                                    { return nil }
func TerminateProcess(int) error                                      { return nil }
func ReadHidden(string, *os.File, io.Writer) (string, error)          { return "", nil }
func LocalIPv4s() ([]net.IP, error)                                   { return nil, nil }
func AccountSID(string) (string, error)                               { return "S-1-5-21-0", nil }
func SetKeyACL(string) error                                          { return nil }
func ACLText(string) (string, error)                                  { return "", nil }
func OwnerSID(string) (string, error)                                 { return "", nil }
func SystemCanCreateFolders(string) (bool, error)                     { return false, nil }
func EventLog(int, string, string) error                              { return nil }
func RegisterEventSource(string) error                                { return nil }
func RemoveEventSource(string) error                                  { return nil }
func InstallService(InstallSpec) error                                { return nil }
func ConfigureService(InstallSpec) error                              { return nil }
func SetRecovery(string, []RecoveryAction, time.Duration, bool) error { return nil }
func StartService(string) error                                       { return nil }
func StopService(string, time.Duration) error                         { return nil }
func DeleteService(string) error                                      { return nil }
func SetServiceEnvironment(string, []string) error                    { return nil }
func QueryService(string) (ServiceInfo, error)                        { return ServiceInfo{State: StateNotInstalled}, nil }
func QueryServiceConfig(string) (ServiceConfig, error)                { return ServiceConfig{}, ErrNotInstalled }
func RegisterTask(TaskSpec) error                                     { return nil }
func DeleteTask(string) error                                         { return nil }
func QueryTask(string) (TaskInfo, error)                              { return TaskInfo{}, nil }
func QueryFirewall(string) (FirewallRuleInfo, error)                  { return FirewallRuleInfo{}, nil }
func UserExists(string) (bool, error)                                 { return false, nil }

// EventLogAdapter is a no-op on non-Windows.
type EventLogAdapter struct{}

func (EventLogAdapter) Info(int, string) error    { return nil }
func (EventLogAdapter) Warning(int, string) error { return nil }
func (EventLogAdapter) Error(int, string) error   { return nil }

// errNotWindows is returned by the winsys calls that have no non-Windows equivalent.
var errNotWindows = errors.New("winsys: this call is only available on Windows")

// AccountRights has no account database off Windows; no account holds any right.
func AccountRights(string) ([]string, error) { return nil, nil }

// RunPowerShell returns an error on non-Windows.
func RunPowerShell(context.Context, string, []string, time.Duration) ToolResult {
	return ToolResult{Exit: -1, SpawnErr: errNotWindows}
}

// VolumeOf has no volumes to snapshot off Windows; use FakeSnapshots in tests.
func VolumeOf(string) (VolumeInfo, error) { return VolumeInfo{}, errNotWindows }

// DiskFreeBytes is not read off Windows; the caller reports the row as unread.
func DiskFreeBytes(string) (int64, error) { return 0, errNotWindows }

// WNetAddConnection has no network-share client off Windows; nothing is connected.
func WNetAddConnection(string, string, string, bool) error { return errNotWindows }

// WNetCancelConnection has no network-share client off Windows; nothing is disconnected.
func WNetCancelConnection(string, bool) error { return errNotWindows }

// SendARP has no ARP table off Windows; no MAC is resolved.
func SendARP(net.IP) (string, error) { return "", errNotWindows }

// EventSourceRegistered has no Event Log registry off Windows; no source is registered.
func EventSourceRegistered(string) (bool, error) { return false, nil }

// DiskSpace is not read off Windows; the caller reports the row as unread.
func DiskSpace(string) (total, free int64, err error) { return 0, 0, errNotWindows }

// ReadADPaths has no registry off Windows; no paths are set.
func ReadADPaths() (ADPaths, error) { return ADPaths{}, nil }

// LongPathsEnabled has no registry off Windows; the caller reports the value as unread.
func LongPathsEnabled() (bool, error) { return false, errNotWindows }

// EnableLongPaths has no registry off Windows.
func EnableLongPaths() error { return errNotWindows }

// DHCPEnabled has no interface table off Windows; DHCP is reported as not enabled.
func DHCPEnabled(net.IP) (bool, error) { return false, nil }

// OSVersion names the non-Windows build; it is never empty.
func OSVersion() string { return "non-Windows build (fake)" }

// RunElevated is the non-Windows stand-in for ShellExecute "runas": always an error.
func RunElevated(string, []string) error { return errNotWindows }

// NotifyConsoleClose is the non-Windows stand-in: nothing is ever delivered, stop is a no-op.
func NotifyConsoleClose(func()) (stop func()) { return func() {} }

// ReadEventLog has no Event Log off Windows.
func ReadEventLog(context.Context, int) (string, error) { return "", errNotWindows }
