package config

import (
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"aam/internal/core/schedule"
)

var (
	driveAbsRe   = regexp.MustCompile(`^[A-Za-z]:\\`)
	bucketCharRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,61}[a-z0-9]$`)
	dottedQuadRe = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{1,3}){3}$`)
	uncRe        = regexp.MustCompile(`^\\\\[^\\/]+\\[^\\/]+(\\[^\\/]+)*$`)
	nasUserPlain = regexp.MustCompile(`^[^\\@/:*?"<>|]+$`)
	nasUserDom   = regexp.MustCompile(`^[^\\]+\\[^\\]+$`)
	macColonRe   = regexp.MustCompile(`^[0-9A-Fa-f]{2}(:[0-9A-Fa-f]{2}){5}$`)
	macDashRe    = regexp.MustCompile(`^[0-9A-Fa-f]{2}(-[0-9A-Fa-f]{2}){5}$`)
	hostRe       = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,62})(\.[A-Za-z0-9]([A-Za-z0-9-]{0,62}))*$`)
	schedDaily   = regexp.MustCompile(`^daily [0-2][0-9]:[0-5][0-9]$`)
	schedWeekly  = regexp.MustCompile(`^weekly (mon|tue|wed|thu|fri|sat|sun) [0-2][0-9]:[0-5][0-9]$`)
	schedMonthly = regexp.MustCompile(`^monthly ([1-9]|1[0-9]|2[0-8]) [0-2][0-9]:[0-5][0-9]$`)
)

// Validate checks all field bounds, formats, cross-field rules, and warnings without short-circuiting.
func Validate(c *Config, env Env) []Problem {
	var probs []Problem
	addErr := func(key, code, msg string) {
		probs = append(probs, Problem{Key: key, Severity: SevError, Code: code, Msg: msg})
	}
	addWarn := func(key, code, msg string) {
		probs = append(probs, Problem{Key: key, Severity: SevWarning, Code: code, Msg: msg})
	}

	// 1. schema_version
	if c.SchemaVersion != 1 {
		addErr("schema_version", "bound", "schema_version must be 1")
	}

	// 2. firm_name: 1..80 runes, no control chars
	firmRunes := []rune(c.FirmName)
	if len(firmRunes) < 1 || len(firmRunes) > 80 {
		addErr("firm_name", "bound", "firm_name must be between 1 and 80 characters")
	} else if hasControlChar(c.FirmName) {
		addErr("firm_name", "format", "firm_name must not contain control characters")
	}

	// 3. source.mode
	if c.Source.Mode != "fy" && c.Source.Mode != "whole_drive" {
		addErr("source.mode", "format", "source.mode must be 'fy' or 'whole_drive'")
	}

	// 4. source.path
	if !validSourcePath(c.Source.Path) {
		addErr("source.path", "format", "source.path must be an absolute Windows drive path without '/', '..', or trailing '\\' (except X:\\)")
	}

	// 5. fy MMDD ranges
	if !inOverlapRange(c.FY.OverlapActivateOn) {
		addErr("fy.overlap_activate_on", "bound", "fy.overlap_activate_on must be in 10-01..12-31 or 01-01..03-31")
	}
	if !inDeadlineRange(c.FY.OldYearDeadline) {
		addErr("fy.old_year_deadline", "bound", "fy.old_year_deadline must be in 04-02..06-30")
	}

	// 6. cloud.bucket
	if !validBucket(c.Cloud.Bucket) {
		addErr("cloud.bucket", "format", "cloud.bucket must be 3..63 lowercase GCS bucket characters without '..' or IP form")
	}

	// 7. cloud.prefix
	if !validPrefix(c.Cloud.Prefix) {
		addErr("cloud.prefix", "format", "cloud.prefix must be <= 200 chars with no leading/trailing '/', no '\\', no '..', and no control chars")
	}

	// 8. cloud.schedule & 9. cloud.max_hours
	if !validScheduleGrammar(c.Cloud.Schedule) {
		addErr("cloud.schedule", "format", "cloud.schedule must match 'daily HH:MM', 'weekly <day> HH:MM', 'monthly <1..28> HH:MM', 'manual' or 'off'")
	}
	if c.Cloud.MaxHours < 1 || c.Cloud.MaxHours > 23 {
		addErr("cloud.max_hours", "bound", "cloud.max_hours must be between 1 and 23")
	}

	// 10. cloud bwlimits
	if err := CheckBWLimit(c.Cloud.BWLimit); err != nil {
		addErr("cloud.bwlimit", "format", err.Error())
	}

	// 11-14. NAS rules
	if c.NAS != nil {
		if !validUNC(c.NAS.Path) {
			addErr("nas.path", "format", "nas.path must be a UNC path \\\\host\\share[\\folder] without '..' or trailing '\\'")
		}
		if !validNASUser(c.NAS.Username) {
			addErr("nas.username", "format", "nas.username must be empty, user, DOMAIN\\user, or HOST\\user (<= 104 chars)")
		}
		if !validScheduleGrammar(c.NAS.Schedule) {
			addErr("nas.schedule", "format", "nas.schedule must match 'daily HH:MM', 'weekly <day> HH:MM', 'monthly <1..28> HH:MM', 'manual' or 'off'")
		}
		if c.NAS.MaxHours < 1 || c.NAS.MaxHours > 23 {
			addErr("nas.max_hours", "bound", "nas.max_hours must be between 1 and 23")
		}
		if err := CheckBWLimit(c.NAS.BWLimit); err != nil {
			addErr("nas.bwlimit", "format", err.Error())
		}
		if c.NAS.VersionsRetentionDays < 7 || c.NAS.VersionsRetentionDays > 3650 {
			addErr("nas.versions_retention_days", "bound", "nas.versions_retention_days must be between 7 and 3650")
		}
		if c.NAS.WOL.Enabled {
			if !validMAC(c.NAS.WOL.MAC) {
				addErr("nas.wol.mac", "format", "nas.wol.mac must be a valid non-zero, non-broadcast MAC address")
			}
			ip := net.ParseIP(c.NAS.WOL.Broadcast)
			if ip == nil || ip.To4() == nil {
				addErr("nas.wol.broadcast", "format", "nas.wol.broadcast must be an IPv4 address")
			}
		}
	}

	// Guards bounds
	if c.Guards.MaxDeleteFiles < 0 || c.Guards.MaxDeleteFiles > 100000000 {
		addErr("guards.max_delete_files", "bound", "guards.max_delete_files must be between 0 and 100000000")
	}
	if c.Guards.MaxDeletePercent < 0 || c.Guards.MaxDeletePercent > 10000 {
		addErr("guards.max_delete_percent", "bound", "guards.max_delete_percent must be between 0 and 100")
	}
	if c.Guards.MinDeleteFloorFiles < 0 || c.Guards.MinDeleteFloorFiles > 100000 {
		addErr("guards.min_delete_floor_files", "bound", "guards.min_delete_floor_files must be between 0 and 100000")
	}

	// Rclone bounds
	if c.Rclone.NoOutputMinutes < 10 || c.Rclone.NoOutputMinutes > 240 {
		addErr("rclone.no_output_minutes", "bound", "rclone.no_output_minutes must be between 10 and 240")
	}

	// Jobs
	// jobs.weekly_audit is no longer a schedule (P118, P120): any value loads, and a set value is only a warning.
	if c.Jobs.WeeklyAudit != "" {
		addWarn("jobs.weekly_audit", "ignored", "jobs.weekly_audit is ignored: the weekly full check now runs inside the backup on check nights (NAS Saturday, cloud Sunday); Verify now runs a check on demand. Remove the key.")
	}
	if c.Jobs.AuditMaxHours < 1 || c.Jobs.AuditMaxHours > 23 {
		addErr("jobs.audit_max_hours", "bound", "jobs.audit_max_hours must be between 1 and 23")
	}

	// Notifications
	if !validHostOrIP(c.Notifications.SMTPHost) {
		addErr("notifications.smtp_host", "format", "notifications.smtp_host must be a valid hostname or IP")
	}
	if c.Notifications.SMTPPort < 1 || c.Notifications.SMTPPort > 65535 || c.Notifications.SMTPPort == 465 {
		addErr("notifications.smtp_port", "bound", "notifications.smtp_port must be between 1 and 65535 (not 465)")
	}
	if !validPlainEmail(c.Notifications.SMTPUsername) {
		addErr("notifications.smtp_username", "format", "notifications.smtp_username must be a plain email address")
	}
	if !validPlainEmail(c.Notifications.Sender) {
		addErr("notifications.sender", "format", "notifications.sender must be a plain email address")
	}
	checkEmailList := func(key string, list []string) {
		if len(list) > 20 {
			addErr(key, "bound", key+" must have at most 20 entries")
		}
		seen := make(map[string]bool, len(list))
		for _, a := range list {
			if !validPlainEmail(a) {
				addErr(key, "format", key+" contains invalid email address "+a)
				continue
			}
			low := strings.ToLower(strings.TrimSpace(a))
			if seen[low] {
				addErr(key, "format", key+" contains duplicate address "+a)
			}
			seen[low] = true
		}
	}
	checkEmailList("notifications.alerts", c.Notifications.Alerts)
	checkEmailList("notifications.reports", c.Notifications.Reports)
	checkEmailList("notifications.support", c.Notifications.Support)
	if !validOptionalHTTPSURL(c.Notifications.HealthcheckURL, true) {
		addErr("notifications.healthcheck_url", "format", "notifications.healthcheck_url must be empty or an https:// URL without userinfo or fragment")
	}

	// Dashboard
	if !validListenAddr(c.Dashboard.Listen) {
		addErr("dashboard.listen", "format", "dashboard.listen must be host:port with port 1..65535")
	}
	if !validPublicURL(c.Dashboard.PublicURL) {
		addErr("dashboard.public_url", "format", "dashboard.public_url must be empty or an https:// URL without path, query, or fragment")
	}

	// Cross-field rules
	if validPlainEmail(c.Notifications.SMTPUsername) && validPlainEmail(c.Notifications.Sender) {
		if !strings.EqualFold(strings.TrimSpace(c.Notifications.Sender), strings.TrimSpace(c.Notifications.SMTPUsername)) {
			addErr("notifications.sender", "cross", "Gmail sends only as the logged-in account: sender must equal smtp_username")
		}
	}
	if len(c.Notifications.Alerts) == 0 && len(c.Notifications.Reports) == 0 {
		addErr("notifications.alerts", "cross", "notifications.alerts and notifications.reports cannot both be empty")
	}
	if c.NAS != nil {
		if host := uncHost(c.NAS.Path); host != "" {
			if isLocalHost(host, env) {
				addErr("nas.path", "cross", "nas.path host must not be this machine")
			}
		}
		if c.Source.Mode == "whole_drive" && validUNC(c.NAS.Path) {
			trimmed := strings.TrimPrefix(c.NAS.Path, `\\`)
			if len(strings.Split(trimmed, `\`)) < 3 {
				addErr("nas.path", "cross", "in whole_drive mode nas.path must include at least one folder below the share")
			}
		}
	}

	// Warnings
	if env.PathExists != nil {
		ok, err := env.PathExists(c.Source.Path)
		if err != nil {
			addWarn("source.path", "path_missing", fmt.Sprintf("source.path check failed: %v", err))
		} else if !ok {
			addWarn("source.path", "path_missing", "source.path does not exist now")
		} else if env.IsDir != nil {
			// A path that exists but is a file is a typo, not a drive that is not mounted yet. It is a warning
			// here like a missing folder (P251: the service still starts); the dashboard refuses to save it.
			if dir, err := env.IsDir(c.Source.Path); err == nil && !dir {
				addWarn("source.path", "path_not_folder", "source.path is a file, not a folder")
			}
		}
	}
	if c.NAS != nil && c.NAS.ShutdownAfterBackup && !c.NAS.WOL.Enabled {
		addWarn("nas.shutdown_after_backup", "wol_shutdown", "the NAS is shut down only when this program woke it; with Wake-on-LAN off it is never shut down")
	}

	// Heavy-job schedule overlap warnings (06 s6.6)
	cloudSp, cloudErr := schedule.Parse(c.Cloud.Schedule)
	if c.NAS != nil {
		if nasSp, nasErr := schedule.Parse(c.NAS.Schedule); nasErr == nil {
			// Equal schedules are the default (P193): both fall due together and the one heavy worker runs
			// the NAS first, the cloud straight behind it. That is by design, so it is not warned about.
			if cloudErr == nil && c.Cloud.Schedule != c.NAS.Schedule {
				if _, ok := schedule.FirstOverlap(cloudSp, c.Cloud.MaxHours, nasSp, c.NAS.MaxHours); ok {
					addWarn("nas.schedule", "schedule_overlap", "cloud.schedule window overlaps with nas.schedule")
				}
			}
		}
	}

	return probs
}

// LoadAndValidate loads config.toml and validates it, returning warnings separately from errors.
func LoadAndValidate(path string, env Env) (*Config, []Problem, error) {
	cfg, err := Load(path)
	if err != nil {
		return nil, nil, err
	}
	all := Validate(cfg, env)
	var errs, warns []Problem
	for _, p := range all {
		if p.Severity == SevWarning {
			warns = append(warns, p)
		} else {
			errs = append(errs, p)
		}
	}
	if len(errs) > 0 {
		return nil, warns, &Invalid{Problems: errs}
	}
	return cfg, warns, nil
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7F {
			return true
		}
	}
	return false
}

func validSourcePath(p string) bool {
	if p == "" || !driveAbsRe.MatchString(p) || strings.HasPrefix(p, `\\`) || strings.Contains(p, "/") || hasControlChar(p) {
		return false
	}
	if len(p) > 3 && strings.HasSuffix(p, `\`) {
		return false
	}
	for _, seg := range strings.Split(p, `\`) {
		if seg == ".." {
			return false
		}
	}
	return true
}

func inOverlapRange(m MMDD) bool {
	return (m.Month >= 10 && m.Month <= 12) || (m.Month >= 1 && m.Month <= 3)
}

func inDeadlineRange(m MMDD) bool {
	if m.Month == 4 {
		return m.Day >= 2 && m.Day <= 30
	}
	return m.Month == 5 || m.Month == 6
}

func validBucket(b string) bool {
	if len(b) < 3 || len(b) > 63 || !bucketCharRe.MatchString(b) || strings.Contains(b, "..") || dottedQuadRe.MatchString(b) {
		return false
	}
	return true
}

func validPrefix(p string) bool {
	if p == "" {
		return true
	}
	if len(p) > 200 || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") || strings.Contains(p, `\`) || hasControlChar(p) {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

func validScheduleGrammar(s string) bool {
	if schedule.DestModeOf(s) != schedule.ModeScheduled {
		return true // "manual" or "off" (P165)
	}
	var hhmm string
	switch {
	case schedDaily.MatchString(s):
		hhmm = s[len(s)-5:]
	case schedWeekly.MatchString(s):
		hhmm = s[len(s)-5:]
	case schedMonthly.MatchString(s):
		hhmm = s[len(s)-5:]
	default:
		return false
	}
	hh, _ := strconv.Atoi(hhmm[:2])
	return hh >= 0 && hh <= 23
}

func validUNC(p string) bool {
	if !uncRe.MatchString(p) {
		return false
	}
	for _, seg := range strings.Split(p, `\`) {
		if seg == ".." {
			return false
		}
	}
	return true
}

func validNASUser(u string) bool {
	if u == "" {
		return true
	}
	if len(u) > 104 {
		return false
	}
	return nasUserPlain.MatchString(u) || nasUserDom.MatchString(u)
}

func validMAC(m string) bool {
	if !macColonRe.MatchString(m) && !macDashRe.MatchString(m) {
		return false
	}
	norm := strings.ToUpper(strings.ReplaceAll(m, "-", ":"))
	return norm != "00:00:00:00:00:00" && norm != "FF:FF:FF:FF:FF:FF"
}

func validPlainEmail(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || strings.Count(trimmed, "@") != 1 {
		return false
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Name != "" || addr.Address != trimmed {
		return false
	}
	at := strings.IndexByte(trimmed, '@')
	return strings.Contains(trimmed[at+1:], ".")
}

func validHostOrIP(h string) bool {
	if h == "" {
		return false
	}
	if net.ParseIP(h) != nil {
		return true
	}
	return hostRe.MatchString(h)
}

func validOptionalHTTPSURL(raw string, allowPath bool) bool {
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return false
	}
	if !allowPath && u.Path != "" && u.Path != "/" {
		return false
	}
	return true
}

func validPublicURL(raw string) bool {
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return false
	}
	return u.Path == "" || u.Path == "/"
}

func validListenAddr(addr string) bool {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host != "" && !validHostOrIP(host) {
		return false
	}
	port, err := strconv.Atoi(portStr)
	return err == nil && port >= 1 && port <= 65535
}

func uncHost(p string) string {
	if !strings.HasPrefix(p, `\\`) {
		return ""
	}
	rest := strings.TrimPrefix(p, `\\`)
	idx := strings.IndexByte(rest, '\\')
	if idx < 0 {
		return rest
	}
	return rest[:idx]
}

func isLocalHost(host string, env Env) bool {
	low := strings.ToLower(host)
	if low == "localhost" {
		return true
	}
	if env.LocalNames != nil {
		for _, n := range env.LocalNames() {
			if strings.EqualFold(n, low) {
				return true
			}
		}
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() {
			return true
		}
		if env.LocalIPs != nil {
			for _, lip := range env.LocalIPs() {
				if lip.Equal(ip) {
					return true
				}
			}
		}
	}
	return false
}
