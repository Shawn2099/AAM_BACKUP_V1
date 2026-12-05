package setup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/winsys"
)

// RollbackOptions controls setup.Rollback (20 s6.11).
type RollbackOptions struct {
	StopWait    time.Duration
	CurrentUser func() string
	// PrevVersion returns the version of the program file at path (default: run "<path> version"). An error
	// means the version is unknown, and the 2.0.3 guard then applies (#111).
	PrevVersion func(ctx context.Context, path string) (string, error)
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
		return fail("elevation", fmt.Errorf("this command needs administrator rights"), 3)
	}
	steps = append(steps, StepResult{Name: "elevation", State: "done"})

	aamExe := d.Paths.AamExe()
	aamPrev := aamExe + ".prev"
	if _, err := os.Stat(aamPrev); err != nil {
		return fail("precheck", fmt.Errorf("There is no previous version to install again (%s is missing)", aamPrev), 1)
	}

	// 2.1 plan section 3 (rollback): the previous version (2.0.3) refuses unknown keys and some values. Checked
	// before anything is touched, so a refusal leaves the running service as it is.
	// The guard is for a previous version that refuses 2.1 settings. When aam.exe.prev is 2.1 or newer it
	// accepts them, and the guard is skipped (#111). An unknown version keeps the guard (the safe side).
	if prevAcceptsConfig(ctx, aamPrev, opts.PrevVersion) {
		steps = append(steps, StepResult{Name: "config_203", State: "skipped",
			Detail: "the previous version is 2.1 or newer and reads config.toml as it is"})
	} else {
		cfgStep, err := configFor203(ctx, d.Paths.Config(), d.Now())
		if err != nil {
			return fail("config_203", err, 1)
		}
		if cfgStep.Name != "" {
			steps = append(steps, cfgStep)
		}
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
		return fail("swap_aam", fmt.Errorf("%w. AAM Backup did not roll back, and the Windows service is stopped. To start the current version, run 'sc start %s'. "+
			"Or fix the cause and run 'aam rollback' again.", err, winsys.ServiceName), 1)
	}
	rcloneExe := d.Paths.RcloneExe()
	rclonePrev := rcloneExe + ".prev"
	if _, err := os.Stat(rclonePrev); err == nil {
		if err := swapPrevBinary(rcloneExe, rclonePrev); err != nil {
			return fail("swap_rclone", fmt.Errorf("%w. aam.exe is already the previous version (the newer one is %s). "+
				"The Windows service is stopped. To start it, run 'sc start %s'.", err, aamExe+".new-discard", winsys.ServiceName), 1)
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
		return fail("start_service", fmt.Errorf("%w. If the old program does not accept the database, restore aam.pre-<NNN>.db (see docs/runbooks/upgrade-rollback.md).", err), 1)
	}
	steps = append(steps, StepResult{Name: "start_service", State: "done"})
	return Result{Exit: 0, Steps: steps, Report: formatReport(steps)}
}

// prevAcceptsConfig tells whether the program file at prevExe is version 2.1 or newer, which reads every 2.1
// setting. Any failure to find the version gives false.
func prevAcceptsConfig(ctx context.Context, prevExe string, probe func(context.Context, string) (string, error)) bool {
	if probe == nil {
		probe = func(ctx context.Context, p string) (string, error) {
			return winsys.RunProgramVersion(ctx, p, 15*time.Second)
		}
	}
	out, err := probe(ctx, prevExe)
	if err != nil {
		return false
	}
	v, ok := buildinfo.ParseBanner(out)
	return ok && buildinfo.AtLeast(v, 2, 1)
}

// reset203 tells, for each key config.NotFor203 can name, how to set it back so that 2.0.3 accepts the file.
var reset203 = map[string]string{
	"window.start":                    "In Settings, set \"Night window starts\" to 23:00 (the old value)",
	"window.end":                      "In Settings, set \"Night window ends\" to 06:00 (the old value)",
	"notifications.time_limit_nights": "In Settings, Email, set \"Nights at the time limit before an email\" to 3 (the old value)",
	"network.proxy":                   "clear \"Proxy\" in Settings, Network",
	"notifications.smtp_port":         "In Settings, Email, set \"Email server port (SMTP port)\" to 587 (the previous version cannot use 465)",
	"notifications.smtp_username":     "In Settings, Email, set \"Email server user name\" to the full email address of the email account",
	"notifications.sender":            "In Settings, Email, set \"Sender address\" to the same address as the email server user name",
}

// configFor203 makes sure config.toml can be read by the previous version (2.0.3) before a rollback. A setting
// that 2.0.3 refuses (config.NotFor203) stops the rollback with one line per key saying how to set it back. A
// file edited by hand can also hold a 2.1 key at its default value, which NotFor203 cannot see (the loaded
// Config is the same) but 2.0.3 refuses as unknown: the file is saved again through config.Save, which writes
// no default 2.1 key, whenever that changes its bytes (config.toml.bak then holds the file as it was). A file
// written by a 2.1 save is left untouched. No config.toml: nothing to check.
func configFor203(ctx context.Context, cfgPath string, now time.Time) (StepResult, error) {
	cfg, err := config.Load(cfgPath)
	if errors.Is(err, config.ErrNotFound) {
		return StepResult{}, nil
	}
	if err != nil {
		return StepResult{}, fmt.Errorf("AAM Backup cannot read config.toml (%v). The previous version cannot start with it. "+
			"Fix config.toml, or copy config.toml.bak over it. Then run 'aam rollback' again. Setup changed nothing.", err)
	}
	if keys := config.NotFor203(cfg); len(keys) > 0 {
		lines := make([]string, 0, len(keys))
		for _, k := range keys {
			how, ok := reset203[k]
			if !ok {
				how = "set it to the value from before the upgrade"
			}
			lines = append(lines, fmt.Sprintf("%s: %s (or remove %s from config.toml)", k, how, k))
		}
		return StepResult{}, fmt.Errorf("The previous version does not know these settings: %s. "+
			"Set them to the old values on the dashboard. Then run 'aam rollback' again. Setup changed nothing.", strings.Join(lines, "; "))
	}
	// Save into a side file first and compare: a file already in the 2.0.3 shape is not rewritten.
	side := cfgPath + ".rollback-check"
	_ = os.Remove(side)
	defer func() { _ = os.Remove(side) }()
	if err := config.Save(ctx, side, nil, cfg, "setup", nil, now); err != nil {
		return StepResult{}, fmt.Errorf("AAM Backup could not check config.toml for the previous version (%v). Setup changed nothing.", err)
	}
	want, err := os.ReadFile(side)
	if err != nil {
		return StepResult{}, err
	}
	have, err := os.ReadFile(cfgPath)
	if err != nil {
		return StepResult{}, err
	}
	if bytes.Equal(bytes.TrimPrefix(have, []byte{0xEF, 0xBB, 0xBF}), want) {
		return StepResult{Name: "config_203", State: "unchanged"}, nil
	}
	if err := config.Save(ctx, cfgPath, nil, cfg, "setup", nil, now); err != nil {
		return StepResult{}, fmt.Errorf("AAM Backup could not save config.toml in the form of the previous version (%v). Setup changed nothing.", err)
	}
	return StepResult{Name: "config_203", State: "done",
		Detail: "AAM Backup saved config.toml again without the settings that have their default value (same meaning). The old file is config.toml.bak"}, nil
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
