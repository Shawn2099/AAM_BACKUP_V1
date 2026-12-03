package notify

// D-232 tests: locked_io.go (lockedRowPaths, lockedRows, lockedFilesRunEnd), the OnRunEnd step 6 call,
// and the pure helpers lockedHash12 / lockedFileCopied in locked.go. Spec 14 s6.8; flow E2E-144 (04 FLOWS).
//
// Package notify (internal), so the unexported functions are reachable. Reuses the lck rig, lckP, lckBase,
// lckKey and lckRaise from locked_test.go (same package). Test names use the TestD232_ prefix.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/store"
)

const d232FY = "FY26-27"

// d232At is the started_at of the row i days before lckBase (0 = newest).
func d232At(i int) time.Time { return lckBase.Add(-time.Duration(i) * 24 * time.Hour) }

// d232Detail is a detail_json carrying locked_count and locked_paths (07 s6.8.3). paths may be empty.
func d232Detail(count int, paths ...string) string {
	if paths == nil {
		paths = []string{}
	}
	b, _ := json.Marshal(map[string]any{"locked_count": count, "locked_paths": paths})
	return string(b)
}

// d232Unknown is a detail_json without locked_count: the row's locked set is unknown (14 s6.8).
func d232Unknown(paths ...string) string {
	if paths == nil {
		paths = []string{}
	}
	b, _ := json.Marshal(map[string]any{"locked_paths": paths})
	return string(b)
}

// d232Dir makes a run directory holding a locked.txt with the given lines (CRLF separated).
func d232Dir(t *testing.T, lines ...string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "locked.txt"), []byte(strings.Join(lines, "\r\n")), 0o600); err != nil {
		t.Fatalf("write locked.txt: %v", err)
	}
	return dir
}

// d232Spec describes one backup row: terminal status, detail_json and run_dir ("" for a path that is not
// a real directory, which is only read when locked_count exceeds the listed paths).
type d232Spec struct {
	Status string
	Detail string
	Dir    string
}

// d232Rows inserts one backup row per spec for (cloud, FY26-27), one day apart. specs[0] is the newest.
// Rows are inserted oldest first so ids ascend with age. Returns the rows newest first.
func d232Rows(t *testing.T, rig *lckRig, specs []d232Spec) []store.Run {
	t.Helper()
	ctx := context.Background()
	runs := make([]store.Run, len(specs))
	for i := len(specs) - 1; i >= 0; i-- {
		at := d232At(i)
		rig.Env.Clock.Set(at)
		s := specs[i]
		dir := s.Dir
		if dir == "" {
			dir = `C:\run`
		}
		var id int64
		if err := rig.Env.DB.Write(ctx, func(tx *store.Tx) error {
			var err error
			id, err = tx.InsertRun(ctx, store.NewRun{
				Job: "backup", Target: "cloud", FY: d232FY, PassOrder: 1, Trigger: "scheduled",
				ScheduledFor: at, Status: "QUEUED", AppVersion: "2.0.0", DetailJSON: s.Detail,
			})
			if err != nil {
				return err
			}
			return tx.MarkRunning(ctx, id, store.RunStart{StartedAt: at, BootID: "boot-d232", PID: 4242, RunDir: dir})
		}); err != nil {
			t.Fatalf("insert row %d: %v", i, err)
		}
		reason := ""
		if s.Status == "FAILED" {
			reason = "fault"
		}
		term := store.Terminal{Status: s.Status, StatusReason: reason, EndedAt: at, DetailPatch: "{}"}
		if err := rig.Env.DB.Write(ctx, func(tx *store.Tx) error { return tx.Finish(ctx, id, term) }); err != nil {
			t.Fatalf("finish row %d (%s): %v", i, s.Status, err)
		}
		r, err := rig.Env.DB.GetRun(ctx, id)
		if err != nil {
			t.Fatalf("GetRun %d: %v", id, err)
		}
		runs[i] = r
	}
	return runs
}

// d232Good is n SUCCESS rows with the same detail_json and no run_dir.
func d232Good(n int, detail string) []d232Spec {
	out := make([]d232Spec, n)
	for i := range out {
		out[i] = d232Spec{Status: "SUCCESS", Detail: detail}
	}
	return out
}

