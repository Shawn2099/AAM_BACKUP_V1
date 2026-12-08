package report

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// The weekly full check now runs inside the backup on check nights and writes detail.full_check on the backup
// row (P118, P120); weekly_audit rows come only from "Verify Now". The last check of each year is the newer of
// the two, and the badge rules read both.

// checkBackup is a backup row of the cloud target carrying detail.full_check.
func checkBackup(id int64, fy, fullCheck string, sched time.Time) store.Run {
	r := modelRun(id, "scheduled", fy, "SUCCESS", sched)
	r.DetailJSON = `{"full_check":` + fullCheck + `}`
	end := sched.Add(3 * time.Hour)
	r.EndedAt = &end
	return r
}

func TestLastCheckIsNewerOfAuditAndCheckNight(t *testing.T) {
	audit := modelAudit(100, "AUDIT_FAILED", ist(2026, 11, 15, 6, 0))
	night := checkBackup(5, "FY26-27", `{"ran":true,"result":"repaired","repaired_paths":3,"remaining":0}`, ist(2026, 11, 22, 21, 0))
	oldYear := checkBackup(6, "FY25-26", `{"ran":true,"result":"incomplete"}`, ist(2026, 11, 22, 22, 0))
	waited := checkBackup(7, "FY24-25", `{"ran":false,"why":"backup_not_good"}`, ist(2026, 11, 22, 23, 0))

	cases := []struct {
		name string
		rows []store.Run
		want []string // "FY: label"
	}{
		{"check night newer than the audit", []store.Run{audit, night}, []string{"FY26-27: AAM Backup repaired 3 files"}},
		{"audit newer than the check night", []store.Run{night, modelAudit(101, "VERIFIED", ist(2026, 11, 23, 6, 0))}, []string{"FY26-27: Correct"}},
		{"one line per year, a check that waited is no check", []store.Run{night, oldYear, waited},
			[]string{"FY25-26: Not finished", "FY26-27: AAM Backup repaired 3 files"}},
		{"differences left", []store.Run{checkBackup(8, "FY26-27", `{"ran":true,"result":"differences","remaining":2}`, ist(2026, 11, 22, 21, 0))},
			[]string{"FY26-27: Differences remain (2 files)"}},
		{"no check", []store.Run{modelRun(9, "scheduled", "FY26-27", "SUCCESS", ist(2026, 11, 22, 21, 0))}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := modelHealthy()
			in.Targets[0].CheckRows = c.rows
			var got []string
			for _, l := range Build(in).Targets[0].LastChecks {
				got = append(got, l.FY+": "+l.Label)
			}
			if strings.Join(got, "|") != strings.Join(c.want, "|") {
				t.Fatalf("LastChecks = %v, want %v", got, c.want)
			}
		})
	}
}

func TestBadgeReadsCheckNightRows(t *testing.T) {
	cases := []struct {
		name      string
		fullCheck string
		badge     Badge
		reason    string
	}{
		{"differences left on a check night (rule 4)", `{"ran":true,"result":"differences","remaining":2}`, BadgeAtRisk, "The newest weekly check found differences"},
		{"check night did not finish (rule 8)", `{"ran":true,"result":"incomplete"}`, BadgeAttentionNeeded, "The weekly check did not finish"},
		{"clean check night", `{"ran":true,"result":"verified","compared":4}`, BadgeProtected, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := modelHealthy()
			in.Targets[0].AuditRows = nil
			in.Targets[0].BackupRows = []store.Run{checkBackup(1, "FY26-27", c.fullCheck, ist(2026, 11, 18, 18, 0))}
			m := Build(in)
			if m.Badge != c.badge {
				t.Fatalf("badge = %s, want %s (reasons %v)", m.Badge, c.badge, m.BadgeReasons)
			}
			if c.reason != "" && (len(m.BadgeReasons) == 0 || !strings.HasPrefix(m.BadgeReasons[0], c.reason)) {
				t.Fatalf("reasons = %v, want one starting %q", m.BadgeReasons, c.reason)
			}
		})
	}

	// A newer clean check of the same year in the period clears an older audit's differences.
	in := modelHealthy()
	in.Targets[0].AuditRows = []store.Run{modelAudit(100, "AUDIT_FAILED", ist(2026, 11, 17, 6, 0))}
	in.Targets[0].BackupRows = []store.Run{checkBackup(1, "FY26-27", `{"ran":true,"result":"verified","compared":4}`, ist(2026, 11, 18, 18, 0))}
	// The AUDIT_FAILED row stays an exception row of the period (rule 7), but not AT RISK (rule 4).
	if m := Build(in); m.Badge != BadgeAttentionNeeded || strings.Contains(strings.Join(m.BadgeReasons, "|"), "found differences") {
		t.Fatalf("badge = %s (%v), want ATTENTION NEEDED without rule 4: the newer check night is clean", m.Badge, m.BadgeReasons)
	}
}

// LoadInput finds the last check night of each year in the store, also when it is older than the period.
func TestLoadInputFindsLastCheckNight(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	ctx := context.Background()
	insert := func(job string, sched time.Time, st, detail string) {
		t.Helper()
		err := env.DB.Write(ctx, func(tx *store.Tx) error {
			_, err := tx.InsertRun(ctx, store.NewRun{Job: job, Target: "cloud", FY: "FY26-27", PassOrder: 1,
				Trigger: "scheduled", ScheduledFor: sched, Status: st, AppVersion: runVersion, DetailJSON: detail, EndedAt: &sched})
			return err
		})
		if err != nil {
			t.Fatalf("insert %s row: %v", job, err)
		}
	}
	insert("weekly_audit", ist(2026, 11, 1, 6, 0), "VERIFIED", "{}")
	insert("backup", ist(2026, 11, 10, 2, 0), "SUCCESS", `{"full_check":{"ran":true,"result":"repaired","repaired_paths":1}}`)
	insert("backup", ist(2026, 11, 11, 2, 0), "SUCCESS", `{"verify":{"pass":true}}`)
	insert("backup", ist(2026, 11, 18, 2, 0), "SUCCESS", "{}")

	p := weeklyPeriodFor(ist(2026, 11, 23, 8, 0))
	in, _, err := LoadInput(ctx, env.DB, runConfig(), p, "", runNow, runVersion)
	if err != nil {
		t.Fatalf("LoadInput: %v", err)
	}
	m := Build(in)
	lc := m.Targets[0].LastChecks
	if len(lc) != 1 || lc[0].FY != "FY26-27" || lc[0].Label != "AAM Backup repaired 1 file" {
		t.Fatalf("LastChecks = %+v, want FY26-27 AAM Backup repaired 1 file (the 10 Nov check night, newer than the 1 Nov audit)", lc)
	}
}
