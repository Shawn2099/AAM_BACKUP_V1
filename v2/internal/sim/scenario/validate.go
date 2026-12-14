//go:build sim

package scenario

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"
)

// SizeProfile is a standard size (HARNESS.md section 6).
type SizeProfile struct {
	Name string
	// FilesTotal > 0: spread over the year folders; otherwise FilesPerYear per folder.
	FilesTotal   int
	FilesPerYear int
	MinFileSize  int64
	MaxFileSize  int64
	Clients      int // client folders per year
	Note         string
}

const (
	kb = int64(1024)
	mb = 1024 * kb
	gb = 1024 * mb
)

// Sizes are the standard sizes. Byte totals follow from count and the uniform size range.
var Sizes = map[string]SizeProfile{
	// Owner, 2026-12-03: about 500 files of 1 to 5 MB, about 1.5 GB in all, over the year folders.
	"demo":   {Name: "demo", FilesTotal: 500, MinFileSize: 1 * mb, MaxFileSize: 5 * mb, Clients: 12, Note: "about 1.5 GB in all"},
	"small":  {Name: "small", FilesPerYear: 4000, MinFileSize: 16 * kb, MaxFileSize: 1008 * kb, Clients: 40, Note: "about 2 GB per year"},
	"office": {Name: "office", FilesPerYear: 40000, MinFileSize: 16 * kb, MaxFileSize: 1008 * kb, Clients: 150, Note: "about 20 GB per year, about 1 GB changed per day"},
	"full":   {Name: "full", FilesPerYear: 400000, MinFileSize: 16 * kb, MaxFileSize: 1008 * kb, Clients: 400, Note: "about 200 GB per year, 10 GB changed per day"},
}

// officeParams lists each office event's parameters and their types.
var officeParams = map[string]map[string]string{
	"mass_delete":          {"files": "int", "year": "string"},
	"zip_and_delete":       {"year": "string", "folder": "string"},
	"rename_client_folder": {"year": "string", "folder": "string", "to": "string"},
	"move_client_folders":  {"from": "string", "to": "string", "count": "int"},
	"rename_year_folder":   {"from": "string", "to": "string"},
	"delete_folder":        {"path": "string"},
	"create_year_folder":   {"name": "string"},
	"save_outside_year":    {"files": "int", "folder": "string"},
	"deny_file":            {"path": "string", "hours": "float", "change": "bool", "year": "string"},
	"deny_folder":          {"path": "string", "hours": "float", "year": "string"},
	"tally_overnight":      {"lock": "string"},
	"open_overnight":       {"files": "int"},
	"mmap_write":           {"path": "string"},
	"same_size_rewrite":    {"path": "string"},
	"late_night":           {"until": "string", "staff": "int"},
	"copy_last_year":       {"folder": "string"},
	"lock_file":            {"path": "string", "lock": "string", "hours": "float", "change": "bool", "year": "string"},
	"save_file":            {"year": "string", "size": "string", "files": "int"},
	"bad_name":             {"year": "string", "kind": "string"},
	"bad_name_fix":         {},
}

