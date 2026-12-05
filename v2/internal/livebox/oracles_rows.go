//go:build livebox

package livebox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/fy"
	"aam/internal/core/status"
	"aam/internal/core/verify"
	"aam/internal/store"
)

// PlannedPass is one run row the calendar expects for a day (calendar Day.Passes, field for field).
type PlannedPass struct {
	Job       string   // backup, maintenance, weekly_report or monthly_report (weekly_audit is never planned)
	Target    string   // cloud or nas; "" for jobs without a target
	FY        string   // FYyy-yy; "" for jobs without an FY
	Order     int      // pass_order: 0 current, 1 previous, 2 next
	Allowed   []string // healthy statuses for the row, for example SUCCESS
	FullCheck bool     // a backup pass of a check night: the row carries detail.full_check (GO-ROWS-02)
}

// PlannedMail is one mail the calendar expects on a day (calendar Day.Mails, field for field).
type PlannedMail struct {
	Kind     string // REPORT, INFO, ACTION, WARNING or RESOLVED
	Code     string // fault code; "weekly" or "monthly" for REPORT; "" matches any code of Kind
	Audience string // reports or alerts
	Count    int
}

// PlannedDay is the part of one simulated day the oracles read (calendar Day).
type PlannedDay struct {
	Date      time.Time // the sim day; only its IST calendar date is used
	Idle      bool      // no-change night: Sunday or 1-7 August (GO-ROWS-04)
	Passes    []PlannedPass
	Mails     []PlannedMail
	FYFolders []string // FY folders the source root must hold on this day (GO-FY-02)
}

// FYFacts are the lane facts the FY oracles need besides the database.
type FYFacts struct {
	Targets      []string  // backup targets, for example cloud and nas
	SourceRoot   string    // source.path; the FY folders live directly under it
	ConfigPath   string    // lane config.toml
	ConfigSHA256 string    // hex sha256 of config.toml at lane start; "" skips the comparison
	LaneStart    time.Time // config_changes rows before this are not counted
}

var fyFolderRE = regexp.MustCompile(`^FY\d{2}-\d{2}$`)

// istMidnight returns 00:00 IST of the calendar date of t.
func istMidnight(t time.Time) time.Time {
	l := t.In(buildinfo.IST())
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, buildinfo.IST())
}

// dayKeyIST is the IST calendar date of t as YYYY-MM-DD.
func dayKeyIST(t time.Time) string {
	return t.In(buildinfo.IST()).Format("2006-01-02")
}

// listAllRuns reads every runs row, newest first, in pages of 1000.
func listAllRuns(ctx context.Context, db *store.DB) ([]store.Run, error) {
	const page = 1000
	var out []store.Run
	var before int64
	for {
		rows, err := db.ListRuns(ctx, store.RunFilter{Limit: page, BeforeID: before})
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
		if len(rows) < page {
			return out, nil
		}
		before = rows[len(rows)-1].ID
	}
}

// newOracleResult builds the Check of one rule for one day: Pass with no violations, Fail otherwise.
func newOracleResult(id, day string, expected, observed any, violations []string) Check {
	c := Check{ID: id, Day: day, Expected: expected, Observed: observed}
	if len(violations) == 0 {
		c.Verdict = Pass
	} else {
		c.Verdict = Fail
		c.Evidence = violations
	}
	return c
}

func filterPasses(passes []PlannedPass, job string) []PlannedPass {
	var out []PlannedPass
	for _, p := range passes {
		if p.Job == job {
			out = append(out, p)
		}
	}
	return out
}

