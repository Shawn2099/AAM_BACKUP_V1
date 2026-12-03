package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/lab"
	"aam/internal/winsys"
)

// UpgradeOptions controls setup.Upgrade (20 s6.7).
type UpgradeOptions struct {
	NewBinDir     string
	Quiet         bool
	StopWait      time.Duration // defaults to 5m30s (StopGrace + 30s)
	BusyPoll      time.Duration // defaults to 30s
	Busy          func(ctx context.Context) (bool, error)
	PromptUpgrade func(until string) (wait bool) // true = wait until idle; false = install now
	DoctorQuick   func(ctx context.Context) (string, error)
	CurrentUser   func() string
}

type maintenanceFlag struct {
	Purpose   string `json:"purpose"`
	CreatedAt string `json:"created_at"`
	By        string `json:"by"`
}

// writeMaintenanceFlag writes Root\run\maintenance.flag atomically.
func writeMaintenanceFlag(flagPath, purpose, by string, now time.Time) error {
	if err := os.MkdirAll(filepath.Dir(flagPath), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(maintenanceFlag{
		Purpose:   purpose,
		CreatedAt: buildinfo.TS(now),
		By:        by,
	})
	if err != nil {
		return err
	}
	tmp := flagPath + ".tmp"
	if err := writeFsyncRename(tmp, flagPath, b, 0o600); err != nil {
		return err
	}
	return nil
}

func writeFsyncRename(tmpPath, dstPath string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, dstPath)
}

