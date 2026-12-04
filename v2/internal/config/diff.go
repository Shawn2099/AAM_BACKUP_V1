package config

import (
	"bytes"
	"encoding/json"
	"strconv"
)

// Change is one changed key with its rendered old and new values (01 s6.5 step 2).
type Change struct {
	Key, Old, New string
}

// JobTarget is a (job, target) pair whose tick floor moves (01 s6.6).
type JobTarget struct {
	Job, Target string
}

// nasPresenceKey is the key of the [nas] table itself; its presence is listed, its sub-keys only when both
// sides have the table (01 s6.5 step 2).
const nasPresenceKey = "nas"

// diffField is one s8.1 key: how it is rendered, and whether it belongs to the [nas] table.
type diffField struct {
	key   string
	get   func(c *Config) string
	isNAS bool // a nas.* key; its value exists only while the table is present
}

func nasPresence(c *Config) string {
	if c != nil && c.NAS != nil {
		return "present"
	}
	return "absent"
}

// listText renders a string list as JSON array text, so nil and empty lists both give [].
func listText(list []string) string {
	if list == nil {
		list = []string{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(list); err != nil {
		return ""
	}
	return string(bytes.TrimRight(buf.Bytes(), "\n"))
}

func itoa(n int) string { return strconv.Itoa(n) }

// diffFields lists the s8.1 keys in table order. The nas presence row sits where the table puts [nas].
// The get functions of isNAS fields are only called on a config whose NAS table is present.
var diffFields = []diffField{
	{key: "schema_version", get: func(c *Config) string { return itoa(c.SchemaVersion) }},
	{key: "firm_name", get: func(c *Config) string { return c.FirmName }},
	{key: "source.mode", get: func(c *Config) string { return c.Source.Mode }},
	{key: "source.path", get: func(c *Config) string { return c.Source.Path }},
	{key: "fy.overlap_activate_on", get: func(c *Config) string { return c.FY.OverlapActivateOn.String() }},
	{key: "fy.old_year_deadline", get: func(c *Config) string { return c.FY.OldYearDeadline.String() }},
	{key: "cloud.bucket", get: func(c *Config) string { return c.Cloud.Bucket }},
	{key: "cloud.prefix", get: func(c *Config) string { return c.Cloud.Prefix }},
	{key: "cloud.schedule", get: func(c *Config) string { return c.Cloud.Schedule }},
	{key: "cloud.max_hours", get: func(c *Config) string { return itoa(c.Cloud.MaxHours) }},
	{key: "cloud.bwlimit", get: func(c *Config) string { return c.Cloud.BWLimit }},
	{key: "rclone.no_output_minutes", get: func(c *Config) string { return itoa(c.Rclone.NoOutputMinutes) }},
	{key: nasPresenceKey, get: nasPresence},
	{key: "nas.path", isNAS: true, get: func(c *Config) string { return c.NAS.Path }},
	{key: "nas.username", isNAS: true, get: func(c *Config) string { return c.NAS.Username }},
	{key: "nas.schedule", isNAS: true, get: func(c *Config) string { return c.NAS.Schedule }},
	{key: "nas.max_hours", isNAS: true, get: func(c *Config) string { return itoa(c.NAS.MaxHours) }},
	{key: "nas.bwlimit", isNAS: true, get: func(c *Config) string { return c.NAS.BWLimit }},
	{key: "nas.versions_retention_days", isNAS: true, get: func(c *Config) string { return itoa(c.NAS.VersionsRetentionDays) }},
	{key: "nas.wol.enabled", isNAS: true, get: func(c *Config) string { return strconv.FormatBool(c.NAS.WOL.Enabled) }},
	{key: "nas.wol.mac", isNAS: true, get: func(c *Config) string { return c.NAS.WOL.MAC }},
	{key: "nas.wol.broadcast", isNAS: true, get: func(c *Config) string { return c.NAS.WOL.Broadcast }},
	{key: "nas.shutdown_after_backup", isNAS: true, get: func(c *Config) string { return strconv.FormatBool(c.NAS.ShutdownAfterBackup) }},
	{key: "guards.max_delete_files", get: func(c *Config) string { return strconv.FormatInt(c.Guards.MaxDeleteFiles, 10) }},
	{key: "guards.max_delete_percent", get: func(c *Config) string { return c.Guards.MaxDeletePercent.String() }},
	{key: "guards.min_delete_floor_files", get: func(c *Config) string { return strconv.FormatInt(c.Guards.MinDeleteFloorFiles, 10) }},
	{key: "jobs.weekly_audit", get: func(c *Config) string { return c.Jobs.WeeklyAudit }},
	{key: "jobs.audit_max_hours", get: func(c *Config) string { return itoa(c.Jobs.AuditMaxHours) }},
	{key: "jobs.weekly_report", get: func(c *Config) string { return strconv.FormatBool(c.Jobs.WeeklyReport) }},
	{key: "jobs.monthly_report", get: func(c *Config) string { return strconv.FormatBool(c.Jobs.MonthlyReport) }},
	{key: "notifications.smtp_host", get: func(c *Config) string { return c.Notifications.SMTPHost }},
	{key: "notifications.smtp_port", get: func(c *Config) string { return itoa(c.Notifications.SMTPPort) }},
	{key: "notifications.smtp_username", get: func(c *Config) string { return c.Notifications.SMTPUsername }},
	{key: "notifications.sender", get: func(c *Config) string { return c.Notifications.Sender }},
	{key: "notifications.alerts", get: func(c *Config) string { return listText(c.Notifications.Alerts) }},
	{key: "notifications.reports", get: func(c *Config) string { return listText(c.Notifications.Reports) }},
	{key: "notifications.support", get: func(c *Config) string { return listText(c.Notifications.Support) }},
	{key: "notifications.healthcheck_url", get: func(c *Config) string { return c.Notifications.HealthcheckURL }},
	{key: "notifications.time_limit_nights", get: func(c *Config) string { return itoa(c.Notifications.TimeLimitNights) }},
	{key: "dashboard.listen", get: func(c *Config) string { return c.Dashboard.Listen }},
	{key: "dashboard.public_url", get: func(c *Config) string { return c.Dashboard.PublicURL }},
	// 2.1 keys (plan section 3). Save writes them only when not the default; they are listed here so a change
	// is saved and recorded, and so Save's round-trip check covers them.
	{key: "window.start", get: func(c *Config) string { return c.NightWindow.Start }},
	{key: "window.end", get: func(c *Config) string { return c.NightWindow.End }},
	{key: "network.proxy", get: func(c *Config) string { return c.Network.Proxy }},
}

// Diff lists the changed keys in s8.1 order (01 s6.5 step 2). old == nil lists every key with Old "".
// The [nas] table is one key, "nas", with absent/present; when its presence changes, its sub-keys are not
// listed one by one. Values use the rendering of Save (decimal numbers, MM-DD, true/false, JSON lists).
func Diff(oldCfg, newCfg *Config) []Change {
	if newCfg == nil {
		return nil
	}
	var out []Change
	for _, f := range diffFields {
		switch {
		case f.key == nasPresenceKey:
			o, n := nasPresence(oldCfg), nasPresence(newCfg)
			if oldCfg == nil {
				o = ""
			} else if o == n {
				continue
			}
			out = append(out, Change{Key: f.key, Old: o, New: n})
		case f.isNAS:
			if newCfg.NAS == nil {
				continue
			}
			n := f.get(newCfg)
			if oldCfg == nil {
				out = append(out, Change{Key: f.key, Old: "", New: n})
				continue
			}
			if oldCfg.NAS == nil {
				continue // the presence row covers the whole table
			}
			if o := f.get(oldCfg); o != n {
				out = append(out, Change{Key: f.key, Old: o, New: n})
			}
		default:
			n := f.get(newCfg)
			if oldCfg == nil {
				out = append(out, Change{Key: f.key, Old: "", New: n})
				continue
			}
			if o := f.get(oldCfg); o != n {
				out = append(out, Change{Key: f.key, Old: o, New: n})
			}
		}
	}
	return out
}

// riskyKeySet is the s8.1 "Risky" column: refused while a backup or audit runs (01 s6.8).
var riskyKeySet = map[string]bool{
	"source.mode": true, "source.path": true, "cloud.bucket": true, "cloud.prefix": true,
	"nas": true, "nas.path": true, "nas.username": true,
	"guards.max_delete_files": true, "guards.max_delete_percent": true, "guards.min_delete_floor_files": true,
}

// restartKeySet is the s8.1 "Hot or restart" column that says restart (01 s6.7).
var restartKeySet = map[string]bool{
	"dashboard.listen": true, "nas": true,
	"network.proxy": true, // 2.1, B12: rclone, the clock check and the healthcheck take it at start
}

// RiskyKeys returns the keys of ch whose s8.1 Risky column is yes, in ch order.
func RiskyKeys(ch []Change) []string {
	return keysIn(ch, riskyKeySet)
}

// RestartKeys returns the keys of ch whose s8.1 column is restart, in ch order.
func RestartKeys(ch []Change) []string {
	return keysIn(ch, restartKeySet)
}

func keysIn(ch []Change, set map[string]bool) []string {
	var out []string
	for _, c := range ch {
		if set[c.Key] {
			out = append(out, c.Key)
		}
	}
	return out
}

// ScheduleJobs maps the changed keys to the (job, target) floors that must move (01 s6.6). Duplicates are
// removed; the order follows ch.
func ScheduleJobs(ch []Change) []JobTarget {
	var out []JobTarget
	add := func(job, target string) {
		jt := JobTarget{Job: job, Target: target}
		for _, x := range out {
			if x == jt {
				return
			}
		}
		out = append(out, jt)
	}
	for _, c := range ch {
		switch c.Key {
		case "cloud.schedule":
			add("backup", "cloud")
		case "nas.schedule":
			add("backup", "nas")
		case nasPresenceKey:
			add("backup", "nas")
		// jobs.weekly_audit is ignored (P118, P120): weekly_audit is manual only and has no schedule floor.
		case "jobs.weekly_report":
			add("weekly_report", "")
		case "jobs.monthly_report":
			add("monthly_report", "")
		}
	}
	return out
}

// Effective is the config the running service uses after a hot reload (01 s6.7): a copy of onDisk where
// dashboard.listen and network.proxy keep the running value and the NAS presence follows running when running has no NAS
// or onDisk has none. All other keys come from onDisk.
func Effective(running, onDisk *Config) *Config {
	if onDisk == nil {
		return nil
	}
	eff := *onDisk
	if running == nil {
		return &eff
	}
	eff.Dashboard.Listen = running.Dashboard.Listen
	eff.Network.Proxy = running.Network.Proxy // a restart key (2.1, B12), like dashboard.listen
	switch {
	case running.NAS == nil:
		eff.NAS = nil
	case onDisk.NAS == nil:
		eff.NAS = running.NAS
	}
	return &eff
}
