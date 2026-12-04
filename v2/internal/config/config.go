// Package config owns config.toml structs, defaults, strict TOML decoding, and validation.
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"aam/internal/lab"
)

var (
	// ErrNotFound is returned when config.toml does not exist.
	ErrNotFound = errors.New("config: config.toml not found")
	// ErrSecretInConfig is the canonical message when a secret key appears in config.toml.
	ErrSecretInConfig = errors.New("a secret must not be in config.toml; use aam set-secret")
)

// Config is the root configuration structure for config.toml.
type Config struct {
	SchemaVersion int           `toml:"schema_version"`
	FirmName      string        `toml:"firm_name"`
	Source        Source        `toml:"source"`
	FY            FYConfig      `toml:"fy"`
	Cloud         Cloud         `toml:"cloud"`
	NAS           *NAS          `toml:"nas"`
	Guards        Guards        `toml:"guards"`
	Rclone        Rclone        `toml:"rclone"`
	Jobs          Jobs          `toml:"jobs"`
	Notifications Notifications `toml:"notifications"`
	Dashboard     Dashboard     `toml:"dashboard"`
}

// Source configures the local folder and mode ("fy" or "whole_drive").
type Source struct {
	Mode string `toml:"mode"`
	Path string `toml:"path"`
}

// FYConfig configures Indian financial year overlap and deadline dates.
type FYConfig struct {
	OverlapActivateOn MMDD `toml:"overlap_activate_on"`
	OldYearDeadline   MMDD `toml:"old_year_deadline"`
}

// Cloud configures the Google Cloud Storage backup leg.
type Cloud struct {
	Bucket   string `toml:"bucket"`
	Prefix   string `toml:"prefix"`
	Schedule string `toml:"schedule"`
	MaxHours int    `toml:"max_hours"`
	BWLimit  string `toml:"bwlimit"`
}

// NAS configures the optional Windows SMB NAS backup leg.
type NAS struct {
	Path                  string `toml:"path"`
	Username              string `toml:"username"`
	Schedule              string `toml:"schedule"`
	MaxHours              int    `toml:"max_hours"`
	BWLimit               string `toml:"bwlimit"`
	VersionsRetentionDays int    `toml:"versions_retention_days"`
	WOL                   WOL    `toml:"wol"`
	ShutdownAfterBackup   bool   `toml:"shutdown_after_backup"`
}

// WOL configures Wake-on-LAN for the NAS.
type WOL struct {
	Enabled   bool   `toml:"enabled"`
	MAC       string `toml:"mac"`
	Broadcast string `toml:"broadcast"`
}

// Guards configures deletion safety caps.
type Guards struct {
	MaxDeleteFiles      int64      `toml:"max_delete_files"`
	MaxDeletePercent    Hundredths `toml:"max_delete_percent"`
	MinDeleteFloorFiles int64      `toml:"min_delete_floor_files"`
}

// Rclone configures rclone stall detection.
type Rclone struct {
	NoOutputMinutes int `toml:"no_output_minutes"`
}

// Jobs configures audit and report schedules.
type Jobs struct {
	// WeeklyAudit is ignored and kept only so an older config.toml still loads. The weekly full check runs
	// inside the backup on check nights, on the backup's snapshot (P118, P120); weekly_audit is now only the
	// on-demand "Verify now", whose budget is AuditMaxHours. Validate warns when it is set.
	WeeklyAudit   string `toml:"weekly_audit"`
	AuditMaxHours int    `toml:"audit_max_hours"`
	WeeklyReport  bool   `toml:"weekly_report"`
	MonthlyReport bool   `toml:"monthly_report"`
}

// Notifications configures Gmail SMTP and recipient lists.
type Notifications struct {
	SMTPHost       string   `toml:"smtp_host"`
	SMTPPort       int      `toml:"smtp_port"`
	SMTPUsername   string   `toml:"smtp_username"`
	Sender         string   `toml:"sender"`
	Alerts         []string `toml:"alerts"`
	Reports        []string `toml:"reports"`
	HealthcheckURL string   `toml:"healthcheck_url"`
	// Support lists extra addresses (the vendor, "us" in P94) that also receive the watchdog's alerts, through
	// notify and through the watchdog's direct fallback mail. Optional; empty by default.
	Support []string `toml:"support,omitempty"`
}

// Dashboard configures the embedded HTTPS web dashboard.
type Dashboard struct {
	Listen    string `toml:"listen"`
	PublicURL string `toml:"public_url"`
}

// MMDD represents a calendar month-day ("MM-DD").
type MMDD struct {
	Month int
	Day   int
}

