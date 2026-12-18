package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/password"
	"aam/internal/secrets"
	"aam/internal/store"
)

// Answers holds the installer's JSON answers file (03 s10.8).
type Answers struct {
	FirmName      string `json:"firm_name"`
	SourceMode    string `json:"source_mode"`
	SourcePath    string `json:"source_path"`
	CloudBucket   string `json:"cloud_bucket"`
	CloudPrefix   string `json:"cloud_prefix"`
	CloudSchedule string `json:"cloud_schedule"`
	// CloudMaxHours is the cloud run's time budget in whole hours (1 to 23); 0 keeps config's default. The
	// night window ends at schedule plus max hours (there is no separate window key in config).
	CloudMaxHours   int      `json:"cloud_max_hours"`
	SMTPHost        string   `json:"smtp_host"`
	SMTPPort        int      `json:"smtp_port"`
	SMTPUsername    string   `json:"smtp_username"`
	Sender          string   `json:"sender"`
	Alerts          []string `json:"alerts"`
	Reports         []string `json:"reports"`
	HealthcheckURL  string   `json:"healthcheck_url"`
	DashboardListen string   `json:"dashboard_listen"`
	PublicURL       string   `json:"public_url"`
	SMTPPassword    string   `json:"smtp_password"`

	// The GCS service-account key: either the JSON text itself (gcs_key_json) or the absolute path of the key
	// file (gcs_key_file), never both. Neither is allowed when the key is already stored (set-secret): the
	// install's cloud probe then checks the stored key. The key file is read, never moved or deleted.
	GCSKeyJSON string `json:"gcs_key_json"`
	GCSKeyFile string `json:"gcs_key_file"`

	// Dashboard passwords, plain values like smtp_password. Install stores only their hashes (the users table,
	// and settings admin_hash and viewer_hash for the sign-in page); the values are never written to
	// config.toml, a log or the report. admin_password sets the Admin (made when there is none); admin_name
	// gives the Admin's name (P281). viewer_password is deprecated and still accepted: it sets the user "User".
	AdminPassword  string `json:"admin_password"`
	AdminName      string `json:"admin_name"`
	ViewerPassword string `json:"viewer_password"`

	// NAS leg (optional). An empty nas_path means no NAS; every other nas_* field then must be empty too.
	// nas_password goes to the secrets store (secrets.NameNASPassword), like smtp_password; it is never
	// written to config.toml. Wake-on-LAN is on when nas_wake_mac is set; it needs nas_wake_broadcast.
	NASPath                string `json:"nas_path"`
	NASUsername            string `json:"nas_username"`
	NASPassword            string `json:"nas_password"`
	NASSchedule            string `json:"nas_schedule"`
	NASMaxHours            int    `json:"nas_max_hours"`
	NASRetentionDays       int    `json:"nas_retention_days"` // _versions keep period, 7 to 3650; 0 keeps the default
	NASWakeMAC             string `json:"nas_wake_mac"`
	NASWakeBroadcast       string `json:"nas_wake_broadcast"`
	NASShutdownAfterBackup bool   `json:"nas_shutdown_after_backup"`

	// 2.1 keys (plan section 3). Absent or empty keeps the existing value (on a first install the default).
	WindowStart     string `json:"window_start"`      // window.start, HH:MM 18:00..23:30
	WindowEnd       string `json:"window_end"`        // window.end, HH:MM 03:00..07:00
	TimeLimitNights int    `json:"time_limit_nights"` // notifications.time_limit_nights, 1..14; 0 keeps
	Proxy           string `json:"proxy"`             // network.proxy, http://host:port; "" clears it

	// P291: the wizard's Backup Times page. false is a real value, so a key given as false switches the report off.
	WeeklyReport  bool `json:"weekly_report"`  // jobs.weekly_report
	MonthlyReport bool `json:"monthly_report"` // jobs.monthly_report

	// present holds the keys the JSON gave with a value other than null (ParseAnswers). It is nil for answers
	// built in code; a field then counts as given when it is not empty, zero or false.
	present map[string]bool
}

