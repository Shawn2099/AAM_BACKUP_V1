package fy_test

import (
	"fmt"
	"testing"

	"aam/internal/core/fy"
)

// OD1 branches (05 s13.5). The calendar simulator in calendar_test.go runs the pure state machine and a
// simulated notify ledger. The runner, the G1 guard, the retry rows and the notify decisions are not here:
// each FY-4xx test says what its runner/guard part is. Scenarios run from 2027-03-31 so that the FY26-27
// previous-FY pass is the only one under test (the FY25-26 install floor keeps the older FY out).

// od1Write returns the value a Change wrote for key, or "" when it writes nothing for it.
func od1Write(ws []fy.Setting, key string) string {
	for _, w := range ws {
		if w.Key == key {
			return w.Value
		}
	}
	return ""
}

// od1HasPass reports whether passes contains the pass fyName with order.
func od1HasPass(passes []fy.Pass, fyName string, order int) bool {
	for _, p := range passes {
		if p.FY == fyName && p.Order == order {
			return true
		}
	}
	return false
}

// od1Scenario is the common shape of the OD1 runs: one April, installed a year earlier, deadline 04-30.
func od1Scenario(name, start, end string) calScenario {
	return calScenario{
		name: name, overlap: "12-31", deadline: "04-30", installed: "2026-04-01 00:00",
		start: start, end: end,
	}
}

// TestFY401_GoodOnFirstNightOfApril (a): a good run on the first night of April retires the FY at once,
// with no FY mail. The good run closes final with good_run and no incident is open, so no RESOLVED.
// Runner part (not here): the RETIRED run row and the E2E mail counts.
func TestFY401_GoodOnFirstNightOfApril(t *testing.T) {
	sc := od1Scenario("FY-401", "2027-03-31 00:00", "2027-04-03 00:00")
	sc.good = calGoodOnDay("FY26-27", "2027-04-01")
	sc.active = []calWin{
		{target: calCloud, from: calAt("2027-04-01 00:00"), to: calAt("2027-04-01 18:00")},
		{target: calNAS, from: calAt("2027-04-01 00:00"), to: calAt("2027-04-01 01:00")},
	}
	sc.want = []string{
		"2027-04-01 01:00 nas retired FY26-27",
		"2027-04-01 18:00 cloud retired FY26-27",
	}
	calRun(t, sc)
}

// TestFY402_GoodAfterFailedNightsAndRetry (b): the nights of April 1 and 2 fail (including the transport
// retry of April 1, a runner matter), the run of April 3 is good: retired on April 3, no FY-01, no RESOLVED.
// Runner part (not here): run_failed mail deferral rules, which are counted in the E2E rows.
func TestFY402_GoodAfterFailedNightsAndRetry(t *testing.T) {
	sc := od1Scenario("FY-402", "2027-03-31 00:00", "2027-04-04 00:00")
	sc.good = calGoodOnDay("FY26-27", "2027-04-03")
	sc.active = []calWin{
		{target: calCloud, from: calAt("2027-04-01 00:00"), to: calAt("2027-04-03 18:00")},
		{target: calNAS, from: calAt("2027-04-01 00:00"), to: calAt("2027-04-03 01:00")},
	}
	sc.want = []string{
		"2027-04-03 01:00 nas retired FY26-27",
		"2027-04-03 18:00 cloud retired FY26-27",
	}
	calRun(t, sc)
}

// TestFY403_DeadlineReachedHeldOnce (c): every night fails through 04-30. Exactly one CRITICAL per target
// (Held once), the state is held from 05-01 06:00, no order-1 pass afterwards, never retired.
func TestFY403_DeadlineReachedHeldOnce(t *testing.T) {
	sc := od1Scenario("FY-403", "2027-03-31 00:00", "2027-06-02 00:00")
	sc.good = calGoodNever
	sc.active = append(calYearWins(calCloud, []int{2027}, "04-01 00:00", "05-01 06:00"),
		calYearWins(calNAS, []int{2027}, "04-01 00:00", "05-01 06:00")...)
	sc.want = calHeldAt("2027-05-01 06:00", "FY26-27")
	calRun(t, sc)
}

