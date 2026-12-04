//go:build sim

package timeline

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/sim/journal"
	"aam/internal/sim/trace"
)

func at(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, buildinfo.IST()) }

// TestMailBounds: consecutive rows' mail windows meet at the morning judgment, so a mail held overnight
// and sent just after it (L00d RUN-04, 07:30:04) and a morning report (09:45) land in a row.
func TestMailBounds(t *testing.T) {
	ja := 7*time.Hour + 30*time.Minute
	f1, t1 := MailBounds(at(30, 0, 0), 1, ja)
	f2, t2 := MailBounds(at(31, 0, 0), 2, ja)
	if !f1.IsZero() || !t1.Equal(at(31, 7, 30)) || !f2.Equal(t1) || !t2.Equal(time.Date(2027, 1, 1, 7, 30, 0, 0, buildinfo.IST())) {
		t.Fatalf("bounds: [%v %v) [%v %v)", f1, t1, f2, t2)
	}
	f3, _ := MailBounds(time.Date(2027, 1, 1, 0, 0, 0, 0, buildinfo.IST()), 3, ja)
	for _, m := range []time.Time{time.Date(2027, 1, 1, 7, 30, 4, 0, buildinfo.IST()), time.Date(2027, 1, 1, 9, 45, 29, 0, buildinfo.IST())} {
		if m.Before(f3) || !m.Before(f3.Add(24*time.Hour)) {
			t.Errorf("mail at %v not in night 3's window from %v", m, f3)
		}
	}
}

func TestMergeAndNight(t *testing.T) {
	jr := []journal.Rec{
		{Seq: 1, T: at(22, 10, 5), Op: journal.OpWrite, Kind: "create", Path: "FY26-27/a.pdf", Actor: "staff1"},
		{Seq: 2, T: at(22, 10, 5), Op: journal.OpDone, Ref: 1},
		{Seq: 3, T: at(22, 10, 40), Op: journal.OpWrite, Kind: "save", Path: "FY26-27/b.xlsx", Actor: "staff2"},
		{Seq: 4, T: at(22, 22, 40), Op: journal.OpLock, Kind: "share_read", Path: "FY26-27/Ledger.xlsx", Actor: "staff3", Handle: "h1"},
		{Seq: 5, T: at(22, 23, 1), Op: journal.OpNote, Actor: "nas", Note: "woken by magic packet; boot delay 40s"},
		{Seq: 6, T: at(23, 9, 0), Op: journal.OpNote, Actor: "operator", Note: "Run now nas"},
	}
	tr := []trace.Rec{
		{TS: at(22, 23, 0), Seq: 1, Boot: "b", Step: "S0", Edge: "end", Outcome: "ok"},
		{TS: at(22, 23, 2), Seq: 2, Boot: "b", Step: "S7a", Edge: "end", Target: "nas", FY: "FY26-27", Outcome: "fail", Reason: "rclone_exit_1"},
	}
	ob := []Observed{{T: at(22, 23, 0), Actor: "nas", Text: "wake packet received for 02:aa:51:00:00:0a"}}
	all := Merge(FromJournal(jr), FromTrace(tr, nil), FromObserved(ob))
	from, to := NightBounds(at(22, 3, 0))
	night := Between(all, from, to)
	md := Markdown("Night of 22 December", night)
	for _, want := range []string{
		"staff3 holds `FY26-27/Ledger.xlsx` open (share_read)",
		"S7a end nas FY26-27: fail (rclone_exit_1)",
		"nas: wake packet received",
		"HUMAN ACTION operator: Run now nas",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("timeline lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "staff (hour)") {
		t.Error("morning staff work before 12:00 leaked into the night")
	}
	// The trace S0 end and the wake output share the 23:00 row, input first.
	if !strings.Contains(md, "| 12-22 23:00:00 |  | S0 end: ok | nas: wake packet") {
		t.Errorf("same-time row not merged:\n%s", md)
	}
	// Day counts.
	c := CountStaff(jr, at(22, 0, 0), at(23, 0, 0))
	if c.Added != 1 || c.Changed != 1 || c.LeftOpen != 1 {
		t.Fatalf("counts %+v", c)
	}
	// The hour summary appears for daytime.
	if day := Markdown("d", Between(all, at(22, 0, 0), at(22, 12, 0))); !strings.Contains(day, "staff (hour): 1 write:create, 1 write:save") {
		t.Errorf("hour summary:\n%s", day)
	}
}

func TestReportRoundTrip(t *testing.T) {
	r := &Report{Lane: "L00_demo", Scenario: "L00.toml", Mode: "dry (no product)", Started: at(1, 0, 0)}
	r.Upsert(DayRow{Day: 2, Date: "2026-12-23", Targets: []Target{{Name: "nas", Statuses: []string{"FY26-27 ok"}, Judge: "pass", Files: 10}}})
	r.Upsert(DayRow{Day: 1, Date: "2026-12-22", Mails: []string{"standin: night summary"}, Judge: "match"})
	r.Upsert(DayRow{Day: 2, Date: "2026-12-23", Judge: "replaced"})
	if len(r.Rows) != 2 || r.Rows[0].Day != 1 || r.Rows[1].Judge != "replaced" {
		t.Fatalf("rows %+v", r.Rows)
	}
	r.Differences = append(r.Differences, Difference{Day: 2, T: at(23, 7, 0), What: "x | y", Ref: "f"})
	dir := t.TempDir()
	if err := r.Save(filepath.Join(dir, "r.json"), filepath.Join(dir, "r.md")); err != nil {
		t.Fatal(err)
	}
	back, err := LoadReport(filepath.Join(dir, "r.json"))
	if err != nil || len(back.Rows) != 2 {
		t.Fatalf("load: %v %+v", err, back)
	}
	md := r.Markdown()
	if !strings.Contains(md, "| Day, date | What staff did | Events | Expected | Actual | Judge |") || !strings.Contains(md, "x | y (f)") {
		t.Fatalf("markdown:\n%s", md)
	}
	if empty, err := LoadReport(filepath.Join(dir, "none.json")); err != nil || len(empty.Rows) != 0 {
		t.Fatal("missing report not empty")
	}
}
