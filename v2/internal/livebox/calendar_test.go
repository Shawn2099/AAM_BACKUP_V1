//go:build livebox

package livebox

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/fy"
	"aam/internal/core/guard"
	"aam/internal/core/sched"
	"aam/internal/core/schedule"
)

// Goldens: testdata/calendar_s14_python.json (2026-12-25, 14 days) and testdata/calendar_a2r_python.json
// (2026-10-01, 728 days). Generated from the Python calendar generator tools/livebox/calendar.py in the
// aam_rclone checkout at commit f356499469dcf8ea493e9108d9c4468476724a2a (HEAD on 2026-11-29), by the
// script of LIVEBOX_GO_TESTMATRIX_2026-11-29.md section 3. The goldens are read only here.
const calPythonCommit = "f356499469dcf8ea493e9108d9c4468476724a2a"

// calDelta is one explicit, reviewed Go-vs-Python difference of backup pass FY sets. It is keyed by date
// and target and must match exactly; any other difference fails. Python rows whose run_suffix contains
// "-rollover-final" are not part of the comparison (they are the 06:00 rollover rows; Go has no rollover
// job, and calCheckFinals pins them to the switch days).
type calDelta struct {
	Date   string
	Target string
	GoFYs  []string // expected Go backup pass FYs of the target on that day (sorted)
	PyFYs  []string // expected Python backup FYs of the target on that day, finals excluded (sorted)
	Reason string
}

// calP181Dec31 reports a 31 December: the Python goldens activate the next FY on that day (06:00 rollover
// check), Go from 00:00 on 1 January (P181, fy.overlap_activate_on = 01-01). The goldens are not edited.
func calP181Dec31(date string) bool { return strings.HasSuffix(date, "-12-31") }

const (
	calReasonActivation = "P181: Go activates the next FY from 00:00 on 1 Jan; the Python goldens activate it on 31 Dec (06:00 rollover check), so Python's 21:01 lan run of 31 Dec has the next FY and Go's 21:01 NAS run does not. On 1 Jan both have it (Go from 00:00, LB-CAL-10)."
	calReasonSwitch     = "Switch day. Go keeps the previous-FY pass (order 1) on this target until its first backup occurrence of the day, the 21:01 NAS run, which retires it. Python's 21:01 lan row carries only the new FY; its closing-FY backup is the 06:00 rollover-final row, which is excluded from this comparison."
)

// calBackupDeltas is the explicit exception table of LB-CAL-05. Dates are IST. The 1 Apr switch day has
// Python 5 raw backup rows (cloud 3, lan 2: 02:01 configured + next, 06:00 final cloud, 21:01 lan, 06:00
// final lan) and Go 4 (cloud 2, nas 2). Without the two finals, Python has cloud 2 and lan 1.
var calBackupDeltas = []calDelta{
	{"2026-12-31", TargetNAS, []string{"FY26-27"}, []string{"FY26-27", "FY27-28"}, calReasonActivation},
	{"2027-04-01", TargetNAS, []string{"FY26-27", "FY27-28"}, []string{"FY27-28"}, calReasonSwitch},
	{"2027-12-31", TargetNAS, []string{"FY27-28"}, []string{"FY27-28", "FY28-29"}, calReasonActivation},
	{"2028-04-01", TargetNAS, []string{"FY27-28", "FY28-29"}, []string{"FY28-29"}, calReasonSwitch},
}

// calDocumentedDeltas are the mail and event deltas that are not row-level (LB-CAL-06, LB-CAL-07).
const (
	calDeltaActivatedMail = "Python activated mail on 31 Dec; Go sends none (notify.go:819, GO-MAIL-01)"
	calDeltaAnnounceMail  = "Python announce mail on 1 Apr; Go sends none (notify.go:819, GO-MAIL-01)"
	calDeltaMonthlyTime   = "Python monthly report 08:30; Go monthly_report 08:00 (sched.MonthlyReportSchedule)"
	calDeltaRolloverTime  = "Python rollover_check 06:00; Go maintenance 05:00 (sched.MaintenanceSchedule), no rollover job"
	calDeltaNoAudit       = "Python weekly audit rows on Sundays; Go schedules none: the weekly full check runs inside the backup on check nights (P118, P120), LB-CAL-11"
	calDeltaPreInstallRpt = "Python mails the report due on the install day (a lane starting on a Monday or the 1st); its period ended at the install, so Go mails none (UI-M1, report.Build NotInstalled)"
)

type pyGolden struct {
	Generator string         `json:"generator"`
	Start     string         `json:"start"`
	Days      int            `json:"days"`
	Totals    map[string]int `json:"totals"`
	PerDay    []pyDay        `json:"per_day"`
}

