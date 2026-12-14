package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

var secretKeyNames = map[string]bool{
	"password":      true,
	"smtp_password": true,
	"nas_password":  true,
	"gcs_key":       true,
	"gcs_key_json":  true,
	"session_key":   true,
}

type rawConfig struct {
	SchemaVersion *int64            `toml:"schema_version"`
	FirmName      *string           `toml:"firm_name"`
	Source        *rawSource        `toml:"source"`
	FY            *rawFY            `toml:"fy"`
	Cloud         *rawCloud         `toml:"cloud"`
	NAS           *rawNAS           `toml:"nas"`
	Guards        *rawGuards        `toml:"guards"`
	Rclone        *rawRclone        `toml:"rclone"`
	Jobs          *rawJobs          `toml:"jobs"`
	Notifications *rawNotifications `toml:"notifications"`
	Dashboard     *rawDashboard     `toml:"dashboard"`
	Window        *rawWindow        `toml:"window"`
	Network       *rawNetwork       `toml:"network"`
}

// rawWindow and rawNetwork are the 2.1 tables; both are optional and absent means the default.
type rawWindow struct {
	Start *string `toml:"start"`
	End   *string `toml:"end"`
}

type rawNetwork struct {
	Proxy *string `toml:"proxy"`
}

type rawSource struct {
	Mode *string `toml:"mode"`
	Path *string `toml:"path"`
}

type rawFY struct {
	OverlapActivateOn *string `toml:"overlap_activate_on"`
	OldYearDeadline   *string `toml:"old_year_deadline"`
}

type rawCloud struct {
	Bucket   *string `toml:"bucket"`
	Prefix   *string `toml:"prefix"`
	Schedule *string `toml:"schedule"`
	MaxHours *int64  `toml:"max_hours"`
	BWLimit  *string `toml:"bwlimit"`
	// SeedBWLimit is still accepted so an older aam.toml loads (strict decoding), but it is ignored:
	// the first-upload seed limit is gone (P58, ARCHITECTURE s15). Saving drops the key.
	SeedBWLimit *string `toml:"seed_bwlimit"`
}

type rawNAS struct {
	Path                  *string `toml:"path"`
	Username              *string `toml:"username"`
	Schedule              *string `toml:"schedule"`
	MaxHours              *int64  `toml:"max_hours"`
	BWLimit               *string `toml:"bwlimit"`
	VersionsRetentionDays *int64  `toml:"versions_retention_days"`
	WOL                   *rawWOL `toml:"wol"`
	ShutdownAfterBackup   *bool   `toml:"shutdown_after_backup"`
}

type rawWOL struct {
	Enabled   *bool   `toml:"enabled"`
	MAC       *string `toml:"mac"`
	Broadcast *string `toml:"broadcast"`
}

type rawGuards struct {
	MaxDeleteFiles      *int64 `toml:"max_delete_files"`
	MaxDeletePercent    any    `toml:"max_delete_percent"`
	MinDeleteFloorFiles *int64 `toml:"min_delete_floor_files"`
}

type rawRclone struct {
	NoOutputMinutes *int64 `toml:"no_output_minutes"`
}

type rawJobs struct {
	WeeklyAudit   *string `toml:"weekly_audit"`
	AuditMaxHours *int64  `toml:"audit_max_hours"`
	WeeklyReport  *bool   `toml:"weekly_report"`
	MonthlyReport *bool   `toml:"monthly_report"`
}

type rawNotifications struct {
	SMTPHost       *string   `toml:"smtp_host"`
	SMTPPort       *int64    `toml:"smtp_port"`
	SMTPUsername   *string   `toml:"smtp_username"`
	Sender         *string   `toml:"sender"`
	Alerts         *[]string `toml:"alerts"`
	Reports        *[]string `toml:"reports"`
	HealthcheckURL *string   `toml:"healthcheck_url"`
	Support        *[]string `toml:"support"`
	// TimeLimitNights is a 2.1 key; absent means the default (3).
	TimeLimitNights *int64 `toml:"time_limit_nights"`
}