// copyFileAtomic copies src to dst via dst.new, fsync, rename (20 s6.7 step 6).
func copyFileAtomic(src, dst string, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func copyFileIfPresent(src, dst string, perm os.FileMode) error {
	if _, err := os.Stat(src); os.IsNotExist(err) {
		return nil
	}
	return copyFileAtomic(src, dst, perm)
}

// Upgrade performs an in-place upgrade of binaries and Windows objects (20 s6.7, F-UPGRADE).
func Upgrade(ctx context.Context, d Deps, opts UpgradeOptions) Result {
	if d.Win == nil {
		d.Win = RealWin{}
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if opts.StopWait <= 0 {
		opts.StopWait = 5*time.Minute + 30*time.Second
	}
	if opts.BusyPoll <= 0 {
		opts.BusyPoll = 30 * time.Second
	}
	by := "setup"
	if opts.CurrentUser != nil {
		by = opts.CurrentUser()
	}

	var steps []StepResult
	fail := func(name string, err error, code int) Result {
		steps = append(steps, StepResult{Name: name, State: "failed", Detail: err.Error()})
		return Result{Exit: code, Steps: steps, Report: formatReport(steps)}
	}

	// 1. Require elevation.
	if !d.Win.IsElevated() {
		return fail("elevation", fmt.Errorf("administrator rights required"), 3)
	}
	steps = append(steps, StepResult{Name: "elevation", State: "done"})

	// Require an installed system (config.toml and service exist).
	cfg, _, err := config.LoadAndValidate(d.Paths.Config(), config.DefaultEnv())
	if err != nil {
		return fail("precheck", fmt.Errorf("nothing to upgrade; run install (%w)", err), 1)
	}
	if _, err := d.Win.QueryService(winsys.ServiceName); err != nil {
		return fail("precheck", fmt.Errorf("nothing to upgrade; run install (%w)", err), 1)
	}
	if opts.NewBinDir == "" {
		return fail("precheck", fmt.Errorf("new binary directory is required"), 1)
	}
	if _, err := os.Stat(filepath.Join(opts.NewBinDir, "aam.exe")); err != nil {
		return fail("precheck", fmt.Errorf("new aam.exe not found in %s: %w", opts.NewBinDir, err), 1)
	}

	// 2. Write maintenance.flag atomically.
	if err := writeMaintenanceFlag(d.Paths.MaintenanceFlag(), "upgrade", by, d.Now()); err != nil {
		return fail("maintenance_flag", err, 1)
	}

	// 3. Busy check.
	if opts.Busy != nil {
		busy, berr := opts.Busy(ctx)
		if berr != nil {
			busy = true
		}
		if busy {
			wait := opts.Quiet
			if !opts.Quiet && opts.PromptUpgrade != nil {
				wait = opts.PromptUpgrade("backup finishes")
			}
			if wait {
				for busy {
					select {
					case <-ctx.Done():
						return fail("busy_wait", ctx.Err(), 1)
					case <-time.After(opts.BusyPoll):
					}
					busy, berr = opts.Busy(ctx)
					if berr != nil {
						busy = true
					}
				}
				if err := writeMaintenanceFlag(d.Paths.MaintenanceFlag(), "upgrade", by, d.Now()); err != nil {
					return fail("maintenance_flag", err, 1)
				}
			}
		}
	}

	// 4. StopService and wait for Stopped.
	if err := d.Win.StopService(winsys.ServiceName, opts.StopWait); err != nil {
		return fail("stop_service", err, 1)
	}
	steps = append(steps, StepResult{Name: "stop_service", State: "done"})

	// 5. Rename Bin\aam.exe -> aam.exe.prev, rclone.exe -> rclone.exe.prev; copy config.toml -> config.toml.bak.
	aamExe := d.Paths.AamExe()
	aamPrev := aamExe + ".prev"
	rcloneExe := d.Paths.RcloneExe()
	rclonePrev := rcloneExe + ".prev"

	hadAam := false
	if _, err := os.Stat(aamExe); err == nil {
		_ = os.Remove(aamPrev)
		if err := os.Rename(aamExe, aamPrev); err != nil {
			return fail("backup_bin", err, 1)
		}
		hadAam = true
	}
	hadRclone := false
	if _, err := os.Stat(rcloneExe); err == nil {
		_ = os.Remove(rclonePrev)
		if err := os.Rename(rcloneExe, rclonePrev); err != nil {
			if hadAam {
				_ = os.Rename(aamPrev, aamExe)
			}
			return fail("backup_bin", err, 1)
		}
		hadRclone = true
	}
	if err := copyFileAtomic(d.Paths.Config(), d.Paths.Config()+".bak", 0o640); err != nil {
		if hadAam {
			_ = os.Rename(aamPrev, aamExe)
		}
		if hadRclone {
			_ = os.Rename(rclonePrev, rcloneExe)
		}
		return fail("backup_config", err, 1)
	}

	// 6. Copy new aam.exe, rclone.exe, THIRD_PARTY_LICENSES.txt from NewBinDir.
	restorePrev := func() {
		if hadAam {
			_ = os.Rename(aamPrev, aamExe)
		}
		if hadRclone {
			_ = os.Rename(rclonePrev, rcloneExe)
		}
		_ = d.Win.StartService(winsys.ServiceName)
	}
	if err := copyFileAtomic(filepath.Join(opts.NewBinDir, "aam.exe"), aamExe, 0o755); err != nil {
		restorePrev()
		return fail("copy_aam", err, 1)
	}
	if err := copyFileIfPresent(filepath.Join(opts.NewBinDir, "rclone.exe"), rcloneExe, 0o755); err != nil {
		restorePrev()
		return fail("copy_rclone", err, 1)
	}
	if err := copyFileIfPresent(filepath.Join(opts.NewBinDir, "THIRD_PARTY_LICENSES.txt"), filepath.Join(d.Paths.Bin, "THIRD_PARTY_LICENSES.txt"), 0o644); err != nil {
		restorePrev()
		return fail("copy_licenses", err, 1)
	}
	steps = append(steps, StepResult{Name: "swap_binaries", State: "done"})

	// 7. Re-apply ACLs and Windows objects idempotently. EnsureService sets the account to Local System every time,
	// so an upgrade of an older install (dedicated account, or an account changed by hand) ends on Local System (STATUS I5).
	if err := ApplyRootACL(ctx, d.Win, d.Paths.Root); err != nil {
		return fail("acls", err, 1)
	}
	if err := d.Win.RegisterEventSource(winsys.EventSource); err != nil {
		return fail("event_source", err, 1)
	}
	listen := cfg.Dashboard.Listen
	if s := lab.Active(); s != nil {
		listen = s.Listen(listen) // a lab dashboard is on the lab port
	}
	if err := EnsureFirewall(ctx, d.Win, listen); err != nil {
		return fail("firewall", err, 1)
	}
	if err := EnsureService(d.Win, aamExe); err != nil {
		return fail("service", err, 1)
	}
	if err := EnsureWatchdogTask(d.Win, aamExe, d.Paths.RunDir(), d.Now()); err != nil {
		return fail("task", err, 1)
	}
	steps = append(steps, StepResult{Name: "windows_objects", State: "done"})

	// 8. StartService and run quick doctor.
	if err := d.Win.StartService(winsys.ServiceName); err != nil {
		return fail("start_service", err, 1)
	}
	steps = append(steps, StepResult{Name: "start_service", State: "done"})

	if opts.DoctorQuick != nil {
		docOut, derr := opts.DoctorQuick(ctx)
		if derr != nil {
			steps = append(steps, StepResult{Name: "doctor_quick", State: "warn", Detail: derr.Error()})
		} else {
			steps = append(steps, StepResult{Name: "doctor_quick", State: "done", Detail: docOut})
		}
	}

	return Result{Exit: 0, Steps: steps, Report: formatReport(steps)}
}