// d232Lists is n SUCCESS rows that each list lckP as locked (locked_count 1).
func d232Lists(n int) []d232Spec {
	out := make([]d232Spec, n)
	for i := range out {
		out[i] = d232Spec{Status: "SUCCESS", Detail: d232Detail(1, lckP)}
	}
	return out
}

// d232End runs OnRunEnd for the given terminal row, as the runner does.
func d232End(t *testing.T, rig *lckRig, run store.Run) {
	t.Helper()
	if err := rig.N.OnRunEnd(context.Background(), run, RunEndInfo{}); err != nil {
		t.Fatalf("OnRunEnd(run %d, %s): %v", run.ID, run.Status, err)
	}
}

// d232Mails counts the captured mails whose subject starts with prefix and whose body names lckP
// (when named is true) or any mail with that subject prefix (when named is false).
func d232Mails(rig *lckRig, prefix string, named bool) int {
	n := 0
	for _, m := range rig.Sink.Mails() {
		if !strings.HasPrefix(m.Subject, prefix) {
			continue
		}
		if named && !strings.Contains(m.Body, lckP) {
			continue
		}
		n++
	}
	return n
}

// d232Incident returns the AAM-LCK-01 incident of lckP on cloud FY26-27, failing the test if it is missing.
func d232Incident(t *testing.T, rig *lckRig) *store.Incident {
	t.Helper()
	inc, err := rig.Env.DB.GetIncident(context.Background(), lckKey(lckP))
	if err != nil {
		t.Fatalf("GetIncident: %v", err)
	}
	if inc == nil {
		t.Fatalf("no locked incident under key %q", lckKey(lckP))
	}
	return inc
}

// d232OpenMailed raises AAM-LCK-01 for lckP the way the escalation does, so the incident is open and MAILED.
func d232OpenMailed(t *testing.T, rig *lckRig) {
	t.Helper()
	lckRaise(t, rig, LockedPath{Path: lckP, Days: lckSevenNights})
	if inc := d232Incident(t, rig); inc.FirstMailedAt == nil {
		t.Fatalf("setup: incident not mailed after raise")
	}
}

// d232OpenUnmailed puts an open locked incident for lckP with no mail sent (first_mailed_at NULL).
func d232OpenUnmailed(t *testing.T, rig *lckRig) {
	t.Helper()
	detail, _ := json.Marshal(map[string]string{"path": lckP, "days": "7", "target": "cloud", "fy": d232FY})
	inc := store.Incident{
		Key: lckKey(lckP), Class: "locked", Kind: "ACTION", FaultCode: faults.CodeLCK01,
		Target: "cloud", FY: d232FY, Job: "backup", OpenedAt: d232At(0), DetailJSON: string(detail),
	}
	if err := rig.Env.DB.Write(context.Background(), func(tx *store.Tx) error {
		return tx.PutIncident(context.Background(), inc)
	}); err != nil {
		t.Fatalf("PutIncident: %v", err)
	}
}

// ---------------------------------------------------------------------------------------------
// lockedRowPaths: the row's locked set, from detail_json.locked_paths and locked.txt (14 s6.8 input).
// ---------------------------------------------------------------------------------------------

// The listed paths are the whole set when locked_count equals their number. Keys are lower-case, values the
// original spelling, and locked.txt is not read.
func TestD232_RowPathsListedWhenCountMatches(t *testing.T) {
	run := store.Run{DetailJSON: d232Detail(2, lckP, `Payroll\Q.xlsx`)}
	got, ok := lockedRowPaths(run)
	if !ok {
		t.Fatalf("lockedRowPaths ok = false for a row with locked_count 2")
	}
	if len(got) != 2 {
		t.Fatalf("paths = %d, want 2 (%v)", len(got), got)
	}
	if got[strings.ToLower(lckP)] != lckP {
		t.Errorf("value for lower(P) = %q, want original %q", got[strings.ToLower(lckP)], lckP)
	}
	if _, ok := got[`payroll\q.xlsx`]; !ok {
		t.Errorf("lower-case key for the second path missing: %v", got)
	}
}

