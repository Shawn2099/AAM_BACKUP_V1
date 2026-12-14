package report

// UI-M1 (UI flow findings 2026-12-04): a report of a period that ended before the install was built AT RISK
// ("No backups recorded") with a "last good backup" from after the period, and a manual `aam run weekly_report`
// in the first days of the install mailed it as "ATTENTION". A period that ends at or before installed_at is
// "AAM was not installed in this period" (no badge rule, no mail from the job), and "last good backup" is bounded
// by the period end.

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

func uim1SetInstalled(t *testing.T, env *tempenv.Env, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error { return tx.SetTime(ctx, store.KeyInstalledAt, at) }); err != nil {
		t.Fatalf("set installed_at: %v", err)
	}
}

// TestUIM1_BuildNotInstalledPeriod: the install boundary of Build. Period [2026-11-16, 2026-11-23).
func TestUIM1_BuildNotInstalledPeriod(t *testing.T) {
	p := Weekly(ist(2026, 11, 23, 8, 0))
	cases := []struct {
		name      string
		installed time.Time
		want      bool
	}{
		{"installed after the period", ist(2026, 12, 4, 7, 40), true},
		{"installed exactly at the period end", p.End, true},
		{"installed inside the period", ist(2026, 11, 20, 10, 0), false},
		{"installed_at unknown", time.Time{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := Build(Input{Kind: KindWeekly, Period: p, FirmName: "Firm", GeneratedAt: ist(2026, 12, 4, 23, 0),
				InstalledAt: tc.installed, Targets: []TargetInput{{Target: "cloud"}}})
			if m.NotInstalled != tc.want {
				t.Fatalf("NotInstalled = %v, want %v (badge %s)", m.NotInstalled, tc.want, m.Badge)
			}
			subj := Subject(m)
			if !tc.want {
				if m.Badge != BadgeAtRisk || !strings.Contains(subj, "Needs Attention") {
					t.Errorf("badge %s, subject %q: want the normal AT RISK report", m.Badge, subj)
				}
				return
			}
			if m.Badge != BadgeNotInstalled || m.NoBackups {
				t.Errorf("badge %s, NoBackups %v; want %s and no AAM-RPT-01", m.Badge, m.NoBackups, BadgeNotInstalled)
			}
			if len(m.BadgeReasons) != 1 || !strings.HasPrefix(m.BadgeReasons[0], "AAM Backup was not installed in this period") {
				t.Errorf("reasons = %q", m.BadgeReasons)
			}
			if strings.Contains(subj, "Needs Attention") {
				t.Errorf("subject %q has ATTENTION", subj)
			}
			html, err := RenderHTML(m)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(html, "Not Set Up Yet") || strings.Contains(html, "At Risk") || strings.Contains(html, "AAM-RPT-01") {
				t.Errorf("HTML does not read as not installed")
			}
			if _, err := RenderPDF(m); err != nil {
				t.Errorf("RenderPDF: %v", err)
			}
		})
	}
}

// TestUIM1_RunSendsNoMailBeforeInstall: the scheduled/manual job for a period that ended before installed_at
// sends nothing and ends SUCCESS; the same job for a period after the install still sends.
func TestUIM1_RunSendsNoMailBeforeInstall(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	uim1SetInstalled(t, env, ist(2026, 11, 24, 7, 40)) // after the period [11-16, 11-23) of runNow
	runRow(t, env, "cloud", ist(2026, 11, 24, 8, 0), "SUCCESS")
	s := runSentSender()
	st, fault := Run(context.Background(), runDeps(env, runConfig(), s), KindWeekly, runNow)
	if st != "SUCCESS" || fault != "" {
		t.Fatalf("Run = (%s, %s), want (SUCCESS, \"\")", st, fault)
	}
	if len(s.mails) != 0 {
		t.Fatalf("SendReport called %d times for a period before the install, want 0 (subject %q)", len(s.mails), s.mails[0].Subject)
	}

	env2 := tempenv.New(t, tempenv.Options{})
	uim1SetInstalled(t, env2, ist(2026, 11, 20, 9, 0))
	s2 := runSentSender()
	if st, _ := Run(context.Background(), runDeps(env2, runConfig(), s2), KindWeekly, runNow); st != "SUCCESS" {
		t.Fatalf("Run after install = %s", st)
	}
	runOneMail(t, s2)
}

// TestUIM1_LastGoodBoundedByPeriodEnd: a good backup scheduled after the period is not the period's "last good
// backup"; the newest one scheduled inside it is, also when it ended after the period end (a Sunday-night run).
func TestUIM1_LastGoodBoundedByPeriodEnd(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	p := Weekly(ist(2026, 11, 23, 8, 0)) // [11-16, 11-23)
	inside := runRow(t, env, "cloud", ist(2026, 11, 22, 23, 30), "SUCCESS")
	runRow(t, env, "cloud", ist(2026, 11, 23, 8, 30), "SUCCESS") // after the period end

	in, _, err := LoadInput(context.Background(), env.DB, runConfig(), p, "", ist(2026, 12, 4, 23, 0), runVersion)
	if err != nil {
		t.Fatal(err)
	}
	var lg *store.Run
	var perFY []store.Run
	for _, ti := range in.Targets {
		if ti.Target == "cloud" {
			lg, perFY = ti.LastGood, ti.NewestGoodPerFY
		}
	}
	if lg == nil || lg.ID != inside {
		t.Fatalf("LastGood = %+v, want run %d (the newest inside the period)", lg, inside)
	}
	for _, r := range perFY {
		if !r.ScheduledFor.Before(p.End) {
			t.Errorf("NewestGoodPerFY has run %d scheduled %s, after the period end %s", r.ID, r.ScheduledFor, p.End)
		}
	}
}