var (
	statusWordRe = regexp.MustCompile(`^(AAM-[A-Z]+-[0-9]{2}|[a-z_]+)$`)
	hhmmRe       = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])$`)
	rangeRe      = regexp.MustCompile(`^([0-9]+)\.\.([0-9]+)$`)
	yearKeyRe    = regexp.MustCompile(`^FY[0-9]{2}-[0-9]{2}/(source|nas|cloud)$`)
	sizeRe       = regexp.MustCompile(`^(?i)([0-9]+(?:\.[0-9]+)?)\s*(B|KB|MB|GB|TB)?$`)
	weekday      = map[string]time.Weekday{
		"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
		"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday,
	}
)

// Validate checks the whole lane and returns every problem found, one per line.
func (s *Scenario) Validate() error {
	var errs []string
	add := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }

	// Lane
	if strings.TrimSpace(s.Lane.Name) == "" {
		add("lane.name is required")
	}
	if _, err := s.StartDate(); err != nil {
		add("lane.start: %v", err)
	}
	if s.Lane.Days < 1 {
		add("lane.days must be at least 1, got %d", s.Lane.Days)
	}
	if s.Lane.Time != "lapse" && s.Lane.Time != "real" {
		add(`lane.time must be "lapse" or "real", got %q`, s.Lane.Time)
	}

	// Machine
	if s.Machine.Cores < 0 || s.Machine.MemoryCapMB < 0 || s.Machine.DataVolumeGB < 0 || s.Machine.ShadowStorageGB < 0 {
		add("machine: cores, memory_cap_mb, data_volume_gb and shadow_storage_gb must not be negative")
	}
	if d := s.Machine.SourceDrive; d != "" && !regexp.MustCompile(`^[A-Za-z]:$`).MatchString(d) {
		add(`machine.source_drive must look like "E:", got %q`, d)
	}

	// Program
	if s.Program.Mode != "year" && s.Program.Mode != "whole" {
		add(`program.mode must be "year" or "whole", got %q`, s.Program.Mode)
	}
	for i, sc := range s.Program.Schedules {
		if sc.Target != "nas" && sc.Target != "cloud" {
			add(`program.schedules[%d].target must be "nas" or "cloud", got %q`, i, sc.Target)
		}
		if !hhmmRe.MatchString(sc.At) {
			add(`program.schedules[%d].at must be "HH:MM", got %q`, i, sc.At)
		}
	}
	checkWindow := func(name string, w Window, required bool) {
		if w.Start == "" && w.End == "" && !required {
			return
		}
		if !hhmmRe.MatchString(w.Start) || !hhmmRe.MatchString(w.End) {
			add(`%s.start and .end must be "HH:MM", got %q and %q`, name, w.Start, w.End)
		}
	}
	checkWindow("program.window", s.Program.Window, false)
	if s.Program.RetentionDays < 0 {
		add("program.retention_days must not be negative")
	}
	for _, d := range s.Program.CheckDays {
		if _, ok := weekday[strings.ToLower(d)]; !ok {
			add("program.check_days: unknown weekday %q (use mon, tue, ...)", d)
		}
	}

	// Data
	if _, err := s.Profile(); err != nil {
		add("data: %v", err)
	}
	for i, sh := range s.Data.Mix {
		if !fileKinds[sh.Kind] {
			add("data.mix[%d].kind %q is not a known file kind (%s)", i, sh.Kind, keys(fileKinds))
		}
		if sh.Weight < 0 {
			add("data.mix[%d].weight must not be negative", i)
		}
	}
	for i, l := range s.Data.LargeDaily {
		if l.Name == "" {
			add("data.large_daily[%d].name is required", i)
		}
		if _, err := ParseSize(l.Size); err != nil {
			add("data.large_daily[%d].size: %v", i, err)
		}
		for _, v := range []string{l.ChangePerDay, l.AppendPerDay} {
			if v == "" {
				continue
			}
			if _, err := ParseSize(v); err != nil {
				add("data.large_daily[%d]: %v", i, err)
			}
		}
		if l.ChangeAtHHMM != "" && !hhmmRe.MatchString(l.ChangeAtHHMM) {
			add(`data.large_daily[%d].change_at must be "HH:MM"`, i)
		}
	}
	for _, n := range s.Data.NameStyles {
		if n != "malayalam" && n != "long" && n != "special" && n != "case" {
			add("data.name_styles: unknown style %q (malayalam, long, special, case)", n)
		}
	}

	// Staff
	if s.Staff.Count < 0 {
		add("staff.count must not be negative")
	}
	checkWindow("staff.hours", s.Staff.Hours, false)
	checkWindow("staff.lunch", s.Staff.Lunch, false)
	for _, d := range s.Staff.WorkDays {
		if _, ok := weekday[strings.ToLower(d)]; !ok {
			add("staff.work_days: unknown weekday %q", d)
		}
	}
	for _, d := range s.Staff.Holidays {
		if _, err := time.Parse("2006-01-02", d); err != nil {
			add("staff.holidays: %q is not a date YYYY-MM-DD", d)
		}
	}
	if s.Staff.ActionsPerHour < 0 {
		add("staff.actions_per_hour must not be negative")
	}
	for i, sh := range s.Staff.Mix {
		if !actionKinds[sh.Kind] {
			add("staff.mix[%d].kind %q is not a known action (%s)", i, sh.Kind, keys(actionKinds))
		}
		if sh.Weight < 0 {
			add("staff.mix[%d].weight must not be negative", i)
		}
	}
	for name, v := range map[string]float64{"open_overnight_share": s.Staff.OpenOvernightShare, "tally_overnight_share": s.Staff.TallyOvernightShare} {
		if v < 0 || v > 1 {
			add("staff.%s must be between 0 and 1, got %v", name, v)
		}
	}
	if l := s.Staff.TallyLock; l != "" && l != "exclusive" && l != "range" {
		add(`staff.tally_lock must be "exclusive" or "range", got %q`, l)
	}
	for _, d := range s.Staff.LateNights {
		if d == "deadlines" {
			continue
		}
		if _, err := time.Parse("2006-01-02", d); err != nil {
			add(`staff.late_nights: %q is neither a date nor "deadlines"`, d)
		}
	}
	if s.Staff.LateUntil != "" && !hhmmRe.MatchString(s.Staff.LateUntil) {
		add(`staff.late_until must be "HH:MM"`)
	}

	// Events and operator actions
	s.validateEvents(add)
	if d := s.Operator.ReactionDelay; d != "" && d != "next_working_morning" {
		if _, err := time.ParseDuration(d); err != nil {
			add(`operator.reaction_delay must be a duration such as "2h" or "next_working_morning", got %q`, d)
		}
	}
	for i, a := range s.Operator.Actions {
		if _, _, err := s.EventDays(a.Day, ""); err != nil {
			add("operator.actions[%d]: %v", i, err)
		}
		if a.At != "" && !hhmmRe.MatchString(a.At) {
			add(`operator.actions[%d].at must be "HH:MM"`, i)
		}
	}

	// Lab
	s.validateLab(add)

	// Expectations
	for i, x := range s.Expectations {
		if _, _, err := s.EventDays(x.Day, x.Days); err != nil {
			add("expectations[%d]: %v", i, err)
		}
		for target, st := range x.Statuses {
			if target != "nas" && target != "cloud" {
				add("expectations[%d].statuses: unknown target %q", i, target)
			}
			// The day verdict's words (timeline.CompareStatus): ok, none, fail, any, ?, or a word that must be in a
			// pass status (a fault code such as AAM-NAS-01, or a reason such as budget); the older status names too.
			if !contains([]string{"SUCCESS", "PARTIAL", "SKIPPED_FILES", "FAILED", "BLOCKED", "MISSED", "ABANDONED", "VERIFIED", "NONE",
				"ok", "none", "fail", "any", "?"}, st) && !statusWordRe.MatchString(st) {
				add("expectations[%d].statuses.%s: unknown status %q", i, target, st)
			}
		}
		// The year-state oracle (timeline.CompareYears, audit F9): "FY27-28/source" = "folder",
		// "FY26-27/nas" = "retired" (or "folder retired").
		for k, v := range x.Years {
			m := yearKeyRe.FindStringSubmatch(k)
			if m == nil {
				add(`expectations[%d].years: key %q must look like "FY26-27/nas" (source, nas or cloud)`, i, k)
				continue
			}
			words := strings.Fields(v)
			if len(words) == 0 {
				add("expectations[%d].years.%s: empty", i, k)
			}
			states := 0
			for _, w := range words {
				switch w {
				case "folder":
				case "active", "held", "retired", "unset":
					states++
					if m[1] == "source" {
						add("expectations[%d].years.%s: the source has no year state (%q)", i, k, w)
					}
				default:
					add("expectations[%d].years.%s: unknown word %q (folder, active, held, retired, unset)", i, k, w)
				}
			}
			if states > 1 {
				add("expectations[%d].years.%s: more than one state in %q", i, k, v)
			}
		}
	}

	if len(errs) > 0 {
		return errors.New("invalid scenario:\n  " + strings.Join(errs, "\n  "))
	}
	return nil
}

// File kinds the office actor can write.
var fileKinds = map[string]bool{"docx": true, "xlsx": true, "pdf": true, "jpg": true, "txt": true, "xml": true, "zip": true}

// Action kinds of the staff mix.
var actionKinds = map[string]bool{
	"create_folder": true, "add": true, "edit": true, "rename": true, "move": true, "delete": true,
	"copy_template": true, "same_size_rewrite": true, "mmap_write": true,
}

func checkParams(spec map[string]string, params map[string]any) []string {
	var out []string
	for _, k := range sortedKeys(params) {
		typ, ok := spec[k]
		if !ok {
			out = append(out, fmt.Sprintf("unknown parameter %q (known: %s)", k, keys(spec)))
			continue
		}
		v := params[k]
		good := false
		switch typ {
		case "int":
			_, good = v.(int64)
		case "float":
			switch v.(type) {
			case int64, float64:
				good = true
			}
		case "string":
			_, good = v.(string)
		case "bool":
			_, good = v.(bool)
		}
		if !good {
			out = append(out, fmt.Sprintf("parameter %q must be %s, got %T", k, typ, v))
		}
	}
	return out
}

// StartDate returns lab day 1 at 00:00 Indian time.
func (s *Scenario) StartDate() (time.Time, error) {
	return time.ParseInLocation("2006-01-02", s.Lane.Start, buildinfo.IST())
}

// DayDate returns the start of lab day n (1-based) in Indian time.
func (s *Scenario) DayDate(n int) time.Time {
	d, _ := s.StartDate()
	return d.AddDate(0, 0, n-1)
}

// EventDays returns the first and last lab day of a "day" or "days" value.
func (s *Scenario) EventDays(day int, days string) (int, int, error) {
	if day != 0 && days != "" {
		return 0, 0, errors.New(`give either day or days, not both`)
	}
	first, last := day, day
	if days != "" {
		m := rangeRe.FindStringSubmatch(days)
		if m == nil {
			return 0, 0, fmt.Errorf(`days must look like "4..7", got %q`, days)
		}
		first, _ = strconv.Atoi(m[1])
		last, _ = strconv.Atoi(m[2])
		if last < first {
			return 0, 0, fmt.Errorf("days %q ends before it starts", days)
		}
	}
	if first < 1 {
		return 0, 0, errors.New("day is required and starts at 1")
	}
	if s.Lane.Days > 0 && last > s.Lane.Days {
		return 0, 0, fmt.Errorf("day %d is after the lane's last day %d", last, s.Lane.Days)
	}
	return first, last, nil
}

// ResolvedData is the starting tree after defaults and overrides.
type ResolvedData struct {
	Years       []string
	FilesByYear map[string]int
	MinFileSize int64
	MaxFileSize int64
	Clients     int
}

// Profile resolves the data group against its standard size.
func (s *Scenario) Profile() (ResolvedData, error) {
	d := s.Data
	var p SizeProfile
	switch d.Size {
	case "custom":
		p = SizeProfile{Name: "custom", Clients: 10}
		if d.FilesTotal == 0 && d.FilesPerYear == 0 {
			return ResolvedData{}, errors.New(`size "custom" needs files_total or files_per_year`)
		}
		if d.MinFileSize == "" || d.MaxFileSize == "" {
			return ResolvedData{}, errors.New(`size "custom" needs min_file_size and max_file_size`)
		}
	default:
		var ok bool
		if p, ok = Sizes[d.Size]; !ok {
			return ResolvedData{}, fmt.Errorf(`size must be one of demo, small, office, full, custom; got %q`, d.Size)
		}
	}
	if d.FilesTotal < 0 || d.FilesPerYear < 0 || d.ClientsPerYr < 0 {
		return ResolvedData{}, errors.New("files_total, files_per_year and clients_per_year must not be negative")
	}
	if d.FilesTotal > 0 && d.FilesPerYear > 0 {
		return ResolvedData{}, errors.New("give files_total or files_per_year, not both")
	}
	if d.FilesTotal > 0 {
		p.FilesTotal, p.FilesPerYear = d.FilesTotal, 0
	}
	if d.FilesPerYear > 0 {
		p.FilesTotal, p.FilesPerYear = 0, d.FilesPerYear
	}
	if d.MinFileSize != "" {
		v, err := ParseSize(d.MinFileSize)
		if err != nil {
			return ResolvedData{}, fmt.Errorf("min_file_size: %v", err)
		}
		p.MinFileSize = v
	}
	if d.MaxFileSize != "" {
		v, err := ParseSize(d.MaxFileSize)
		if err != nil {
			return ResolvedData{}, fmt.Errorf("max_file_size: %v", err)
		}
		p.MaxFileSize = v
	}
	if p.MinFileSize < 0 || p.MaxFileSize < p.MinFileSize {
		return ResolvedData{}, fmt.Errorf("file size range %d..%d is not valid", p.MinFileSize, p.MaxFileSize)
	}
	if d.ClientsPerYr > 0 {
		p.Clients = d.ClientsPerYr
	}
	scale := d.Scale
	if scale == 0 {
		scale = 1
	}
	if scale < 0 {
		return ResolvedData{}, errors.New("scale must not be negative")
	}
	years := d.Years
	if len(years) == 0 {
		start, err := s.StartDate()
		if err != nil {
			return ResolvedData{}, errors.New("years cannot default without a valid lane.start")
		}
		cur := FYStart(start)
		years = []string{FYName(cur - 1), FYName(cur)}
	}
	seen := map[string]bool{}
	for _, y := range years {
		if y == "" || strings.ContainsAny(y, `\/:*?"<>|`) {
			return ResolvedData{}, fmt.Errorf("year folder name %q is not a valid folder name", y)
		}
		if seen[strings.ToLower(y)] {
			return ResolvedData{}, fmt.Errorf("year folder %q given twice", y)
		}
		seen[strings.ToLower(y)] = true
	}
	r := ResolvedData{Years: years, FilesByYear: map[string]int{}, MinFileSize: p.MinFileSize, MaxFileSize: p.MaxFileSize, Clients: p.Clients}
	if p.FilesTotal > 0 {
		total := int(math.Round(float64(p.FilesTotal) * scale))
		// Spread evenly; the remainder goes to the newest years.
		for i, y := range years {
			n := total / len(years)
			if i >= len(years)-total%len(years) {
				n++
			}
			r.FilesByYear[y] = n
		}
	} else {
		for _, y := range years {
			r.FilesByYear[y] = int(math.Round(float64(p.FilesPerYear) * scale))
		}
	}
	return r, nil
}

