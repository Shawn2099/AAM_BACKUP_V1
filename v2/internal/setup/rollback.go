package setup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"aam/internal/config"
	"aam/internal/winsys"
)

// RollbackOptions controls setup.Rollback (20 s6.11).
type RollbackOptions struct {
	StopWait    time.Duration
	CurrentUser func() string
}

// Rollback restores the previous binaries (.prev) and, if schema_version changed, config.toml.bak (20 s6.11, F-ROLLBACK).
func Rollback(ctx context.Context, d Deps, opts RollbackOptions) (res Result) {
	if d.Win == nil {
		d.Win = RealWin{}
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if opts.StopWait <= 0 {
		opts.StopWait = 5*time.Minute + 30*time.Second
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

	if !d.Win.IsElevated() {
		return fail("elevation", fmt.Errorf("administrator rights required"), 3)
	}
	steps = append(steps, StepResult{Name: "elevation", State: "done"})

	aamExe := d.Paths.AamExe()
	aamPrev := aamExe + ".prev"
	if _, err := os.Stat(aamPrev); err != nil {
		return fail("precheck", fmt.Errorf("nothing to roll back to (%s missing)", aamPrev), 1)
	}

	if err := writeMaintenanceFlag(d.Paths.MaintenanceFlag(), "rollback", by, d.Now()); err != nil {
		return fail("maintenance_flag", err, 1)
	}

	// A failed rollback must not leave a fresh flag that silences the watchdog (R4-1).
	defer func() {
		if res.Exit != 0 {
			_ = os.Remove(d.Paths.MaintenanceFlag())
		}
	}()

	if err := d.Win.StopService(winsys.ServiceName, opts.StopWait); err != nil {
		return fail("stop_service", err, 1)
	}
	steps = append(steps, StepResult{Name: "stop_service", State: "done"})

	if err := swapPrevBinary(aamExe, aamPrev); err != nil {
		return fail("swap_aam", fmt.Errorf("%w. Nothing was rolled back and the service is stopped: start it with "+
			"'sc start %s' (the current version), or fix the cause and run 'aam rollback' again", err, winsys.ServiceName), 1)
	}
	rcloneExe := d.Paths.RcloneExe()
	rclonePrev := rcloneExe + ".prev"
	if _, err := os.Stat(rclonePrev); err == nil {
		if err := swapPrevBinary(rcloneExe, rclonePrev); err != nil {
			return fail("swap_rclone", fmt.Errorf("%w. aam.exe is already the previous version (the newer one is %s); "+
				"the service is stopped: start it with 'sc start %s'", err, aamExe+".new-discard", winsys.ServiceName), 1)
		}
	}
	steps = append(steps, StepResult{Name: "swap_binaries", State: "done"})

	// Restore config.toml.bak over config.toml only when schema_version differs (20 s6.11).
	bakPath := d.Paths.Config() + ".bak"
	if _, err := os.Stat(bakPath); err == nil {
		curVer, curErr := readSchemaVersion(d.Paths.Config())
		bakVer, bakErr := readSchemaVersion(bakPath)
		if curErr == nil && bakErr == nil && curVer != bakVer {
			if err := copyFileAtomic(bakPath, d.Paths.Config(), 0o640); err != nil {
				return fail("restore_config", err, 1)
			}
			steps = append(steps, StepResult{Name: "restore_config", State: "done"})
		} else {
			steps = append(steps, StepResult{Name: "restore_config", State: "unchanged"})
		}
	}

	if err := startFresh(d.Win, opts.StopWait); err != nil {
		return fail("start_service", fmt.Errorf("%w; if the old binary refused the DB, restore aam.pre-<NNN>.db per docs/runbooks/upgrade-rollback.md", err), 1)
	}
	steps = append(steps, StepResult{Name: "start_service", State: "done"})
	return Result{Exit: 0, Steps: steps, Report: formatReport(steps)}
}

// renameFile renames a file (a variable so tests can make a rename fail).
var renameFile = os.Rename

// swapPrevBinary puts prev in place of cur; the current file is set aside as cur.new-discard. It never leaves the
// machine without cur (#59): when prev cannot be renamed, the discard file is renamed back. If that also fails,
// the error names both files and the one command that recovers.
func swapPrevBinary(cur, prev string) error {
	discard := cur + ".new-discard"
	_ = os.Remove(discard)
	setAside := false
	if _, err := os.Stat(cur); err == nil {
		if err := renameFile(cur, discard); err != nil {
			return err
		}
		setAside = true
	}
	if err := renameFile(prev, cur); err != nil {
		if !setAside {
			return err
		}
		if uerr := renameFile(discard, cur); uerr != nil {
			return fmt.Errorf("could not rename %s to %s (%v), and could not put %s back (%v): %s is missing. "+
				"To recover, run as administrator: ren \"%s\" %s",
				prev, cur, err, discard, uerr, cur, discard, filepath.Base(cur))
		}
		return fmt.Errorf("could not rename %s to %s (%w); %s was left in place", prev, cur, err, cur)
	}
	return nil
}

func readSchemaVersion(cfgPath string) (int, error) {
	cfg, _, err := config.LoadAndValidate(cfgPath, config.DefaultEnv())
	if err != nil {
		return 0, err
	}
	return cfg.SchemaVersion, nil
}
