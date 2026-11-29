package notify

// M6-C15 test writer file: locked-files 7-night escalation (03 s18.12, 14 s6.8, s6.2 step 3, s6.3;
// 04 E2E-144; 05 s6 mutation target "LockedEscalationRuns >=").
//
// Test IDs as assigned by M6.md for M6-C15: NTF-048 and NTF-052. ID NOTE (decision log): in 14 s13 the
// row NTF-048 reads "SendReport with CSV attachment" and NTF-052 reads "class mail skipped". The
// locked-files cases of 14 s13 are NTF-041 (rule a, 7 nights), NTF-042 (rule b, baseline), NTF-043 (case
// and key hash), NTF-044 (locked.txt beyond cap), NTF-045 (closes on file_copied). This file follows the
// M6.md row for M6-C15 as instructed: TestNTF048_* covers rule (a) and the ACTION mail, TestNTF052_* covers
// rule (b) and the no-re-mail rule. Opus must resolve the ID map (see the report). NTF-041..045 are NOT
// written here.
//
// Package notify (internal test), because the compile-only stub block at the bottom declares
// LockedEscalations, LockedRow and LockedPath in this package. Same convention as
// internal/core/verify/audit_test.go and internal/core/guard/deletes_held_m6_test.go.
//
// Helpers here are prefixed lck and do not reuse helpers_ntf_test.go (package notify_test, not reachable
// from this package).

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/mail"
	"aam/internal/secrets"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
)

// lckSevenNights is the value of LockedEscalationRuns (03 s9 constants table: 7).
const lckSevenNights = 7

// lckP is the locked path in its original spelling; the lower-case form is used for comparisons.
const lckP = `Accounts\Ledger 2026.xlsx`

var lckIST = time.FixedZone("IST", 5*3600+1800)

// lckBase is the started_at of the newest row. Each older row is one day earlier.
var lckBase = time.Date(2026, time.November, 28, 2, 0, 0, 0, lckIST)

// lckRow builds the row at index i (0 = newest) with the given paths and terminal good flag.
func lckRow(i int, good bool, paths ...string) LockedRow {
	m := make(map[string]string, len(paths))
	for _, p := range paths {
		m[strings.ToLower(p)] = p
	}
	return LockedRow{
		RunID:     int64(1000 - i),
		StartedAt: lckBase.Add(-time.Duration(i) * 24 * time.Hour),
		Good:      good,
		Paths:     m,
	}
}

// lckRowsWith builds n rows newest first. has(i) says whether row i lists lckP as locked.
func lckRowsWith(n int, has func(i int) bool) []LockedRow {
	rows := make([]LockedRow, 0, n)
	for i := 0; i < n; i++ {
		var paths []string
		if has(i) {
			paths = []string{lckP}
		}
		rows = append(rows, lckRow(i, true, paths...))
	}
	return rows
}

// lckAll is a has() that lists lckP in every row.
func lckAll(int) bool { return true }

// lckFind returns the result for path (case-insensitive) and whether it is present.
func lckFind(got []LockedPath, path string) (LockedPath, bool) {
	for _, g := range got {
		if strings.EqualFold(g.Path, path) {
			return g, true
		}
	}
	return LockedPath{}, false
}

// lckHash12 is the key part of 14 s6.8 step 4: first 12 hex of sha1(lower(P)).
func lckHash12(p string) string {
	sum := sha1.Sum([]byte(strings.ToLower(p)))
	return hex.EncodeToString(sum[:])[:12]
}

// lckEventLog discards Event Log writes.
type lckEventLog struct{}

func (lckEventLog) Info(int, string) error    { return nil }
func (lckEventLog) Warning(int, string) error { return nil }
func (lckEventLog) Error(int, string) error   { return nil }

// lckRig is a real Notifier with a loopback SMTP sink behind mail.SendWith, as in newNTFRig.
type lckRig struct {
	N    *Notifier
	Env  *tempenv.Env
	Sink *smtpsink.Sink
}

