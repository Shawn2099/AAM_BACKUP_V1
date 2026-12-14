package verify

import (
	"testing"
	"time"
)

func ist(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, time.FixedZone("IST", 5*3600+1800))
}

func TestIsCheckNight(t *testing.T) {
	// 2026-12-05 is a Saturday.
	cases := []struct {
		target string
		at     time.Time
		want   bool
	}{
		{"nas", ist(2026, 12, 5, 23, 0), true},    // Saturday 23:00
		{"nas", ist(2026, 12, 6, 5, 59), true},    // Sunday 05:59 is still Saturday night
		{"nas", ist(2026, 12, 6, 23, 0), false},   // Sunday night
		{"cloud", ist(2026, 12, 6, 23, 30), true}, // Sunday night
		{"cloud", ist(2026, 12, 7, 2, 0), true},   // Monday 02:00 is Sunday night
		{"cloud", ist(2026, 12, 5, 23, 0), false},
		{"other", ist(2026, 12, 5, 23, 0), false},
		{"nas", time.Date(2026, 12, 5, 17, 30, 0, 0, time.UTC), true}, // 23:00 IST given in UTC
	}
	for _, c := range cases {
		if got := IsCheckNight(c.target, c.at); got != c.want {
			t.Errorf("IsCheckNight(%s, %v) = %v, want %v", c.target, c.at, got, c.want)
		}
	}
	if n := NightDate(ist(2026, 12, 6, 1, 0)); n != "2026-12-05" {
		t.Errorf("NightDate = %s", n)
	}
}

func TestFullCheckWanted(t *testing.T) {
	cases := []struct {
		night  bool
		st     string
		want   bool
		reason string
	}{
		{true, "SUCCESS", true, ""},
		{true, "SKIPPED_FILES", true, ""},
		{true, "PARTIAL", false, "backup_not_good"},
		{true, "FAILED", false, "backup_not_good"},
		{false, "SUCCESS", false, "not_check_night"},
	}
	for _, c := range cases {
		got, r := FullCheckWanted(c.night, c.st)
		if got != c.want || r != c.reason {
			t.Errorf("FullCheckWanted(%v,%s) = %v %q", c.night, c.st, got, r)
		}
	}
}

func TestDecideRepair(t *testing.T) {
	ok := RepairInput{Compared: 1000, Repairable: 3, ClockConfirmed: true, MarkerOK: true, SourceReadable: true}
	cases := []struct {
		name   string
		mod    func(*RepairInput)
		allow  bool
		reason string
	}{
		{"allowed", func(*RepairInput) {}, true, ""},
		{"nothing", func(i *RepairInput) { i.Repairable = 0 }, false, "nothing_to_repair"},
		{"clock", func(i *RepairInput) { i.ClockConfirmed = false }, false, "clock"},
		{"marker", func(i *RepairInput) { i.MarkerOK = false }, false, "marker"},
		{"source", func(i *RepairInput) { i.SourceReadable = false }, false, "source"},
		{"49 of 100 is many but under 50", func(i *RepairInput) { i.Compared = 100; i.Repairable = 49 }, true, ""},
		{"50 of 100 over 1%", func(i *RepairInput) { i.Compared = 100; i.Repairable = 50 }, false, "over_limit"},
		{"50 of 5000 is exactly 1%", func(i *RepairInput) { i.Compared = 5000; i.Repairable = 50 }, true, ""},
		{"51 of 5000 over 1%", func(i *RepairInput) { i.Compared = 5000; i.Repairable = 51 }, false, "over_limit"},
		{"80 of 10000 under 1%", func(i *RepairInput) { i.Compared = 10000; i.Repairable = 80 }, true, ""},
	}
	for _, c := range cases {
		in := ok
		c.mod(&in)
		d := DecideRepair(in)
		if d.Allowed != c.allow || d.Reason != c.reason {
			t.Errorf("%s: %+v", c.name, d)
		}
	}
}

func es(syms string) []Entry {
	var out []Entry
	for i, s := range syms {
		out = append(out, Entry{Sym: Sym(s), Path: string(rune('a' + i))})
	}
	return out
}

