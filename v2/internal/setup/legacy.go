package setup

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"aam/internal/lab"
	"aam/internal/winsys"
)

// StaleServiceNames is the FIXED list of Windows services of older AAM Backup installs that install removes
// (P211; names from docs/experiments/2026-12-04_old_aam_disabled.md). It is never a pattern: no wildcard, no
// AamLab_* lab service, and never the current service AamBackup, which install reconfigures instead. A listed
// name is removed only when its configuration also proves it is AAM Backup (isAAMBackupService): other
// programs of the same vendor (an "AAM Merger") must never be touched.
var StaleServiceNames = []string{
	"AamBackupAgent",
	"AamChaosAgent",
	"AamChaosServer",
	"AamF4Rig",
	"AamPrefectServer",
	"AamWatchdog",
}

// StaleTaskNames is the FIXED list of scheduled tasks of older installs that install removes (P211), each only
// when its action points into an AAM Backup folder. The \AAM\Watchdog task is not here: install replaces it
// (EnsureWatchdogTask).
var StaleTaskNames = []string{
	`\AAM Seed Test Files`,
}

// staleStopWait is how long install waits for an old service to stop before it is reported as failed.
const staleStopWait = 30 * time.Second

// ReportTakeover returns a report step for an existing AamBackup service that install is about to
// reconfigure: its start type and account, read before EnsureService changes them. No step when the service
// does not exist (a fresh install).
func ReportTakeover(w WinOps) []StepResult {
	cfg, err := w.QueryServiceConfig(winsys.ServiceName)
	if err != nil {
		if errors.Is(err, winsys.ErrNotInstalled) {
			return nil
		}
		return []StepResult{{Name: "existing_service", State: "warning", Detail: "could not read: " + err.Error()}}
	}
	return []StepResult{{Name: "existing_service", State: "reconfigured", Detail: fmt.Sprintf(
		"existing service reconfigured: was %s, account %s", startTypeLabel(cfg.StartType), cfg.Account)}}
}

func startTypeLabel(s string) string {
	switch s {
	case "automatic":
		return "Automatic"
	case "manual":
		return "Manual"
	case "disabled":
		return "Disabled"
	case "":
		return "unknown"
	}
	return s
}