// Keys whose empty value is a real value: given as "" (or false) in the answers file they clear the setting
// on a re-run; left out they keep it (B1). Every other empty string or zero number means "keep".
const (
	keyCloudPrefix   = "cloud_prefix"
	keyHealthcheck   = "healthcheck_url"
	keyPublicURL     = "public_url"
	keyProxy         = "proxy"
	keyNASPath       = "nas_path"
	keyNASUsername   = "nas_username"
	keyNASWakeMAC    = "nas_wake_mac"
	keyNASWakeBcast  = "nas_wake_broadcast"
	keyNASShutdown   = "nas_shutdown_after_backup"
	keyWeeklyReport  = "weekly_report"
	keyMonthlyReport = "monthly_report"
	requiredKeysText = "firm_name, source_path, cloud_bucket"
)

// given reports whether key was given. JSON answers know it from the file; answers built in code count a
// key as given when its value is set (nonZero).
func (a Answers) given(key string, nonZero bool) bool {
	if a.present != nil {
		return a.present[key]
	}
	return nonZero
}

// ErrConfigUnreadable starts the stop message of an install whose existing config.toml does not load (B1). The
// install never falls back to the defaults, which would wipe the dashboard's settings.
var ErrConfigUnreadable = errors.New("config.toml cannot be read")

// LoadBase returns the config an answers file is merged into (B1): the existing config.toml, or, when there
// is none, config.Default() with first true. A config.toml that exists but does not load is an error that
// names the problem and the way out; the caller stops and writes nothing.
func LoadBase(path string) (base config.Config, first bool, err error) {
	c, lerr := config.Load(path)
	switch {
	case lerr == nil:
		return *c, false, nil
	case errors.Is(lerr, config.ErrNotFound):
		return config.Default(), true, nil
	default:
		return config.Config{}, false, fmt.Errorf("%w: %v. Fix it, or copy config.toml.bak over it. Then run again.", ErrConfigUnreadable, lerr)
	}
}

// CheckFirstInstall applies the rules of a first install, where the answers are the whole configuration:
// firm_name, source_path and cloud_bucket are required. A re-run needs none of them (B1).
func (a Answers) CheckFirstInstall() error {
	if strings.TrimSpace(a.FirmName) == "" || strings.TrimSpace(a.SourcePath) == "" || strings.TrimSpace(a.CloudBucket) == "" {
		return errors.New("setup: answers missing required fields (" + requiredKeysText + ")")
	}
	return nil
}

// Validate checks answers meant for a first install: their shape, the required keys, and the merge into the
// defaults (nas_* keys without a NAS, a wake-up address without its pair). The full rules (UNC form, schedule
// grammar, MAC form, NAS not this machine) are config.Validate's, applied when the merged config is saved.
func (a Answers) Validate() error {
	if err := a.CheckFirstInstall(); err != nil {
		return err
	}
	if err := a.validateShape(); err != nil {
		return err
	}
	_, err := a.Apply(config.Default())
	return err
}

// validateShape checks each given value on its own, without a base config: the secrets, the hour and day
// ranges, the UNC form of nas_path. ParseAnswers applies it to every answers file, first install or re-run.
func (a Answers) validateShape() error {
	if err := a.validateSecrets(); err != nil {
		return err
	}
	if a.CloudMaxHours < 0 || a.CloudMaxHours > 23 {
		return fmt.Errorf("setup: cloud_max_hours %d must be between 1 and 23 (0 for the default)", a.CloudMaxHours)
	}
	if a.TimeLimitNights < 0 || a.TimeLimitNights > 14 {
		return fmt.Errorf("setup: time_limit_nights %d must be between 1 and 14 (0 for the default)", a.TimeLimitNights)
	}
	if strings.TrimSpace(a.NASPath) != "" && !strings.HasPrefix(a.NASPath, `\\`) {
		return fmt.Errorf(`setup: nas_path %q must be a UNC path (\\host\share)`, a.NASPath)
	}
	if a.NASMaxHours < 0 || a.NASMaxHours > 23 {
		return fmt.Errorf("setup: nas_max_hours %d must be between 1 and 23 (0 for the default)", a.NASMaxHours)
	}
	if a.NASRetentionDays != 0 && (a.NASRetentionDays < 7 || a.NASRetentionDays > 3650) {
		return fmt.Errorf("setup: nas_retention_days %d must be between 7 and 3650 (0 for the default)", a.NASRetentionDays)
	}
	return nil
}

