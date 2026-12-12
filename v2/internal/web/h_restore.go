package web

// GET /restore (17 s6.12, viewer): the plain-text instructions for the NAS copies and the cloud restore.
// The page has no form and no input. Paths come from config and are escaped by html/template.

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/core/maint"
	"aam/internal/core/status"
	"aam/internal/restore"
	"aam/internal/store"
)

// restoreRootDir is the folder the cloud restore copies into (03 s9 RestoreRoot, shown with a trailing \): the same
// folder the restore tool uses (B5).
func restoreRootDir() string { return restore.DefaultRoot() }

// restoreNASTarget is the target name of the NAS copies in the fy settings keys.
const restoreNASTarget = "nas"

// restoreLine is one FY mirror folder of the NAS section.
type restoreLine struct {
	FY   string
	Path string
}

// restorePage is the data of restore.html. The NAS fields are set only when [nas] exists.
type restorePage struct {
	layoutData
	HasNAS        bool
	FYMode        bool          // fy mode: Mirrors; whole_drive: MirrorPath
	Mirrors       []restoreLine // one per FY of the pass set and per retired FY, ascending
	MirrorPath    string
	OlderCopies   string
	RetentionDays int
	CloudRoot     string
}

// restoreHandler is GET /restore (17 s6.12).
func restoreHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := configOf(d)
		if cfg == nil || d.Store == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		page := restorePage{
			layoutData: layoutFor(r.Context(), "Restore"),
			CloudRoot:  restoreRootDir() + `\`,
		}
		if cfg.NAS != nil {
			if err := restoreNASSection(r.Context(), d, log, cfg, clockOf(d)(), &page); err != nil {
				log.Error("restore_page", "err", err.Error())
				writeMessage(w, programErrorMessage())
				return
			}
		}
		body, err := renderPage("restore", page)
		if err != nil {
			log.Error("render", "page", "restore", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		writeHTMLPage(w, http.StatusOK, body)
	})
}

// restoreNASSection fills the NAS fields of page (17 s6.12). Only a read error from the store fails it.
func restoreNASSection(ctx context.Context, d ServerDeps, log *slog.Logger, cfg *config.Config, now time.Time, page *restorePage) error {
	page.HasNAS = true
	page.RetentionDays = cfg.NAS.VersionsRetentionDays
	nasPath := strings.TrimRight(cfg.NAS.Path, `\`)
	if cfg.Source.Mode == fy.ModeWholeDrive {
		page.MirrorPath = nasPath
		page.OlderCopies = restoreParentDir(nasPath) + `_versions\`
		return nil
	}
	page.FYMode = true
	page.OlderCopies = nasPath + `\_versions\`
	names, err := restoreFYNames(ctx, d, log, cfg, now)
	if err != nil {
		return err
	}
	for _, name := range names {
		page.Mirrors = append(page.Mirrors, restoreLine{FY: name, Path: nasPath + `\` + name})
	}
	return nil
}

// restoreFYNames lists the FY folders of the NAS mirror: the FYs of the current pass set (fy.ExpectedPasses
// with the stored state of the previous FY) and every FY whose NAS state is retired. The result is sorted and
// unique. A pass set that cannot be computed (a config that fails the fy checks) leaves the current FY alone,
// so the restore text still shows the folder of this year.
func restoreFYNames(ctx context.Context, d ServerDeps, log *slog.Logger, cfg *config.Config, now time.Time) ([]string, error) {
	settings, err := d.Store.SettingsWithPrefix(ctx, "")
	if err != nil {
		return nil, err
	}
	names := map[string]bool{fy.Of(now).Name(): true}

	fcfg, err := maint.FYConfig(cfg)
	if err == nil {
		prev := fy.Of(now).Prev().Name()
		st := fy.Stored{
			State:         settings[store.KeyFYState(restoreNASTarget, prev)],
			ActiveSince:   settings[store.KeyFYActiveSince(restoreNASTarget, prev)],
			FinalDeadline: settings[store.KeyFinalDeadline(restoreNASTarget, prev)],
			RetiredAt:     settings[store.KeyFYRetiredAt(restoreNASTarget, prev)],
		}
		eff := fy.EffectivePrev(restoreNASTarget, now, st, parseInstalledAt(settings[store.KeyInstalledAt]), fcfg)
		for _, p := range eff.Problems {
			log.Warn("fy_state_problem", "target", restoreNASTarget, "fy", prev, "problem", p)
		}
		passes, err := fy.ExpectedPasses(fcfg, now, eff)
		if err != nil {
			log.Warn("restore_pass_set", "err", err.Error())
		}
		for _, p := range passes {
			if p.FY != "" {
				names[p.FY] = true
			}
		}
	} else {
		log.Warn("restore_pass_set", "err", err.Error())
	}

	retiredPrefix := "fy_state:" + restoreNASTarget + ":"
	for key, value := range settings {
		if !strings.HasPrefix(key, retiredPrefix) || value != string(fy.StateRetired) {
			continue
		}
		// An old year that someone copied by hand has the state "retired" but no backup: show no folder for it.
		name := strings.TrimPrefix(key, retiredPrefix)
		for _, good := range status.GoodStatuses() {
			run, err := d.Store.NewestWithStatus(ctx, "backup", restoreNASTarget, name, string(good))
			if err != nil {
				return nil, err
			}
			if run != nil {
				names[name] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(names)), nil
}

// restoreParentDir returns the folder that holds p, with a trailing \ ("\nas\b\Data" gives "\nas\b\").
// The older copies of whole_drive mode live in this folder (17 s6.12).
func restoreParentDir(p string) string {
	i := strings.LastIndex(p, `\`)
	if i < 0 {
		return ""
	}
	return p[:i+1]
}
