package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"aam/internal/config"
	"aam/internal/core/target"
	"aam/internal/nas"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/store"
)

// errNASNoStore is returned by the nas settings adapter when the app has no database.
var errNASNoStore = errors.New("nas: no settings store")

// NewWithNASDeps composes exactly like New. The non-zero fields of nasDeps override the nas
// target's side-effect seams (WNet, Dial, SendUDP, Sleep, Now, ...); unset fields keep the app's
// own wiring (Secrets = the live secrets store, Settings = db, ClockResult = NASClockResult(db)).
func NewWithNASDeps(p paths.Paths, cfg *config.Config, s *secrets.Store, log *slog.Logger, db *store.DB, nowFn func() time.Time, el notify.EventLogWriter, nasDeps nas.Deps) (*App, error) {
	return compose(p, cfg, s, log, db, nowFn, el, composeSeams{nas: nasDeps})
}

// newNASTarget builds the nas target from cfg.NAS and cfg.Source.Mode. Each seam set in over is used
// as given; the rest gets the app's wiring. A path nas.New refuses is an error, never a silent skip.
func newNASTarget(cfg *config.Config, s *secrets.Store, db *store.DB, log *slog.Logger, nowFn func() time.Time, over nas.Deps) (target.Target, error) {
	d := over
	if d.Now == nil {
		d.Now = nowFn
	}
	if d.Log == nil {
		d.Log = log
	}
	if d.Secrets == nil {
		d.Secrets = liveNASSecrets{store: s}
	}
	if d.Settings == nil {
		d.Settings = nasSettings{db: db}
	}
	if d.ClockResult == nil {
		d.ClockResult = NASClockResult(db)
	}
	d = labNASDeps(d)
	smb, err := nas.New(nas.Options{
		Path:                  cfg.NAS.Path,
		Username:              cfg.NAS.Username,
		WoLEnabled:            cfg.NAS.WOL.Enabled,
		WoLMAC:                cfg.NAS.WOL.MAC,
		WoLBroadcast:          cfg.NAS.WOL.Broadcast,
		ShutdownAfterBackup:   cfg.NAS.ShutdownAfterBackup,
		VersionsRetentionDays: cfg.NAS.VersionsRetentionDays,
		SourceMode:            cfg.Source.Mode,
		Deps:                  d,
	})
	if err != nil {
		return nil, fmt.Errorf("nas target: %w", err)
	}
	return nasTarget{SMB: smb}, nil
}

// nasTarget is the registered nas target. It embeds *nas.SMB, so Name, Kind, Root, Prepare,
// VersionsDir, PurgeVersions and FinishOccurrence are the SMB's own. Its Finish has the
// target.Target signature that nas.SMB does not have (D-054).
type nasTarget struct {
	*nas.SMB
}

// Finish satisfies target.Target. The shutdown decision runs only through FinishOccurrence, which
// the runner calls once per occurrence with the retry and run-dir context (D-063). This one-shot
// form therefore does nothing and reports not_applicable with no error.
func (nasTarget) Finish(context.Context, target.FinishInput) (target.FinishResult, error) {
	return target.FinishResult{Skipped: "not_applicable"}, nil
}

// liveNASSecrets is the nas.Deps.Secrets adapter over the live secrets store. It serves only the
// NAS password, and it reads the store on every call, so a changed secret takes effect at the next
// connect. Nothing is cached and nothing is logged here.
type liveNASSecrets struct {
	store *secrets.Store
}

// Get returns the stored NAS password. Any other name is refused, so the NAS leg cannot read
// another secret.
func (l liveNASSecrets) Get(name string) (string, error) {
	if name != secrets.NameNASPassword {
		return "", secrets.ErrUnknownName
	}
	if l.store == nil {
		return "", secrets.ErrNotFound
	}
	return l.store.Get(name)
}

// nasSettings is the nas.Settings adapter over the store database (nas_woken_by_us).
type nasSettings struct {
	db *store.DB
}

// Get reads a setting from the store.
func (n nasSettings) Get(ctx context.Context, key string) (string, bool, error) {
	if n.db == nil {
		return "", false, errNASNoStore
	}
	return n.db.GetSetting(ctx, key)
}

// Set writes a setting to the store.
func (n nasSettings) Set(ctx context.Context, key, value string) error {
	if n.db == nil {
		return errNASNoStore
	}
	return n.db.SetSetting(ctx, key, value)
}

// NASClockResult returns the function wired to nas.Deps.ClockResult. It reads the last clock check
// from settings clock_last on every call and returns its "result" ("OK" or "SKEWED"), or
// "UNVERIFIED" when no check is stored. A missing, unreadable or unknown value is UNVERIFIED too,
// so the versions purge still runs and skips only on a SKEWED clock.
func NASClockResult(db *store.DB) func() string {
	return func() string {
		if db == nil {
			return nas.ClockUnverified
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		raw, ok, err := db.GetSetting(ctx, store.KeyClockLast)
		if err != nil || !ok {
			return nas.ClockUnverified
		}
		var c struct {
			Result string `json:"result"`
		}
		if json.Unmarshal([]byte(raw), &c) != nil {
			return nas.ClockUnverified
		}
		switch c.Result {
		case nas.ClockOK, nas.ClockSkewed:
			return c.Result
		default:
			return nas.ClockUnverified
		}
	}
}