// validateSecrets applies the secrets store's and set-password's rules to the secret values, so a bad value
// stops the install before anything is written. No error text contains a secret value.
func (a Answers) validateSecrets() error {
	if a.GCSKeyJSON != "" && a.GCSKeyFile != "" {
		return errors.New("setup: the answers have both gcs_key_json and gcs_key_file. Give only one.")
	}
	if a.GCSKeyFile != "" && !filepath.IsAbs(a.GCSKeyFile) {
		return fmt.Errorf("setup: gcs_key_file %q must be an absolute path", a.GCSKeyFile)
	}
	if a.GCSKeyJSON != "" {
		if _, err := secrets.ValidateGCSKey([]byte(a.GCSKeyJSON)); err != nil {
			return fmt.Errorf("setup: gcs_key_json: %w", err)
		}
	}
	if a.SMTPPassword != "" {
		if _, _, err := secrets.NormalizeSMTPPassword(a.SMTPPassword); err != nil {
			return fmt.Errorf("setup: smtp_password: %w", err)
		}
	}
	if a.NASPassword != "" {
		if err := secrets.ValidateNASPassword(a.NASPassword); err != nil {
			return fmt.Errorf("setup: nas_password: %w", err)
		}
	}
	if a.AdminName != "" {
		if _, err := password.CheckUserName(a.AdminName); err != nil {
			return fmt.Errorf("setup: AAM Backup does not accept admin_name: %w", err)
		}
		if a.ViewerPassword != "" && password.NameKey(a.AdminName) == password.NameKey(store.DefaultUserName) {
			return errors.New(`setup: admin_name must not be "User" when the answers have viewer_password`)
		}
	}
	if a.AdminPassword != "" {
		if err := password.CheckNew(a.AdminPassword); err != nil {
			return fmt.Errorf("setup: AAM Backup does not accept admin_password: %w", err)
		}
	}
	if a.ViewerPassword != "" {
		if err := password.CheckNew(a.ViewerPassword); err != nil {
			return fmt.Errorf("setup: AAM Backup does not accept viewer_password: %w", err)
		}
		if a.ViewerPassword == a.AdminPassword {
			return errors.New("setup: admin_password and viewer_password must not be the same")
		}
	}
	return nil
}

// gcsKeyFileMax bounds the key file read (the stored key itself is limited to secrets.GCSKeyMaxBytes).
const gcsKeyFileMax = 4 * secrets.GCSKeyMaxBytes

// LoadKeyFile reads gcs_key_file into GCSKeyJSON and checks it with the secrets store's key rules. It does
// nothing when gcs_key_file is empty. The file is left where it is (the owner keeps their copy).
func (a *Answers) LoadKeyFile() error {
	if a.GCSKeyFile == "" {
		return nil
	}
	fi, err := os.Stat(a.GCSKeyFile)
	if err != nil {
		return fmt.Errorf("setup: gcs_key_file %q cannot be read: %w", a.GCSKeyFile, err)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("setup: gcs_key_file %q is not a file", a.GCSKeyFile)
	}
	if fi.Size() > gcsKeyFileMax {
		return fmt.Errorf("setup: gcs_key_file %q is too large for a key file", a.GCSKeyFile)
	}
	raw, err := os.ReadFile(a.GCSKeyFile)
	if err != nil {
		return fmt.Errorf("setup: gcs_key_file %q cannot be read: %w", a.GCSKeyFile, err)
	}
	if _, err := secrets.ValidateGCSKey(raw); err != nil {
		return fmt.Errorf("setup: gcs_key_file %q: %w", a.GCSKeyFile, err)
	}
	a.GCSKeyJSON = string(raw)
	return nil
}

