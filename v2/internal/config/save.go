package config

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Recorder is implemented by the store adapter; config never imports store (01 s3.2). A nil Recorder
// given to Save records nothing (used by setup, which installs before the database exists).
type Recorder interface {
	RecordConfigChange(ctx context.Context, rc ConfigChangeRecord) error
}

// ConfigChangeRecord is the input of Recorder.RecordConfigChange (01 s3.2).
type ConfigChangeRecord struct {
	At              time.Time
	Actor           string
	Diff            []Change
	ScheduleJobs    []JobTarget
	ClearDBRestored bool
}

// ErrNotApplied means the change was recorded but config.toml could not be replaced (01 s3.2).
var ErrNotApplied = errors.New("config: change recorded but config.toml could not be replaced")

// renameFailedActor and renameFailedKey name the second record of a failed replace (01 s6.5 step 8).
const (
	renameFailedActor = "system:rename_failed"
	renameFailedKey   = "rename_failed"
)

type saveGuards struct {
	MaxDeleteFiles      int64   `toml:"max_delete_files"`
	MaxDeletePercent    float64 `toml:"max_delete_percent"`
	MinDeleteFloorFiles int64   `toml:"min_delete_floor_files"`
}

type saveConfig struct {
	SchemaVersion int               `toml:"schema_version"`
	FirmName      string            `toml:"firm_name"`
	Source        Source            `toml:"source"`
	FY            FYConfig          `toml:"fy"`
	Cloud         Cloud             `toml:"cloud"`
	NAS           *NAS              `toml:"nas,omitempty"`
	Guards        saveGuards        `toml:"guards"`
	Rclone        Rclone            `toml:"rclone"`
	Jobs          Jobs              `toml:"jobs"`
	Notifications saveNotifications `toml:"notifications"`
	Dashboard     Dashboard         `toml:"dashboard"`
	Window        *saveWindow       `toml:"window,omitempty"`
	Network       *saveNetwork      `toml:"network,omitempty"`
}

// saveNotifications is Notifications as written to the file: the 2.0.3 keys in their 2.0.3 order, then
// the 2.1 key, written only when it is not the default. 2.0.3 refuses unknown keys, so a 2.1 save of a
// config that uses no 2.1 setting must give the bytes 2.0.3 wrote (rollback, plan section 3).
type saveNotifications struct {
	SMTPHost        string   `toml:"smtp_host"`
	SMTPPort        int      `toml:"smtp_port"`
	SMTPUsername    string   `toml:"smtp_username"`
	Sender          string   `toml:"sender"`
	Alerts          []string `toml:"alerts"`
	Reports         []string `toml:"reports"`
	HealthcheckURL  string   `toml:"healthcheck_url"`
	Support         []string `toml:"support,omitempty"`
	TimeLimitNights *int     `toml:"time_limit_nights,omitempty"`
}

// saveWindow and saveNetwork are the 2.1 tables. A table is written only when one of its keys is not the
// default, and then only the keys that are not the default.
type saveWindow struct {
	Start *string `toml:"start,omitempty"`
	End   *string `toml:"end,omitempty"`
}

type saveNetwork struct {
	Proxy *string `toml:"proxy,omitempty"`
}

// nonDefault returns &v when v differs from def, else nil (an omitted key).
func nonDefault[T comparable](v, def T) *T {
	if v == def {
		return nil
	}
	return &v
}

func saveNotificationsOf(n Notifications) saveNotifications {
	return saveNotifications{
		SMTPHost:        n.SMTPHost,
		SMTPPort:        n.SMTPPort,
		SMTPUsername:    n.SMTPUsername,
		Sender:          n.Sender,
		Alerts:          n.Alerts,
		Reports:         n.Reports,
		HealthcheckURL:  n.HealthcheckURL,
		Support:         n.Support,
		TimeLimitNights: nonDefault(n.TimeLimitNights, DefaultTimeLimitNights),
	}
}

func saveWindowOf(w WindowConfig) *saveWindow {
	sw := saveWindow{Start: nonDefault(w.Start, DefaultWindowStart), End: nonDefault(w.End, DefaultWindowEnd)}
	if sw.Start == nil && sw.End == nil {
		return nil
	}
	return &sw
}

func saveNetworkOf(n Network) *saveNetwork {
	if n.Proxy == "" {
		return nil
	}
	return &saveNetwork{Proxy: &n.Proxy}
}

