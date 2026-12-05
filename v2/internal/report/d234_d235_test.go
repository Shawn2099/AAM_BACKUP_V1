package report

// D-234 (M6-C20d): report.Run stores the mail with the Run id carried on the context by WithRunID (the
// runner sets it for the report row). Without it the mail is stored with run id 0 (a call outside the runner).
// D-235 (M6-C20d): weeklyPeriodFor maps a scheduled report to the period whose report Monday is the most
// recent Monday on or before scheduledFor (IST). E2E-163: a late catch-up report covers the previous week.

import (
	"context"
	"testing"
	"time"

	"aam/internal/testsupport/tempenv"
)

// TestD234_RunWithoutRunIDStoresZero documents that a Run call outside the runner (no WithRunID) stores 0.
func TestD234_RunWithoutRunIDStoresZero(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := runConfig()
	s := runSentSender()

	if st, fault := Run(context.Background(), runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0)); st != "SUCCESS" {
		t.Fatalf("Run = (%q, %q), want SUCCESS", st, fault)
	}
	if got := runOneMail(t, s).RunID; got != 0 {
		t.Fatalf("mail RunID = %d, want 0 when no run id is on the context", got)
	}
}

// TestD234_RunWithRunIDStoresThatID: the id set by WithRunID reaches the mail for both weekly and monthly.
func TestD234_RunWithRunIDStoresThatID(t *testing.T) {
	cases := []struct {
		name  string
		kind  Kind
		sched time.Time
	}{
		{"weekly", KindWeekly, ist(2026, 11, 23, 8, 0)},
		{"monthly", KindMonthly, ist(2026, 12, 1, 8, 30)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := tempenv.New(t, tempenv.Options{})
			cfg := runConfig()
			s := runSentSender()
			ctx := WithRunID(context.Background(), 4242)

			if st, fault := Run(ctx, runDeps(env, cfg, s), c.kind, c.sched); st != "SUCCESS" {
				t.Fatalf("Run = (%q, %q), want SUCCESS", st, fault)
			}
			if got := runOneMail(t, s).RunID; got != 4242 {
				t.Fatalf("mail RunID = %d, want 4242", got)
			}
		})
	}
}

// TestD234_RunIDFromContext checks the carrier directly: unset gives 0, set gives the id, a later WithRunID wins.
func TestD234_RunIDFromContext(t *testing.T) {
	if got := runIDFrom(context.Background()); got != 0 {
		t.Fatalf("runIDFrom(empty) = %d, want 0", got)
	}
	ctx := WithRunID(context.Background(), 7)
	if got := runIDFrom(ctx); got != 7 {
		t.Fatalf("runIDFrom = %d, want 7", got)
	}
	if got := runIDFrom(WithRunID(ctx, 9)); got != 9 {
		t.Fatalf("runIDFrom(override) = %d, want 9", got)
	}
}

// TestD235_WeeklyPeriodForIST is the table of scheduled times and the period each one reports. The period
// of the Monday report 2026-11-23 is [Mon 2026-11-16 00:00 IST, Mon 2026-11-23 00:00 IST), ID 2026-11-23.
func TestD235_WeeklyPeriodForIST(t *testing.T) {
	ist17 := ist(2026, 11, 16, 0, 0)
	cases := []struct {
		name      string
		scheduled time.Time
		wantID    string
		wantStart time.Time
	}{
		{"Monday 08:00 scheduled", ist(2026, 11, 23, 8, 0), "2026-11-23", ist17},
		{"Monday 00:00 (week's own Monday)", ist(2026, 11, 23, 0, 0), "2026-11-23", ist17},
		{"Monday 11:03 late catch-up", ist(2026, 11, 23, 11, 3), "2026-11-23", ist17},
		{"Tuesday 00:00 catch-up (period end)", ist(2026, 11, 24, 0, 0), "2026-11-23", ist17},
		{"Tuesday 00:00 given as Monday 18:30 UTC", time.Date(2026, 11, 23, 18, 30, 0, 0, time.UTC), "2026-11-23", ist17},
		{"Wednesday 11:03 catch-up", ist(2026, 11, 25, 11, 3), "2026-11-23", ist17},
		{"Sunday 23:59 before the next Monday", ist(2026, 11, 29, 23, 59), "2026-11-23", ist17},
		{"next Monday 08:00 is the next period", ist(2026, 11, 30, 8, 0), "2026-11-30", ist(2026, 11, 23, 0, 0)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := weeklyPeriodFor(c.scheduled)
			if p.Kind != KindWeekly {
				t.Fatalf("kind = %q, want weekly", p.Kind)
			}
			if got := p.ID(); got != c.wantID {
				t.Fatalf("ID = %q, want %q", got, c.wantID)
			}
			if !p.Start.Equal(c.wantStart) {
				t.Fatalf("Start = %v, want %v", p.Start, c.wantStart)
			}
		})
	}
}

// TestD235_WednesdayCatchUpNoLongerReportsNextWeek is the regression for the old Weekly(t-1ns) mapping,
// which sent a Wednesday catch-up to the following week's period (2026-11-30).
func TestD235_WednesdayCatchUpNoLongerReportsNextWeek(t *testing.T) {
	p := weeklyPeriodFor(ist(2026, 11, 25, 11, 3))
	if p.ID() == "2026-11-30" {
		t.Fatalf("Wednesday catch-up reports the next week (ID %s)", p.ID())
	}
}

// TestE2E163_LateReportCoversPreviousWeek: server off Monday 07:00-11:00, the weekly report runs at about
// 11:03 with the scheduled_for of Monday 08:00. The mail covers the week Mon 2026-11-16..Sun 2026-11-22 (2.1 #43),
// and the rows of that week are in the CSV. The end of the period is not asserted (D-225 open question).
func TestE2E163_LateReportCoversPreviousWeek(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := runConfig()
	inWeek := runRow(t, env, "cloud", ist(2026, 11, 18, 1, 0), "SUCCESS")
	mondayNight := runRow(t, env, "cloud", ist(2026, 11, 16, 23, 0), "SUCCESS") // Monday night of the week
	_ = runRow(t, env, "cloud", ist(2026, 11, 23, 1, 0), "SUCCESS")             // after the period: not in this report
	s := runSentSender()

	deps := runDeps(env, cfg, s)
	deps.Now = func() time.Time { return ist(2026, 11, 23, 11, 3) }
	st, fault := Run(context.Background(), deps, KindWeekly, ist(2026, 11, 23, 8, 0))
	if st != "SUCCESS" || fault != "" {
		t.Fatalf("Run = (%q, %q), want (SUCCESS, \"\")", st, fault)
	}
	m := runOneMail(t, s)
	if want := "[AAM Backup REPORT] Firm - Weekly backup report 2026-11-16..2026-11-22"; m.Subject != want {
		t.Errorf("subject = %q, want %q", m.Subject, want)
	}
	if a := m.Attachments[0]; a.Name != "aam-weekly-2026-11-23.csv" {
		t.Errorf("attachment = %q, want aam-weekly-2026-11-23.csv", a.Name)
	}
	recs := runCSVRecords(t, runCSVBody(t, m))
	if got, want := runCSVRunIDs(recs), runIDStr(mondayNight, inWeek); !runSameStrings(got, want) {
		t.Errorf("CSV run IDs = %v, want %v", got, want)
	}
}