// ParseAnswers parses answers JSON and checks each value's shape. Unknown keys are refused, so a misspelt key
// (a password under a wrong name, say) cannot be dropped silently. The keys a first install needs are not
// checked here (CheckFirstInstall), so an answers file may hold only the keys it changes (B1). It reads no
// file and changes nothing.
func ParseAnswers(raw []byte) (Answers, error) {
	var a Answers
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		return Answers{}, fmt.Errorf("setup: parse answers: %w", err)
	}
	if dec.More() {
		return Answers{}, errors.New("setup: parse answers: extra data after the JSON object")
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return Answers{}, fmt.Errorf("setup: parse answers: %w", err)
	}
	a.present = make(map[string]bool, len(keys))
	for k, v := range keys {
		if string(bytes.TrimSpace(v)) != "null" {
			a.present[strings.ToLower(k)] = true // encoding/json matches keys without regard to case
		}
	}
	// P314: the paths are taken in their one valid form, whatever slashes or quotes were typed or pasted.
	a.SourcePath = config.CleanSourcePath(a.SourcePath)
	a.NASPath = config.CleanNASPath(a.NASPath)
	a.CloudPrefix = config.CleanCloudPrefix(a.CloudPrefix)
	a.GCSKeyFile = config.CleanFilePath(a.GCSKeyFile)
	if err := a.validateShape(); err != nil {
		return Answers{}, err
	}
	return a, nil
}

// ReadAnswers reads the JSON answers file, then overwrites it with zeros, syncs, closes, and deletes it.
// It then parses and validates the answers and loads gcs_key_file, if given, into GCSKeyJSON.
func ReadAnswers(path string) (Answers, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Answers{}, err
	}
	// Destroy the answers file before doing anything else.
	if err := shredAndRemove(path, len(raw)); err != nil {
		return Answers{}, fmt.Errorf("setup: destroy answers file: %w", err)
	}
	a, err := ParseAnswers(raw)
	if err != nil {
		return Answers{}, err
	}
	if err := a.LoadKeyFile(); err != nil {
		return Answers{}, err
	}
	return a, nil
}

func shredAndRemove(path string, length int) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if length > 0 {
		zeros := make([]byte, length)
		_, _ = f.WriteAt(zeros, 0)
		_ = f.Sync()
	}
	_ = f.Close()
	return os.Remove(path)
}

// ToConfig is the configuration of a first install: the answers merged into config.Default(). An answers
// error that Apply reports is left to Validate, which the first install runs.
func (a Answers) ToConfig() config.Config {
	cfg, _ := a.Apply(config.Default())
	return cfg
}