type pyDay struct {
	Index            int            `json:"index"`
	Date             string         `json:"date"`
	Weekday          int            `json:"weekday"` // Mon=0
	ConfiguredFY     string         `json:"configured_fy"`
	ConfiguredFYEnd  string         `json:"configured_fy_end"`
	NextFYEnd        *string        `json:"next_fy_end"`
	IsSunday         bool           `json:"is_sunday"`
	IsMonday         bool           `json:"is_monday"`
	IsFirstOfMonth   bool           `json:"is_first_of_month"`
	IsLeapDay        bool           `json:"is_leap_day"`
	IsActivationDay  bool           `json:"is_activation_day"`
	IsSwitchDay      bool           `json:"is_switch_day"`
	OverlapActiveEnd bool           `json:"overlap_active_end"`
	BackupRows       [][]string     `json:"backup_rows"` // [leg, fy, pass_kind, run_suffix]
	AuditRows        [][]string     `json:"audit_rows"`  // [leg, fy, pass_kind]
	Mails            map[string]int `json:"mails"`
}

func calLoadGolden(t *testing.T, name string) pyGolden {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	var g pyGolden
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatalf("decode golden %s: %v", name, err)
	}
	if len(g.PerDay) != g.Days {
		t.Fatalf("golden %s: %d per_day rows, header says %d days", name, len(g.PerDay), g.Days)
	}
	return g
}

func calBuild(t *testing.T, start string, days int) []Day {
	t.Helper()
	d, err := fy.ParseDate(start)
	if err != nil {
		t.Fatalf("start %s: %v", start, err)
	}
	out, err := BuildCalendar(DefaultLaneConfig(), d, days)
	if err != nil {
		t.Fatalf("BuildCalendar(%s, %d): %v", start, days, err)
	}
	if len(out) != days {
		t.Fatalf("BuildCalendar(%s, %d) returned %d days", start, days, len(out))
	}
	return out
}

// calGoFYs returns the sorted FYs of the passes of one job and target on a Go day.
func calGoFYs(d Day, job, target string) []string {
	var out []string
	for _, p := range d.Passes {
		if p.Job == job && p.Target == target {
			out = append(out, p.FY)
		}
	}
	sort.Strings(out)
	return out
}

// calPyBackupFYs returns the sorted FYs of the Python backup rows of one target (finals excluded).
func calPyBackupFYs(d pyDay, target string) []string {
	leg := map[string]string{TargetCloud: "cloud", TargetNAS: "lan"}[target]
	var out []string
	for _, r := range d.BackupRows {
		if r[0] == leg && !calIsFinal(r[3]) {
			out = append(out, r[1])
		}
	}
	sort.Strings(out)
	return out
}

func calIsFinal(suffix string) bool {
	return strings.HasPrefix(suffix, "-rollover-final")
}

// calPyAuditFYs returns the sorted FYs of the Python audit rows of one target.
func calPyAuditFYs(d pyDay, target string) []string {
	leg := map[string]string{TargetCloud: "audit_cloud", TargetNAS: "audit_lan"}[target]
	var out []string
	for _, r := range d.AuditRows {
		if r[0] == leg {
			out = append(out, r[1])
		}
	}
	sort.Strings(out)
	return out
}

func calSameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func calIST(d fy.Date, hh, mm int) time.Time {
	return time.Date(d.Y, d.M, d.D, hh, mm, 0, 0, buildinfo.IST())
}

func calDayByDate(t *testing.T, days []Day, date string) Day {
	t.Helper()
	for _, d := range days {
		if d.Date.String() == date {
			return d
		}
	}
	t.Fatalf("date %s not in calendar", date)
	return Day{}
}

// calGoldenDates is the set of dates of a golden, for stale-exception checks.
func calGoldenDates(g pyGolden) map[string]bool {
	m := map[string]bool{}
	for _, d := range g.PerDay {
		m[d.Date] = true
	}
	return m
}

// LB-CAL-01: the Go date flags equal Python for every day of both goldens.
func TestLBCAL01_DateFlagsMatchPython(t *testing.T) {
	for _, tc := range []struct {
		name, start string
		days        int
	}{
		{"calendar_s14_python.json", "2026-12-25", 14},
		{"calendar_a2r_python.json", "2026-10-01", 728},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := calLoadGolden(t, tc.name)
			days := calBuild(t, tc.start, tc.days)
			leap := 0
			for i, py := range g.PerDay {
				gd := days[i]
				if gd.Date.String() != py.Date {
					t.Fatalf("day %d: date %s, python %s", i, gd.Date.String(), py.Date)
				}
				// Python Monday=0; Go time.Weekday Sunday=0.
				if wantGo := (py.Weekday + 1) % 7; int(gd.Weekday) != wantGo {
					t.Errorf("%s: weekday go=%d want=%d", py.Date, gd.Weekday, wantGo)
				}
				if gd.Flags.Sunday != py.IsSunday {
					t.Errorf("%s: sunday go=%v py=%v", py.Date, gd.Flags.Sunday, py.IsSunday)
				}
				if gd.Flags.Monday != py.IsMonday {
					t.Errorf("%s: monday go=%v py=%v", py.Date, gd.Flags.Monday, py.IsMonday)
				}
				if gd.Flags.FirstOfMonth != py.IsFirstOfMonth {
					t.Errorf("%s: first-of-month go=%v py=%v", py.Date, gd.Flags.FirstOfMonth, py.IsFirstOfMonth)
				}
				if gd.Flags.LeapDay != py.IsLeapDay {
					t.Errorf("%s: leap day go=%v py=%v", py.Date, gd.Flags.LeapDay, py.IsLeapDay)
				}
				if py.IsLeapDay {
					leap++
				}
			}
			if tc.days == 728 && leap != 1 {
				t.Errorf("A2R must contain exactly one leap day (2028-02-29), found %d", leap)
			}
		})
	}
}

