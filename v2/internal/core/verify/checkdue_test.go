package verify

import (
	"testing"
	"time"

	"aam/internal/buildinfo"
)

// dec is a time on the 2026-12 calendar in Indian time. 2026-12-05 is a Saturday, 2026-12-06 a Sunday.
func dec(day, hour int) time.Time {
	return time.Date(2026, 12, day, hour, 0, 0, 0, buildinfo.IST())
}

func TestFullCheckDue(t *testing.T) {
	incomplete := func(at time.Time) FullCheckRecord {
		return FullCheckRecord{ScheduledFor: at, Ran: true, Result: FullIncomplete}
	}
	done := func(at time.Time, result string) FullCheckRecord {
		return FullCheckRecord{ScheduledFor: at, Ran: true, Result: result}
	}
	waited := func(at time.Time) FullCheckRecord {
		return FullCheckRecord{ScheduledFor: at, Why: "backup_not_good"}
	}
	cases := []struct {
		name   string
		target string
		at     time.Time
		hist   []FullCheckRecord
		want   bool
		reason string
	}{
		{"nas regular saturday night", "nas", dec(5, 22), nil, true, DueCheckNight},
		{"nas saturday night after midnight", "nas", dec(6, 2), nil, true, DueCheckNight},
		{"cloud regular sunday night", "cloud", dec(6, 23), nil, true, DueCheckNight},
		{"nas sunday, no history", "nas", dec(6, 22), nil, false, DueNone},
		{"nas sunday after incomplete saturday", "nas", dec(6, 22), []FullCheckRecord{incomplete(dec(5, 22))}, true, DueRetryIncomplete},
		{"nas sunday after waited saturday", "nas", dec(6, 22), []FullCheckRecord{waited(dec(5, 22))}, true, DueRetryWaited},
		{"nas sunday after verified saturday", "nas", dec(6, 22), []FullCheckRecord{done(dec(5, 22), FullVerified)}, false, DueNone},
		{"nas sunday after differences", "nas", dec(6, 22), []FullCheckRecord{done(dec(5, 22), FullDifferences)}, false, DueNone},
		{"could_not_check is finished, not retried", "nas", dec(6, 22), []FullCheckRecord{done(dec(5, 22), FullCouldNotCheck)}, false, DueNone},
		{"incomplete twice, still owed on tuesday", "nas", dec(8, 22),
			[]FullCheckRecord{incomplete(dec(5, 22)), incomplete(dec(6, 22))}, true, DueRetryIncomplete},
		{"retry finished on sunday, monday not owed", "nas", dec(7, 22),
			[]FullCheckRecord{done(dec(6, 22), FullRepaired), incomplete(dec(5, 22))}, false, DueNone},
		{"latest night wins over slice order", "nas", dec(7, 22),
			[]FullCheckRecord{incomplete(dec(5, 22)), done(dec(6, 22), FullVerified)}, false, DueNone},
		{"tonight's own record is ignored", "nas", dec(6, 22),
			[]FullCheckRecord{incomplete(dec(5, 22)), done(dec(6, 21), FullVerified)}, true, DueRetryIncomplete},
		{"record before the last check night is ignored", "nas", dec(6, 22),
			[]FullCheckRecord{incomplete(dec(4, 22))}, false, DueNone},
		{"last week's incomplete is not carried past a check night", "nas", dec(13, 22),
			[]FullCheckRecord{incomplete(dec(5, 22))}, false, DueNone},
		{"cloud monday after incomplete sunday", "cloud", dec(7, 23), []FullCheckRecord{incomplete(dec(6, 23))}, true, DueRetryIncomplete},
		{"cloud sunday ignores the nas saturday", "cloud", dec(6, 1), nil, false, DueNone},
		{"unknown target never", "other", dec(6, 22), []FullCheckRecord{incomplete(dec(5, 22))}, false, DueNone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, reason := FullCheckDue(FullCheckDueInput{Target: c.target, ScheduledFor: c.at, History: c.hist})
			if got != c.want || reason != c.reason {
				t.Fatalf("FullCheckDue = %v %q, want %v %q", got, reason, c.want, c.reason)
			}
		})
	}
}

func TestFullCheckDueInjectedRule(t *testing.T) {
	never := func(string, time.Time) bool { return false }
	got, reason := FullCheckDue(FullCheckDueInput{Target: "nas", ScheduledFor: dec(5, 22), IsCheckNight: never})
	if got || reason != DueNone {
		t.Fatalf("FullCheckDue with a never rule = %v %q, want false %q", got, reason, DueNone)
	}
}

func TestParseFullCheckRecord(t *testing.T) {
	at := dec(5, 22)
	cases := []struct {
		name   string
		detail string
		ok     bool
		want   FullCheckRecord
	}{
		{"ran incomplete", `{"full_check":{"result":"incomplete","compared":0,"ran":true,"repaired_paths":0}}`, true,
			FullCheckRecord{ScheduledFor: at, Ran: true, Result: FullIncomplete}},
		{"waited", `{"full_check":{"ran":false,"why":"backup_not_good"}}`, true,
			FullCheckRecord{ScheduledFor: at, Why: "backup_not_good"}},
		{"no full_check", `{"verify":{"pass":true}}`, false, FullCheckRecord{}},
		{"empty", ``, false, FullCheckRecord{}},
		{"broken", `{"full_check":`, false, FullCheckRecord{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := ParseFullCheckRecord(at, c.detail)
			if ok != c.ok || got != c.want {
				t.Fatalf("ParseFullCheckRecord = %+v %v, want %+v %v", got, ok, c.want, c.ok)
			}
		})
	}
}

func TestFullCheckRecordClean(t *testing.T) {
	at := dec(5, 22)
	cases := []struct {
		name   string
		detail string
		clean  bool
	}{
		{"verified", `{"full_check":{"ran":true,"result":"verified","compared":10}}`, true},
		{"repaired", `{"full_check":{"ran":true,"result":"repaired","repaired_paths":3,"remaining":0}}`, true},
		{"nothing to compare", `{"full_check":{"ran":true,"result":"nothing_to_compare"}}`, true},
		{"incomplete", `{"full_check":{"ran":true,"result":"incomplete"}}`, false},
		{"differences", `{"full_check":{"ran":true,"result":"differences","remaining":2}}`, false},
		{"could not check", `{"full_check":{"ran":true,"result":"could_not_check"}}`, false},
		{"did not run", `{"full_check":{"ran":false,"why":"backup_not_good"}}`, false},
		{"result without ran", `{"full_check":{"result":"verified"}}`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec, ok := ParseFullCheckRecord(at, c.detail)
			if !ok {
				t.Fatalf("ParseFullCheckRecord(%s) not ok", c.detail)
			}
			if got := rec.Clean(); got != c.clean {
				t.Fatalf("Clean() = %v, want %v (record %+v)", got, c.clean, rec)
			}
		})
	}
	rec, _ := ParseFullCheckRecord(at, `{"full_check":{"ran":true,"result":"repaired","repaired_paths":3,"remaining":1}}`)
	if rec.Repaired != 3 || rec.Remaining != 1 {
		t.Fatalf("Repaired, Remaining = %d, %d, want 3, 1", rec.Repaired, rec.Remaining)
	}
}
