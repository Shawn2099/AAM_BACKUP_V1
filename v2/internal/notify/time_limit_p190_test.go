package notify_test

import (
	"strings"
	"testing"
	"time"

	"aam/internal/notify"
	"aam/internal/store"
)

func tlNight(d int) runOpt {
	return func(r *store.NewRun) {
		r.ScheduledFor = time.Date(2027, 1, 10+d, 23, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))
	}
}

func tlSubjects(rig *ntfRig) []string { return mailSubjects(rig.Sink.Mails()) }

// P190, C1, P164: PARTIAL time_limit is dashboard-only for one or two nights; the third night in a row for the
// same destination and year sends one mail; later nights send nothing more; a good night closes it with the
// one resolved mail. Goes through OnRunEnd and Flush, the way the runner calls the notifier.
func TestP190_TimeLimitMailedOnlyAfterThreeNightsInARow(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, reports: []string{"rep@example.test"}})
	end := func(run store.Run) {
		ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})
		ntfMustFlush(t, rig)
	}
	limit := func(night int, opts ...runOpt) store.Run {
		return ntfRun(t, rig.Env, "PARTIAL", append([]runOpt{ntfReason("time_limit"), tlNight(night)}, opts...)...)
	}

	end(limit(0))
	end(limit(1))
	if m := tlSubjects(rig); len(m) != 0 {
		t.Fatalf("after 2 nights mails = %v, want none", m)
	}
	if incs, _ := rig.Env.DB.OpenIncidents(t.Context(), nil); len(incs) != 0 {
		t.Fatalf("after 2 nights open incidents = %d, want 0", len(incs))
	}

	// Another year and another destination do not count toward the streak.
	end(limit(2, ntfFY("FY25-26")))
	end(limit(2, ntfTarget("nas")))
	if m := tlSubjects(rig); len(m) != 0 {
		t.Fatalf("other year or destination mails = %v, want none", m)
	}

	end(limit(2))
	m := tlSubjects(rig)
	if len(m) != 1 || !strings.HasPrefix(m[0], "[AAM WARNING] Firm - ") {
		t.Fatalf("after 3 nights mails = %v, want one [AAM WARNING]", m)
	}

	end(limit(3))
	end(limit(4))
	if m := tlSubjects(rig); len(m) != 1 {
		t.Fatalf("nights 4 and 5 mails = %v, want still one (P164)", m)
	}

	end(ntfRun(t, rig.Env, "SUCCESS", tlNight(5)))
	m = tlSubjects(rig)
	if len(m) != 2 || !strings.Contains(m[1], "RESOLVED") {
		t.Fatalf("after a good night mails = %v, want a second, resolved mail", m)
	}
	if incs, _ := rig.Env.DB.OpenIncidents(t.Context(), nil); len(incs) != 0 {
		t.Fatalf("open incidents after a good night = %d, want 0", len(incs))
	}
}

// A night that is not at the limit in between breaks the streak.
func TestP190_AGoodNightBreaksTheStreak(t *testing.T) {
	rig := newNTFRig(t, ntfRigOpts{alerts: []string{"ops@example.test"}, reports: []string{"rep@example.test"}})
	for i, st := range []string{"PARTIAL", "PARTIAL", "SUCCESS", "PARTIAL", "PARTIAL"} {
		var opts []runOpt
		if st == "PARTIAL" {
			opts = append(opts, ntfReason("time_limit"))
		}
		run := ntfRun(t, rig.Env, st, append(opts, tlNight(i))...)
		ntfMustOnRunEnd(t, rig, run, notify.RunEndInfo{})
		ntfMustFlush(t, rig)
	}
	if m := tlSubjects(rig); len(m) != 0 {
		t.Fatalf("mails = %v, want none (no 3 nights in a row)", m)
	}
}

func TestP190_RuleTable(t *testing.T) {
	for n, want := range map[int]bool{0: false, 1: false, 2: false, 3: true, 7: true} {
		if got := notify.RunFactsDecide(notify.RunFactsIn{TimeLimitNights: n}).TimeLimit; got != want {
			t.Errorf("TimeLimitNights %d: TimeLimit = %v, want %v", n, got, want)
		}
	}
	if got := notify.TimeLimitNightsInRow([]bool{true, true, false, true}); got != 2 {
		t.Errorf("TimeLimitNightsInRow = %d, want 2", got)
	}
}