func newLckRig(t *testing.T) *lckRig {
	t.Helper()
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "app-password"})
	env := tempenv.New(t, tempenv.Options{})
	host, port := sink.Addr()
	cfg := config.Default()
	cfg.FirmName = "Firm"
	cfg.Notifications.SMTPHost = host
	cfg.Notifications.SMTPPort = port
	cfg.Notifications.SMTPUsername = "alerts@example.test"
	cfg.Notifications.Sender = "alerts@example.test"
	cfg.Notifications.Alerts = []string{"ops@example.test"}
	cfg.Dashboard.PublicURL = "https://aam.example.test:8443/"
	n := New(Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "app-password"}, nil },
		Send: func(ctx context.Context, s mail.Settings, password string, m mail.Mail) mail.Result {
			s.RootCAs = sink.CA()
			return mail.SendWith(ctx, s, password, m, mail.Options{
				Backoff:  []time.Duration{time.Millisecond},
				Attempts: 1,
				Timeout:  2 * time.Second,
			})
		},
		EventLog: lckEventLog{},
		Protect:  func(b []byte) ([]byte, error) { return append([]byte("DPAPI:"), b...), nil },
		Paths:    env.Paths,
		Now:      env.Clock.Now,
	})
	return &lckRig{N: n, Env: env, Sink: sink}
}

// lckRaise raises AAM-LCK-01 for one escalation result the way 14 s6.8 step 4 defines it:
// key locked:<target>:<fy>:AAM-LCK-01:<hash>, vars path and days.
func lckRaise(t *testing.T, rig *lckRig, p LockedPath) {
	t.Helper()
	ev := Event{
		Code:   faults.CodeLCK01,
		Target: "cloud",
		FY:     "FY26-27",
		Extra:  lckHash12(p.Path),
		Vars:   map[string]string{"path": p.Path, "target": "cloud", "days": strconv.Itoa(p.Days)},
	}
	if err := rig.N.Raise(context.Background(), ev); err != nil {
		t.Fatalf("Raise(AAM-LCK-01, %q): %v", p.Path, err)
	}
}

// lckKey is the incident key 14 s6.8 step 4 gives for path p on cloud FY26-27.
func lckKey(p string) string {
	return IncidentKey("locked", "cloud", "FY26-27", faults.CodeLCK01, lckHash12(p))
}

// ---------------------------------------------------------------------------------------------
// NTF-048: rule (a), 7 consecutive newest rows, and the ACTION mail it raises.
// ---------------------------------------------------------------------------------------------

// NTF-048: the path is in each of the newest 7 rows -> exactly one result, Path in the original
// spelling, Days = 7. No baseline is given (rule b off).
func TestNTF048_SevenNightsEscalatesOnce(t *testing.T) {
	rows := lckRowsWith(lckSevenNights, lckAll)
	got := LockedEscalations(rows, nil)
	if len(got) != 1 {
		t.Fatalf("LockedEscalations(7 rows with P) returned %d results, want 1: %+v", len(got), got)
	}
	if got[0].Path != lckP {
		t.Errorf("Path = %q, want original spelling %q", got[0].Path, lckP)
	}
	if got[0].Days != lckSevenNights {
		t.Errorf("Days = %d, want %d (consecutive newest rows containing P)", got[0].Days, lckSevenNights)
	}
}

// lckMustEscalate is the positive control for the negative tests: the same rule must escalate P
// for a control input, so a negative assertion cannot pass just because nothing is implemented.
func lckMustEscalate(t *testing.T, rows []LockedRow, baseline *time.Time) {
	t.Helper()
	if _, ok := lckFind(LockedEscalations(rows, baseline), lckP); !ok {
		t.Fatalf("control: P must escalate for %d rows (baseline set: %v)", len(rows), baseline != nil)
	}
}

