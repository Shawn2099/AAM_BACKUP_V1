//go:build sim && windows

package win

import (
	"fmt"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// CPUTime returns the kernel plus user time pid has used so far.
func CPUTime(pid uint32) (time.Duration, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	var c, x, k, u windows.Filetime
	if err := windows.GetProcessTimes(h, &c, &x, &k, &u); err != nil {
		return 0, err
	}
	return time.Duration(k.Nanoseconds() + u.Nanoseconds()), nil
}

// LabTaskState returns the state of the lane's lab watchdog task ("Ready", "Running", "Disabled", ...).
func LabTaskState(name, lab string) (string, error) {
	if lab == "" || !strings.EqualFold(name, lab) || !strings.HasPrefix(strings.ToLower(name), "aamlab") {
		return "", fmt.Errorf("refused: task %q is not the lane's lab task %q", name, lab)
	}
	out, err := PS(60*time.Second, fmt.Sprintf("(Get-ScheduledTask -TaskName %s -ErrorAction Stop).State", Q(name)))
	return strings.TrimSpace(out), err
}

// BlockProgramPorts adds outbound block rules for one program path to the given TCP remote ports
// ("445,139"), any address: the lane's NAS is unreachable for that program only.
func BlockProgramPorts(name, program, ports string) error {
	if err := labName(name); err != nil {
		return err
	}
	_, err := PS(60*time.Second, fmt.Sprintf(
		"Remove-NetFirewallRule -Name %s -ErrorAction SilentlyContinue; New-NetFirewallRule -Name %s -DisplayName %s -Direction Outbound -Action Block -Protocol TCP -RemotePort %s -Program %s | Out-Null",
		Q(name), Q(name), Q(name), ports, Q(program)))
	return err
}

// BlockProgramExceptPorts blocks outbound TCP of one program to every remote port except the listed ones
// (given as the allowed ranges, "1-444,446-65535"), and all its UDP. Used for "internet down" in a lane
// whose NAS is a real machine: the NAS (SMB, port 445) is on the office network, not the internet.
func BlockProgramExceptPorts(name, program, tcpRanges string) error {
	if err := labName(name); err != nil {
		return err
	}
	_, err := PS(60*time.Second, fmt.Sprintf(
		"Remove-NetFirewallRule -Name %s -ErrorAction SilentlyContinue; Remove-NetFirewallRule -Name %s -ErrorAction SilentlyContinue; "+
			"New-NetFirewallRule -Name %s -DisplayName %s -Direction Outbound -Action Block -Protocol TCP -RemotePort %s -Program %s | Out-Null; "+
			"New-NetFirewallRule -Name %s -DisplayName %s -Direction Outbound -Action Block -Protocol UDP -Program %s | Out-Null",
		Q(name), Q(name+"_udp"), Q(name), Q(name), tcpRanges, Q(program), Q(name+"_udp"), Q(name+"_udp"), Q(program)))
	return err
}
