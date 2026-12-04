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
	"aam/internal/password"
	"aam/internal/secrets"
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

	// Dashboard passwords, plain values like smtp_password. Install stores only their hashes (settings
	// admin_hash and viewer_hash, as `aam set-password` does); the values are never written to config.toml,
	// a log or the report. Both are optional; the viewer login exists only when viewer_password is set.
	AdminPassword  string `json:"admin_password"`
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
}

// Validate checks the answers' own shape. The full rules (UNC form, schedule grammar, MAC form, NAS not
// this machine) are config.Validate's, applied when ToConfig's result is saved.
func (a Answers) Validate() error {
	if strings.TrimSpace(a.FirmName) == "" || strings.TrimSpace(a.SourcePath) == "" || strings.TrimSpace(a.CloudBucket) == "" {
		return errors.New("setup: answers missing required fields (firm_name, source_path, cloud_bucket)")
	}
	if err := a.validateSecrets(); err != nil {
		return err
	}
	if a.CloudMaxHours < 0 || a.CloudMaxHours > 23 {
		return fmt.Errorf("setup: cloud_max_hours %d must be between 1 and 23 (0 for the default)", a.CloudMaxHours)
	}
	if strings.TrimSpace(a.NASPath) == "" {
		if a.NASUsername != "" || a.NASPassword != "" || a.NASSchedule != "" || a.NASMaxHours != 0 || a.NASRetentionDays != 0 ||
			a.NASWakeMAC != "" || a.NASWakeBroadcast != "" || a.NASShutdownAfterBackup {
			return errors.New("setup: answers set nas_* fields but no nas_path")
		}
		return nil
	}
	if !strings.HasPrefix(a.NASPath, `\\`) {
		return fmt.Errorf(`setup: nas_path %q must be a UNC path (\\host\share)`, a.NASPath)
	}
	if a.NASMaxHours < 0 || a.NASMaxHours > 23 {
		return fmt.Errorf("setup: nas_max_hours %d must be between 1 and 23 (0 for the default)", a.NASMaxHours)
	}
	if a.NASRetentionDays != 0 && (a.NASRetentionDays < 7 || a.NASRetentionDays > 3650) {
		return fmt.Errorf("setup: nas_retention_days %d must be between 7 and 3650 (0 for the default)", a.NASRetentionDays)
	}
	if (a.NASWakeMAC == "") != (a.NASWakeBroadcast == "") {
		return errors.New("setup: nas_wake_mac and nas_wake_broadcast go together")
	}
	if a.NASPassword != "" && a.NASUsername == "" {
		return errors.New("setup: nas_password without nas_username")
	}
	return nil
}

// validateSecrets applies the secrets store's and set-password's rules to the secret values, so a bad value
// stops the install before anything is written. No error text contains a secret value.
func (a Answers) validateSecrets() error {
	if a.GCSKeyJSON != "" && a.GCSKeyFile != "" {
		return errors.New("setup: answers set both gcs_key_json and gcs_key_file; give only one")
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
	if a.AdminPassword != "" {
		if err := password.CheckNew(a.AdminPassword); err != nil {
			return fmt.Errorf("setup: admin_password is not accepted: %w", err)
		}
	}
	if a.ViewerPassword != "" {
		if err := password.CheckNew(a.ViewerPassword); err != nil {
			return fmt.Errorf("setup: viewer_password is not accepted: %w", err)
		}
		if a.ViewerPassword == a.AdminPassword {
			return errors.New("setup: admin_password and viewer_password must be different")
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

// ParseAnswers parses and validates answers JSON. Unknown keys are refused, so a misspelt key (a password
// under a wrong name, say) cannot be dropped silently. It reads no file and changes nothing.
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
	if err := a.Validate(); err != nil {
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

// ToConfig builds a validated Config from Answers.
func (a Answers) ToConfig() config.Config {
	cfg := config.Default()
	cfg.SchemaVersion = 1
	cfg.FirmName = a.FirmName
	if a.SourceMode != "" {
		cfg.Source.Mode = a.SourceMode // otherwise config.Default: year folders (P213)
	}
	cfg.Source.Path = filepath.Clean(a.SourcePath)
	cfg.Cloud.Bucket = a.CloudBucket
	cfg.Cloud.Prefix = a.CloudPrefix
	if a.CloudSchedule != "" {
		cfg.Cloud.Schedule = a.CloudSchedule
	}
	if a.CloudMaxHours > 0 {
		cfg.Cloud.MaxHours = a.CloudMaxHours
	}
	if a.SMTPHost != "" {
		cfg.Notifications.SMTPHost = a.SMTPHost
	}
	if a.SMTPPort > 0 {
		cfg.Notifications.SMTPPort = a.SMTPPort
	}
	cfg.Notifications.SMTPUsername = a.SMTPUsername
	if a.Sender != "" {
		cfg.Notifications.Sender = a.Sender
	} else {
		cfg.Notifications.Sender = a.SMTPUsername
	}
	cfg.Notifications.Alerts = append([]string(nil), a.Alerts...)
	cfg.Notifications.Reports = append([]string(nil), a.Reports...)
	cfg.Notifications.HealthcheckURL = a.HealthcheckURL
	if a.DashboardListen != "" {
		cfg.Dashboard.Listen = a.DashboardListen
	}
	cfg.Dashboard.PublicURL = a.PublicURL
	if strings.TrimSpace(a.NASPath) != "" {
		n := config.DefaultNAS()
		n.Path = a.NASPath
		n.Username = a.NASUsername
		n.ShutdownAfterBackup = a.NASShutdownAfterBackup
		if a.NASSchedule != "" {
			n.Schedule = a.NASSchedule
		}
		if a.NASMaxHours > 0 {
			n.MaxHours = a.NASMaxHours
		}
		if a.NASRetentionDays > 0 {
			n.VersionsRetentionDays = a.NASRetentionDays
		}
		if a.NASWakeMAC != "" {
			n.WOL = config.WOL{Enabled: true, MAC: a.NASWakeMAC, Broadcast: a.NASWakeBroadcast}
		}
		cfg.NAS = &n
	}
	return cfg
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
