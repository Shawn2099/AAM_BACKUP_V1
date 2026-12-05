//go:build sim

package labdb

import (
	"context"
	"fmt"
	"sort"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/sched"
	"aam/internal/store"
)

// The harness-timing check (audit fix F2, docs/reviews/2026-12-04_harness_honesty_audit.md). The program
// starts a job row within a tick of its due time (or its not_before), once the worker is free; it closes a row
// still waiting at its deadline at the next tick. In stage 1 maintenance and the weekly report started up to
// 18 hours late and retries were closed MISSED a day after their deadline, because the time-lapse skipped
// the program's timers, and no verdict showed it. This check reads the rows after each lab day and names
// every such lateness, so a harness timing fault can never pass as product behaviour.

// LateTolerance is how late (lab time) a row may start after it could start, or end after its deadline: one
// scheduler tick (sched.TickInterval) and a margin: stage 1 shows legitimate gaps of 2 to 2.5 minutes between
// rows (a mail retry or a NAS connect retry between two passes), and the harness's own poll adds seconds.
const LateTolerance = sched.TickInterval + 4*time.Minute

// RowTiming is one job row's times in lab time (converted by the caller from the program's times; ok false
// when a time could not be put on the lab timeline, for example across a clock event).
type RowTiming struct {
	ID       int64
	FY       string
	Fault    string // the row's fault code ("" when none)
	Job      string
	Target   string
	Status   string
	Reason   string
	Due      time.Time // not_before when set, else scheduled_for
	Started  time.Time // zero: never started
	Ended    time.Time
	Deadline time.Time
	Heavy    bool // the heavy worker's job (backup, weekly_audit); else the light worker
	OK       bool
}

// Down is a lab interval in which the program could not act on its own: the scenario had the server off, the
// service was not running, or it was inside its startup grace. A row due inside it may start at its end.
type Down struct {
	From, To time.Time
	Why      string
}

// Late checks rows whose due time lies in [from, to) and returns one line per harness-timing fault:
//
//   - started more than LateTolerance after the time it could start: the later of its due time, the end of a
//     down interval covering that time, and the end of the last row of the same worker that ended before it
//     started (a second destination waits behind the first);
//   - started after its deadline_at;
//   - never started and ended (MISSED) more than LateTolerance after its deadline_at, or still QUEUED at now
//     that long after it: the deadline's tick was skipped.
//
// Rows that could not be put on the lab timeline, and rows due inside an excused interval (the scenario makes
// the clock or internet time wrong: the program pauses by its own rule, P188), are reported as not checked,
// never as late.
func Late(rows []RowTiming, down, excused []Down, from, to, now time.Time) (late, notChecked []string) {
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	for _, r := range rows {
		if !r.OK {
			if !r.Due.IsZero() && !r.Due.Before(from) && r.Due.Before(to) {
				notChecked = append(notChecked, fmt.Sprintf("row %d %s %s: times not on the lab timeline (clock event)", r.ID, r.Job, r.Target))
			}
			continue
		}
		if r.Due.Before(from) || !r.Due.Before(to) {
			continue
		}
		ex := ""
		for _, d := range excused {
			if !r.Due.Before(d.From) && r.Due.Before(d.To) {
				ex = d.Why
			}
		}
		if ex != "" {
			notChecked = append(notChecked, fmt.Sprintf("row %d %s %s: due inside %s", r.ID, r.Job, r.Target, ex))
			continue
		}
		could := r.Due
		for changed := true; changed; {
			changed = false
			for _, d := range down {
				if !could.Before(d.From) && could.Before(d.To) {
					could, changed = d.To, true
				}
			}
		}
		name := fmt.Sprintf("row %d %s %s", r.ID, r.Job, r.Target)
		if !r.Started.IsZero() {
			for _, o := range rows {
				if o.ID != r.ID && o.OK && o.Heavy == r.Heavy && !o.Ended.IsZero() && !o.Ended.After(r.Started) && o.Ended.After(could) {
					could = o.Ended
				}
			}
			if d := r.Started.Sub(could); d > LateTolerance {
				late = append(late, fmt.Sprintf("%s started %s, %v after it could start (%s): the harness skipped a product timer",
					name, buildinfo.TS(r.Started), d.Round(time.Second), buildinfo.TS(could)))
			}
			if !r.Deadline.IsZero() && r.Started.After(r.Deadline) {
				late = append(late, fmt.Sprintf("%s started %s, after its deadline %s", name, buildinfo.TS(r.Started), buildinfo.TS(r.Deadline)))
			}
			continue
		}
		if r.Deadline.IsZero() {
			continue
		}
		end := r.Deadline
		for _, d := range down {
			if !end.Before(d.From) && end.Before(d.To) {
				end = d.To
			}
		}
		if r.Status == "QUEUED" && now.Sub(end) > LateTolerance {
			late = append(late, fmt.Sprintf("%s still QUEUED at %s, %v after its deadline %s: the harness skipped the deadline",
				name, buildinfo.TS(now), now.Sub(end).Round(time.Second), buildinfo.TS(r.Deadline)))
		}
		if r.Status == "MISSED" && !r.Ended.IsZero() {
			if d := r.Ended.Sub(end); d > LateTolerance {
				late = append(late, fmt.Sprintf("%s never started and was closed %s %s, %v after its deadline %s: the harness skipped the deadline",
					name, r.Status, buildinfo.TS(r.Ended), d.Round(time.Second), buildinfo.TS(r.Deadline)))
			}
		}
	}
	return late, notChecked
}