func TestDecideFullCheck(t *testing.T) {
	allowed := RepairDecision{Allowed: true}
	cases := []struct {
		name  string
		in    FullCheckInput
		want  string
		fails bool
	}{
		{"not run", FullCheckInput{}, FullCouldNotCheck, false},
		{"killed by the time limit", FullCheckInput{Check: CheckRun{Ran: true, Killed: "deadline"}}, FullIncomplete, false},
		{"stopped", FullCheckInput{Check: CheckRun{Ran: true, Killed: "stop"}}, FullIncomplete, false},
		{"unparsed", FullCheckInput{Check: CheckRun{Ran: true, Exit: 1}}, FullCouldNotCheck, false},
		{"exit 7", FullCheckInput{Check: CheckRun{Ran: true, Exit: 7, DiffParsed: true}}, FullCouldNotCheck, false},
		{"verified", FullCheckInput{Check: CheckRun{Ran: true, DiffParsed: true, Entries: es("===")}}, FullVerified, false},
		{"nothing to compare", FullCheckInput{Check: CheckRun{Ran: true, DiffParsed: true}}, FullNothingToCompare, false},
		{"exit 1 without entries", FullCheckInput{Check: CheckRun{Ran: true, Exit: 1, DiffParsed: true, Entries: es("==")}}, FullCouldNotCheck, false},
		{"read errors", FullCheckInput{Check: CheckRun{Ran: true, Exit: 1, DiffParsed: true, Entries: es("=!")}}, FullCouldNotCheck, false},
		{"differences, no repair", FullCheckInput{Check: CheckRun{Ran: true, Exit: 1, DiffParsed: true, Entries: es("==*")}, Repair: RepairDecision{Reason: "over_limit"}}, FullDifferences, true},
		{"repaired", FullCheckInput{Check: CheckRun{Ran: true, Exit: 1, DiffParsed: true, Entries: es("==*+")}, Repair: allowed, Repaired: true,
			Recheck: CheckRun{Ran: true, DiffParsed: true, Entries: es("==")}}, FullRepaired, false},
		{"repair did not fix", FullCheckInput{Check: CheckRun{Ran: true, Exit: 1, DiffParsed: true, Entries: es("=*")}, Repair: allowed, Repaired: true,
			Recheck: CheckRun{Ran: true, Exit: 1, DiffParsed: true, Entries: es("*")}}, FullDifferences, true},
		{"extra at destination is never repaired", FullCheckInput{Check: CheckRun{Ran: true, Exit: 1, DiffParsed: true, Entries: es("=*-")}, Repair: allowed, Repaired: true,
			Recheck: CheckRun{Ran: true, DiffParsed: true, Entries: es("=")}}, FullDifferences, true},
		{"recheck killed", FullCheckInput{Check: CheckRun{Ran: true, Exit: 1, DiffParsed: true, Entries: es("*")}, Repair: allowed, Repaired: true,
			Recheck: CheckRun{Ran: true, Killed: "deadline"}}, FullDifferences, true},
		{"repair copy failed", FullCheckInput{Check: CheckRun{Ran: true, Exit: 1, DiffParsed: true, Entries: es("*")}, Repair: allowed}, FullDifferences, true},
	}
	for _, c := range cases {
		v := DecideFullCheck(c.in)
		if v.Result != c.want || v.CheckFails != c.fails {
			t.Errorf("%s: %+v", c.name, v)
		}
	}
}

func TestQuickPrecheck(t *testing.T) {
	if run, _, _ := QuickPrecheck(3, 3, true); !run {
		t.Error("copied files not checked")
	}
	if run, sk, v := QuickPrecheck(0, 0, true); run || sk != "nothing_copied" || !v.Pass {
		t.Error("nothing copied")
	}
	if run, _, v := QuickPrecheck(0, 4, true); run || v.Pass || v.Fault != "AAM-CHK-02" {
		t.Error("lost list must be could_not_check")
	}
	if _, _, v := QuickPrecheck(0, 0, false); v.Pass {
		t.Error("unknown stats must not pass")
	}
}