type rawDashboard struct {
	Listen    *string `toml:"listen"`
	PublicURL *string `toml:"public_url"`
}

// Load reads and strictly decodes config.toml, filling absent optional keys with Default().
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}

	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		data = data[3:]
	} else if bytes.HasPrefix(data, []byte{0xFF, 0xFE}) || bytes.HasPrefix(data, []byte{0xFE, 0xFF}) {
		return nil, &Invalid{Problems: []Problem{{
			Severity: SevError,
			Code:     "syntax",
			Msg:      "config.toml must be saved as UTF-8",
		}}}
	}

	var raw rawConfig
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return nil, decodeErrToInvalid(err)
	}

	cfg := Default()
	var probs []Problem

	if raw.SchemaVersion == nil {
		probs = append(probs, requiredProb("schema_version"))
	} else {
		cfg.SchemaVersion = int(*raw.SchemaVersion)
	}
	if raw.FirmName == nil {
		probs = append(probs, requiredProb("firm_name"))
	} else {
		cfg.FirmName = *raw.FirmName
	}

	if raw.Source == nil {
		probs = append(probs, requiredProb("source.path"))
	} else {
		// source.mode is optional: year folders ("fy") when it is absent (P213).
		if raw.Source.Mode != nil {
			cfg.Source.Mode = *raw.Source.Mode
		}
		if raw.Source.Path == nil {
			probs = append(probs, requiredProb("source.path"))
		} else {
			cfg.Source.Path = *raw.Source.Path
		}
	}

	if raw.FY != nil {
		if raw.FY.OverlapActivateOn != nil {
			if m, err := parseMMDD(*raw.FY.OverlapActivateOn); err != nil {
				probs = append(probs, Problem{Key: "fy.overlap_activate_on", Severity: SevError, Code: "format", Msg: err.Error()})
			} else {
				cfg.FY.OverlapActivateOn = m
			}
		}
		if raw.FY.OldYearDeadline != nil {
			if m, err := parseMMDD(*raw.FY.OldYearDeadline); err != nil {
				probs = append(probs, Problem{Key: "fy.old_year_deadline", Severity: SevError, Code: "format", Msg: err.Error()})
			} else {
				cfg.FY.OldYearDeadline = m
			}
		}
	}

	if raw.Cloud == nil {
		probs = append(probs, requiredProb("cloud.bucket"))
	} else {
		if raw.Cloud.Bucket == nil {
			probs = append(probs, requiredProb("cloud.bucket"))
		} else {
			cfg.Cloud.Bucket = *raw.Cloud.Bucket
		}
		if raw.Cloud.Prefix != nil {
			cfg.Cloud.Prefix = *raw.Cloud.Prefix
		}
		if raw.Cloud.Schedule != nil {
			cfg.Cloud.Schedule = *raw.Cloud.Schedule
		}
		if raw.Cloud.MaxHours != nil {
			cfg.Cloud.MaxHours = int(*raw.Cloud.MaxHours)
		}
		if raw.Cloud.BWLimit != nil {
			cfg.Cloud.BWLimit = *raw.Cloud.BWLimit
		}
	}

	if raw.NAS != nil {
		n := defaultNAS()
		if raw.NAS.Path == nil {
			probs = append(probs, requiredProb("nas.path"))
		} else {
			n.Path = *raw.NAS.Path
		}
		if raw.NAS.Username != nil {
			n.Username = *raw.NAS.Username
		}
		if raw.NAS.Schedule != nil {
			n.Schedule = *raw.NAS.Schedule
		}
		if raw.NAS.MaxHours != nil {
			n.MaxHours = int(*raw.NAS.MaxHours)
		}
		if raw.NAS.BWLimit != nil {
			n.BWLimit = *raw.NAS.BWLimit
		}
		if raw.NAS.VersionsRetentionDays != nil {
			n.VersionsRetentionDays = int(*raw.NAS.VersionsRetentionDays)
		}
		if raw.NAS.WOL != nil {
			if raw.NAS.WOL.Enabled != nil {
				n.WOL.Enabled = *raw.NAS.WOL.Enabled
			}
			if raw.NAS.WOL.MAC != nil {
				n.WOL.MAC = *raw.NAS.WOL.MAC
			}
			if raw.NAS.WOL.Broadcast != nil {
				n.WOL.Broadcast = *raw.NAS.WOL.Broadcast
			}
		}
		if raw.NAS.ShutdownAfterBackup != nil {
			n.ShutdownAfterBackup = *raw.NAS.ShutdownAfterBackup
		}
		cfg.NAS = &n
	}

	if raw.Guards != nil {
		if raw.Guards.MaxDeleteFiles != nil {
			cfg.Guards.MaxDeleteFiles = *raw.Guards.MaxDeleteFiles
		}
		if raw.Guards.MaxDeletePercent != nil {
			h, err := parseHundredths(raw.Guards.MaxDeletePercent)
			if err != nil {
				probs = append(probs, Problem{Key: "guards.max_delete_percent", Severity: SevError, Code: "format", Msg: err.Error()})
			} else {
				cfg.Guards.MaxDeletePercent = h
			}
		}
		if raw.Guards.MinDeleteFloorFiles != nil {
			cfg.Guards.MinDeleteFloorFiles = *raw.Guards.MinDeleteFloorFiles
		}
	}

	if raw.Rclone != nil && raw.Rclone.NoOutputMinutes != nil {
		cfg.Rclone.NoOutputMinutes = int(*raw.Rclone.NoOutputMinutes)
	}

	if raw.Jobs != nil {
		if raw.Jobs.WeeklyAudit != nil {
			cfg.Jobs.WeeklyAudit = *raw.Jobs.WeeklyAudit
		}
		if raw.Jobs.AuditMaxHours != nil {
			cfg.Jobs.AuditMaxHours = int(*raw.Jobs.AuditMaxHours)
		}
		if raw.Jobs.WeeklyReport != nil {
			cfg.Jobs.WeeklyReport = *raw.Jobs.WeeklyReport
		}
		if raw.Jobs.MonthlyReport != nil {
			cfg.Jobs.MonthlyReport = *raw.Jobs.MonthlyReport
		}
	}

	if raw.Notifications == nil {
		probs = append(probs, requiredProb("notifications.smtp_username"), requiredProb("notifications.sender"))
	} else {
		if raw.Notifications.SMTPHost != nil {
			cfg.Notifications.SMTPHost = *raw.Notifications.SMTPHost
		}
		if raw.Notifications.SMTPPort != nil {
			cfg.Notifications.SMTPPort = int(*raw.Notifications.SMTPPort)
		}
		if raw.Notifications.SMTPUsername == nil {
			probs = append(probs, requiredProb("notifications.smtp_username"))
		} else {
			cfg.Notifications.SMTPUsername = *raw.Notifications.SMTPUsername
		}
		if raw.Notifications.Sender == nil {
			probs = append(probs, requiredProb("notifications.sender"))
		} else {
			cfg.Notifications.Sender = *raw.Notifications.Sender
		}
		if raw.Notifications.Alerts != nil {
			cfg.Notifications.Alerts = *raw.Notifications.Alerts
		}
		if raw.Notifications.Reports != nil {
			cfg.Notifications.Reports = *raw.Notifications.Reports
		}
		if raw.Notifications.HealthcheckURL != nil {
			cfg.Notifications.HealthcheckURL = *raw.Notifications.HealthcheckURL
		}
		if raw.Notifications.Support != nil {
			cfg.Notifications.Support = *raw.Notifications.Support
		}
		if raw.Notifications.TimeLimitNights != nil {
			cfg.Notifications.TimeLimitNights = int(*raw.Notifications.TimeLimitNights)
		}
	}

	if raw.Dashboard != nil {
		if raw.Dashboard.Listen != nil {
			cfg.Dashboard.Listen = *raw.Dashboard.Listen
		}
		if raw.Dashboard.PublicURL != nil {
			cfg.Dashboard.PublicURL = *raw.Dashboard.PublicURL
		}
	}

	if raw.Window != nil {
		if raw.Window.Start != nil {
			cfg.NightWindow.Start = *raw.Window.Start
		}
		if raw.Window.End != nil {
			cfg.NightWindow.End = *raw.Window.End
		}
	}

	if raw.Network != nil && raw.Network.Proxy != nil {
		cfg.Network.Proxy = *raw.Network.Proxy
	}

	if len(probs) > 0 {
		return nil, &Invalid{Problems: probs}
	}
	return &cfg, nil
}