// locked_count larger than the listed paths: the full set is every line of locked.txt, deduplicated
// case-insensitively, with blank lines and CR removed. The listed path keeps its original spelling.
func TestD232_RowPathsSpillToLockedTxt(t *testing.T) {
	dir := d232Dir(t,
		strings.ToLower(lckP), // duplicate of the listed path, other case
		`Payroll\Q.xlsx`,      // new
		"",                    // blank line
		`Other\R.xlsx`,        // new
	)
	run := store.Run{DetailJSON: d232Detail(4, lckP), RunDir: &dir}
	got, ok := lockedRowPaths(run)
	if !ok {
		t.Fatalf("lockedRowPaths ok = false although locked.txt is readable")
	}
	if len(got) != 3 {
		t.Fatalf("paths = %d, want 3 (%v)", len(got), got)
	}
	if got[strings.ToLower(lckP)] != lckP {
		t.Errorf("value for lower(P) = %q, want the listed spelling %q", got[strings.ToLower(lckP)], lckP)
	}
	for _, k := range []string{`payroll\q.xlsx`, `other\r.xlsx`} {
		if _, ok := got[k]; !ok {
			t.Errorf("spilled path %q missing from %v", k, got)
		}
	}
	if _, ok := got[""]; ok {
		t.Errorf("blank line became a path")
	}
}

// locked.txt is read only when locked_count exceeds the listed paths. Here count == len, so a
// locked.txt with extra lines must not change the result.
func TestD232_RowPathsSpillNotReadWhenCountEqualsList(t *testing.T) {
	dir := d232Dir(t, `Extra\Unlisted.xlsx`)
	run := store.Run{DetailJSON: d232Detail(1, lckP), RunDir: &dir}
	got, ok := lockedRowPaths(run)
	if !ok {
		t.Fatalf("ok = false for a row with locked_count 1")
	}
	if len(got) != 1 {
		t.Fatalf("paths = %v, want only the listed path", got)
	}
	if _, ok := got[`extra\unlisted.xlsx`]; ok {
		t.Errorf("locked.txt was read although locked_count equals the listed count")
	}
}

// locked_count larger than the list but locked.txt cannot be read (no run_dir, missing file, missing
// directory): the row is unknown, so ok is false.
func TestD232_RowPathsUnreadableSpillIsUnknown(t *testing.T) {
	detail := d232Detail(3, lckP)
	noFile := t.TempDir() // a directory without locked.txt
	missingDir := filepath.Join(t.TempDir(), "gone")

	cases := map[string]store.Run{
		"no run_dir":          {DetailJSON: detail},
		"locked.txt missing":  {DetailJSON: detail, RunDir: &noFile},
		"run_dir not present": {DetailJSON: detail, RunDir: &missingDir},
	}
	for name, run := range cases {
		if _, ok := lockedRowPaths(run); ok {
			t.Errorf("%s: ok = true, want false (row unknown)", name)
		}
	}
}

// A row with no locked_count (older rows, or a runner that does not yet write the key) is unknown, even
// when it lists paths. So are an empty detail_json and a detail_json that is not valid JSON.
func TestD232_RowPathsWithoutLockedCountIsUnknown(t *testing.T) {
	cases := map[string]string{
		"empty detail":      "",
		"no locked_count":   d232Unknown(lckP),
		"invalid JSON":      `{"locked_count":`,
		"null locked_count": `{"locked_count":null,"locked_paths":["` + lckP + `"]}`,
	}
	for name, detail := range cases {
		if _, ok := lockedRowPaths(store.Run{DetailJSON: detail}); ok {
			t.Errorf("%s: ok = true, want false", name)
		}
	}
}

// locked_count 0 is a known, empty row. It must not be confused with the unknown case above.
func TestD232_RowPathsZeroCountIsKnownEmpty(t *testing.T) {
	got, ok := lockedRowPaths(store.Run{DetailJSON: d232Detail(0)})
	if !ok {
		t.Fatalf("ok = false for locked_count 0; a known empty row must be ok")
	}
	if len(got) != 0 {
		t.Errorf("paths = %v, want none", got)
	}
}

// ---------------------------------------------------------------------------------------------
// locked.go pure helpers.
// ---------------------------------------------------------------------------------------------

