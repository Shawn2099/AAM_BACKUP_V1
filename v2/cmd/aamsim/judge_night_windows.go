//go:build sim && windows

package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"aam/internal/sim/journal"
	"aam/internal/sim/judge"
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
	// SyncStarted: the trace has S7a start, so rclone may have changed the destination.
	SyncStarted bool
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
// count of judged runs since the last full match (judge.Gap) must stay within judge.MaxGap (H4).
func (c *controller) judgeNight(n int, t *timeline.Target, in nightJudgment) bool {
	target := t.Name
	opts := judge.Options{Journal: in.J, Dest: in.Dest, Versions: in.Versions, Start: in.Start, End: in.End,
		Mode: in.Mode, RetentionDays: c.sc.Program.RetentionDays, Ledger: c.judgeLedger(target), ClosedBefore: in.ClosedBefore}
	// A run row with no status at all (killed before any pass ended) did not end well either.
	failed := judge.ClassifyRun(t.Statuses) != judge.RunGood
	var (
		res     *judge.Result
		nl      *judge.Ledger
		jerr    error
		problem []string
	)
	if failed {
		if p := judge.ExpectationNamesOutcome(c.expectedStatuses(n)[target], t.Statuses); p != "" {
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
	if p := gap.Observe(judge.NightInput{Day: n, FullMatch: !failed && res.Pass, DestDown: c.sc.DestDown(target, n),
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
	_ = res.WriteJSON(filepath.Join(c.plan.Results, fmt.Sprintf("judge-day%02d-%s.json", n, target)))
	// A run that did not end well hands back the ledger unchanged; a lost version must keep failing.
	if !failed || res.Pass {
		_ = nl.Save(c.judgeLedgerPath(target))
	}
	return len(bad) == 0
}