func requiredProb(key string) Problem {
	return Problem{
		Key:      key,
		Severity: SevError,
		Code:     "required",
		Msg:      key + " is required",
	}
}

func decodeErrToInvalid(err error) *Invalid {
	var sme *toml.StrictMissingError
	if errors.As(err, &sme) {
		var secrets, unknowns []Problem
		for _, e := range sme.Errors {
			parts := e.Key()
			fullKey := strings.Join(parts, ".")
			row, _ := e.Position()
			last := ""
			if len(parts) > 0 {
				last = strings.ToLower(parts[len(parts)-1])
			}
			if secretKeyNames[last] {
				secrets = append(secrets, Problem{
					Key:      fullKey,
					Line:     row,
					Severity: SevError,
					Code:     "secret_in_config",
					Msg:      fmt.Sprintf("%s (key %s)", ErrSecretInConfig.Error(), fullKey),
				})
			} else {
				unknowns = append(unknowns, Problem{
					Key:      fullKey,
					Line:     row,
					Severity: SevError,
					Code:     "unknown_key",
					Msg:      "unknown setting " + fullKey,
				})
			}
		}
		return &Invalid{Problems: append(secrets, unknowns...)}
	}

	var de *toml.DecodeError
	if errors.As(err, &de) {
		row, _ := de.Position()
		code := "syntax"
		if strings.Contains(de.Error(), "cannot decode") || strings.Contains(de.Error(), "cannot unmarshal") {
			code = "type"
		}
		return &Invalid{Problems: []Problem{{
			Key:      strings.Join(de.Key(), "."),
			Line:     row,
			Severity: SevError,
			Code:     code,
			Msg:      de.Error(),
		}}}
	}

	return &Invalid{Problems: []Problem{{
		Severity: SevError,
		Code:     "syntax",
		Msg:      err.Error(),
	}}}
}