// FYStart returns the starting calendar year of the Indian financial year (April-March) containing t.
func FYStart(t time.Time) int {
	t = t.In(buildinfo.IST())
	if t.Month() >= time.April {
		return t.Year()
	}
	return t.Year() - 1
}

// FYName returns the year folder name for the FY starting in April of start, "FY26-27".
func FYName(start int) string {
	return fmt.Sprintf("FY%02d-%02d", start%100, (start+1)%100)
}

var yearLikeRe = regexp.MustCompile(`(?i)^FY[ _-]?([0-9]{2}|[0-9]{4})(?: ?[-_] ?| )([0-9]{2}|[0-9]{4})$`)

// LooksLikeYear reports whether a folder name is a year folder name such as "FY26-27" (the harness's own
// copy of the rule; it does not import the product's year package).
func LooksLikeYear(name string) bool { return yearLikeRe.MatchString(strings.TrimSpace(name)) }

// YearStartOf returns the starting calendar year of a year folder name ("FY26-27" -> 2026), 0 when the
// name is not a year folder.
func YearStartOf(name string) int {
	m := yearLikeRe.FindStringSubmatch(strings.TrimSpace(name))
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	if len(m[1]) == 2 {
		n += 2000
	}
	return n
}

// ClosedBefore is the judge's open-year rule (judge.Options.ClosedBefore, P191, P194): in year mode,
// years that started before the financial year of the lane's first day are closed and never backed up
// by the program. 0 (nothing closed) in whole mode.
func (s *Scenario) ClosedBefore() int {
	if s.Program.Mode != "year" {
		return 0
	}
	return FYStart(s.DayDate(1))
}