// LB-CAL-02: the Go activation days are the Python is_activation_day days moved one day later (P181:
// Python activates on 31 Dec, Go on 1 Jan), so 1 Jan 2027 and 1 Jan 2028 in A2R.
func TestLBCAL02_ActivationDays(t *testing.T) {
	for _, tc := range []struct {
		name, start string
		days        int
		want        []string
	}{
		{"calendar_s14_python.json", "2026-12-25", 14, []string{"2027-01-01"}},
		{"calendar_a2r_python.json", "2026-10-01", 728, []string{"2027-01-01", "2028-01-01"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := calLoadGolden(t, tc.name)
			days := calBuild(t, tc.start, tc.days)
			var goAct, pyAct []string
			for i, d := range days {
				if d.Flags.ActivationDay {
					goAct = append(goAct, d.Date.String())
				}
				if g.PerDay[i].IsActivationDay && i+1 < len(g.PerDay) {
					pyAct = append(pyAct, g.PerDay[i+1].Date) // P181: one day later
				}
			}
			if !calSameStrings(goAct, pyAct) {
				t.Errorf("activation days go=%v python=%v", goAct, pyAct)
			}
			if !calSameStrings(goAct, tc.want) {
				t.Errorf("activation days go=%v want=%v", goAct, tc.want)
			}
		})
	}
}

// LB-CAL-03: days with a next-FY pass (order 2) equal Python overlap_active_end days, and the Go
// OverlapEnd flag equals Python overlap_active_end on every day.
func TestLBCAL03_OverlapDays(t *testing.T) {
	for _, tc := range []struct {
		name, start string
		days        int
	}{
		{"calendar_s14_python.json", "2026-12-25", 14},
		{"calendar_a2r_python.json", "2026-10-01", 728},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := calLoadGolden(t, tc.name)
			days := calBuild(t, tc.start, tc.days)
			nextDays := 0
			for i, d := range days {
				py := g.PerDay[i]
				hasNext := false
				for _, p := range d.Passes {
					if p.Order == fy.PassOrderNext {
						hasNext = true
					}
				}
				if hasNext {
					nextDays++
				}
				// P181 delta: Python activates on 31 Dec, Go on 1 Jan, so 31 Dec has no overlap in Go.
				pyOverlap := py.OverlapActiveEnd && !calP181Dec31(py.Date)
				if d.Flags.OverlapEnd != pyOverlap {
					t.Errorf("%s: overlap end go=%v py=%v (P181-adjusted)", py.Date, d.Flags.OverlapEnd, pyOverlap)
				}
				if hasNext != pyOverlap {
					t.Errorf("%s: next pass on day=%v, python overlap_active_end=%v (P181-adjusted)", py.Date, hasNext, pyOverlap)
				}
			}
			if tc.days == 728 && nextDays != 181 {
				t.Errorf("A2R overlap days = %d, want 181 (Python 183 minus the two 31 Decs, P181)", nextDays)
			}
		})
	}
}

// LB-CAL-04: the switch day (first day of the new date FY) equals Python is_switch_day.
func TestLBCAL04_SwitchDays(t *testing.T) {
	for _, tc := range []struct {
		name, start string
		days        int
		want        []string
	}{
		{"calendar_s14_python.json", "2026-12-25", 14, nil},
		{"calendar_a2r_python.json", "2026-10-01", 728, []string{"2027-04-01", "2028-04-01"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := calLoadGolden(t, tc.name)
			days := calBuild(t, tc.start, tc.days)
			var goSw, pySw []string
			for i, d := range days {
				if i > 0 && days[i-1].FY != d.FY {
					if !d.Flags.SwitchDay {
						t.Errorf("%s: FY changed %s->%s but SwitchDay is false", d.Date.String(), days[i-1].FY, d.FY)
					}
				}
				if d.Flags.SwitchDay {
					goSw = append(goSw, d.Date.String())
				}
				if g.PerDay[i].IsSwitchDay {
					pySw = append(pySw, g.PerDay[i].Date)
				}
			}
			if !calSameStrings(goSw, pySw) {
				t.Errorf("switch days go=%v python=%v", goSw, pySw)
			}
			if !calSameStrings(goSw, tc.want) {
				t.Errorf("switch days go=%v want=%v", goSw, tc.want)
			}
		})
	}
}