var mmddRe = regexp.MustCompile(`^[0-9]{2}-[0-9]{2}$`)
var daysInMonth = [13]int{0, 31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}

func parseMMDD(s string) (MMDD, error) {
	if !mmddRe.MatchString(s) {
		return MMDD{}, fmt.Errorf("expected MM-DD format, got %q", s)
	}
	m, _ := strconv.Atoi(s[:2])
	d, _ := strconv.Atoi(s[3:])
	if m < 1 || m > 12 || d < 1 || d > daysInMonth[m] {
		return MMDD{}, fmt.Errorf("invalid calendar date %q (Feb 29 not allowed)", s)
	}
	return MMDD{Month: m, Day: d}, nil
}

func parseHundredths(v any) (Hundredths, error) {
	switch x := v.(type) {
	case int64:
		// Range-check before multiplying: x*100 wraps modulo 2^64 (review C3).
		if x < 0 || x > 100 {
			return 0, fmt.Errorf("guards.max_delete_percent must be between 0 and 100")
		}
		return Hundredths(x * 100), nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, fmt.Errorf("invalid number")
		}
		if x < 0 || x > 100 {
			return 0, fmt.Errorf("guards.max_delete_percent must be between 0 and 100")
		}
		h := math.Round(x * 100)
		if math.Abs(x*100-h) > 1e-6 {
			return 0, fmt.Errorf("guards.max_delete_percent must have at most 2 decimals")
		}
		return Hundredths(int64(h)), nil
	default:
		return 0, fmt.Errorf("guards.max_delete_percent must be a number")
	}
}

// FileFingerprint returns the SHA-256 (hex) and the change time of the config file, for the start-up log line.
// A hand edit of config.toml shows as a changed hash. The error is returned for the caller to log.
func FileFingerprint(path string) (sum string, mtime time.Time, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", time.Time{}, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", time.Time{}, err
	}
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:]), fi.ModTime(), nil
}
