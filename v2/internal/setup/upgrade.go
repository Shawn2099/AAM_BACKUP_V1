package setup

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/lab"
	"aam/internal/winsys"
)

// UpgradeOptions controls setup.Upgrade (20 s6.7).
type UpgradeOptions struct {
	NewBinDir string
	Quiet     bool
	StopWait  time.Duration // defaults to 5m30s (StopGrace + 30s)
	BusyPoll  time.Duration // defaults to 30s
	// Busy is not wired in v1 (P244: the upgrade does not wait for a running backup) and must not be
	// wired as it is: the wait has no time limit and a busy-check error counts as busy, so a quiet
	// install could loop for ever.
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

// sameContent reports whether both files exist and have the same SHA-256.
func sameContent(a, b string) bool {
	ha, err := fileSHA256(a)
	if err != nil {
		return false
	}
	hb, err := fileSHA256(b)
	return err == nil && ha == hb
}

func fileSHA256(path string) ([32]byte, error) {
	var sum [32]byte
	f, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

func copyFileIfPresent(src, dst string, perm os.FileMode) error {
	if _, err := os.Stat(src); os.IsNotExist(err) {
		return nil
	}
	return copyFileAtomic(src, dst, perm)
}

// Upgrade performs an in-place upgrade of binaries and Windows objects (20 s6.7, F-UPGRADE).
//
// Once maintenance.flag is written, any failed exit removes it again, so the watchdog is not held off for two
// hours by an upgrade that is over (R4-1). A failure after the service was stopped puts the old binaries back and
// starts the old service (see abort below).
func Upgrade(ctx context.Context, d Deps, opts UpgradeOptions) (res Result) {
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
	defer func() {
		if res.Exit != 0 {
			_ = os.Remove(d.Paths.MaintenanceFlag())
		}
	}()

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

	// 4. StopService and wait for Stopped (an already stopped service is success).
	if err := d.Win.StopService(winsys.ServiceName, opts.StopWait); err != nil {
		return fail("stop_service", err, 1)
	}
	steps = append(steps, StepResult{Name: "stop_service", State: "done"})

	aamExe := d.Paths.AamExe()
	aamPrev := aamExe + ".prev"
	rcloneExe := d.Paths.RcloneExe()
	rclonePrev := rcloneExe + ".prev"

	// abort ends a failed upgrade after the service was stopped (R4-1): it puts back the binaries renamed to
	// .prev in this run, starts the old service and says exactly what state the machine is left in.
	// An earlier .prev (the last different good build) is set aside as .prev.keep while this run uses .prev, and
	// abort puts it back, so a failed upgrade never loses the rollback target (UPG-1).
	aamKeep := aamPrev + ".keep"
	rcloneKeep := rclonePrev + ".keep"
	keptAam, keptRclone := false, false
	abort := func(name string, cause error, restoreAam, restoreRclone bool) Result {
		steps = append(steps, StepResult{Name: name, State: "failed", Detail: cause.Error()})
		var problems []string
		restore := func(cur, prev, keep string, swap, kept bool) {
			if swap {
				if err := swapPrevBinary(cur, prev); err != nil {
					problems = append(problems, fmt.Sprintf("could not restore %s from %s: %v", cur, prev, err))
					if kept {
						problems = append(problems, fmt.Sprintf("the earlier rollback copy is %s", keep))
					}
					return
				}
			}
			if kept {
				if err := os.Rename(keep, prev); err != nil {
					problems = append(problems, fmt.Sprintf("could not put back %s from %s: %v", prev, keep, err))
				}
			}
		}
		restore(aamExe, aamPrev, aamKeep, restoreAam, keptAam)
		restore(rcloneExe, rclonePrev, rcloneKeep, restoreRclone, keptRclone)
		if len(problems) == 0 {
			if err := startFresh(d.Win, opts.StopWait); err != nil {
				problems = append(problems, fmt.Sprintf("could not start the service: %v", err))
			}
		} else {
			problems = append(problems, "the service was not started")
		}
		if len(problems) == 0 {
			steps = append(steps, StepResult{Name: "rollback", State: "done",
				Detail: "the previous version is back and the service is started; nothing was upgraded"})
		} else {
			steps = append(steps, StepResult{Name: "rollback", State: "failed",
				Detail: "THE MACHINE IS IN AN UNKNOWN STATE (the service may be stopped): " + strings.Join(problems, "; ") +
					". Run 'aam rollback' as administrator, or copy aam.exe.prev over aam.exe and start the AamBackup service"})
		}
		return Result{Exit: 1, Steps: steps, Report: formatReport(steps)}
	}

	// 5. Rename Bin\aam.exe -> aam.exe.prev, rclone.exe -> rclone.exe.prev; copy config.toml -> config.toml.bak.
	// A repeated upgrade (same staged build already installed) keeps the existing .prev: the installed binary is
	// the new one, and copying it over .prev would lose the last different good build (R4-5).
	newAam := filepath.Join(opts.NewBinDir, "aam.exe")
	newRclone := filepath.Join(opts.NewBinDir, "rclone.exe")
	hadAam := false
	if _, err := os.Stat(aamExe); err == nil {
		if _, perr := os.Stat(aamPrev); perr == nil && sameContent(aamExe, newAam) {
			// keep .prev
		} else {
			_ = os.Remove(aamKeep)
			if _, perr := os.Stat(aamPrev); perr == nil {
				if err := os.Rename(aamPrev, aamKeep); err != nil {
					return abort("backup_bin", err, false, false)
				}
				keptAam = true
			}
			if err := os.Rename(aamExe, aamPrev); err != nil {
				return abort("backup_bin", err, false, false)
			}
			hadAam = true
		}
	}
	hadRclone := false
	if _, err := os.Stat(rcloneExe); err == nil {
		if _, perr := os.Stat(rclonePrev); perr == nil && sameContent(rcloneExe, newRclone) {
			// keep .prev
		} else {
			_ = os.Remove(rcloneKeep)
			if _, perr := os.Stat(rclonePrev); perr == nil {
				if err := os.Rename(rclonePrev, rcloneKeep); err != nil {
					return abort("backup_bin", err, hadAam, false)
				}
				keptRclone = true
			}
			if err := os.Rename(rcloneExe, rclonePrev); err != nil {
				return abort("backup_bin", err, hadAam, false)
			}
			hadRclone = true
		}
	}
	if err := copyFileAtomic(d.Paths.Config(), d.Paths.Config()+".bak", 0o640); err != nil {
		return abort("backup_config", err, hadAam, hadRclone)
	}

	// 6. Copy new aam.exe, rclone.exe, THIRD_PARTY_LICENSES.txt from NewBinDir.
	if err := copyFileAtomic(newAam, aamExe, 0o755); err != nil {
		return abort("copy_aam", err, hadAam, hadRclone)
	}
	if err := copyFileIfPresent(newRclone, rcloneExe, 0o755); err != nil {
		return abort("copy_rclone", err, hadAam, hadRclone)
	}
	if err := copyFileIfPresent(filepath.Join(opts.NewBinDir, "THIRD_PARTY_LICENSES.txt"), filepath.Join(d.Paths.Bin, "THIRD_PARTY_LICENSES.txt"), 0o644); err != nil {
		return abort("copy_licenses", err, hadAam, hadRclone)
	}
	steps = append(steps, StepResult{Name: "swap_binaries", State: "done"})

	// 7. Re-apply ACLs and Windows objects idempotently. EnsureService sets the account to Local System every time,
	// so an upgrade of an older install (dedicated account, or an account changed by hand) ends on Local System (STATUS I5).
	if err := ApplyRootACL(ctx, d.Win, d.Paths.Root); err != nil {
		return abort("acls", err, hadAam, hadRclone)
	}
	if err := d.Win.RegisterEventSource(winsys.EventSource); err != nil {
		return abort("event_source", err, hadAam, hadRclone)
	}
	listen := cfg.Dashboard.Listen
	if s := lab.Active(); s != nil {
		listen = s.Listen(listen) // a lab dashboard is on the lab port
	}
	if err := EnsureFirewall(ctx, d.Win, listen); err != nil {
		return abort("firewall", err, hadAam, hadRclone)
	}
	if err := EnsureService(d.Win, aamExe); err != nil {
		return abort("service", err, hadAam, hadRclone)
	}
	if err := EnsureWatchdogTask(d.Win, aamExe, d.Paths.RunDir(), d.Now()); err != nil {
		return abort("task", err, hadAam, hadRclone)
	}
	steps = append(steps, StepResult{Name: "windows_objects", State: "done"})

	// P245: enable Windows long paths. A failed write is a warning only; it never aborts the upgrade (P197).
	lpStep, lpWarned := EnsureLongPaths(d.Win)
	steps = append(steps, lpStep)

	// 8. StartService and run quick doctor.
	if err := startFresh(d.Win, opts.StopWait); err != nil {
		return abort("start_service", err, hadAam, hadRclone)
	}
	steps = append(steps, StepResult{Name: "start_service", State: "done"})
	_ = os.Remove(aamKeep)
	_ = os.Remove(rcloneKeep)

	if opts.DoctorQuick != nil {
		docOut, derr := opts.DoctorQuick(ctx)
		if derr != nil {
			steps = append(steps, StepResult{Name: "doctor_quick", State: "warn", Detail: derr.Error()})
		} else {
			steps = append(steps, StepResult{Name: "doctor_quick", State: "done", Detail: docOut})
		}
	}

	return Result{Exit: 0, Warned: lpWarned, Steps: steps, Report: formatReport(steps)}
}

// startFresh starts the service after the binaries were swapped, making sure the process that runs is one
// started from the current files. The SCM recovery actions (restart after 60 s / 5 min / 15 min) can start
// the old exe between "stopped" and "swapped", for example when the service had crashed before the upgrade
// and its restart timer was still pending: Stop then finds it already stopped, the timer fires during the
// swap, and a plain Start would answer ALREADY_RUNNING (accepted as success by winsys.StartService) with the
// old exe running under swapped binaries. So a running or starting service is stopped and started again.
func startFresh(w WinOps, stopWait time.Duration) error {
	if info, err := w.QueryService(winsys.ServiceName); err == nil &&
		(info.State == winsys.StateRunning || info.State == winsys.StateStartPending) {
		if err := w.StopService(winsys.ServiceName, stopWait); err != nil {
			return fmt.Errorf("service was started by the SCM during the swap and could not be stopped again: %w", err)
		}
	}
	return w.StartService(winsys.ServiceName)
}
