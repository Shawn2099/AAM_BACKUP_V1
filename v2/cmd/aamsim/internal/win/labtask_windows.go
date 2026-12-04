//go:build sim && windows

package win

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

func checkLabTaskName(name, lab string) error {
	if lab == "" || !strings.EqualFold(name, lab) || !strings.HasPrefix(strings.ToLower(name), "aamlab") {
		return fmt.Errorf("refused: task %q is not the lane's lab task %q", name, lab)
	}
	return nil
}

// LabTaskTimeTrigger switches the lab watchdog task's time trigger (its 10-minute repetition in real time) on
// or off, keeping the task itself, its boot trigger and its action. The task is re-registered from its own
// XML by schtasks /Create /XML /F, the way the product registers it. tmpDir holds the XML file briefly.
func LabTaskTimeTrigger(name, lab string, enabled bool, tmpDir string) error {
	if err := checkLabTaskName(name, lab); err != nil {
		return err
	}
	r, err := Run(60*time.Second, "schtasks.exe", "/Query", "/TN", name, "/XML")
	if err != nil {
		return err
	}
	x, err := SetTimeTriggerEnabled(r.Out, enabled)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(tmpDir, name+"_trigger.xml")
	u := utf16.Encode([]rune(x))
	b := make([]byte, 2+2*len(u))
	b[0], b[1] = 0xFF, 0xFE
	for i, v := range u {
		b[2+2*i], b[3+2*i] = byte(v), byte(v>>8)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return err
	}
	defer os.Remove(path)
	_, err = Run(60*time.Second, "schtasks.exe", "/Create", "/TN", name, "/XML", path, "/F")
	return err
}

// RunLabTask starts the lab watchdog task once now (schtasks /Run): the pass runs with the task's own account
// and command line. A disabled task cannot be run.
func RunLabTask(name, lab string) error {
	if err := checkLabTaskName(name, lab); err != nil {
		return err
	}
	_, err := Run(60*time.Second, "schtasks.exe", "/Run", "/TN", name)
	return err
}

// ProcessStart returns a process's creation time (zero when it cannot be read).
func ProcessStart(pid uint32) time.Time {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return time.Time{}
	}
	defer windows.CloseHandle(h)
	var c, x, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &x, &k, &u) != nil {
		return time.Time{}
	}
	return time.Unix(0, c.Nanoseconds())
}