// The key part is the first 12 hex digits of sha1(lower(P)): 12 characters, case-insensitive, and
// different for different paths.
func TestD232_Hash12IsSha1OfLowerPath(t *testing.T) {
	got := lockedHash12(lckP)
	if len(got) != 12 {
		t.Fatalf("lockedHash12 length = %d, want 12 (%q)", len(got), got)
	}
	if got != lckHash12(lckP) {
		t.Errorf("lockedHash12(P) = %q, want %q (sha1 of lower(P))", got, lckHash12(lckP))
	}
	if lockedHash12(strings.ToUpper(lckP)) != got {
		t.Errorf("hash changes with case; the key must use lower(P)")
	}
	if lockedHash12(`Payroll\Q.xlsx`) == got {
		t.Errorf("two different paths gave the same hash")
	}
}

// file_copied rule: the path is closed only when the good row does not list it, matching case-insensitively.
func TestD232_FileCopiedRule(t *testing.T) {
	listed := map[string]string{strings.ToLower(lckP): lckP}
	if lockedFileCopied(lckP, listed) {
		t.Errorf("lockedFileCopied(P listed) = true, want false (still locked)")
	}
	if lockedFileCopied(strings.ToUpper(lckP), listed) {
		t.Errorf("lockedFileCopied(upper-case P listed) = true, want false (case-insensitive)")
	}
	if !lockedFileCopied(`Payroll\Q.xlsx`, listed) {
		t.Errorf("lockedFileCopied(unlisted path) = false, want true (file copied)")
	}
	if !lockedFileCopied(lckP, map[string]string{}) {
		t.Errorf("lockedFileCopied(P, empty row) = false, want true")
	}
}

// ---------------------------------------------------------------------------------------------
// Escalation through OnRunEnd (E2E-144 rule a and rule b, one ACTION each).
// ---------------------------------------------------------------------------------------------

// Seven good rows list P through locked_count and locked_paths. The newest row's OnRunEnd raises exactly one
// ACTION AAM-LCK-01 with the 14 s6.8 key and vars path and days.
func TestD232_SevenNightsRaisesOneActionOnRunEnd(t *testing.T) {
	rig := newLckRig(t)
	runs := d232Rows(t, rig, d232Lists(lckSevenNights))
	d232End(t, rig, runs[0])

	if n := d232Mails(rig, "[AAM ACTION] ", true); n != 1 {
		t.Fatalf("ACTION mails naming P = %d, want 1 (subjects %v)", n, lckSubjects(rig.Sink.Mails()))
	}
	if n := len(rig.Sink.Mails()); n != 1 {
		t.Errorf("total mails = %d, want 1 (subjects %v)", n, lckSubjects(rig.Sink.Mails()))
	}
	inc := d232Incident(t, rig)
	if inc.Class != "locked" || inc.Kind != "ACTION" || inc.FaultCode != faults.CodeLCK01 {
		t.Errorf("incident class/kind/code = %q/%q/%q, want locked/ACTION/AAM-LCK-01", inc.Class, inc.Kind, inc.FaultCode)
	}
	var vars map[string]string
	if err := json.Unmarshal([]byte(inc.DetailJSON), &vars); err != nil {
		t.Fatalf("incident detail_json: %v", err)
	}
	if vars["path"] != lckP || vars["days"] != "7" {
		t.Errorf("incident vars path/days = %q/%q, want %q/7", vars["path"], vars["days"], lckP)
	}
}

// Six good rows are not enough for rule (a) and no baseline is set: nothing is raised.
func TestD232_SixNightsRaisesNothingOnRunEnd(t *testing.T) {
	rig := newLckRig(t)
	runs := d232Rows(t, rig, d232Lists(lckSevenNights-1))
	d232End(t, rig, runs[0])

	if inc, err := rig.Env.DB.GetIncident(context.Background(), lckKey(lckP)); err != nil || inc != nil {
		t.Fatalf("incident after six nights = %v (err %v), want none", inc, err)
	}
	if n := len(rig.Sink.Mails()); n != 0 {
		t.Errorf("mails after six nights = %d, want 0 (%v)", n, lckSubjects(rig.Sink.Mails()))
	}
}