// RemoveStale removes the stale services, the stale scheduled tasks and the legacy local account of older
// installs (P211) and returns one step per item found. A failure is a step with State "warning" and the
// error; it never stops the install (P197 style); warned is true when there was one. In a lab build every
// removal is skipped (lab safety).
func RemoveStale(w WinOps) (steps []StepResult, warned bool) {
	if lab.Active() != nil {
		return []StepResult{{Name: "stale_cleanup", State: "skipped", Detail: "skipped (lab)"}}, false
	}
	warn := func(name, detail string) {
		warned = true
		steps = append(steps, StepResult{Name: name, State: "warning", Detail: detail})
	}
	var legacyInUse bool // a service that remains uses the legacy account
	usesLegacy := func(c winsys.ServiceConfig) bool { return sameAccount(c.Account, winsys.LegacyServiceAccount) }
	for _, name := range StaleServiceNames {
		step := "stale_service " + name
		info, err := w.QueryService(name)
		if err != nil {
			warn(step, "query failed: "+err.Error())
			continue
		}
		if info.State == winsys.StateNotInstalled {
			continue // absent: nothing to report
		}
		// Ownership (owner correction to P211): the name alone is not enough; the configuration must show
		// that this is an AAM Backup service. Anything else is left alone.
		cfg, err := w.QueryServiceConfig(name)
		if errors.Is(err, winsys.ErrNotInstalled) {
			continue // gone between the two queries
		}
		if err != nil {
			warn(step, "found, configuration unreadable, kept: "+err.Error())
			legacyInUse = true // unknown account: keep the user
			continue
		}
		if !isAAMBackupService(cfg) {
			steps = append(steps, StepResult{Name: step, State: "kept", Detail: fmt.Sprintf(
				"kept: not an AAM Backup service (%s, %s)", cfg.DisplayName, cfg.BinaryPath)})
			legacyInUse = legacyInUse || usesLegacy(cfg)
			continue
		}
		detail := "found"
		if info.State != winsys.StateStopped {
			if err := w.StopService(name, staleStopWait); err != nil {
				warn(step, detail+", stop failed: "+err.Error())
				legacyInUse = legacyInUse || usesLegacy(cfg)
				continue
			}
			detail += ", stopped"
		}
		if err := w.DeleteService(name); err != nil {
			warn(step, detail+", remove failed: "+err.Error())
			legacyInUse = legacyInUse || usesLegacy(cfg)
			continue
		}
		steps = append(steps, StepResult{Name: step, State: "removed", Detail: detail + ", removed"})
	}
	for _, name := range StaleTaskNames {
		step := "stale_task " + name
		info, err := w.QueryTask(name)
		if err != nil {
			warn(step, "query failed: "+err.Error())
			continue
		}
		if !info.Exists {
			continue
		}
		if !underAAMBackupDir(info.ExecPath) {
			steps = append(steps, StepResult{Name: step, State: "kept",
				Detail: "kept: not an AAM Backup task (" + info.ExecPath + ")"})
			continue
		}
		if err := w.DeleteTask(name); err != nil {
			warn(step, "found, remove failed: "+err.Error())
			continue
		}
		steps = append(steps, StepResult{Name: step, State: "removed", Detail: "found, removed"})
	}
	// The legacy account goes only when no remaining service uses it: not the current AamBackup service
	// (reconfigured to Local System by now) and not a kept or unremovable stale service. DeleteLocalUser
	// returns nil for a missing account (as uninstall relies on), so the report says "if present".
	if winsys.LegacyServiceAccount != "" {
		if c, err := w.QueryServiceConfig(winsys.ServiceName); err == nil && usesLegacy(c) {
			legacyInUse = true
		}
		if legacyInUse {
			steps = append(steps, StepResult{Name: "legacy_service_account", State: "kept",
				Detail: "kept: a service still uses " + winsys.LegacyServiceAccount})
		} else if err := w.DeleteLocalUser(winsys.LegacyServiceAccount); err != nil {
			warn("legacy_service_account", "remove failed: "+err.Error())
		} else {
			steps = append(steps, StepResult{Name: "legacy_service_account", State: "removed",
				Detail: winsys.LegacyServiceAccount + " deleted if present"})
		}
	}
	return steps, warned
}

// aamBackupDirs are the lower-case path prefixes of old AAM Backup installs (and their renamed copies).
var aamBackupDirs = []string{
	`c:\aambackup\`,
	`c:\aambackup_v113\`,
	`c:\aambackup_pre_v1_`,
	`c:\aambackup_v113_pre_v1_`,
	`c:\program files\aam backup\`,
	`c:\program files\aam backup_pre_v1_`,
}

// isAAMBackupService is true when the display name contains "AAM Backup" or the binary lies in an AAM Backup
// folder. It never goes by a name prefix.
func isAAMBackupService(c winsys.ServiceConfig) bool {
	return strings.Contains(strings.ToLower(c.DisplayName), "aam backup") || underAAMBackupDir(c.BinaryPath)
}

// underAAMBackupDir reports whether the executable of a command line lies under an AAM Backup folder.
func underAAMBackupDir(cmdline string) bool {
	p := strings.TrimSpace(cmdline)
	if strings.HasPrefix(p, `"`) {
		if i := strings.Index(p[1:], `"`); i >= 0 {
			p = p[1 : 1+i]
		}
	}
	p = strings.ToLower(strings.ReplaceAll(p, "/", `\`))
	for _, d := range aamBackupDirs {
		if strings.HasPrefix(p, d) {
			return true
		}
	}
	return false
}

func sameAccount(a, b string) bool {
	norm := func(s string) string { return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), `.\`)) }
	return a != "" && b != "" && norm(a) == norm(b)
}