// TestFY404_ExtendThenGoodOrHeldAgain (d): (c), then OnExtend on 05-02 (new deadline max(04-30, 05-02)+7 =
// 05-09). Variant A: good on 05-04, retired on 05-04, and no RESOLVED (the extend had closed the incident).
// Variant B: no good, so a second CRITICAL on 05-10 06:00 (after the 05-09 deadline).
func TestFY404_ExtendThenGoodOrHeldAgain(t *testing.T) {
	t.Run("good_after_extend", func(t *testing.T) {
		sc := od1Scenario("FY-404 good", "2027-03-31 00:00", "2027-05-06 00:00")
		sc.decide = calDecideBoth("2027-05-02 06:00", "extend")
		sc.good = calGoodOnDay("FY26-27", "2027-05-04")
		sc.active = []calWin{
			{target: calCloud, from: calAt("2027-04-01 00:00"), to: calAt("2027-05-01 06:00")},
			{target: calNAS, from: calAt("2027-04-01 00:00"), to: calAt("2027-05-01 06:00")},
			{target: calCloud, from: calAt("2027-05-02 06:00"), to: calAt("2027-05-04 18:00")},
			{target: calNAS, from: calAt("2027-05-02 06:00"), to: calAt("2027-05-04 01:00")},
		}
		sc.want = append(calHeldAt("2027-05-01 06:00", "FY26-27"),
			"2027-05-02 06:00 cloud extended FY26-27 to 2027-05-09",
			"2027-05-02 06:00 nas extended FY26-27 to 2027-05-09",
			"2027-05-04 01:00 nas retired FY26-27",
			"2027-05-04 18:00 cloud retired FY26-27")
		calRun(t, sc)
	})
	t.Run("no_good_second_critical", func(t *testing.T) {
		sc := od1Scenario("FY-404 no good", "2027-03-31 00:00", "2027-05-12 00:00")
		sc.decide = calDecideBoth("2027-05-02 06:00", "extend")
		sc.good = calGoodNever
		sc.active = []calWin{
			{target: calCloud, from: calAt("2027-04-01 00:00"), to: calAt("2027-05-01 06:00")},
			{target: calNAS, from: calAt("2027-04-01 00:00"), to: calAt("2027-05-01 06:00")},
			{target: calCloud, from: calAt("2027-05-02 06:00"), to: calAt("2027-05-10 06:00")},
			{target: calNAS, from: calAt("2027-05-02 06:00"), to: calAt("2027-05-10 06:00")},
		}
		sc.want = append(calHeldAt("2027-05-01 06:00", "FY26-27"),
			"2027-05-02 06:00 cloud extended FY26-27 to 2027-05-09",
			"2027-05-02 06:00 nas extended FY26-27 to 2027-05-09")
		sc.want = append(sc.want, calHeldAt("2027-05-10 06:00", "FY26-27")...)
		calRun(t, sc)
	})
}

// TestFY405_AcceptAndRetire (e): (c), then OnRetire on 05-02 (why final_deadline). Change.Retired is set,
// the close of final is a decision (no RESOLVED, no mail), and no order-1 pass follows.
// Runner part (not here): the RETIRED row with reason accepted, and closing the blocked G1 incidents
// (OnRetire returns no field for them; the caller infers them from the retirement).
func TestFY405_AcceptAndRetire(t *testing.T) {
	sc := od1Scenario("FY-405", "2027-03-31 00:00", "2027-05-06 00:00")
	sc.decide = calDecideBoth("2027-05-02 06:00", "retire")
	sc.good = calGoodNever
	sc.active = append(calYearWins(calCloud, []int{2027}, "04-01 00:00", "05-01 06:00"),
		calYearWins(calNAS, []int{2027}, "04-01 00:00", "05-01 06:00")...)
	sc.want = append(calHeldAt("2027-05-01 06:00", "FY26-27"),
		"2027-05-02 06:00 cloud retired FY26-27 (decision)",
		"2027-05-02 06:00 nas retired FY26-27 (decision)")
	calRun(t, sc)
}

// TestFY406_RebootMidRetryGoodRetryRetires (f), pure part. The order-1 run of April 1 18:00 is RUNNING at
// the reboot and becomes ABANDONED (not good, so no OnGoodRun for it). The after_crash retry starts 19:30
// with the same scheduled_for and is good: OnGoodRun retires the FY with the retry's own start time. A run
// that started before ActiveSince does not count. Runner/store part (TCK-2xx): the ABANDONED row, the retry
// row, and the F02 rule that the occurrence has a final row.
func TestFY406_RebootMidRetryGoodRetryRetires(t *testing.T) {
	cfg := calCfg(t, "12-31", "04-30")
	installed := calAt("2026-04-01 00:00")
	at := calAt("2027-04-01 18:00")
	e := fy.EffectivePrev(calCloud, at, fy.Stored{}, installed, cfg)

	passes, err := fy.ExpectedPasses(cfg, at, e)
	if err != nil {
		t.Fatalf("ExpectedPasses: %v", err)
	}
	if !od1HasPass(passes, "FY26-27", fy.PassOrderPrevious) {
		t.Fatalf("order-1 pass of FY26-27 missing at 18:00: %+v", passes)
	}

	e2, ch := fy.OnGoodRun(e, calCloud, calAt("2027-04-01 19:30"), calAt("2027-04-01 19:45"), true)
	if !ch.Retired || ch.CloseFinal != "good_run" {
		t.Errorf("retry good: Retired=%v CloseFinal=%q, want retired with good_run", ch.Retired, ch.CloseFinal)
	}
	if got := od1Write(ch.Writes, "fy_state:cloud:FY26-27"); got != "retired" {
		t.Errorf("retry good: fy_state = %q, want retired", got)
	}
	if got := od1Write(ch.Writes, "fy_retired_at:cloud:FY26-27"); got != "2027-04-01T19:45:00+05:30" {
		t.Errorf("retry good: fy_retired_at = %q, want the retry's now 2027-04-01T19:45:00+05:30", got)
	}
	_ = e2

	// A run that started before ActiveSince (2027-04-01 00:00) does not count (E-07).
	if _, ch0 := fy.OnGoodRun(e, calCloud, calAt("2027-03-31 23:00"), calAt("2027-04-01 19:45"), true); ch0.Retired {
		t.Errorf("run started before ActiveSince retired the FY")
	}
}