// The seven nights are spilled to locked.txt in each row's run directory (locked_count 1, no listed path).
// The path is found only through the I/O wrapper, so the ACTION proves lockedRows reads the file.
func TestD232_SevenNightsSpilledToLockedTxtRaisesOneAction(t *testing.T) {
	rig := newLckRig(t)
	specs := make([]d232Spec, lckSevenNights)
	for i := range specs {
		specs[i] = d232Spec{Status: "SUCCESS", Detail: d232Detail(1), Dir: d232Dir(t, lckP)}
	}
	runs := d232Rows(t, rig, specs)
	d232End(t, rig, runs[0])

	if n := d232Mails(rig, "[AAM ACTION] ", true); n != 1 {
		t.Fatalf("ACTION mails naming P from spilled rows = %d, want 1 (subjects %v)", n, lckSubjects(rig.Sink.Mails()))
	}
}

// Rule (b): baseline set between row 1 and row 2. Rows 0 and 1 started since the baseline and both list P.
// Row 2 is before it and does not list P. One ACTION with days 2.
func TestD232_BaselineTwoRowsRaisesOneAction(t *testing.T) {
	rig := newLckRig(t)
	runs := d232Rows(t, rig, []d232Spec{
		{Status: "SUCCESS", Detail: d232Detail(1, lckP)},
		{Status: "SUCCESS", Detail: d232Detail(1, lckP)},
		{Status: "SUCCESS", Detail: d232Detail(0)},
	})
	setD232Baseline(t, rig, d232At(0).Add(-36*time.Hour))
	d232End(t, rig, runs[0])

	if n := d232Mails(rig, "[AAM ACTION] ", true); n != 1 {
		t.Fatalf("ACTION mails = %d, want 1 (subjects %v)", n, lckSubjects(rig.Sink.Mails()))
	}
	var vars map[string]string
	if err := json.Unmarshal([]byte(d232Incident(t, rig).DetailJSON), &vars); err != nil {
		t.Fatalf("incident detail_json: %v", err)
	}
	if vars["days"] != "2" {
		t.Errorf("days = %q, want 2 (rule b, two rows since baseline)", vars["days"])
	}
}

// Rule (b) needs two rows since the baseline. With one row since the baseline and two older rows listing P,
// nothing is raised.
func TestD232_BaselineOneRowSinceRaisesNothing(t *testing.T) {
	rig := newLckRig(t)
	runs := d232Rows(t, rig, d232Lists(3))
	setD232Baseline(t, rig, d232At(0).Add(-12*time.Hour))
	d232End(t, rig, runs[0])

	if inc, err := rig.Env.DB.GetIncident(context.Background(), lckKey(lckP)); err != nil || inc != nil {
		t.Fatalf("incident with one row since baseline = %v (err %v), want none", inc, err)
	}
	if n := len(rig.Sink.Mails()); n != 0 {
		t.Errorf("mails = %d, want 0", n)
	}
}

// An unknown row (no locked_count) in the middle of the seven nights stops the evidence there. Only three
// rows are known, so nothing is raised. Control: the same seven rows with that row known raise one ACTION.
func TestD232_UnknownRowInWindowStopsEscalation(t *testing.T) {
	unknownRig := newLckRig(t)
	specs := d232Lists(lckSevenNights)
	specs[3] = d232Spec{Status: "SUCCESS", Detail: d232Unknown(lckP)}
	runs := d232Rows(t, unknownRig, specs)
	d232End(t, unknownRig, runs[0])
	if inc, err := unknownRig.Env.DB.GetIncident(context.Background(), lckKey(lckP)); err != nil || inc != nil {
		t.Fatalf("escalation with an unknown row in the window = %v (err %v), want none", inc, err)
	}

	controlRig := newLckRig(t)
	runs = d232Rows(t, controlRig, d232Lists(lckSevenNights))
	d232End(t, controlRig, runs[0])
	if n := d232Mails(controlRig, "[AAM ACTION] ", true); n != 1 {
		t.Fatalf("control: ACTION mails = %d, want 1", n)
	}
}

// A failed newest row still counts for rule (a): Good is not read for escalation. The ACTION is raised once,
// and the failed run does not close anything.
func TestD232_FailedRowsStillEscalate(t *testing.T) {
	rig := newLckRig(t)
	specs := d232Lists(lckSevenNights)
	specs[0].Status = "FAILED"
	runs := d232Rows(t, rig, specs)
	d232End(t, rig, runs[0])

	if n := d232Mails(rig, "[AAM ACTION] ", true); n != 1 {
		t.Fatalf("ACTION mails naming P with a failed newest row = %d, want 1 (subjects %v)", n, lckSubjects(rig.Sink.Mails()))
	}
}