func marshalConfig(cfg *Config) ([]byte, error) {
	sc := saveConfig{
		SchemaVersion: cfg.SchemaVersion,
		FirmName:      cfg.FirmName,
		Source:        cfg.Source,
		FY:            cfg.FY,
		Cloud:         cfg.Cloud,
		NAS:           cfg.NAS,
		Guards: saveGuards{
			MaxDeleteFiles:      cfg.Guards.MaxDeleteFiles,
			MaxDeletePercent:    cfg.Guards.MaxDeletePercent.Float(),
			MinDeleteFloorFiles: cfg.Guards.MinDeleteFloorFiles,
		},
		Rclone:        cfg.Rclone,
		Jobs:          cfg.Jobs,
		Notifications: saveNotificationsOf(cfg.Notifications),
		Dashboard:     cfg.Dashboard,
		Window:        saveWindowOf(cfg.NightWindow),
		Network:       saveNetworkOf(cfg.Network),
	}
	return toml.Marshal(sc)
}

// Save atomically replaces config.toml with newCfg (01 s6.5). oldCfg is nil on the first write. The order is
// fixed: validate; diff (no change = no file, no row); write and re-read config.toml.tmp; record the change
// (one store transaction, before the replace); keep one config.toml.bak; rename over config.toml. A failed
// replace after the record writes a second record (actor system:rename_failed) and answers ErrNotApplied.
// Invalid settings answer *Invalid and write nothing.
func Save(ctx context.Context, path string, oldCfg, newCfg *Config, actor string, rec Recorder, now time.Time) error {
	if newCfg == nil {
		return errors.New("config: Save needs a config")
	}
	var errs []Problem
	for _, p := range Validate(newCfg, DefaultEnv()) {
		if p.Severity == SevError {
			errs = append(errs, p)
		}
	}
	if len(errs) > 0 {
		return &Invalid{Problems: errs}
	}
	ch := Diff(oldCfg, newCfg)
	if oldCfg != nil && len(ch) == 0 {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	body, err := marshalConfig(newCfg)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := writeTmp(tmp, body); err != nil {
		return err
	}
	reloaded, err := Load(tmp)
	if err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("config: save round-trip failed: %w", err)
	}
	if len(Diff(newCfg, reloaded)) != 0 {
		_ = os.Remove(tmp)
		return errors.New("config: save round-trip failed")
	}

	if rec != nil {
		rc := ConfigChangeRecord{At: now, Actor: actor, Diff: ch, ClearDBRestored: true}
		if oldCfg != nil {
			rc.ScheduleJobs = ScheduleJobs(ch)
		}
		if err := rec.RecordConfigChange(ctx, rc); err != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("config: recording the change: %w", err)
		}
	}

	if _, serr := os.Stat(path); serr == nil || !os.IsNotExist(serr) {
		if err := keepBak(path, path+".bak"); err != nil {
			return applyFailed(ctx, rec, tmp, now, err)
		}
	}
	if err := os.Rename(tmp, path); err != nil {
		return applyFailed(ctx, rec, tmp, now, err)
	}
	return nil
}

// applyFailed is step 8 of Save: the change is already recorded, so a second record says the replace failed.
// The first record is not undone.
func applyFailed(ctx context.Context, rec Recorder, tmp string, now time.Time, cause error) error {
	_ = os.Remove(tmp)
	if rec == nil {
		return fmt.Errorf("%w: %w", ErrNotApplied, cause)
	}
	rr := ConfigChangeRecord{
		At:    now,
		Actor: renameFailedActor,
		Diff:  []Change{{Key: renameFailedKey, Old: "", New: cause.Error()}},
		// no ScheduleJobs and no ClearDBRestored: nothing was applied
	}
	if err := rec.RecordConfigChange(ctx, rr); err != nil {
		return fmt.Errorf("%w: %w (the %s row was not written: %v)", ErrNotApplied, cause, renameFailedActor, err)
	}
	return fmt.Errorf("%w: %w", ErrNotApplied, cause)
}

// writeTmp writes and syncs the temporary file. A file that cannot be created (for example a directory
// sits at that name) is reported and left alone.
func writeTmp(tmp string, body []byte) error {
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(body); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// keepBak copies the current config.toml to config.toml.bak (one copy, overwritten each save).
func keepBak(src, dst string) error {
	fi, err := os.Stat(src)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return fmt.Errorf("%s is a directory", src)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
