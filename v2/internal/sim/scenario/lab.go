//go:build sim

package scenario

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"
)

var macRe = regexp.MustCompile(`^([0-9A-Fa-f]{2})([:-][0-9A-Fa-f]{2}){5}$`)

func (s *Scenario) validateLab(add func(string, ...any)) {
	l := s.Lab
	if l.Index < -1 || l.Index > 99 {
		add("lab.index must be 0..99 (or -1 for the lane name's digits), got %d", l.Index)
	}
	if l.NAS != "" && l.NAS != "stand_in" && l.NAS != "remote" {
		add(`lab.nas must be "stand_in" or "remote", got %q`, l.NAS)
	}
	if l.NAS == "remote" && (s.Program.Wake || s.Program.Shutdown) {
		add("lab.nas = \"remote\" (a real other machine) needs program.wake = false and program.shutdown = false")
	}
	if l.NAS == "remote" {
		if err := CheckRemoteNASPath(l.NASPath); err != nil {
			add("lab.nas_path: %v", err)
		}
		if strings.TrimSpace(l.NASUser) == "" {
			add("lab.nas = \"remote\" needs lab.nas_user (the share login)")
		}
	} else if l.NASPath != "" || l.NASUser != "" {
		add("lab.nas_path and lab.nas_user are only for lab.nas = \"remote\"")
	}
	if l.NASMAC != "" && !macRe.MatchString(l.NASMAC) {
		add("lab.nas_mac %q is not a MAC address", l.NASMAC)
	}
	if l.NASBootS < 0 || l.NASVolumeMB < 0 || l.SourceVolMB < 0 {
		add("lab: nas_boot_s, nas_volume_mb and source_volume_mb must not be negative")
	}
	if (l.NASVolumeMB > 0 && l.NASVolumeMB < 64) || (l.SourceVolMB > 0 && l.SourceVolMB < 64) {
		add("lab: a virtual disk needs at least 64 MB")
	}
	if l.JudgeAt != "" && !hhmmRe.MatchString(l.JudgeAt) {
		add(`lab.judge_at must be "HH:MM"`)
	}
	if s.Lane.Time == "real" {
		for i, e := range s.Events {
			if e.Actor == "clock" {
				add("events[%d]: clock events need a time-lapse lane", i)
			}
		}
	}
}

// CheckRemoteNASPath accepts only \\host\share\<folder>[\...] whose last folder starts with "aam_sim": the
// lane's own folder on a real NAS share, never the share root or a folder of the real backup (P146: the
// development PC's share also holds the client-style FY and _versions folders, which a lane never touches).
func CheckRemoteNASPath(p string) error {
	if !strings.HasPrefix(p, `\\`) {
		return fmt.Errorf(`%q is not a UNC path \\host\share\aam_sim_<lane>`, p)
	}
	parts := strings.Split(strings.TrimPrefix(p, `\\`), `\`)
	if len(parts) < 3 {
		return fmt.Errorf("%q has no folder below the share: a lane writes only in its own aam_sim folder", p)
	}
	for _, x := range parts {
		if x == "" || x == "." || x == ".." || strings.ContainsAny(x, "/:*?\"<>|") {
			return fmt.Errorf("%q has an empty or invalid element %q", p, x)
		}
	}
	if !strings.HasPrefix(strings.ToLower(parts[len(parts)-1]), "aam_sim") {
		return fmt.Errorf("%q: the lane folder's name must start with aam_sim", p)
	}
	return nil
}

// LabIndex returns the lane's lab index: lab.index when set, else the lane name's two digits.
func (s *Scenario) LabIndex() int {
	if s.Lab.Index > 0 {
		return s.Lab.Index
	}
	if len(s.Lane.Name) >= 3 {
		if n, err := strconv.Atoi(s.Lane.Name[1:3]); err == nil {
			return n
		}
	}
	return 0
}

// NASMAC returns the stand-in's MAC.
func (s *Scenario) NASMAC() string {
	if s.Lab.NASMAC != "" {
		return s.Lab.NASMAC
	}
	return fmt.Sprintf("02:aa:51:00:00:%02x", 10+s.LabIndex())
}

// NASBoot returns the stand-in's boot delay.
func (s *Scenario) NASBoot() time.Duration {
	if s.Lab.NASBootS > 0 {
		return time.Duration(s.Lab.NASBootS * float64(time.Second))
	}
	return 40 * time.Second
}

// JudgeAt returns the minutes after midnight of the morning judgment.
func (s *Scenario) JudgeAt() int {
	if m, err := ParseHHMM(s.Lab.JudgeAt); err == nil {
		return m
	}
	return 7*60 + 30
}

var spanRe = regexp.MustCompile(`^([+-]?)([0-9]+(?:\.[0-9]+)?)(d|h|m|s)$`)

// ParseSpan parses "+30d", "-2d", "3m", "40s", "1.5h" (d = 24 hours).
func ParseSpan(v string) (time.Duration, error) {
	m := spanRe.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return 0, fmt.Errorf("%q is not a span such as +30d, -2d, 3m, 40s", v)
	}
	f, _ := strconv.ParseFloat(m[2], 64)
	unit := map[string]time.Duration{"d": 24 * time.Hour, "h": time.Hour, "m": time.Minute, "s": time.Second}[m[3]]
	d := time.Duration(f * float64(unit))
	if m[1] == "-" {
		d = -d
	}
	return d, nil
}

func parseDate(v string) (time.Time, error) {
	for _, l := range []string{"2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(l, v, buildinfo.IST()); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a date YYYY-MM-DD", v)
}

// ParseDate parses a scenario date ("2019-01-01" or "2019-01-01T00:00", Indian time).
func ParseDate(v string) (time.Time, error) { return parseDate(v) }

// Window returns the lab interval an event is active on lab day n (for state events) or the moment it
// happens (point events: from == to).
func (s *Scenario) Window(e Event, n int) (from, to time.Time, ok bool) {
	first, last, err := s.EventDays(e.Day, e.Days)
	if err != nil || n < first || n > last {
		return time.Time{}, time.Time{}, false
	}
	sp, _ := Spec(e.Actor, e.Event)
	mins := 0
	if e.At != "" {
		mins, _ = ParseHHMM(e.At)
	} else if sp.Kind == KindPoint && e.Actor == "office" {
		mins = 11 * 60
	}
	day := s.DayDate(n)
	if sp.Kind != KindState {
		at := day.Add(time.Duration(mins) * time.Minute)
		return at, at, true
	}
	if n != first {
		return time.Time{}, time.Time{}, false // a state event starts once, on its first day
	}
	from = day.Add(time.Duration(mins) * time.Minute)
	if h := e.ParamFloat("hours", 0); h > 0 {
		return from, from.Add(time.Duration(h * float64(time.Hour))), true
	}
	return from, s.DayDate(last + 1), true
}

// JudgeAtDuration is JudgeAt as a duration after midnight.
func (s *Scenario) JudgeAtDuration() time.Duration { return time.Duration(s.JudgeAt()) * time.Minute }