// calCheckFinals pins the Python rollover-final rows: they exist only on the switch days, two per day
// (cloud and lan, closing FY), so excluding them from LB-CAL-05 hides nothing else.
func calCheckFinals(t *testing.T, g pyGolden) {
	t.Helper()
	for _, py := range g.PerDay {
		n := 0
		for _, r := range py.BackupRows {
			if calIsFinal(r[3]) {
				n++
			}
		}
		want := 0
		if py.IsSwitchDay {
			want = 2
		}
		if n != want {
			t.Errorf("%s: python rollover-final rows=%d want=%d", py.Date, n, want)
		}
	}
}

// LB-CAL-05: per-day, per-target backup pass FYs equal Python backup_rows, except the explicit
// calBackupDeltas table (exact match on both sides). Python's Sunday audit rows have no Go counterpart
// (calDeltaNoAudit): Go plans no weekly_audit pass on any day.
func TestLBCAL05_BackupPassCounts(t *testing.T) {
	for _, tc := range []struct {
		name, start string
		days        int
	}{
		{"calendar_s14_python.json", "2026-12-25", 14},
		{"calendar_a2r_python.json", "2026-10-01", 728},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := calLoadGolden(t, tc.name)
			days := calBuild(t, tc.start, tc.days)
			calCheckFinals(t, g)
			dates := calGoldenDates(g)
			used := map[string]bool{}
			pyAudits := 0
			for i, d := range days {
				py := g.PerDay[i]
				for _, target := range []string{TargetCloud, TargetNAS} {
					goSet := calGoFYs(d, JobBackup, target)
					pySet := calPyBackupFYs(py, target)
					if calSameStrings(goSet, pySet) {
						continue
					}
					key := py.Date + "/" + target
					matched := false
					for _, dl := range calBackupDeltas {
						if dl.Date == py.Date && dl.Target == target {
							matched = true
							used[key] = true
							if !calSameStrings(goSet, dl.GoFYs) || !calSameStrings(pySet, dl.PyFYs) {
								t.Errorf("%s %s: delta table mismatch go=%v (want %v) py=%v (want %v)",
									py.Date, target, goSet, dl.GoFYs, pySet, dl.PyFYs)
							}
						}
					}
					if !matched {
						t.Errorf("%s %s: backup passes go=%v python=%v (no exception)", py.Date, target, goSet, pySet)
					}
				}
				for _, target := range []string{TargetCloud, TargetNAS} {
					if goA := calGoFYs(d, JobWeeklyAudit, target); len(goA) > 0 {
						t.Errorf("%s %s: audit passes go=%v, want none (%s)", py.Date, target, goA, calDeltaNoAudit)
					}
					pyAudits += len(calPyAuditFYs(py, target))
				}
			}
			t.Logf("documented delta: %d python audit passes, go 0 (%s)", pyAudits, calDeltaNoAudit)
			for _, dl := range calBackupDeltas {
				if !dates[dl.Date] {
					continue
				}
				if !used[dl.Date+"/"+dl.Target] {
					t.Errorf("exception %s %s is stale: the days now match Python", dl.Date, dl.Target)
				}
			}
			t.Logf("%s: python totals rows_cloud=%d rows_lan=%d (raw, finals included)", tc.name, g.Totals["rows_cloud"], g.Totals["rows_lan"])
		})
	}
}