// ReadTimings reads the job rows (backup, weekly_audit, maintenance, reports) read-only, newest first up to
// 1000, and converts their program times with toLab (false: the time is not on the lab timeline).
func ReadTimings(ctx context.Context, home string, now time.Time, toLab func(time.Time) (time.Time, bool)) ([]RowTiming, error) {
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeReadOnly, Root: home, Now: func() time.Time { return now }})
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.ListRuns(ctx, store.RunFilter{Limit: 1000})
	if err != nil {
		return nil, err
	}
	heavy := map[string]bool{}
	for _, j := range sched.Jobs() {
		heavy[j.Job] = j.Worker == "heavy"
	}
	var out []RowTiming
	for _, r := range rows {
		t := RowTiming{ID: r.ID, FY: r.FY, Job: r.Job, Target: r.Target, Status: r.Status, Heavy: heavy[r.Job], OK: true}
		if r.StatusReason != nil {
			t.Reason = *r.StatusReason
		}
		if r.FaultCode != nil {
			t.Fault = *r.FaultCode
		}
		conv := func(p *time.Time) time.Time {
			if p == nil || p.IsZero() {
				return time.Time{}
			}
			l, ok := toLab(*p)
			if !ok {
				t.OK = false
			}
			return l
		}
		due := r.ScheduledFor
		if r.NotBefore != nil {
			due = *r.NotBefore
		}
		t.Due = conv(&due)
		t.Started = conv(r.StartedAt)
		t.Ended = conv(r.EndedAt)
		t.Deadline = conv(r.DeadlineAt)
		out = append(out, t)
	}
	return out, nil
}

// NightRows are the target's backup rows due in [from, to), in row order.
func NightRows(rows []RowTiming, target string, from, to time.Time) []RowTiming {
	var sel []RowTiming
	for _, r := range rows {
		if r.Job == "backup" && r.Target == target && !r.Due.IsZero() && !r.Due.Before(from) && r.Due.Before(to) {
			sel = append(sel, r)
		}
	}
	sort.Slice(sel, func(i, j int) bool { return sel[i].ID < sel[j].ID })
	return sel
}

// NightStatuses are the backup rows of target due in [from, to) (lab time), oldest first, in the form the day
// verdict compares with (audit F4, timeline.CompareStatus): "<fy> <STATUS> <fault or -> <reason or ->". These
// are the product's own run rows read through the store, not trace words, so SUCCESS, SKIPPED_FILES, FAILED
// and MISSED are told apart. A row still QUEUED or RUNNING at the morning gives that status, never a success.
func NightStatuses(rows []RowTiming, target string, from, to time.Time) []string {
	sel := NightRows(rows, target, from, to)
	dash := func(s string) string {
		if s == "" {
			return "-"
		}
		return s
	}
	var out []string
	for _, r := range sel {
		out = append(out, fmt.Sprintf("%s %s %s %s", dash(r.FY), r.Status, dash(r.Fault), dash(r.Reason)))
	}
	return out
}