// dayRunsOf returns the rows of job whose scheduled_for falls on the IST date day, oldest first.
func dayRunsOf(runs []store.Run, job, day string) []store.Run {
	var out []store.Run
	for _, r := range runs {
		if r.Job == job && dayKeyIST(r.ScheduledFor) == day {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].ScheduledFor.Equal(out[j].ScheduledFor) {
			return out[i].ScheduledFor.Before(out[j].ScheduledFor)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func passKey(target, fyName string, order int) string {
	return fmt.Sprintf("%s/%s/%d", target, fyName, order)
}

// matchPassRows compares the planned rows of one job with the stored rows of that job on day. Each planned
// row consumes one stored row with the same target, FY and pass_order; its status must be in Allowed. Stored
// rows left over are unexpected, and the key sequence (scheduled order) must equal the planned order.
func matchPassRows(job, day string, passes []PlannedPass, runs []store.Run) (violations, expected, observed []string) {
	mine := dayRunsOf(runs, job, day)
	used := make([]bool, len(mine))
	var planKeys, gotKeys []string
	for _, p := range passes {
		planKeys = append(planKeys, passKey(p.Target, p.FY, p.Order))
		expected = append(expected, fmt.Sprintf("%s %s", passKey(p.Target, p.FY, p.Order), strings.Join(p.Allowed, "|")))
		idx := -1
		for i, r := range mine {
			if !used[i] && r.Target == p.Target && r.FY == p.FY && r.PassOrder == p.Order {
				idx = i
				break
			}
		}
		if idx < 0 {
			violations = append(violations, fmt.Sprintf("%s: no %s row for %s", day, job, passKey(p.Target, p.FY, p.Order)))
			continue
		}
		used[idx] = true
		if !containsString(p.Allowed, mine[idx].Status) {
			violations = append(violations, fmt.Sprintf("%s: %s %s status %s not in %v",
				day, job, passKey(p.Target, p.FY, p.Order), mine[idx].Status, p.Allowed))
		}
	}
	for i, r := range mine {
		gotKeys = append(gotKeys, passKey(r.Target, r.FY, r.PassOrder))
		observed = append(observed, fmt.Sprintf("%s %s", passKey(r.Target, r.FY, r.PassOrder), r.Status))
		if !used[i] {
			violations = append(violations, fmt.Sprintf("%s: unexpected %s row %d %s status %s",
				day, job, r.ID, passKey(r.Target, r.FY, r.PassOrder), r.Status))
		}
	}
	if len(planKeys) == len(gotKeys) && strings.Join(planKeys, ",") != strings.Join(gotKeys, ",") {
		violations = append(violations, fmt.Sprintf("%s: %s row order %v, expected %v", day, job, gotKeys, planKeys))
	}
	return violations, expected, observed
}

// matchFullChecks checks detail.full_check of the day's backup rows against the plan: a row of a planned pass
// with FullCheck must hold a check that ran with a HealthyFullCheck result; a row of a planned pass without it
// must hold none (on a healthy lane no check is owed from an earlier night). Rows with no planned pass are
// GO-ROWS-01's business.
func matchFullChecks(day string, passes []PlannedPass, runs []store.Run) (violations, expected, observed []string) {
	plan := map[string]bool{}
	for _, p := range passes {
		k := passKey(p.Target, p.FY, p.Order)
		plan[k] = p.FullCheck
		if p.FullCheck {
			expected = append(expected, fmt.Sprintf("%s full_check %s", k, strings.Join(HealthyFullCheck, "|")))
		}
	}
	for _, r := range dayRunsOf(runs, "backup", day) {
		k := passKey(r.Target, r.FY, r.PassOrder)
		want, planned := plan[k]
		if !planned {
			continue
		}
		rec, ok := verify.ParseFullCheckRecord(r.ScheduledFor, r.DetailJSON)
		switch {
		case want && !ok && nothingToDo(r):
			// The year was empty at both ends: the pass ends at the guard (core/runner/measure.go, nothing_to_do),
			// before the check step, so it owes and records no check. Not a missing check (first fill of a new FY folder).
			observed = append(observed, k+" nothing_to_do, no full_check owed")
		case !want && ok && rec.Ran && containsString(HealthyFullCheck, rec.Result) && fullCheckDueReason(r.DetailJSON) == verify.DueMissedNight && onlyEmptyBefore(runs, r):
			// P224: the earlier nothing_to_do row of this destination and year left the check night without a
			// record (FullCheckDue: a row on the check night itself counts), so the first backup with content
			// catches the check up. Only when every earlier row of the pair ended nothing_to_do.
			observed = append(observed, fmt.Sprintf("%s full_check ran=%v %s (check_missed catch-up after nothing_to_do)", k, rec.Ran, rec.Result))
		case !want && ok:
			observed = append(observed, fmt.Sprintf("%s full_check ran=%v %s", k, rec.Ran, rec.Result))
			violations = append(violations, fmt.Sprintf("%s: backup row %d %s has a full_check (ran=%v result=%q why=%q) on a night that is not a check night",
				day, r.ID, k, rec.Ran, rec.Result, rec.Why))
		case !want:
		case !ok:
			observed = append(observed, k+" no full_check")
			violations = append(violations, fmt.Sprintf("%s: backup row %d %s has no detail.full_check on a check night", day, r.ID, k))
		default:
			observed = append(observed, fmt.Sprintf("%s full_check ran=%v %s", k, rec.Ran, rec.Result))
			if !rec.Ran || !containsString(HealthyFullCheck, rec.Result) {
				violations = append(violations, fmt.Sprintf("%s: backup row %d %s full_check ran=%v result=%q why=%q, expected %v",
					day, r.ID, k, rec.Ran, rec.Result, rec.Why, HealthyFullCheck))
			}
		}
	}
	return violations, expected, observed
}

// nothingToDo reports whether the row ended with status_reason nothing_to_do.
func nothingToDo(r store.Run) bool { return r.StatusReason != nil && *r.StatusReason == "nothing_to_do" }

// fullCheckDueReason reads detail.full_check_due (why the runner decided a check was due), "" when absent.
func fullCheckDueReason(detailJSON string) string {
	var d struct {
		Due string `json:"full_check_due"`
	}
	if detailJSON == "" || json.Unmarshal([]byte(detailJSON), &d) != nil {
		return ""
	}
	return d.Due
}

// onlyEmptyBefore reports whether r is the first backup with content of its destination and year: it has at
// least one earlier backup row (lower id) of the same target and FY, and every one ended nothing_to_do (the year
// folder was empty at both ends, for example a new FY folder the user has not filled yet).
func onlyEmptyBefore(runs []store.Run, r store.Run) bool {
	n := 0
	for _, e := range runs {
		if e.Job != "backup" || e.Target != r.Target || e.FY != r.FY || e.ID >= r.ID {
			continue
		}
		if !nothingToDo(e) {
			return false
		}
		n++
	}
	return n > 0
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// RowsChecks returns GO-ROWS-01..05 for one day. now is the sim instant the drain finished (GO-ROWS-03).
func RowsChecks(ctx context.Context, db *store.DB, day PlannedDay, now time.Time) ([]Check, error) {
	runs, err := listAllRuns(ctx, db)
	if err != nil {
		return nil, err
	}
	dk := dayKeyIST(day.Date)
	var out []Check

	// GO-ROWS-01: backup rows per target x FY pass, scheduled on this IST date.
	v, e, o := matchPassRows("backup", dk, filterPasses(day.Passes, "backup"), runs)
	out = append(out, newOracleResult("GO-ROWS-01", dk, e, o, v))

	// GO-ROWS-02: the weekly full check (P118, P120). No weekly_audit row is scheduled (any planned one is
	// matched, so a lane that plans "Verify now" can still say so); a check night's backup row carries a
	// healthy detail.full_check, and a backup row of another night carries none.
	v, e, o = matchPassRows("weekly_audit", dk, filterPasses(day.Passes, "weekly_audit"), runs)
	fv, fe, fo := matchFullChecks(dk, filterPasses(day.Passes, "backup"), runs)
	out = append(out, newOracleResult("GO-ROWS-02", dk, append(e, fe...), append(o, fo...), append(v, fv...)))

	// GO-ROWS-03: nothing left QUEUED (due) or RUNNING after the drain.
	var stuck []string
	for _, r := range runs {
		switch {
		case r.Status == "RUNNING":
			stuck = append(stuck, fmt.Sprintf("row %d %s %s is still RUNNING", r.ID, r.Job, r.Target))
		case r.Status == "QUEUED" && (r.NotBefore == nil || !r.NotBefore.After(now)):
			stuck = append(stuck, fmt.Sprintf("row %d %s %s is QUEUED and due", r.ID, r.Job, r.Target))
		}
	}
	out = append(out, newOracleResult("GO-ROWS-03", dk, "0 QUEUED due, 0 RUNNING", len(stuck), stuck))

	// GO-ROWS-04: a no-change night transfers nothing and every backup row is SUCCESS.
	idle := Check{ID: "GO-ROWS-04", Day: dk, Expected: "SUCCESS, files_transferred=0 on idle nights"}
	if !day.Idle {
		idle.Verdict = NotRun
		idle.Observed = "not an idle night"
	} else {
		var idleViol []string
		for _, r := range dayRunsOf(runs, "backup", dk) {
			switch {
			case r.Status != "SUCCESS":
				idleViol = append(idleViol, fmt.Sprintf("row %d %s status %s on an idle night", r.ID, r.Target, r.Status))
			case r.FilesTransferred == nil || (*r.FilesTransferred != 0 && !onlyEmptyBefore(runs, r)):
				// onlyEmptyBefore: the first fill of a new FY folder (every earlier row nothing_to_do) is real
				// content to copy, not churn, even when the night itself is idle.
				idleViol = append(idleViol, fmt.Sprintf("row %d %s transferred %s files on an idle night",
					r.ID, r.Target, fmtInt64Ptr(r.FilesTransferred)))
			}
		}
		idle = newOracleResult("GO-ROWS-04", dk, idle.Expected, "checked", idleViol)
	}
	out = append(out, idle)

	// GO-ROWS-05: maintenance daily 05:00, weekly_report Mon 08:00, monthly_report 1st 08:00, and the
	// maintenance clock detail. A missing clock detail is a FINDING (the product does not persist it yet).
	var r5Exp, r5Obs, r5Viol []string
	for _, job := range []string{"maintenance", "weekly_report", "monthly_report"} {
		v, e, o := matchPassRows(job, dk, filterPasses(day.Passes, job), runs)
		if isReportJobName(job) {
			// 2.1 #56 (issue #102, GO-ROWS-05): a report whose mail failed has up to 6 retry rows. The chain is
			// judged here; GO-ROWS-06 records it.
			v, e, o = matchReportRows(job, dk, filterPasses(day.Passes, job), runs, now)
		}
		r5Viol = append(r5Viol, v...)
		r5Exp = append(r5Exp, e...)
		r5Obs = append(r5Obs, o...)
	}
	clockMissing := false
	for _, r := range dayRunsOf(runs, "maintenance", dk) {
		var detail struct {
			Clock json.RawMessage `json:"clock"`
		}
		if err := json.Unmarshal([]byte(r.DetailJSON), &detail); err != nil || len(detail.Clock) == 0 {
			clockMissing = true
			continue
		}
		if !clockDetailOK(detail.Clock) {
			r5Viol = append(r5Viol, fmt.Sprintf("%s: maintenance row %d clock detail %s, expected OK", dk, r.ID, detail.Clock))
		}
	}
	c5 := newOracleResult("GO-ROWS-05", dk, r5Exp, r5Obs, r5Viol)
	if c5.Verdict == Pass && clockMissing {
		c5.Verdict = Finding
		c5.Evidence = []string{fmt.Sprintf("%s: maintenance detail_json has no clock key", dk)}
	}
	out = append(out, c5)
	out = append(out, CheckReportRetryChain(dk, runs, now))
	return out, nil
}

// clockDetailOK accepts a clock detail that is the string OK or an object whose result (the product shape) or kind is OK.
func clockDetailOK(raw json.RawMessage) bool {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s == "OK"
	}
	// the product writes clockcheck.Result.DetailJSON(): {"result":"OK","skew_s":..,"source":..}
	var obj struct {
		Kind   string `json:"kind"`
		Result string `json:"result"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return obj.Result == "OK" || obj.Kind == "OK"
	}
	return false
}

func fmtInt64Ptr(p *int64) string {
	if p == nil {
		return "nil"
	}
	return fmt.Sprintf("%d", *p)
}

func deref64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// MetricChecks returns GO-MET-01..03 for the backup rows of one day.
func MetricChecks(ctx context.Context, db *store.DB, day PlannedDay) ([]Check, error) {
	runs, err := listAllRuns(ctx, db)
	if err != nil {
		return nil, err
	}
	dk := dayKeyIST(day.Date)
	rows := dayRunsOf(runs, "backup", dk)

	var m1 []string
	for _, r := range rows {
		fault := ""
		if r.FaultCode != nil {
			fault = *r.FaultCode
		}
		// GO-MET-01: SUCCESS has no fault, no errors, and a clean daily verify when files moved.
		if r.Status == "SUCCESS" {
			if fault != "" {
				m1 = append(m1, fmt.Sprintf("row %d %s SUCCESS with fault %s", r.ID, r.Target, fault))
			}
			if deref64(r.Errors) != 0 {
				m1 = append(m1, fmt.Sprintf("row %d %s SUCCESS with errors=%d", r.ID, r.Target, deref64(r.Errors)))
			}
			if deref64(r.FilesTransferred) > 0 {
				var d struct {
					Verify *verify.DailyVerdict `json:"verify"`
				}
				if err := json.Unmarshal([]byte(r.DetailJSON), &d); err != nil || d.Verify == nil {
					m1 = append(m1, fmt.Sprintf("row %d %s SUCCESS with %d files but no detail.verify",
						r.ID, r.Target, deref64(r.FilesTransferred)))
				} else if !d.Verify.Pass || d.Verify.Fault != "" {
					m1 = append(m1, fmt.Sprintf("row %d %s verify not clean: pass=%v fault=%q",
						r.ID, r.Target, d.Verify.Pass, d.Verify.Fault))
				}
			}
		}
	}
	return []Check{
		newOracleResult("GO-MET-01", dk, "SUCCESS: no fault, errors=0, clean verify when files moved", len(rows), m1),
	}, nil
}

// checkConfigAndFolders is the file part of GO-FY-02: the config.toml sha256 and the FY folders under the
// source root. notRun is true when no source root is configured.
func checkConfigAndFolders(day PlannedDay, facts FYFacts) (violations []string, observed any, notRun bool) {
	dk := dayKeyIST(day.Date)
	if facts.ConfigSHA256 != "" {
		raw, err := os.ReadFile(facts.ConfigPath)
		if err != nil {
			violations = append(violations, fmt.Sprintf("%s: read config %s: %v", dk, facts.ConfigPath, err))
		} else {
			sum := sha256.Sum256(raw)
			got := hex.EncodeToString(sum[:])
			if got != facts.ConfigSHA256 {
				violations = append(violations, fmt.Sprintf("%s: config.toml sha256 %s, expected %s", dk, got, facts.ConfigSHA256))
			}
		}
	}
	if facts.SourceRoot == "" {
		return violations, "no source root", true
	}
	entries, err := os.ReadDir(facts.SourceRoot)
	if err != nil {
		return append(violations, fmt.Sprintf("%s: read source root: %v", dk, err)), nil, false
	}
	var got []string
	for _, e := range entries {
		if e.IsDir() && fyFolderRE.MatchString(e.Name()) {
			got = append(got, e.Name())
		}
	}
	want := append([]string(nil), day.FYFolders...)
	sort.Strings(got)
	sort.Strings(want)
	observed = got
	// Folders of past years stay on the server; every folder of this day must exist and none may be later.
	have := map[string]bool{}
	for _, g := range got {
		have[g] = true
	}
	bad := false
	for _, w := range want {
		bad = bad || !have[w]
	}
	if len(want) > 0 && len(got) > 0 && got[len(got)-1] > want[len(want)-1] {
		bad = true
	}
	if bad {
		violations = append(violations, fmt.Sprintf("%s: FY folders %v, expected %v", dk, got, want))
	}
	return violations, observed, false
}

// FYChecks returns GO-FY-01..03 for one day.
//   - GO-FY-01: for each target with a previous-FY pass planned, fy_state is active until a good pass of that
//     FY exists, then retired. No fy_state key exists for the next FY.
//   - GO-FY-02: config.toml sha256 unchanged, no config_changes since lane start, and the FY folders under the
//     source root equal day.FYFolders.
//   - GO-FY-03: fy_retired_at:<target>:<prevFY> exists exactly when that FY is retired, and parses.
func FYChecks(ctx context.Context, db *store.DB, day PlannedDay, facts FYFacts) ([]Check, error) {
	dk := dayKeyIST(day.Date)
	dateT := istMidnight(day.Date)
	dayEnd := dateT.AddDate(0, 0, 1)
	cur := fy.Of(dateT)
	nextFY := cur.Next().Name()

	var f1, f3 []string
	var e1, o1 []string
	var e3, o3 []string
	for _, t := range facts.Targets {
		prevFY := ""
		for _, p := range filterPasses(day.Passes, "backup") {
			if p.Target == t && p.Order == 1 {
				prevFY = p.FY
			}
		}
		if prevFY != "" {
			st, ok, err := db.GetSetting(ctx, store.KeyFYState(t, prevFY))
			if err != nil {
				return nil, err
			}
			allRuns, err := listAllRuns(ctx, db)
			if err != nil {
				return nil, err
			}
			want := "active"
			for _, r := range allRuns {
				// any SUCCESS backup row of this (target, FY) scheduled on or before the day retires the pass
				// (status.RetiresYear: a SKIPPED_FILES row is good but never retires a year, R5)
				if r.Job == "backup" && r.Target == t && r.FY == prevFY && status.RetiresYear("backup", status.Status(r.Status)) &&
					dayKeyIST(r.ScheduledFor) <= dk {
					want = "retired"
					break
				}
			}
			e1 = append(e1, fmt.Sprintf("%s %s=%s", t, prevFY, want))
			o1 = append(o1, fmt.Sprintf("%s %s=%q present=%v", t, prevFY, st, ok))
			if !ok {
				f1 = append(f1, fmt.Sprintf("%s: fy_state:%s:%s missing", dk, t, prevFY))
			} else if st != want {
				f1 = append(f1, fmt.Sprintf("%s: fy_state:%s:%s is %q, expected %q", dk, t, prevFY, st, want))
			}

			retAt, hasRet, err := db.GetSetting(ctx, store.KeyFYRetiredAt(t, prevFY))
			if err != nil {
				return nil, err
			}
			e3 = append(e3, fmt.Sprintf("%s %s retired_at present iff retired", t, prevFY))
			o3 = append(o3, fmt.Sprintf("%s %s retired_at present=%v", t, prevFY, hasRet))
			switch {
			case want == "retired" && !hasRet:
				f3 = append(f3, fmt.Sprintf("%s: fy_retired_at:%s:%s missing on a retired FY", dk, t, prevFY))
			case want == "active" && hasRet:
				f3 = append(f3, fmt.Sprintf("%s: fy_retired_at:%s:%s set on an active FY", dk, t, prevFY))
			case hasRet:
				at, perr := time.Parse(time.RFC3339, retAt)
				if perr != nil {
					f3 = append(f3, fmt.Sprintf("%s: fy_retired_at:%s:%s not RFC3339: %q", dk, t, prevFY, retAt))
				} else if !at.Before(dayEnd) {
					f3 = append(f3, fmt.Sprintf("%s: fy_retired_at:%s:%s %s is after the day", dk, t, prevFY, retAt))
				}
			}
		}
		// The next FY never has a state key: the previous FY is the only one the product writes.
		_, hasNext, err := db.GetSetting(ctx, store.KeyFYState(t, nextFY))
		if err != nil {
			return nil, err
		}
		if hasNext {
			f1 = append(f1, fmt.Sprintf("%s: fy_state:%s:%s exists for the next FY", dk, t, nextFY))
		}
	}
	out := []Check{
		newOracleResult("GO-FY-01", dk, e1, o1, f1),
		newOracleResult("GO-FY-03", dk, e3, o3, f3),
	}

	// GO-FY-02 with its own config-change query.
	changes, err := db.ListConfigChanges(ctx, 1000)
	if err != nil {
		return nil, err
	}
	var f2 []string
	for _, c := range changes {
		if !c.At.Before(facts.LaneStart) && c.At.Before(dayEnd) {
			f2 = append(f2, fmt.Sprintf("%s: config_changes row %d at %s", dk, c.ID, c.At.Format(time.RFC3339)))
		}
	}
	fileViol, obs, notRun := checkConfigAndFolders(day, facts)
	f2 = append(f2, fileViol...)
	c2 := newOracleResult("GO-FY-02", dk, "config sha unchanged, no config_changes, FY folders == plan", obs, f2)
	if notRun && len(f2) == 0 {
		c2.Verdict = NotRun
	}
	out = append(out, c2)
	return out, nil
}