// LB-CAL-06: weekly and monthly report mail counts per day equal Python. Activated and announce mails
// are Python-only (documented, expected 0 in Go). Problem mails are 0 on a healthy lane in both.
func TestLBCAL06_MailCounts(t *testing.T) {
	for _, tc := range []struct {
		name, start string
		days        int
	}{
		{"calendar_s14_python.json", "2026-12-25", 14},
		{"calendar_a2r_python.json", "2026-10-01", 728},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := calLoadGolden(t, tc.name)
			days := calBuild(t, tc.start, tc.days)
			var goWeekly, goMonthly, goFirst int
			pyWeeklyTotal, pyMonthlyTotal := g.Totals["weekly"], g.Totals["monthly"]
			for i, d := range days {
				py := g.PerDay[i]
				pyW, pyM := py.Mails["weekly"], py.Mails["monthly"]
				if i == 0 && (pyW != 0 || pyM != 0) {
					// Day 0 is the install day (00:00): a report due on it covers a period that ended at the install.
					t.Logf("documented delta %s: python weekly=%d monthly=%d, go 0 (%s)", py.Date, pyW, pyM, calDeltaPreInstallRpt)
					pyWeeklyTotal -= pyW
					pyMonthlyTotal -= pyM
					pyW, pyM = 0, 0
				}
				w, m := 0, 0
				for _, mail := range d.Mails {
					switch mail.Kind {
					case MailReportWeekly:
						w += mail.Count
					case MailReportMonthly:
						m += mail.Count
					case MailFirstUpload:
						goFirst++
					default:
						t.Errorf("%s: unexpected Go mail kind %q on a healthy lane", py.Date, mail.Kind)
					}
				}
				goWeekly += w
				goMonthly += m
				if w != pyW {
					t.Errorf("%s: weekly mails go=%d python=%d", py.Date, w, pyW)
				}
				if m != pyM {
					t.Errorf("%s: monthly mails go=%d python=%d", py.Date, m, pyM)
				}
				if py.Mails["problem"] != 0 {
					t.Errorf("%s: python problem mails=%d on a healthy lane", py.Date, py.Mails["problem"])
				}
				// Documented Python-only mails: they must stay Python-only (Go has no such kind).
				if py.Mails["activated"] != 0 || py.Mails["announce"] != 0 {
					t.Logf("documented delta %s: python activated=%d announce=%d, go 0 (%s; %s)",
						py.Date, py.Mails["activated"], py.Mails["announce"], calDeltaActivatedMail, calDeltaAnnounceMail)
				}
			}
			if goWeekly != pyWeeklyTotal || goMonthly != pyMonthlyTotal {
				t.Errorf("totals weekly go=%d python=%d, monthly go=%d python=%d (after the documented install-day delta)",
					goWeekly, pyWeeklyTotal, goMonthly, pyMonthlyTotal)
			}
			// P201: the first-upload INFO (AAM-RUN-07) is not mailed, so the calendar plans none.
			if goFirst != 0 {
				t.Errorf("first-upload INFO mails = %d, want 0 (P201)", goFirst)
			}
		})
	}
}

// LB-CAL-07: every Go event instant is an occurrence of its job spec (schedule.Latest returns the
// instant itself), and the counts per job per day follow the specs. Monthly is at 08:00 (Python 08:30,
// calDeltaMonthlyTime) and maintenance at 05:00 (Python rollover 06:00, calDeltaRolloverTime).
func TestLBCAL07_EventTimes(t *testing.T) {
	lane := DefaultLaneConfig()
	cloud := mustSpec(t, lane.CloudSchedule)
	nas := mustSpec(t, lane.NASSchedule)
	maint := mustSpec(t, sched.MaintenanceSchedule)
	weekly := mustSpec(t, sched.WeeklyReportSchedule)
	monthly := mustSpec(t, sched.MonthlyReportSchedule)

	if monthly.Hour != 8 || monthly.Minute != 0 {
		t.Fatalf("monthly report spec = %02d:%02d, want 08:00", monthly.Hour, monthly.Minute)
	}
	if maint.Hour != 5 || maint.Minute != 0 {
		t.Fatalf("maintenance spec = %02d:%02d, want 05:00", maint.Hour, maint.Minute)
	}

	days := calBuild(t, "2026-10-01", 728)
	for _, d := range days {
		counts := map[string]int{}
		for _, ev := range d.Events {
			key := ev.Job
			if ev.Target != "" {
				key += "/" + ev.Target
			}
			counts[key]++
			var spec schedule.Spec
			switch {
			case ev.Job == JobBackup && ev.Target == TargetCloud:
				spec = cloud
			case ev.Job == JobBackup && ev.Target == TargetNAS:
				spec = nas
			case ev.Job == JobMaintenance:
				spec = maint
			case ev.Job == JobWeeklyReport:
				spec = weekly
			case ev.Job == JobMonthlyReport:
				spec = monthly
			case ev.Job == JobProbe0900:
				if ev.At.Hour() != 9 || ev.At.Minute() != 0 {
					t.Errorf("%s: probe_0900 at %s", d.Date.String(), ev.At.Format("15:04"))
				}
				continue
			case ev.Job == JobProbe2330:
				if ev.At.Hour() != 23 || ev.At.Minute() != 30 {
					t.Errorf("%s: probe_2330 at %s", d.Date.String(), ev.At.Format("15:04"))
				}
				continue
			default:
				t.Fatalf("%s: unknown job %q", d.Date.String(), ev.Job)
			}
			if got := schedule.Latest(spec, ev.At); !got.Equal(ev.At) {
				t.Errorf("%s %s/%s: event at %s is not an occurrence (Latest=%s)",
					d.Date.String(), ev.Job, ev.Target, ev.At.Format(time.RFC3339), got.Format(time.RFC3339))
			}
		}
		if counts["backup/cloud"] != 1 || counts["backup/nas"] != 1 || counts[JobMaintenance] != 1 {
			t.Errorf("%s: daily events cloud=%d nas=%d maintenance=%d, want 1 each",
				d.Date.String(), counts["backup/cloud"], counts["backup/nas"], counts[JobMaintenance])
		}
		if counts[JobProbe0900] != 1 || counts[JobProbe2330] != 1 {
			t.Errorf("%s: probes 09:00=%d 23:30=%d, want 1 each", d.Date.String(), counts[JobProbe0900], counts[JobProbe2330])
		}
		// No scheduled weekly_audit (calDeltaNoAudit): an audit event would fail as an unknown job above.
		wantWeekly := 0
		if d.Weekday == time.Monday {
			wantWeekly = 1
		}
		if counts[JobWeeklyReport] != wantWeekly {
			t.Errorf("%s: weekly_report events %d, want %d", d.Date.String(), counts[JobWeeklyReport], wantWeekly)
		}
		wantMonthly := 0
		if d.Flags.FirstOfMonth {
			wantMonthly = 1
		}
		if counts[JobMonthlyReport] != wantMonthly {
			t.Errorf("%s: monthly_report events %d, want %d", d.Date.String(), counts[JobMonthlyReport], wantMonthly)
		}
		for _, ev := range d.Events {
			if ev.Job == JobMonthlyReport && (ev.At.Hour() != 8 || ev.At.Minute() != 0) {
				t.Errorf("%s: monthly report at %s, want 08:00", d.Date.String(), ev.At.Format("15:04"))
			}
		}
	}
}