// Open and mailed incident: the next backup night still lists P, so the escalation is raised again. The
// incident is open and mailed, so no second mail is sent. A SUPPRESSED row is recorded instead.
func TestD232_OpenMailedIncidentSuppressedNotReMailed(t *testing.T) {
	rig := newLckRig(t)
	runs := d232Rows(t, rig, d232Lists(lckSevenNights))
	d232End(t, rig, runs[0])
	if n := d232Mails(rig, "[AAM ACTION] ", true); n != 1 {
		t.Fatalf("setup: ACTION mails = %d, want 1", n)
	}

	next := d232Rows(t, rig, d232Lists(1)) // one more good row listing P, newer than the first set
	d232End(t, rig, next[0])

	if n := len(rig.Sink.Mails()); n != 1 {
		t.Fatalf("total mails after the next night = %d, want 1 (subjects %v)", n, lckSubjects(rig.Sink.Mails()))
	}
	rows, err := rig.Env.DB.ListNotifications(context.Background(), 200)
	if err != nil {
		t.Fatalf("ListNotifications: %v", err)
	}
	if got := ntfCountOutcomeD232(rows, "SUPPRESSED"); got < 1 {
		t.Errorf("SUPPRESSED notification rows = %d, want at least 1", got)
	}
}

// ---------------------------------------------------------------------------------------------
// Closing through OnRunEnd (file_copied, RESOLVED if mailed) and the unknown-row rule.
// ---------------------------------------------------------------------------------------------

// A mailed open incident for P and a good newest row that no longer lists P: the incident closes with
// note file_copied and one RESOLVED mail is sent.
func TestD232_GoodRowNotListingPathClosesFileCopiedResolved(t *testing.T) {
	rig := newLckRig(t)
	d232OpenMailed(t, rig)
	runs := d232Rows(t, rig, d232Good(1, d232Detail(0)))
	d232End(t, rig, runs[0])

	inc := d232Incident(t, rig)
	if inc.ClosedAt == nil {
		t.Fatalf("incident still open after a good row without P")
	}
	if inc.CloseNote == nil || *inc.CloseNote != "file_copied" {
		t.Errorf("close note = %v, want file_copied", inc.CloseNote)
	}
	if n := d232Mails(rig, "[AAM RESOLVED] ", true); n != 1 {
		t.Errorf("RESOLVED mails naming P = %d, want 1 (subjects %v)", n, lckSubjects(rig.Sink.Mails()))
	}
}

// Same close on an open incident that was never mailed: closed with file_copied and no RESOLVED mail.
func TestD232_GoodRowClosesUnmailedIncidentWithoutMail(t *testing.T) {
	rig := newLckRig(t)
	d232OpenUnmailed(t, rig)
	runs := d232Rows(t, rig, d232Good(1, d232Detail(0)))
	d232End(t, rig, runs[0])

	inc := d232Incident(t, rig)
	if inc.ClosedAt == nil || inc.CloseNote == nil || *inc.CloseNote != "file_copied" {
		t.Fatalf("unmailed incident: closed_at %v note %v, want closed with file_copied", inc.ClosedAt, inc.CloseNote)
	}
	if n := len(rig.Sink.Mails()); n != 0 {
		t.Errorf("mails = %d, want 0 for an unmailed incident (subjects %v)", n, lckSubjects(rig.Sink.Mails()))
	}
}

// A good row that still lists P keeps the incident open, also when the listed spelling differs in case.
func TestD232_GoodRowStillListingPathKeepsOpen(t *testing.T) {
	rig := newLckRig(t)
	d232OpenMailed(t, rig)
	runs := d232Rows(t, rig, d232Good(1, d232Detail(1, strings.ToLower(lckP))))
	d232End(t, rig, runs[0])

	if inc := d232Incident(t, rig); inc.ClosedAt != nil {
		t.Errorf("incident closed although the good row still lists P (note %v)", inc.CloseNote)
	}
	if n := d232Mails(rig, "[AAM RESOLVED] ", true); n != 0 {
		t.Errorf("RESOLVED mails = %d, want 0", n)
	}
}