// String formats MMDD as "MM-DD".
func (m MMDD) String() string {
	return fmt.Sprintf("%02d-%02d", m.Month, m.Day)
}

// MarshalText encodes MMDD as "MM-DD" for TOML serialization.
func (m MMDD) MarshalText() ([]byte, error) {
	return []byte(m.String()), nil
}

// Hundredths represents a percentage * 100 as an exact integer (e.g. 12.5% = 1250).
type Hundredths int64

// Float returns the percentage as a float64.
func (h Hundredths) Float() float64 {
	return float64(h) / 100.0
}

// String formats Hundredths without trailing unnecessary zeros (e.g. "10", "12.5", "12.25").
func (h Hundredths) String() string {
	whole := h / 100
	frac := h % 100
	if frac < 0 {
		frac = -frac
	}
	if frac == 0 {
		return strconv.FormatInt(int64(whole), 10)
	}
	if frac%10 == 0 {
		return fmt.Sprintf("%d.%d", whole, frac/10)
	}
	return fmt.Sprintf("%d.%02d", whole, frac)
}

// MarshalTOML encodes Hundredths as a bare TOML number (e.g. 10, 12.5).
func (h Hundredths) MarshalTOML() ([]byte, error) {
	return []byte(h.String()), nil
}

// Severity classifies a config Problem as an error or a warning.
type Severity int

const (
	SevError Severity = iota
	SevWarning
)

// Problem describes one decode or validation issue.
type Problem struct {
	Key      string
	Line     int
	Severity Severity
	Code     string
	Msg      string
}

// Invalid is returned by Load and LoadAndValidate when one or more error-severity problems exist.
type Invalid struct {
	Problems []Problem
}

// Error formats the first problem with its key and line when available.
func (e *Invalid) Error() string {
	if len(e.Problems) == 0 {
		return "config: invalid"
	}
	p := e.Problems[0]
	if p.Key != "" && p.Line > 0 {
		return fmt.Sprintf("%s (line %d): %s", p.Key, p.Line, p.Msg)
	}
	if p.Key != "" {
		return fmt.Sprintf("%s: %s", p.Key, p.Msg)
	}
	if p.Line > 0 {
		return fmt.Sprintf("line %d: %s", p.Line, p.Msg)
	}
	return p.Msg
}

// Env supplies host-environment callbacks to Validate so unit tests remain pure.
type Env struct {
	PathExists func(p string) (bool, error)
	// IsDir reports whether an existing path is a folder (false for a file). Nil skips the check, so an Env built
	// for a test that only answers PathExists keeps working.
	IsDir      func(p string) (bool, error)
	LocalNames func() []string
	LocalIPs   func() []net.IP
}

// DefaultEnv returns an Env backed by the local OS.
func DefaultEnv() Env {
	return Env{
		PathExists: func(p string) (bool, error) {
			_, err := os.Stat(p)
			if err == nil {
				return true, nil
			}
			if os.IsNotExist(err) {
				return false, nil
			}
			return false, err
		},
		IsDir: func(p string) (bool, error) {
			fi, err := os.Stat(p)
			if err != nil {
				return false, err
			}
			return fi.IsDir(), nil
		},
		LocalNames: func() []string {
			names := []string{"localhost"}
			if h, err := os.Hostname(); err == nil && h != "" {
				names = append(names, strings.ToLower(h))
			}
			return names
		},
		LocalIPs: func() []net.IP {
			addrs, err := net.InterfaceAddrs()
			if err != nil {
				return nil
			}
			var ips []net.IP
			for _, a := range addrs {
				if ipnet, ok := a.(*net.IPNet); ok {
					ips = append(ips, ipnet.IP)
				}
			}
			return dropLabNASAddrs(ips)
		},
	}
}

// dropLabNASAddrs is the lab exception of the NAS-is-not-this-machine rule (nas.path host, AAM-DST-07),
// the same one app.labNASDeps makes for the target guard: in a lab build whose lab file has nas_local_ok,
// the TEST-NET-1 addresses (192.0.2.0/24) of the NAS stand-in, which sit on this machine, are not this
// machine's. Loopback, every other address and the computer name stay local. In a release build
// lab.Active is always nil, so ips is returned unchanged.
func dropLabNASAddrs(ips []net.IP) []net.IP {
	s := lab.Active()
	if s == nil || !s.NASLocalOK {
		return ips
	}
	out := ips[:0:0]
	for _, ip := range ips {
		if !lab.IsLabNASAddr(ip) {
			out = append(out, ip)
		}
	}
	return out
}