// Apply merges the answers into base, the existing config.toml or config.Default() on a first install (B1).
// A key that is absent keeps base's value; a key that is given sets it. Empty strings and zero numbers keep
// the value too, except for the keys whose empty value is real (cloud_prefix, healthcheck_url, public_url,
// proxy, the nas_* text keys and nas_shutdown_after_backup): given empty, they clear it. A given empty
// nas_path removes the NAS. base is not changed. The result is not validated (config.Save does that); the
// error names answers that cannot be merged: nas_* values without a NAS, a wake-up address without its pair,
// a NAS password without a NAS user.
func (a Answers) Apply(base config.Config) (config.Config, error) {
	cfg := base
	if base.NAS != nil {
		n := *base.NAS
		cfg.NAS = &n
	}
	cfg.Notifications.Alerts = append([]string(nil), base.Notifications.Alerts...)
	cfg.Notifications.Reports = append([]string(nil), base.Notifications.Reports...)
	cfg.Notifications.Support = append([]string(nil), base.Notifications.Support...)
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = 1
	}
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	setClear := func(dst *string, key, v string) {
		if a.given(key, v != "") {
			*dst = v
		}
	}
	set(&cfg.FirmName, a.FirmName)
	set(&cfg.Source.Mode, a.SourceMode) // a first install without it: year folders (P213, config.Default)
	if a.SourcePath != "" {
		cfg.Source.Path = filepath.Clean(a.SourcePath)
	}
	set(&cfg.Cloud.Bucket, a.CloudBucket)
	setClear(&cfg.Cloud.Prefix, keyCloudPrefix, a.CloudPrefix)
	set(&cfg.Cloud.Schedule, a.CloudSchedule)
	if a.CloudMaxHours > 0 {
		cfg.Cloud.MaxHours = a.CloudMaxHours
	}
	set(&cfg.Notifications.SMTPHost, a.SMTPHost)
	if a.SMTPPort > 0 {
		cfg.Notifications.SMTPPort = a.SMTPPort
	}
	if a.SMTPUsername != "" {
		// Without a sender of its own, the sender follows the user when it was the user (or empty) before:
		// Gmail sends only as the logged-in account.
		if a.Sender == "" && (base.Notifications.Sender == "" ||
			strings.EqualFold(strings.TrimSpace(base.Notifications.Sender), strings.TrimSpace(base.Notifications.SMTPUsername))) {
			cfg.Notifications.Sender = a.SMTPUsername
		}
		cfg.Notifications.SMTPUsername = a.SMTPUsername
	}
	set(&cfg.Notifications.Sender, a.Sender)
	if a.Alerts != nil {
		cfg.Notifications.Alerts = append([]string{}, a.Alerts...)
	}
	if a.Reports != nil {
		cfg.Notifications.Reports = append([]string{}, a.Reports...)
	}
	setClear(&cfg.Notifications.HealthcheckURL, keyHealthcheck, a.HealthcheckURL)
	if a.TimeLimitNights > 0 {
		cfg.Notifications.TimeLimitNights = a.TimeLimitNights
	}
	set(&cfg.Dashboard.Listen, a.DashboardListen)
	setClear(&cfg.Dashboard.PublicURL, keyPublicURL, a.PublicURL)
	set(&cfg.NightWindow.Start, a.WindowStart)
	set(&cfg.NightWindow.End, a.WindowEnd)
	setClear(&cfg.Network.Proxy, keyProxy, a.Proxy)
	if a.given(keyWeeklyReport, a.WeeklyReport) {
		cfg.Jobs.WeeklyReport = a.WeeklyReport
	}
	if a.given(keyMonthlyReport, a.MonthlyReport) {
		cfg.Jobs.MonthlyReport = a.MonthlyReport
	}
	return cfg, a.applyNAS(&cfg)
}