func mustSpec(t *testing.T, s string) schedule.Spec {
	t.Helper()
	sp, err := schedule.Parse(s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return sp
}

// calAuditActive is the independent expectation of the previous-FY state at an occurrence: the
// previous FY of the 2026 install year is retired (install floor); in later FYs the previous pass is
// active from 1 Apr 00:00 until the first backup occurrence of the target on that day (the good run that
// retires it, 02:01 cloud or 21:01 nas), inclusive of that occurrence.
func calPrevActive(target string, job string, at time.Time) bool {
	cur := fy.Of(at)
	if cur.StartYear <= 2026 {
		return false
	}
	start := cur.Start()
	firstHH, firstMM := 2, 1
	if target == TargetNAS {
		firstHH, firstMM = 21, 1
	}
	firstBackup := time.Date(start.Year(), start.Month(), start.Day(), firstHH, firstMM, 0, 0, buildinfo.IST())
	if at.Before(firstBackup) {
		return true
	}
	return job == JobBackup && at.Equal(firstBackup)
}

// LB-CAL-08: the passes of every backup and audit occurrence equal fy.ExpectedPasses driven with the
// previous-FY state the calendar model implies (calPrevActive, computed independently of the calendar).
func TestLBCAL08_PassesMatchExpectedPasses(t *testing.T) {
	lane := DefaultLaneConfig()
	act, err := fy.ParseMonthDay(lane.ActivateOn)
	if err != nil {
		t.Fatal(err)
	}
	dl, err := fy.ParseMonthDay(lane.OldYearDeadline)
	if err != nil {
		t.Fatal(err)
	}
	cfg := fy.Config{Mode: fy.ModeFY, OverlapActivateOn: act, OldYearDeadline: dl}

	for _, tc := range []struct {
		start string
		days  int
	}{
		{"2026-12-25", 14},
		{"2026-10-01", 728},
	} {
		days := calBuild(t, tc.start, tc.days)
		occ := 0
		for _, d := range days {
			for _, ev := range d.Events {
				if ev.Job != JobBackup && ev.Job != JobWeeklyAudit {
					continue
				}
				occ++
				prevState := fy.StateRetired
				if calPrevActive(ev.Target, ev.Job, ev.At) {
					prevState = fy.StateActive
				}
				want, err := fy.ExpectedPasses(cfg, ev.At, fy.Effective{FY: fy.Of(ev.At).Prev(), State: prevState})
				if err != nil {
					t.Fatalf("ExpectedPasses %s %s/%s: %v", ev.At.Format(time.RFC3339), ev.Job, ev.Target, err)
				}
				var got []string
				for _, p := range d.Passes {
					if p.At.Equal(ev.At) && p.Job == ev.Job && p.Target == ev.Target {
						got = append(got, fmt.Sprintf("%d:%s", p.Order, p.FY))
					}
				}
				var wantS []string
				for _, p := range want {
					wantS = append(wantS, fmt.Sprintf("%d:%s", p.Order, p.FY))
				}
				if !calSameStrings(got, wantS) {
					t.Errorf("%s %s/%s at %s: passes go=%v expected=%v",
						d.Date.String(), ev.Job, ev.Target, ev.At.Format("15:04"), got, wantS)
				}
			}
		}
		if occ == 0 {
			t.Fatalf("%s: no backup or audit occurrences", tc.start)
		}
	}
}

// LB-CAL-09: FY folders per day equal fy.FoldersToCreate at 05:00 and the independent rule: the current
// FY always; the next FY from 1 Jan 00:00 IST of the current FY's second calendar year on (P181).
func TestLBCAL09_FYFolders(t *testing.T) {
	lane := DefaultLaneConfig()
	act, _ := fy.ParseMonthDay(lane.ActivateOn)
	dl, _ := fy.ParseMonthDay(lane.OldYearDeadline)
	cfg := fy.Config{Mode: fy.ModeFY, OverlapActivateOn: act, OldYearDeadline: dl}
	for _, tc := range []struct {
		start string
		days  int
	}{
		{"2026-12-25", 14},
		{"2026-10-01", 728},
	} {
		days := calBuild(t, tc.start, tc.days)
		for _, d := range days {
			noon := calIST(d.Date, 12, 0)
			cur := fy.Of(noon)
			want := []string{cur.Name()}
			activation := time.Date(cur.StartYear+1, time.January, 1, 0, 0, 0, 0, buildinfo.IST())
			at5 := calIST(d.Date, 5, 0)
			if !at5.Before(activation) {
				want = append(want, cur.Next().Name())
			}
			if !calSameStrings(d.FYFolders, want) {
				t.Errorf("%s: FY folders go=%v want=%v", d.Date.String(), d.FYFolders, want)
			}
			var lib []string
			for _, f := range fy.FoldersToCreate(cfg, at5) {
				lib = append(lib, f.Name())
			}
			if !calSameStrings(d.FYFolders, lib) {
				t.Errorf("%s: FY folders %v differ from fy.FoldersToCreate %v", d.Date.String(), d.FYFolders, lib)
			}
		}
	}
}

// LB-CAL-10: the 1 Jan 02:01 next-FY pass (P181; 31 Dec has none). Spec 05 s6.2 step 6 gives the next pass
// from 00:00 of the activation day, and decide.go step 5 creates the missing FY folder before the walk (order 2, MayCreate,
// parent present). The folder is then empty and the dest has 0 files, so G1 gives nothing_to_do, which
// the runner (measure.go:263-276) records as SUCCESS with reason nothing_to_do. Expected: SUCCESS.
// The walk on an empty new folder is the only way the row can be SUCCESS, so the test asserts the
// Decide path step by step. With the clock gate closed (MayCreate false) the same night is FAILED
// AAM-SRC-01: a dependency on the clock, not a calendar issue.
func TestLBCAL10_Jan1NextPassStatus(t *testing.T) {
	days := calBuild(t, "2026-12-25", 14)
	dec31 := calDayByDate(t, days, "2026-12-31")
	for _, p := range dec31.Passes {
		if p.Order == fy.PassOrderNext {
			t.Errorf("31 Dec: next-FY pass %+v, want none before 1 Jan (P181)", p)
		}
	}
	d := calDayByDate(t, days, "2027-01-01")

	for _, tc := range []struct {
		target string
		at     time.Time
	}{
		{TargetCloud, calIST(d.Date, 2, 1)},
		{TargetNAS, calIST(d.Date, 21, 1)},
	} {
		var next *PassExpect
		for i := range d.Passes {
			p := d.Passes[i]
			if p.Job == JobBackup && p.Target == tc.target && p.Order == fy.PassOrderNext {
				next = &d.Passes[i]
			}
		}
		if next == nil {
			t.Fatalf("1 Jan %s: no next-FY pass", tc.target)
		}
		if next.FY != "FY27-28" || !next.At.Equal(tc.at) {
			t.Errorf("1 Jan %s: next pass FY=%s at=%s, want FY27-28 at %s", tc.target, next.FY, next.At.Format("15:04"), tc.at.Format("15:04"))
		}
		if !reflect.DeepEqual(next.Allowed, []string{StatusSuccess}) {
			t.Errorf("1 Jan %s: next pass allowed=%v, want [SUCCESS]", tc.target, next.Allowed)
		}
	}

	zero := int64(0)
	facts := &guard.TargetFacts{MarkerPresent: true, MarkerID: "11111111-1111-4111-8111-111111111111", AdoptedID: "11111111-1111-4111-8111-111111111111"}

	// Step A: the folder is missing, the parent exists, the clock allows FY actions -> create_folder.
	a := guard.Decide(guard.Measurement{
		Target: facts, AdoptDone: true, DestFiles: &zero, Walk: &guard.Walk{Missing: true},
	}, guard.Inputs{Target: TargetCloud, Mode: "fy", PassOrder: fy.PassOrderNext, FY: "FY27-28", MayCreate: true})
	if a.Need != "create_folder" {
		t.Fatalf("step A: need=%q outcome=%q, want create_folder (verdicts=%v)", a.Need, a.Outcome, a.Verdicts)
	}

	// Step B: folder created, empty, dest empty -> nothing_to_do (SUCCESS per measure.go:263-276).
	b := guard.Decide(guard.Measurement{
		Target: facts, AdoptDone: true, DestFiles: &zero, FolderCreated: true, Walk: &guard.Walk{},
	}, guard.Inputs{Target: TargetCloud, Mode: "fy", PassOrder: fy.PassOrderNext, FY: "FY27-28", MayCreate: true})
	if b.Outcome != "nothing_to_do" || b.Reason != "nothing_to_do" {
		t.Fatalf("step B: outcome=%q reason=%q, want nothing_to_do", b.Outcome, b.Reason)
	}

	// Step C: clock gate closed -> the folder is not created and the missing source is G1 FAIL AAM-SRC-01.
	c := guard.Decide(guard.Measurement{
		Target: facts, AdoptDone: true, DestFiles: &zero, Walk: &guard.Walk{Missing: true},
	}, guard.Inputs{Target: TargetCloud, Mode: "fy", PassOrder: fy.PassOrderNext, FY: "FY27-28", MayCreate: false})
	if c.Outcome != "fail" || c.Code != "AAM-SRC-01" {
		t.Fatalf("step C: outcome=%q code=%q, want fail AAM-SRC-01 (clock-gated night)", c.Outcome, c.Code)
	}
}

// LB-CAL-11: the calendar is pure (same input, same output), days < 0 is an error, days == 0 is empty.
func TestLBCAL11_PureAndDaysGuard(t *testing.T) {
	lane := DefaultLaneConfig()
	start, err := fy.ParseDate("2026-12-25")
	if err != nil {
		t.Fatal(err)
	}
	a, err := BuildCalendar(lane, start, 14)
	if err != nil {
		t.Fatal(err)
	}
	b, err := BuildCalendar(lane, start, 14)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("same input gave different calendars")
	}
	if _, err := BuildCalendar(lane, start, -1); err == nil {
		t.Errorf("days=-1: want an error")
	}
	empty, err := BuildCalendar(lane, start, 0)
	if err != nil || len(empty) != 0 {
		t.Errorf("days=0: len=%d err=%v, want empty and no error", len(empty), err)
	}
	bad := lane
	bad.ActivateOn = "04-15"
	if _, err := BuildCalendar(bad, start, 1); err == nil {
		t.Errorf("activate on 04-15 (April-September): want an error")
	}
}

