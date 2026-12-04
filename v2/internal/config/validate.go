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
	// 2.1, B11: any SMTP server. Port 465 is TLS from the first byte, any other port mandatory STARTTLS.
	if c.Notifications.SMTPPort < 1 || c.Notifications.SMTPPort > 65535 {
		addErr("notifications.smtp_port", "bound", "notifications.smtp_port must be between 1 and 65535")
	}
	// The login name need not be an address, except on Gmail, which sends only as the logged-in account.
	gmail := isGmailHost(c.Notifications.SMTPHost)
	if gmail {
		if !validPlainEmail(c.Notifications.SMTPUsername) {
			addErr("notifications.smtp_username", "format", "notifications.smtp_username must be a plain email address (Gmail logs in with the address)")
		}
	} else if !validSMTPLogin(c.Notifications.SMTPUsername) {
		addErr("notifications.smtp_username", "format", "notifications.smtp_username must be 1 to 254 characters, without spaces at either end or control characters")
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

	// 2.1 keys (plan section 3)
	if !validWindowTime(c.NightWindow.Start, 18*60, 23*60+30) {
		addErr("window.start", "bound", "window.start must be a time HH:MM from 18:00 to 23:30")
	}
	if !validWindowTime(c.NightWindow.End, 3*60, 7*60) {
		addErr("window.end", "bound", "window.end must be a time HH:MM from 03:00 to 07:00")
	}
	if c.Notifications.TimeLimitNights < 1 || c.Notifications.TimeLimitNights > 14 {
		addErr("notifications.time_limit_nights", "bound", "notifications.time_limit_nights must be between 1 and 14")
	}
	if !validProxy(c.Network.Proxy) {
		addErr("network.proxy", "format", "network.proxy must be empty or http://host:port, without user, password, path or query")
	}

	// Cross-field rules
	// Gmail sends only as the logged-in account (2.0.3 rule, kept for smtp.gmail.com only in 2.1, B11).
	if gmail && validPlainEmail(c.Notifications.SMTPUsername) && validPlainEmail(c.Notifications.Sender) {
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

	// A backup schedule that starts outside the night window (2.1, B7). The run is not refused: it starts when
	// due, but its time budget ends with the window, so it may get little or no time.
	if validWindowTime(c.NightWindow.Start, 18*60, 23*60+30) && validWindowTime(c.NightWindow.End, 3*60, 7*60) {
		warnOutside := func(key, spec string) {
			if startsOutsideWindow(spec, c.Window()) {
				addWarn(key, "outside_window", key+" starts outside the night window ("+c.NightWindow.Start+" to "+c.NightWindow.End+"); the backup gets time only until the window ends")
			}
		}
		warnOutside("cloud.schedule", c.Cloud.Schedule)
		if c.NAS != nil {
			warnOutside("nas.schedule", c.NAS.Schedule)
		}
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

// isGmailHost reports whether host is Gmail's SMTP server, where the 2.0.3 address rules stay (2.1, B11).
func isGmailHost(host string) bool {
	return strings.EqualFold(strings.TrimSpace(host), "smtp.gmail.com")
}

// validSMTPLogin is the login name rule for a server other than Gmail: any name, 1 to 254 characters, no
// control characters, no spaces at either end.
func validSMTPLogin(u string) bool {
	return u != "" && len(u) <= 254 && strings.TrimSpace(u) == u && !hasControlChar(u)
}

// validWindowTime reports whether s is "HH:MM" and lies in [lo, hi] minutes of the day.
func validWindowTime(s string, lo, hi int) bool {
	h, m, ok := parseHHMM(s)
	if !ok {
		return false
	}
	t := h*60 + m
	return t >= lo && t <= hi
}

// startsOutsideWindow reports whether a scheduled spec starts outside w. "manual", "off" and a spec that
// does not parse (an error elsewhere) are not warned about.
func startsOutsideWindow(spec string, w schedule.NightWindow) bool {
	if schedule.DestModeOf(spec) != schedule.ModeScheduled {
		return false
	}
	sp, err := schedule.Parse(spec)
	if err != nil {
		return false
	}
	t := sp.Hour*60 + sp.Minute
	s, e := w.StartHour*60+w.StartMin, w.EndHour*60+w.EndMin
	if s > e { // crosses midnight, as every valid window does
		return t < s && t >= e
	}
	return t < s || t >= e
}

// validProxy is the network.proxy rule (2.1, B12): empty, or http://host:port with a port 1..65535 and no
// user, password, path (not even "/"), query or fragment.
func validProxy(raw string) bool {
	if raw == "" {
		return true
	}
	if strings.TrimSpace(raw) != raw || hasControlChar(raw) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawPath != "" || u.Opaque != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
		return false
	}
	host, portStr := u.Hostname(), u.Port()
	if host == "" || !validHostOrIP(host) {
		return false
	}
	port, err := strconv.Atoi(portStr)
	return err == nil && port >= 1 && port <= 65535 && strconv.Itoa(port) == portStr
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

// NotFor203 lists the settings of cfg that AAM 2.0.3 would refuse (2.1 plan section 3, rollback). 2.0.3
// refuses unknown keys and validates more strictly, so a rollback to it is safe only when this list is
// empty. Each entry is a key name. The checks are, in this order:
//   - a 2.1 key that is not its default (Save writes exactly these: window.start, window.end,
//     notifications.time_limit_nights, network.proxy);
//   - notifications.smtp_port 465 (2.0.3 refused it);
//   - notifications.smtp_username that is not a plain email address;
//   - notifications.sender that differs from smtp_username (2.0.3 required them equal on every server).
//
// A 2.1 config that passes Validate and gives an empty list loads and validates in 2.0.3 (the golden
// testdata/config_203.toml test and TestNotFor203Invariant).
//
// A config.toml edited by hand can hold a 2.1 key with its default value; Save drops it, but the file
// itself is not looked at here.
func NotFor203(cfg *Config) []string {
	if cfg == nil {
		return nil
	}
	var out []string
	if cfg.NightWindow.Start != DefaultWindowStart {
		out = append(out, "window.start")
	}
	if cfg.NightWindow.End != DefaultWindowEnd {
		out = append(out, "window.end")
	}
	if cfg.Notifications.TimeLimitNights != DefaultTimeLimitNights {
		out = append(out, "notifications.time_limit_nights")
	}
	if cfg.Network.Proxy != "" {
		out = append(out, "network.proxy")
	}
	n := cfg.Notifications
	if n.SMTPPort == 465 {
		out = append(out, "notifications.smtp_port")
	}
	if !validPlainEmail(n.SMTPUsername) {
		out = append(out, "notifications.smtp_username")
	}
	// 2.0.3 required the sender to equal the user on every server. When the user is not an address both are
	// listed: the sender has to be set back together with it.
	if !strings.EqualFold(strings.TrimSpace(n.Sender), strings.TrimSpace(n.SMTPUsername)) {
		out = append(out, "notifications.sender")
	}
	return out
}
