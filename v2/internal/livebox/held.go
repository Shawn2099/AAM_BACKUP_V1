//go:build livebox

package livebox

import (
	"fmt"
	"strings"
	"time"

	"aam/internal/buildinfo"

	"aam/internal/core/faults"
	"aam/internal/store"
)

// An injected mass delete (-lb.inject DAY=mass_delete) makes each target hold the deletions until the
// user approves them. The window follows from the inputs only, never from what the product did.

// HeldWindow is the expected state of one target on one day.
type HeldWindow struct {
	Target   string
	Held     bool // the day's current-FY backup ends COPY_ONLY
	Raise    bool // first held day: one ACTION mail
	Resolve  bool // first day it syncs again: one RESOLVED mail
	Incident bool // the incident is open at some time of the day (reminders allowed)
}

// ExpectHeld returns the window of target on day for a mass delete injected on injected. The user
// approves at 10:00, approveDays after the injection (0 = never). The cloud run (02:01) of that day is
// already over, so cloud syncs one day later than NAS (21:01).
func ExpectHeld(target string, day, injected time.Time, approveDays int) HeldWindow {
	w := HeldWindow{Target: target}
	n := int(dayStartIST(day).Sub(dayStartIST(injected)).Hours() / 24)
	if n < 0 {
		return w
	}
	clear := approveDays
	if target == TargetCloud {
		clear++
	}
	never := approveDays <= 0
	w.Held = never || n < clear
	w.Raise = n == 0
	w.Resolve = !never && n == clear
	w.Incident = w.Held || w.Resolve
	return w
}

func dayStartIST(t time.Time) time.Time {
	y, m, d := t.In(buildinfo.IST()).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, buildinfo.IST())
}

// ApplyHeld rewrites the day's expectations for the windows: held current-FY backups end COPY_ONLY.
func ApplyHeld(day PlannedDay, windows []HeldWindow) PlannedDay {
	passes := append([]PlannedPass(nil), day.Passes...)
	for _, w := range windows {
		for i, p := range passes {
			if w.Held && p.Job == "backup" && p.Target == w.Target && p.Order == 0 {
				passes[i].Allowed = []string{"COPY_ONLY"}
			}
		}
	}
	day.Passes = passes
	return day
}

// HeldMailCheck (GO-HELD-01) checks the deletions-held mails of the day: exactly one ACTION per target
// on the first held day and one RESOLVED on the day it syncs again.
func HeldMailCheck(day time.Time, windows []HeldWindow, sent []store.Notification) Check {
	var problems []string
	for _, w := range windows {
		got := map[string]int{}
		for _, n := range sent {
			if n.IncidentKey != nil && isHeldKey(*n.IncidentKey, w.Target) &&
				dayKeyIST(n.CreatedAt) == dayKeyIST(day) && n.Outcome == "SENT" {
				got[n.Kind]++
			}
		}
		if w.Raise && got["ACTION"] != 1 {
			problems = append(problems, fmt.Sprintf("%s: ACTION mails %d, want 1", w.Target, got["ACTION"]))
		}
		want := 0
		if w.Resolve {
			want = 1
		}
		if got["RESOLVED"] != want {
			problems = append(problems, fmt.Sprintf("%s: RESOLVED mails %d, want %d", w.Target, got["RESOLVED"], want))
		}
		if !w.Incident && got["ACTION"] > 0 {
			problems = append(problems, fmt.Sprintf("%s: ACTION mail after deletions were cleared", w.Target))
		}
	}
	return newOracleResult("GO-HELD-01", dayKeyIST(day), "one ACTION when first held, one RESOLVED when synced", len(windows), problems)
}

func isHeldKey(key, target string) bool {
	return strings.HasPrefix(key, "copy_only:"+target+":") && strings.HasSuffix(key, ":"+faults.CodeDEL01)
}