// LB-CAL-11: the weekly full check runs inside the backup on check nights (P88, P118, P120). Every backup pass
// of a check night has FullCheck, and so does the previous year's pass on any night (its final backup includes
// the full comparison, P84); no other pass has it, and no weekly_audit pass is planned. With the lane
// schedules, the NAS check night is the Saturday 21:01 run and the cloud one the Monday 02:01 run (Sunday night:
// the night is the run time minus 12 hours), so each target has exactly one check night a week.
func TestLBCAL11_CheckNights(t *testing.T) {
	days := calBuild(t, "2026-10-01", 728)
	perWeek := map[string]map[string]bool{} // target -> ISO week -> seen
	finals := 0                             // previous-year passes (final backups)
	for _, d := range days {
		for _, p := range d.Passes {
			if p.Job == JobWeeklyAudit {
				t.Fatalf("%s: planned weekly_audit pass %+v", d.Date.String(), p)
			}
			if p.Job != JobBackup {
				continue
			}
			wd := p.At.In(buildinfo.IST()).Weekday()
			want := (p.Target == TargetNAS && wd == time.Saturday) || (p.Target == TargetCloud && wd == time.Monday)
			final := p.Order == fy.PassOrderPrevious
			if final {
				finals++
			}
			if p.FullCheck != (want || final) {
				t.Errorf("%s %s %s at %s (%s): FullCheck=%v, want %v", d.Date.String(), p.Target, p.FY, p.At.Format("15:04"), wd, p.FullCheck, want)
			}
			if want {
				y, w := p.At.ISOWeek()
				key := fmt.Sprintf("%d-%02d", y, w)
				if perWeek[p.Target] == nil {
					perWeek[p.Target] = map[string]bool{}
				}
				perWeek[p.Target][key] = true
			}
		}
	}
	if finals == 0 {
		t.Error("no previous-year pass in 728 days: the final backup's full comparison is not covered")
	}
	for _, target := range []string{TargetCloud, TargetNAS} {
		if n := len(perWeek[target]); n < 103 || n > 105 {
			t.Errorf("%s: check nights in %d ISO weeks over 728 days, want about 104", target, n)
		}
	}
}