// NTF-048: six rows are not enough for rule (a) (LockedEscalationRuns is 7) and no baseline is set.
// Control: seven rows with P escalate.
func TestNTF048_SixNightsDoesNotEscalate(t *testing.T) {
	lckMustEscalate(t, lckRowsWith(lckSevenNights, lckAll), nil)
	rows := lckRowsWith(lckSevenNights-1, lckAll)
	if got := LockedEscalations(rows, nil); len(got) != 0 {
		t.Fatalf("LockedEscalations(6 rows with P, no baseline) = %+v, want none", got)
	}
}

// NTF-048: P is missing in row 4 (index 3) of 7 -> not in each of the newest 7 rows -> no escalation.
// Control: the same seven rows with P in row 4 too escalate.
func TestNTF048_GapInSevenNightsDoesNotEscalate(t *testing.T) {
	lckMustEscalate(t, lckRowsWith(lckSevenNights, lckAll), nil)
	rows := lckRowsWith(lckSevenNights, func(i int) bool { return i != 3 })
	if got := LockedEscalations(rows, nil); len(got) != 0 {
		t.Fatalf("LockedEscalations(P missing in row 4 of 7) = %+v, want none", got)
	}
}

// NTF-048: N counts consecutive newest rows, beyond the 7 needed to escalate (14 s6.8 step 3).
func TestNTF048_DaysCountsBeyondSeven(t *testing.T) {
	rows := lckRowsWith(9, lckAll)
	got, ok := lckFind(LockedEscalations(rows, nil), lckP)
	if !ok {
		t.Fatalf("P locked in 9 consecutive rows did not escalate")
	}
	if got.Days != 9 {
		t.Errorf("Days = %d, want 9", got.Days)
	}
}

// NTF-048: the 7 newest rows count, not the 7 oldest. P is in rows 0..6 but missing from row 0 of
// rows 1..7 (the 7 newest rows of the 8 given). Only the newest row decides the candidate set, so
// nothing escalates because P is not in each of the newest 7.
func TestNTF048_NewestSevenDecide(t *testing.T) {
	lckMustEscalate(t, lckRowsWith(8, lckAll), nil)
	rows := lckRowsWith(8, func(i int) bool { return i >= 1 })
	if got := LockedEscalations(rows, nil); len(got) != 0 {
		t.Fatalf("LockedEscalations(P absent from newest row) = %+v, want none", got)
	}
}

// NTF-048: rows whose terminal status is not good still count for rule (a) (03 s18.12 input: every
// backup row with a terminal status other than MISSED/RETIRED; Good only matters for closing).
func TestNTF048_NonGoodRowsCount(t *testing.T) {
	rows := lckRowsWith(lckSevenNights, lckAll)
	rows[2].Good = false
	rows[5].Good = false
	if got := LockedEscalations(rows, nil); len(got) != 1 || got[0].Days != lckSevenNights {
		t.Fatalf("LockedEscalations(7 rows, two not good) = %+v, want one result with Days 7", got)
	}
}

// NTF-048: the 7-night result raises one ACTION AAM-LCK-01 mail to alerts, subject "[AAM ACTION]",
// body with the path and "7 days", and an incident with the 14 s6.8 key, class locked, MAILED.
func TestNTF048_SevenNightsRaisesOneActionMail(t *testing.T) {
	rig := newLckRig(t)
	got := LockedEscalations(lckRowsWith(lckSevenNights, lckAll), nil)
	if len(got) != 1 {
		t.Fatalf("LockedEscalations(7 rows) returned %d results, want 1", len(got))
	}
	lckRaise(t, rig, got[0])

	mails := rig.Sink.Mails()
	if len(mails) != 1 {
		t.Fatalf("mails after one AAM-LCK-01 raise = %d, want 1 (subjects %v)", len(mails), lckSubjects(mails))
	}
	if !strings.HasPrefix(mails[0].Subject, "[AAM ACTION] ") {
		t.Errorf("subject = %q, want prefix %q", mails[0].Subject, "[AAM ACTION] ")
	}
	if !strings.Contains(mails[0].Body, lckP) {
		t.Errorf("body does not name the path %q", lckP)
	}
	if !strings.Contains(mails[0].Body, "for 7 days") {
		t.Errorf("body does not state the day count %q", "for 7 days")
	}

	inc, err := rig.Env.DB.GetIncident(context.Background(), lckKey(lckP))
	if err != nil {
		t.Fatalf("GetIncident: %v", err)
	}
	if inc == nil {
		t.Fatalf("no incident under key %q", lckKey(lckP))
	}
	if inc.Class != "locked" || inc.Kind != "ACTION" {
		t.Errorf("incident class/kind = %q/%q, want locked/ACTION", inc.Class, inc.Kind)
	}
	if inc.FirstMailedAt == nil {
		t.Errorf("incident not marked mailed (first_mailed_at NULL)")
	}
}