// OpenYear reports whether the year folder name is open by ClosedBefore (true for a name that is not a
// year folder, and for every name in whole mode).
func (s *Scenario) OpenYear(name string) bool {
	cb := s.ClosedBefore()
	y := YearStartOf(name)
	return cb == 0 || y == 0 || y >= cb
}

// ParseSize parses "1.5GB", "512KB", "300" (bytes). Units are binary (1 KB = 1024 bytes).
func ParseSize(s string) (int64, error) {
	m := sizeRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, fmt.Errorf("%q is not a size such as 5MB", s)
	}
	f, _ := strconv.ParseFloat(m[1], 64)
	mult := map[string]int64{"": 1, "B": 1, "KB": kb, "MB": mb, "GB": gb, "TB": 1024 * gb}[strings.ToUpper(m[2])]
	return int64(f * float64(mult)), nil
}

// ParseHHMM returns the minutes after midnight of "HH:MM".
func ParseHHMM(s string) (int, error) {
	m := hhmmRe.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("%q is not HH:MM", s)
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	return h*60 + mi, nil
}

// Weekday parses a weekday name ("mon").
func Weekday(s string) (time.Weekday, bool) {
	d, ok := weekday[strings.ToLower(s)]
	return d, ok
}

// NotImplemented lists every input the H3 controller does not act on, so nothing is silently ignored.
// Events that act on the installed product are listed by NeedsProduct instead.
func (s *Scenario) NotImplemented() []string {
	var out []string
	for i, e := range s.Events {
		if sp, ok := Spec(e.Actor, e.Event); ok && sp.NotAvailable != "" {
			out = append(out, fmt.Sprintf("events[%d] %s %s (day %s): not available yet: %s", i, e.Actor, e.Event, dayText(e.Day, e.Days), sp.NotAvailable))
		}
	}
	for i, a := range s.Operator.Actions {
		if sp := Operators[a.Action]; sp.Via == "" {
			out = append(out, fmt.Sprintf("operator.actions[%d] %s (day %d): not available yet: %s", i, a.Action, a.Day, sp.Note))
		}
	}
	if len(s.Expectations) > 0 {
		out = append(out, fmt.Sprintf("expectations (%d entries): statuses, mails and year states are judged from H4; H3 shows them as notes", len(s.Expectations)))
	}
	m := s.Machine
	if m.DataVolumeGB != 0 || m.BWLimitNAS != "" || m.BWLimitCloud != "" {
		out = append(out, "machine.data_volume_gb and bandwidth limits: need the lab install (H2)")
	}
	return out
}

