// Package paths defines the canonical AAM directory and file path registry as methods on Root and Bin.
package paths

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aam/internal/buildinfo"
)

var (
	// ErrNoProgramData is returned on Windows when %ProgramData% is unset or not absolute.
	ErrNoProgramData = errors.New("paths: %ProgramData% is not set or not absolute")
	// ErrNoHome is returned on non-Windows platforms when AAM_HOME is unset or not absolute.
	ErrNoHome = errors.New("paths: AAM_HOME is not set (non-Windows builds need it)")
)

// Test-only seam hooks populated by seams_testseams.go when built with -tags testseams.
var (
	resolveHook         func() (Paths, bool)
	rcloneExeOverrideFn func() (string, bool)
)

// Paths holds the resolved data root and binary installation directory.
type Paths struct {
	Root string
	Bin  string
}

// New constructs a Paths from root and bin, stripping any trailing path separators.
func New(root, bin string) Paths {
	return Paths{
		Root: strings.TrimRight(filepath.Clean(root), `/\`),
		Bin:  strings.TrimRight(filepath.Clean(bin), `/\`),
	}
}

// AamExe returns Bin\aam.exe.
func (p Paths) AamExe() string { return filepath.Join(p.Bin, "aam.exe") }

// RcloneExe returns Bin\rclone.exe, or AAM_TOOL_RCLONE when set in testseams builds.
func (p Paths) RcloneExe() string {
	if rcloneExeOverrideFn != nil {
		if override, ok := rcloneExeOverrideFn(); ok {
			return override
		}
	}
	return filepath.Join(p.Bin, "rclone.exe")
}

// AamExePrev returns Bin\aam.exe.prev.
func (p Paths) AamExePrev() string { return filepath.Join(p.Bin, "aam.exe.prev") }

// RcloneExePrev returns Bin\rclone.exe.prev.
func (p Paths) RcloneExePrev() string { return filepath.Join(p.Bin, "rclone.exe.prev") }

// Licenses returns Bin\THIRD_PARTY_LICENSES.txt.
func (p Paths) Licenses() string { return filepath.Join(p.Bin, "THIRD_PARTY_LICENSES.txt") }

// Config returns Root\config.toml.
func (p Paths) Config() string { return filepath.Join(p.Root, "config.toml") }

// ConfigBak returns Root\config.toml.bak.
func (p Paths) ConfigBak() string { return filepath.Join(p.Root, "config.toml.bak") }

// ConfigTmp returns Root\config.toml.tmp.
func (p Paths) ConfigTmp() string { return filepath.Join(p.Root, "config.toml.tmp") }

// Secrets returns Root\secrets.dpapi.
func (p Paths) Secrets() string { return filepath.Join(p.Root, "secrets.dpapi") }

// DB returns Root\aam.db.
func (p Paths) DB() string { return filepath.Join(p.Root, "aam.db") }

// DBBackup returns Root\aam.db.bak-YYYY-MM-DD formatted in IST.
func (p Paths) DBBackup(day time.Time) string {
	return filepath.Join(p.Root, "aam.db.bak-"+day.In(buildinfo.IST()).Format("2006-01-02"))
}

// PreMigration returns Root\aam.pre-NNN.db for n in 1..999.
func (p Paths) PreMigration(n int) string {
	if n < 1 || n > 999 {
		panic(fmt.Sprintf("paths: PreMigration n=%d out of range 1..999", n))
	}
	return filepath.Join(p.Root, fmt.Sprintf("aam.pre-%03d.db", n))
}

// DBCorrupt returns Root\aam.db.corrupt-YYYYMMDD-HHmmss formatted in IST.
func (p Paths) DBCorrupt(at time.Time) string {
	return filepath.Join(p.Root, "aam.db.corrupt-"+at.In(buildinfo.IST()).Format("20060102-150405"))
}

// RunDir returns Root\run.
func (p Paths) RunDir() string { return filepath.Join(p.Root, "run") }

// Lock returns Root\run\backup.lock.
func (p Paths) Lock() string { return filepath.Join(p.Root, "run", "backup.lock") }

// Heartbeat returns Root\run\heartbeat.
func (p Paths) Heartbeat() string { return filepath.Join(p.Root, "run", "heartbeat") }

// MaintenanceFlag returns Root\run\maintenance.flag.
func (p Paths) MaintenanceFlag() string { return filepath.Join(p.Root, "run", "maintenance.flag") }

// WatchdogState returns Root\run\watchdog_state.json.
func (p Paths) WatchdogState() string { return filepath.Join(p.Root, "run", "watchdog_state.json") }

// LogsDir returns Root\logs.
func (p Paths) LogsDir() string { return filepath.Join(p.Root, "logs") }

// AppLog returns Root\logs\aam-YYYY-MM-DD.jsonl formatted in IST.
func (p Paths) AppLog(day time.Time) string {
	return filepath.Join(p.Root, "logs", "aam-"+day.In(buildinfo.IST()).Format("2006-01-02")+".jsonl")
}

// WatchdogLog returns Root\logs\watchdog-YYYY-MM-DD.jsonl formatted in IST.
func (p Paths) WatchdogLog(day time.Time) string {
	return filepath.Join(p.Root, "logs", "watchdog-"+day.In(buildinfo.IST()).Format("2006-01-02")+".jsonl")
}

// RunLogsDir returns Root\run_logs.
func (p Paths) RunLogsDir() string { return filepath.Join(p.Root, "run_logs") }

// TraceDir returns Root\trace, the flow trace folder (SIMULATION.md s3.1a, P142).
func (p Paths) TraceDir() string { return filepath.Join(p.Root, "trace") }

// TLSDir returns Root\tls.
func (p Paths) TLSDir() string { return filepath.Join(p.Root, "tls") }

// TLSCert returns Root\tls\server.crt.
func (p Paths) TLSCert() string { return filepath.Join(p.Root, "tls", "server.crt") }

// TLSKey returns Root\tls\server.key.
func (p Paths) TLSKey() string { return filepath.Join(p.Root, "tls", "server.key") }

// LastGoodAlerts returns Root\last_good_alerts.json.
func (p Paths) LastGoodAlerts() string { return filepath.Join(p.Root, "last_good_alerts.json") }

// SupportDir returns Root\support.
func (p Paths) SupportDir() string { return filepath.Join(p.Root, "support") }

// SupportZip returns Root\support\aam-support-YYYYMMDD-HHmmss.zip formatted in IST.
func (p Paths) SupportZip(at time.Time) string {
	return filepath.Join(p.Root, "support", "aam-support-"+at.In(buildinfo.IST()).Format("20060102-150405")+".zip")
}

// EnsureDirs creates the five runtime subdirectories under Root idempotently.
func (p Paths) EnsureDirs() error {
	for _, dir := range []string{
		p.RunDir(),
		p.LogsDir(),
		p.RunLogsDir(),
		p.TLSDir(),
		p.SupportDir(),
	} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("paths: mkdir %s: %w", dir, err)
		}
	}
	return nil
}