// ---------------------------------------------------------------------------------------------
// NTF-052: rule (b) "never copied at all" (14 s6.8 step 2b), and the no-re-mail / per-path rules.
// ---------------------------------------------------------------------------------------------

// NTF-052: baseline set; two rows started at or after it both list P; the row before the baseline
// does not list P and is not needed -> escalates (rule b), Days = 2 (consecutive newest rows).
func TestNTF052_BaselineTwoRowsEscalates(t *testing.T) {
	rows := []LockedRow{
		lckRow(0, true, lckP),
		lckRow(1, true, lckP),
		lckRow(2, true),
	}
	baseline := lckBase.Add(-36 * time.Hour) // row 1 (-24h) is after it, row 2 (-48h) is before it
	got, ok := lckFind(LockedEscalations(rows, &baseline), lckP)
	if !ok {
		t.Fatalf("rule (b) did not escalate: two rows since baseline both list P; got %+v", got)
	}
	if got.Days != 2 {
		t.Errorf("Days = %d, want 2", got.Days)
	}
}

// NTF-052: only one row started since the baseline -> rule (b) needs at least 2 such rows -> none.
// The rows before the baseline list P, but rule (b) must ignore them.
func TestNTF052_BaselineOneRowSinceDoesNotEscalate(t *testing.T) {
	rows := []LockedRow{
		lckRow(0, true, lckP),
		lckRow(1, true, lckP),
		lckRow(2, true, lckP),
	}
	lckMustEscalate(t, rows, ptrTime(lckBase.Add(-36*time.Hour))) // control: rows 0 and 1 since baseline
	baseline := lckBase.Add(-12 * time.Hour)                      // only row 0 (lckBase) is at or after it
	if got := LockedEscalations(rows, &baseline); len(got) != 0 {
		t.Fatalf("rule (b) with one row since baseline = %+v, want none", got)
	}
}

// NTF-052: two rows since the baseline, P missing from one of them -> P is not in every such row -> none.
// Control: the same rows with P in row 1 escalate.
func TestNTF052_BaselineMissingInOneRowDoesNotEscalate(t *testing.T) {
	lckMustEscalate(t, []LockedRow{
		lckRow(0, true, lckP),
		lckRow(1, true, lckP),
		lckRow(2, true),
	}, ptrTime(lckBase.Add(-36*time.Hour)))
	rows := []LockedRow{
		lckRow(0, true, lckP),
		lckRow(1, true),
		lckRow(2, true, lckP),
	}
	baseline := lckBase.Add(-36 * time.Hour)
	if got := LockedEscalations(rows, &baseline); len(got) != 0 {
		t.Fatalf("rule (b) with P missing from a row since baseline = %+v, want none", got)
	}
}

// NTF-052: no baseline_since (nil) disables rule (b); two rows with P are not enough for rule (a).
// Control: the same two rows escalate under rule (b) when a baseline is given.
func TestNTF052_NoBaselineDisablesRuleB(t *testing.T) {
	rows := []LockedRow{
		lckRow(0, true, lckP),
		lckRow(1, true, lckP),
	}
	lckMustEscalate(t, rows, ptrTime(lckBase.Add(-36*time.Hour)))
	if got := LockedEscalations(rows, nil); len(got) != 0 {
		t.Fatalf("two rows with P and nil baseline = %+v, want none", got)
	}
}