// NeedsProduct lists the events and operator actions that act on the installed lab product. A dry run
// reports each as "needs the product" when it comes due.
func (s *Scenario) NeedsProduct() []string {
	var out []string
	for i, e := range s.Events {
		if sp, ok := Spec(e.Actor, e.Event); ok && sp.NeedsProduct && sp.NotAvailable == "" {
			out = append(out, fmt.Sprintf("events[%d] %s %s (day %s)", i, e.Actor, e.Event, dayText(e.Day, e.Days)))
		}
	}
	for i, a := range s.Operator.Actions {
		if Operators[a.Action].Via != "" {
			out = append(out, fmt.Sprintf("operator.actions[%d] %s (day %d)", i, a.Action, a.Day))
		}
	}
	m := s.Machine
	if m.Cores != 0 || m.MemoryCapMB != 0 {
		out = append(out, "machine.cores and memory_cap_mb (limits on the lab service)")
	}
	return out
}

func dayText(day int, days string) string {
	if days != "" {
		return days
	}
	return strconv.Itoa(day)
}

// Param helpers for the controller.

// ParamString returns a string parameter or def.
func (e Event) ParamString(k, def string) string {
	if v, ok := e.Params[k].(string); ok {
		return v
	}
	return def
}

// ParamInt returns an int parameter or def.
func (e Event) ParamInt(k string, def int) int {
	if v, ok := e.Params[k].(int64); ok {
		return int(v)
	}
	return def
}

// ParamBool returns a bool parameter or def.
func (e Event) ParamBool(k string, def bool) bool {
	if v, ok := e.Params[k].(bool); ok {
		return v
	}
	return def
}

// ParamFloat returns a number parameter or def.
func (e Event) ParamFloat(k string, def float64) float64 {
	switch v := e.Params[k].(type) {
	case int64:
		return float64(v)
	case float64:
		return v
	}
	return def
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func keys[V any](m map[string]V) string {
	return strings.Join(sortedKeys(m), ", ")
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