// applyNAS merges the nas_* answers into cfg.NAS (see Apply).
func (a Answers) applyNAS(cfg *config.Config) error {
	if a.given(keyNASPath, a.NASPath != "") {
		if strings.TrimSpace(a.NASPath) == "" {
			cfg.NAS = nil
		} else {
			if cfg.NAS == nil {
				n := config.DefaultNAS()
				cfg.NAS = &n
			}
			cfg.NAS.Path = a.NASPath
		}
	}
	if cfg.NAS == nil {
		// Empty nas_* values clear nothing here; a value would be lost, so it is refused.
		if a.NASUsername != "" || a.NASPassword != "" || a.NASSchedule != "" || a.NASMaxHours != 0 || a.NASRetentionDays != 0 ||
			a.NASWakeMAC != "" || a.NASWakeBroadcast != "" || a.NASShutdownAfterBackup {
			return errors.New("setup: the answers have nas_ fields but no NAS (nas_path)")
		}
		return nil
	}
	n := cfg.NAS
	if a.given(keyNASUsername, a.NASUsername != "") {
		n.Username = a.NASUsername
	}
	if a.NASSchedule != "" {
		n.Schedule = a.NASSchedule
	}
	if a.NASMaxHours > 0 {
		n.MaxHours = a.NASMaxHours
	}
	if a.NASRetentionDays > 0 {
		n.VersionsRetentionDays = a.NASRetentionDays
	}
	if a.given(keyNASShutdown, a.NASShutdownAfterBackup) {
		n.ShutdownAfterBackup = a.NASShutdownAfterBackup
	}
	macGiven, bcGiven := a.given(keyNASWakeMAC, a.NASWakeMAC != ""), a.given(keyNASWakeBcast, a.NASWakeBroadcast != "")
	if macGiven || bcGiven {
		mac, bc := n.WOL.MAC, n.WOL.Broadcast
		if macGiven {
			mac = a.NASWakeMAC
		}
		if bcGiven {
			bc = a.NASWakeBroadcast
		}
		switch {
		case mac == "" && a.NASWakeBroadcast != "":
			return errors.New("setup: give both nas_wake_mac and nas_wake_broadcast, or neither")
		case mac == "": // wake-up is on only with a MAC; an empty one switches it off
			n.WOL = config.WOL{}
		case bc == "":
			return errors.New("setup: give both nas_wake_mac and nas_wake_broadcast, or neither")
		default:
			n.WOL = config.WOL{Enabled: true, MAC: mac, Broadcast: bc}
		}
	}
	if a.NASPassword != "" && n.Username == "" {
		return errors.New("setup: nas_password needs nas_username")
	}
	return nil
}

// DestLayout is what install knows of one destination for the source_mode check (#19).
type DestLayout struct {
	Where   string // shown in the message, for example "the NAS folder \nasackup"
	Stored  string // settings source_mode:<target>: the layout the destination was written in ("" = not stored)
	Adopted bool   // settings adopted_marker_id:<target> is set: the destination has been used
	Moved   bool   // the answers point the destination at another place (bucket and prefix, or NAS path)
}

// ModeSwitchRefusal is the #19 rule of an answers re-run (P260, AAM-DST-15): a source_mode change is refused
// while a destination that stays where it is holds the other layout. The layout is the stored one; an install
// upgraded from 2.0.3 has none stored until its first good night, so a destination that was used (adopted)
// counts as holding oldMode. A destination never used, or one the same answers move to a new place, does not
// block: the run-time guard then checks the new place when it is adopted. nil when the mode does not change.
func ModeSwitchRefusal(oldMode, newMode string, dests []DestLayout) error {
	if oldMode == newMode {
		return nil
	}
	for _, d := range dests {
		if d.Moved {
			continue
		}
		layout := d.Stored
		if layout == "" && d.Adopted {
			layout = oldMode
		}
		if _, ok := guard.LayoutGuard(layout, newMode); !ok {
			f, _ := faults.Lookup(faults.CodeDST15)
			return fmt.Errorf("%s Set source_mode to %q again. Or use a new, empty folder or prefix for %s in the same answers file (%s).",
				strings.ReplaceAll(f.What, "{dest}", capitalize(d.Where)), layout, d.Where, faults.CodeDST15)
		}
	}
	return nil
}

// capitalize puts the first letter of s in upper case (s starts a sentence of the fault text).
func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// ApplySecrets writes SMTPPassword, GCSKeyJSON and NASPassword from Answers into st.
func (a Answers) ApplySecrets(st *secrets.Store) error {
	if st == nil {
		return errors.New("setup: nil secrets store")
	}
	if a.SMTPPassword != "" {
		if _, err := st.Set(secrets.NameSMTPPassword, []byte(a.SMTPPassword)); err != nil {
			return err
		}
	}
	if a.GCSKeyJSON != "" {
		if _, err := st.Set(secrets.NameGCSKeyJSON, []byte(a.GCSKeyJSON)); err != nil {
			return err
		}
	}
	if a.NASPassword != "" {
		if _, err := st.Set(secrets.NameNASPassword, []byte(a.NASPassword)); err != nil {
			return err
		}
	}
	return nil
}