// Unknown data neither escalates nor closes: a good newest row without locked_count leaves the open incident
// open, and no RESOLVED mail is sent.
func TestD232_UnknownGoodRowDoesNotClose(t *testing.T) {
	rig := newLckRig(t)
	d232OpenMailed(t, rig)
	runs := d232Rows(t, rig, d232Good(1, d232Unknown()))
	d232End(t, rig, runs[0])

	if inc := d232Incident(t, rig); inc.ClosedAt != nil {
		t.Errorf("incident closed on a row with unknown data (note %v)", inc.CloseNote)
	}
	if n := len(rig.Sink.Mails()); n != 1 {
		t.Errorf("mails = %d, want only the original ACTION (subjects %v)", n, lckSubjects(rig.Sink.Mails()))
	}
}

// A FAILED row that does not list P is not a good row, so it never closes file_copied.
func TestD232_NonGoodRowDoesNotClose(t *testing.T) {
	rig := newLckRig(t)
	d232OpenMailed(t, rig)
	runs := d232Rows(t, rig, []d232Spec{{Status: "FAILED", Detail: d232Detail(0)}})
	d232End(t, rig, runs[0])

	if inc := d232Incident(t, rig); inc.ClosedAt != nil {
		t.Errorf("incident closed by a FAILED row (note %v), want open", inc.CloseNote)
	}
}

// Retry and same-night manual rows collapse to one row per ScheduledFor IST night (newest wins):
// 4 nights with 3 retry rows (7 rows total) must NOT escalate early.
func TestD232_RetriesSameNightDoNotEscalateEarly(t *testing.T) {
	rig := newLckRig(t)
	ctx := context.Background()
	insertAt := func(at time.Time, statusStr, detail string) store.Run {
		rig.Env.Clock.Set(at)
		var id int64
		if err := rig.Env.DB.Write(ctx, func(tx *store.Tx) error {
			var err error
			id, err = tx.InsertRun(ctx, store.NewRun{
				Job: "backup", Target: "cloud", FY: d232FY, PassOrder: 1, Trigger: "scheduled",
				ScheduledFor: at, Status: "QUEUED", AppVersion: "2.0.0", DetailJSON: detail,
			})
			if err != nil {
				return err
			}
			return tx.MarkRunning(ctx, id, store.RunStart{StartedAt: at, BootID: "boot-d232", PID: 4242, RunDir: `C:\run`})
		}); err != nil {
			t.Fatalf("insert: %v", err)
		}
		reason := ""
		if statusStr == "FAILED" {
			reason = "fault"
		}
		term := store.Terminal{Status: statusStr, StatusReason: reason, EndedAt: at, DetailPatch: "{}"}
		if err := rig.Env.DB.Write(ctx, func(tx *store.Tx) error { return tx.Finish(ctx, id, term) }); err != nil {
			t.Fatalf("finish: %v", err)
		}
		r, err := rig.Env.DB.GetRun(ctx, id)
		if err != nil {
			t.Fatalf("GetRun: %v", err)
		}
		return r
	}

	var newest store.Run
	// 4 nights (oldest to newest); nights 0..2 each have a retry row on the same ScheduledFor.
	for day := 3; day >= 0; day-- {
		at := d232At(day)
		if day > 0 {
			insertAt(at, "FAILED", d232Detail(1, lckP))
		}
		newest = insertAt(at, "SUCCESS", d232Detail(1, lckP))
	}
	d232End(t, rig, newest)

	if inc, err := rig.Env.DB.GetIncident(ctx, lckKey(lckP)); err != nil || inc != nil {
		t.Fatalf("incident after 4 nights + 3 retries = %v (err %v), want none", inc, err)
	}
	if n := len(rig.Sink.Mails()); n != 0 {
		t.Errorf("mails after 4 nights + 3 retries = %d, want 0", n)
	}
}

// setD232Baseline writes baseline_since for cloud (14 s6.8 rule b input).
func setD232Baseline(t *testing.T, rig *lckRig, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := rig.Env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyBaselineSince("cloud"), at)
	}); err != nil {
		t.Fatalf("SetTime(baseline_since): %v", err)
	}
}

// ntfCountOutcomeD232 counts notification rows with the given outcome.
func ntfCountOutcomeD232(rows []store.Notification, outcome string) int {
	n := 0
	for _, r := range rows {
		if r.Outcome == outcome {
			n++
		}
	}
	return n
}
