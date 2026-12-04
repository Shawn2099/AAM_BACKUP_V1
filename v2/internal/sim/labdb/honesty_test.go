//go:build sim

package labdb

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/store"
)

// F4: the night's statuses come from the run rows, in the form the day verdict compares.
func TestNightStatuses(t *testing.T) {
	night := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	rows := []RowTiming{
		{ID: 4, FY: "FY26-27", Job: "backup", Target: "nas", Status: "MISSED", Fault: "AAM-RUN-03", Reason: "budget", Due: night.Add(11*time.Hour + 31*time.Minute)},
		{ID: 3, FY: "FY26-27", Job: "backup", Target: "nas", Status: "FAILED", Fault: "AAM-NAS-01", Reason: "port_closed", Due: night.Add(11 * time.Hour)},
		{ID: 5, FY: "FY26-27", Job: "backup", Target: "cloud", Status: "SUCCESS", Due: night.Add(11 * time.Hour)},
		{ID: 6, Job: "maintenance", Target: "nas", Status: "SUCCESS", Due: night.Add(17 * time.Hour)},
		{ID: 2, FY: "FY26-27", Job: "backup", Target: "nas", Status: "SUCCESS", Due: night.Add(-13 * time.Hour)}, // the night before
		{ID: 7, Job: "backup", Target: "nas", Status: "QUEUED", Due: night.Add(23 * time.Hour)},
		{ID: 8, Job: "backup", Target: "nas", Status: "SUCCESS"}, // not on the lab timeline
	}
	got := NightStatuses(rows, "nas", night, night.Add(24*time.Hour))
	want := []string{"FY26-27 FAILED AAM-NAS-01 port_closed", "FY26-27 MISSED AAM-RUN-03 budget", "- QUEUED - -"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
}

// F4: the FY, status, fault code and reason come through the store as the product wrote them.
func TestNightStatusesFromStore(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	ist := buildinfo.IST()
	at := time.Date(2026, 12, 9, 23, 0, 0, 0, ist)
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: home, Now: func() time.Time { return at }})
	if err != nil {
		t.Fatal(err)
	}
	code := "AAM-NAS-01"
	err = db.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "nas", FY: "FY26-27", Trigger: "schedule", ScheduledFor: at, Status: "QUEUED", AppVersion: "t"})
		if err != nil {
			return err
		}
		return tx.Finish(ctx, id, store.Terminal{Status: "FAILED", StatusReason: "fault", FaultCode: &code, EndedAt: at.Add(time.Minute)})
	})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	rows, err := ReadTimings(ctx, home, at.Add(time.Hour), func(p time.Time) (time.Time, bool) { return p, true })
	if err != nil {
		t.Fatal(err)
	}
	got := NightStatuses(rows, "nas", at.Add(-11*time.Hour), at.Add(13*time.Hour))
	if !reflect.DeepEqual(got, []string{"FY26-27 FAILED AAM-NAS-01 fault"}) {
		t.Fatalf("%q", got)
	}
}

// F3: a clock doubt or a paused clock check outside every clock or internet-time event is a clock seam.
func TestClockSeam(t *testing.T) {
	day := time.Date(2026, 12, 9, 7, 30, 0, 0, time.UTC)
	lines := []ClockLine{
		{At: day.Add(2 * time.Hour), OK: true, Text: "clock doubted drift_s 46519"},
		{At: day.Add(5 * time.Hour), OK: true, Text: "clock pause true episode_open true"},
		{At: day.Add(30 * time.Hour), OK: true, Text: "clock doubted"}, // the next row
		{At: day.Add(3 * time.Hour), OK: false, Text: "clock doubted"},
	}
	if got := ClockSeam(lines, nil, day, day.Add(24*time.Hour)); len(got) != 2 || !strings.HasPrefix(got[0], "clock seam: the program logged \"clock doubted drift_s 46519\"") {
		t.Fatalf("%q", got)
	}
	ex := []Down{{From: day.Add(4 * time.Hour), To: day.Add(6 * time.Hour), Why: "clock jump"}}
	if got := ClockSeam(lines, ex, day, day.Add(24*time.Hour)); len(got) != 1 {
		t.Fatalf("the episode inside the clock event is excused, the doubt is not: %q", got)
	}
	// The event's state change is applied up to ClockLead before its nominal start (H7): a doubt logged then is
	// the event's, not the seam's; one logged earlier still is a seam.
	early := []ClockLine{{At: ex[0].From.Add(-8 * time.Second), OK: true, Text: "clock doubted"}, {At: ex[0].From.Add(-ClockLead - time.Second), OK: true, Text: "clock doubted"}}
	if got := ClockSeam(early, ex, day, day.Add(24*time.Hour)); len(got) != 1 || !strings.Contains(got[0], buildinfo.TS(early[1].At)) {
		t.Fatalf("lead: %q", got)
	}
}

// F3: the product's own log lines are read, and only clock doubts and clock pauses are kept.
func TestReadClockLines(t *testing.T) {
	dir := t.TempDir()
	log := strings.Join([]string{
		`{"time":"2026-12-09T09:30:00.000+05:30","level":"INFO","msg":"clock doubted","event":"clock","drift_s":46519,"behind_last_good":false}`,
		`{"time":"2026-12-09T09:31:00.000+05:30","level":"INFO","msg":"clock","event":"clock","kind":"OK","pause":false,"episode_open":false}`,
		`{"time":"2026-12-09T09:32:00.000+05:30","level":"WARN","msg":"clock","event":"clock","kind":"SKEWED","pause":true,"episode_open":true}`,
		`{"time":"2026-12-09T09:33:00.000+05:30","level":"INFO","msg":"run start","event":"run"}`,
		`not json`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, "aam-2026-12-09.jsonl"), []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
	id := func(t time.Time) (time.Time, bool) { return t, true }
	got, err := ReadClockLines(dir, time.Time{}, id)
	if err != nil || len(got) != 2 || got[0].Text != "clock doubted drift_s 46519" || !strings.Contains(got[1].Text, "pause true") {
		t.Fatalf("%v %+v", err, got)
	}
	if got, _ := ReadClockLines(dir, time.Now().Add(time.Hour), id); len(got) != 0 {
		t.Fatalf("files not modified since the last morning are not read again: %+v", got)
	}
}
