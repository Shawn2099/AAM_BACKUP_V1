//go:build sim && windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aam/internal/sim/journal"
	"aam/internal/sim/judge"
	"aam/internal/sim/labdb"
	"aam/internal/sim/naswarm"
	"aam/internal/sim/timeline"
)

// nightJudgment is what the morning judgment knows about one target's run on one night.
type nightJudgment struct {
	J            *journal.Journal
	Dest         string
	Versions     string
	Start, End   time.Time
	Mode         string
	ClosedBefore int
	// Rows are the target's run rows of the night (labdb.NightRows), with their lab times.
	Rows []labdb.RowTiming
	// SyncStarted: the trace has S7a start, so rclone may have changed the destination.
	SyncStarted bool
	// NoRun: the trace has no record for this destination tonight (F5); Start and End are the night's bounds.
	NoRun bool
}

// labColdLoginNote starts the note the NAS stand-in actor writes at power-on when its address was not ready
// at once (nas_windows.go PowerOn).
const labColdLoginNote = "LAB FAULT (harness, not the product): the stand-in address was not ready"

// labColdLogin says a NAS night's failures are the lab's: the stand-in NAS is an address on the loopback
// interface that Windows (Server 2016) refuses NTLM logins on (Win32 86) for up to about 3 minutes after it
// appears, which is at every power-on (naswarm package, docs/experiments/2026-12-04_l00c_trialbox.md). The
// harness cannot hold the port closed until the address is warm (loopback is not filtered), so the product
// may log on to a cold address. The night counts as lab only when EVERY row of the target that did not end
// SUCCESS refused the login (AAM-NAS-03) and each such row ran while the stand-in actor's "address not ready"
// note was fresh: the row's run [Started, Ended] overlaps the note time plus or minus the actor's warm-up
// limit (naswarm.DefaultLimit; the actor writes the note after its warm-up, and the product's row starts
// when the wake packet comes, before it). A real failure in another pass or in a rerun, or a login refusal
// at another time, keeps the night a difference.
func labColdLogin(target string, rows []labdb.RowTiming, recs []journal.Rec) bool {
	if target != "nas" {
		return false
	}
	var notes []time.Time
	for _, r := range recs {
		if r.Op == journal.OpNote && r.Actor == "nas" && strings.HasPrefix(r.Note, labColdLoginNote) {
			notes = append(notes, r.T)
		}
	}
	refused := 0
	for _, r := range rows {
		if r.Status == "SUCCESS" {
			continue
		}
		if r.Fault != "AAM-NAS-03" || r.Started.IsZero() {
			return false
		}
		end := r.Ended
		if end.IsZero() {
			end = r.Started
		}
		matched := false
		for _, n := range notes {
			if !r.Started.After(n.Add(naswarm.DefaultLimit)) && !end.Before(n.Add(-naswarm.DefaultLimit)) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
		refused++
	}
	return refused > 0
}

// labStreak is the memory of the lab-fault nights of a lane's NAS: a lab fault again before any NAS night
// ended well is not taken as the cold address (the address is cold at most every second power-on, and a good
// night comes between); it is a difference, so a credential or product regression cannot hide as INVALID every
// night. Only a NAS night that ran and ended SUCCESS breaks the streak: nights on which the NAS does not run
// (a schedule every second night, a server off) do not count either way.
type labStreak struct {
	Day    int  `json:"day"`    // the last night with a lab-fault candidate
	Lab    bool `json:"lab"`    // ... and whether it was taken as lab
	Active bool `json:"active"` // a candidate was seen and no NAS night has ended well since
}

// decide says whether night n's candidate is taken as lab, and updates the memory. The same night asked again
// (a resumed morning) gets the same answer.
func (s *labStreak) decide(n int) bool {
	if s.Day == n {
		return s.Lab
	}
	lab := !s.Active
	s.Day, s.Lab, s.Active = n, lab, true
	return lab
}

// good records a NAS night that ran and ended SUCCESS.
func (s *labStreak) good() { s.Active = false }

func (c *controller) labStreakPath(target string) string {
	return filepath.Join(c.plan.Results, "labfault-"+target+".json")
}

// loadLabStreak reads the memory. A missing file is a fresh one. A file that cannot be read or parsed is
// taken as "a lab night already happened" (the next candidate is a difference): never a reset to lab.
func (c *controller) loadLabStreak(target string) labStreak {
	b, err := os.ReadFile(c.labStreakPath(target))
	if errors.Is(err, fs.ErrNotExist) {
		return labStreak{}
	}
	var s labStreak
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err != nil {
		c.logf("lab fault memory %s: %v (taken as a lab night already seen)", target, err)
		return labStreak{Active: true}
	}
	return s
}

func (c *controller) saveLabStreak(target string, s labStreak) {
	b, _ := json.Marshal(s)
	if err := os.WriteFile(c.labStreakPath(target), b, 0o644); err != nil {
		c.logf("lab fault memory %s: not saved: %v", target, err)
	}
}

// labFaultNight asks labColdLogin and the streak rule about night n.
func (c *controller) labFaultNight(n int, target string, in nightJudgment) bool {
	if !labColdLogin(target, in.Rows, in.J.Recs) {
		return false
	}
	s := c.loadLabStreak(target)
	lab := s.decide(n)
	c.saveLabStreak(target, s)
	return lab
}

// labNightGood records that the target's night ran and ended well.
func (c *controller) labNightGood(target string) {
	if target != "nas" {
		return
	}
	s := c.loadLabStreak(target)
	if !s.Active {
		return
	}
	s.good()
	c.saveLabStreak(target, s)
}

func (c *controller) judgeGapPath(target string) string {
	return filepath.Join(c.plan.Results, "judge-gap-"+target+".json")
}

// expectedStatuses are the day's expected statuses by target (scenario expectations covering the morning
// of day n+1), the same map the day verdict compares with.
func (c *controller) expectedStatuses(n int) map[string]string {
	exp := map[string]string{}
	for _, x := range c.sc.Expectations {
		if f, l, err := c.sc.EventDays(x.Day, x.Days); err == nil && n+1 >= f && n+1 <= l {
			for k, v := range x.Statuses {
				exp[k] = v
			}
		}
	}
	return exp
}

// judgeNight judges one target's night and fills t.Files and t.Judge. It returns false when the night is a
// difference. A run that ended well gets the full judgment (destination against source). A run that did not
// (failed, missed, abandoned, partial) is never compared with the source and never skipped: it is judged as
// "nothing lost since the last good run", the day's expectation must name its outcome, and the per-target
// count of judged runs since the last full match (judge.Gap) must stay within judge.MaxGap (H4). A night with
// no run (F5) is judged the same way with no copy started: nothing lost and main unchanged; whether no run was
// right is the status comparison's business, and it does not count towards the gap. A full judgment that
// checked fewer files than the floor (F7) is "invalid: ...", which makes the day DAY INVALID.
func (c *controller) judgeNight(n int, t *timeline.Target, in nightJudgment) bool {
	target := t.Name
	led, lerr := judge.LoadLedger(c.judgeLedgerPath(target))
	if lerr != nil {
		// F7: a ledger that cannot be loaded is a judge error, never "no history"; and it is not overwritten.
		t.Judge = "error: judge ledger: " + lerr.Error()
		return false
	}
	opts := judge.Options{Journal: in.J, Dest: in.Dest, Versions: in.Versions, Start: in.Start, End: in.End,
		Mode: in.Mode, RetentionDays: c.sc.Program.RetentionDays, Ledger: led, ClosedBefore: in.ClosedBefore}
	// A run row with no status at all (killed before any pass ended) did not end well either.
	failed := judge.ClassifyRun(t.Statuses) != judge.RunGood
	// The stand-in's cold address (AAM-NAS-03, Win32 86) is the lab's fault, not the product's: the night is
	// still checked for nothing lost, but the day's expectation need not name it, it does not count towards
	// the gap, and the day is invalid evidence rather than a difference.
	labFault := failed && !in.NoRun && c.labFaultNight(n, target, in)
	if !failed && !in.NoRun {
		c.labNightGood(target)
	}
	var (
		res     *judge.Result
		nl      *judge.Ledger
		jerr    error
		problem []string
	)
	if in.NoRun {
		res, nl, jerr = judge.JudgeFailedRun(opts, false)
		if jerr != nil {
			t.Judge = "error: " + jerr.Error()
			return false
		}
		t.Files = res.DestFiles
		_ = res.WriteJSON(filepath.Join(c.plan.Results, fmt.Sprintf("judge-day%02d-%s.json", n, target)))
		if !res.Pass {
			var bad []string
			for _, ch := range res.Checks {
				if ch.Status == judge.Fail {
					bad = append(bad, fmt.Sprintf("%s (%d)", ch.Name, ch.Failed))
					for i, o := range ch.Offenders {
						if i < 5 {
							c.report.Differences = append(c.report.Differences, timeline.Difference{Day: n, T: in.End, What: fmt.Sprintf("%s %s: %s", target, ch.Name, o.Problem), Ref: o.Path})
						}
					}
				}
			}
			t.Judge = "fail: no run tonight, yet " + strings.Join(bad, ", ")
			return false
		}
		t.Judge = "pass (no run tonight: nothing lost, main unchanged since the last good run)"
		if lost := res.Check(judge.NothingLost); lost != nil && lost.Status == judge.NotEvaluated {
			t.Judge = "pass (no run tonight; no good run judged yet, nothing to compare)"
		}
		return true
	}
	if failed {
		if p := judge.ExpectationNamesOutcome(c.expectedStatuses(n)[target], t.Statuses); p != "" && !labFault {
			problem = append(problem, p)
		}
		res, nl, jerr = judge.JudgeFailedRun(opts, in.SyncStarted)
	} else {
		res, nl, jerr = judge.Judge(opts)
	}
	if jerr != nil {
		t.Judge = "error: " + jerr.Error()
		return false
	}
	t.Files = res.DestFiles

	gap, gerr := judge.LoadGap(c.judgeGapPath(target))
	if gerr != nil {
		t.Judge = "error: " + gerr.Error()
		return false
	}
	if p := gap.Observe(judge.NightInput{Day: n, FullMatch: !failed && res.Pass, DestDown: c.sc.DestDown(target, n) || labFault,
		CheckNight: c.sc.IsCheckNight(c.sc.DayDate(n))}); p != "" {
		problem = append(problem, p)
	}
	if err := gap.Save(c.judgeGapPath(target)); err != nil {
		c.logf("judge gap counter %s: %v", target, err)
	}

	var bad []string
	if !res.Pass {
		for _, ch := range res.Checks {
			if ch.Status == judge.Fail {
				bad = append(bad, fmt.Sprintf("%s (%d)", ch.Name, ch.Failed))
				for i, o := range ch.Offenders {
					if i >= 5 {
						break
					}
					c.report.Differences = append(c.report.Differences, timeline.Difference{Day: n, T: in.End, What: fmt.Sprintf("%s %s: %s", target, ch.Name, o.Problem), Ref: o.Path})
				}
			}
		}
	}
	for _, p := range problem {
		bad = append(bad, p)
		c.report.Differences = append(c.report.Differences, timeline.Difference{Day: n, T: in.End, What: target + " " + p})
	}
	switch {
	case len(bad) > 0:
		t.Judge = "fail: " + strings.Join(bad, ", ")
	case failed:
		t.Judge = fmt.Sprintf("pass (run did not end well; nothing lost since the last good run; %d runs since the last full match)", gap.Nights)
	default:
		t.Judge = "pass"
	}
	if !failed {
		// F7: a full judgment must have covered the source.
		floor, ferr := judge.BelowFloor(opts, c.plan.Source, res)
		if ferr != nil {
			floor = "judge floor: the source could not be counted: " + ferr.Error()
		}
		if floor != "" {
			t.Judge = fmt.Sprintf("invalid: %s at %s (judge said %s)", floor, target, t.Judge)
		}
	}
	if labFault && len(bad) == 0 {
		t.Judge = "invalid: lab fault: the NAS stand-in address was cold at power-on and the product's login was refused (AAM-NAS-03, Win32 86); harness, not the product (judge said " + t.Judge + ")"
	}
	_ = res.WriteJSON(filepath.Join(c.plan.Results, fmt.Sprintf("judge-day%02d-%s.json", n, target)))
	// A run that did not end well hands back the ledger unchanged; a lost version must keep failing.
	if !failed || res.Pass {
		_ = nl.Save(c.judgeLedgerPath(target))
	}
	return len(bad) == 0
}