// NTF-052: a path that meets both rules gives one result for that path, not one per rule.
func TestNTF052_BothRulesGiveOneResult(t *testing.T) {
	rows := lckRowsWith(lckSevenNights+1, lckAll)
	baseline := lckBase.Add(-36 * time.Hour)
	got := LockedEscalations(rows, &baseline)
	n := 0
	for _, g := range got {
		if strings.EqualFold(g.Path, lckP) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("results for P with both rules holding = %d, want 1 (%+v)", n, got)
	}
}

// NTF-052: two different paths that both escalate -> two results; each raises its own incident
// (keys differ by the sha1 part) and its own ACTION mail.
func TestNTF052_TwoPathsTwoIncidents(t *testing.T) {
	const second = `Accounts\Payroll.xlsx`
	rows := lckRowsWith(lckSevenNights, lckAll)
	for i := range rows {
		rows[i].Paths[strings.ToLower(second)] = second
	}
	got := LockedEscalations(rows, nil)
	if _, ok := lckFind(got, lckP); !ok {
		t.Fatalf("first path did not escalate: %+v", got)
	}
	if _, ok := lckFind(got, second); !ok {
		t.Fatalf("second path did not escalate: %+v", got)
	}
	if len(got) != 2 {
		t.Fatalf("results = %d, want 2 (%+v)", len(got), got)
	}

	rig := newLckRig(t)
	for _, p := range got {
		lckRaise(t, rig, p)
	}
	if lckKey(lckP) == lckKey(second) {
		t.Fatalf("keys for two paths are equal: %q", lckKey(lckP))
	}
	if n := len(rig.Sink.Mails()); n != 2 {
		t.Fatalf("mails = %d, want 2 (one per path)", n)
	}
}

// NTF-052: an open incident that was already mailed is not mailed again by a later raise of the
// same key (14 s6.2 step 3: MAILED and no upgrade -> no mail, a SUPPRESSED notification row).
func TestNTF052_NoReMailWhileOpen(t *testing.T) {
	rig := newLckRig(t)
	got := LockedEscalations(lckRowsWith(lckSevenNights, lckAll), nil)
	if len(got) != 1 {
		t.Fatalf("LockedEscalations(7 rows) returned %d results, want 1", len(got))
	}
	lckRaise(t, rig, got[0])
	lckRaise(t, rig, got[0])

	if n := len(rig.Sink.Mails()); n != 1 {
		t.Fatalf("mails after two raises of the same key = %d, want 1 (subjects %v)", n, lckSubjects(rig.Sink.Mails()))
	}
	rows, err := rig.Env.DB.ListNotifications(context.Background(), 100)
	if err != nil {
		t.Fatalf("ListNotifications: %v", err)
	}
	suppressed := 0
	for _, r := range rows {
		if r.Outcome == "SUPPRESSED" {
			suppressed++
		}
	}
	if suppressed != 1 {
		t.Errorf("SUPPRESSED notification rows = %d, want 1", suppressed)
	}
}

// ptrTime returns a pointer to t (baseline_since is optional, 14 s6.8).
func ptrTime(t time.Time) *time.Time { return &t }

// lckSubjects lists the subjects of the mails for failure messages.
func lckSubjects(ms []smtpsink.Mail) []string {
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Subject)
	}
	return out
}

// ---------------------------------------------------------------------------------------------
// COMPILE-ONLY STUB (M6-C15-T). Declares the new symbols of notify/locked.go so this file compiles.
// Every stub returns zero values, so the tests above fail red. The code writer (M6-C15-C) DELETES
// EXACTLY THIS BLOCK, from the BEGIN marker to the END marker, when notify/locked.go is written.
// ---------------------------------------------------------------------------------------------