// TestFY407_PreviousSourceMissingNeverRetired: the G1 guard turns every night into FAILED or BLOCKED, so
// the pass is not good. The FY is never retired and is held after the deadline (one CRITICAL).
// Runner/guard part (not here): the mapping of G1 FAILED and BLOCKED to "not good" and the G1 consistency
// check. The pure part is that no outcome other than a good run retires the FY.
func TestFY407_PreviousSourceMissingNeverRetired(t *testing.T) {
	sc := od1Scenario("FY-407", "2027-03-31 00:00", "2027-06-02 00:00")
	sc.good = calGoodNever
	sc.active = append(calYearWins(calCloud, []int{2027}, "04-01 00:00", "05-01 06:00"),
		calYearWins(calNAS, []int{2027}, "04-01 00:00", "05-01 06:00")...)
	sc.want = calHeldAt("2027-05-01 06:00", "FY26-27")
	calRun(t, sc)
}

// TestFY408_InstallAfterApril1: installed 2027-06-10 12:00. The previous FY (FY26-27) is retired by the
// install floor, is never a pass, and no FY mail is sent in the run up to the next April 1.
func TestFY408_InstallAfterApril1(t *testing.T) {
	sc := calScenario{
		name: "FY-408", overlap: "12-31", deadline: "04-30",
		installed: "2027-06-10 12:00", start: "2027-06-10 12:00", end: "2028-03-31 00:00",
		good: calGoodNever,
		wantSet: map[string]string{
			"fy_state:cloud:FY26-27": "retired",
			"fy_state:nas:FY26-27":   "retired",
		},
	}
	calRun(t, sc)
}

// TestFY409_RetirementIsSilent: a good previous-FY run that retires raises no incident and sends no mail
// (Change.Retired set; ledger 0 raises and 0 mails). The RESOLVED mail appears only for a mailed final
// incident that was open, which is shown in the pure part: a held FY (critical mailed) retired by a queued
// pass that ends good after the hold.
func TestFY409_RetirementIsSilent(t *testing.T) {
	sc := od1Scenario("FY-409", "2027-03-31 00:00", "2027-04-03 00:00")
	sc.good = calGoodOnDay("FY26-27", "2027-04-01")
	sc.active = []calWin{
		{target: calCloud, from: calAt("2027-04-01 00:00"), to: calAt("2027-04-01 18:00")},
		{target: calNAS, from: calAt("2027-04-01 00:00"), to: calAt("2027-04-01 01:00")},
	}
	sc.want = []string{
		"2027-04-01 01:00 nas retired FY26-27",
		"2027-04-01 18:00 cloud retired FY26-27",
	}
	calRun(t, sc)

	cfg := calCfg(t, "12-31", "04-30")
	installed := calAt("2026-04-01 00:00")

	// Silent retirement from an active FY with no incident: Retired, and the ledger stays empty.
	n1 := calAt("2027-04-01 18:00")
	e1 := fy.EffectivePrev(calCloud, n1, fy.Stored{}, installed, cfg)
	if _, ch := fy.OnGoodRun(e1, calCloud, n1, n1, true); !ch.Retired {
		t.Errorf("good run on Apr 1: Retired not set")
	} else {
		led := newCalLedger()
		led.closeFinal(n1, calCloud, "FY26-27", ch.CloseFinal)
		if len(led.mails) != 0 {
			t.Errorf("silent retirement sent mails: %v", led.mails)
		}
	}

	// A mailed final incident existed: the hold raises and mails once; the queued pass that started before
	// the hold ends good after it. The retirement sends exactly one RESOLVED.
	hold := calAt("2027-05-02 06:00")
	eA := fy.EffectivePrev(calCloud, hold, fy.Stored{}, installed, cfg)
	eHeld, chHeld := fy.OnDeadline(eA, calCloud, hold, true, false)
	if !chHeld.Held {
		t.Fatalf("deadline day past: Held not set")
	}
	led := newCalLedger()
	led.raise(hold, calCloud, "FY26-27")
	_, chGood := fy.OnGoodRun(eHeld, calCloud, calAt("2027-04-01 18:00"), calAt("2027-05-02 07:00"), true)
	if !chGood.Retired {
		t.Fatalf("queued good run after hold: Retired not set")
	}
	led.closeFinal(calAt("2027-05-02 07:00"), calCloud, "FY26-27", chGood.CloseFinal)
	if len(led.mails) != 2 || led.mails[1] != fmt.Sprintf("2027-05-02 07:00 %s mail RESOLVED FY26-27", calCloud) {
		t.Errorf("mailed incident then good run: mails %v, want RAISE then one RESOLVED", led.mails)
	}
}
