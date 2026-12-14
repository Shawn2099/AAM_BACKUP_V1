package schedule

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseValidDaily(t *testing.T) {
	// SCD-001
	cases := []struct {
		in   string
		hour int
		min  int
	}{
		{"daily 00:00", 0, 0},
		{"daily 23:59", 23, 59},
		{"daily 01:00", 1, 0},
	}
	for _, tc := range cases {
		sp, err := Parse(tc.in)
		if err != nil {
			t.Fatalf("Parse(%q) unexpected err: %v", tc.in, err)
		}
		if sp.Kind != "daily" || sp.Hour != tc.hour || sp.Minute != tc.min {
			t.Fatalf("Parse(%q) = %+v, want daily %02d:%02d", tc.in, sp, tc.hour, tc.min)
		}
		if got := sp.String(); got != tc.in {
			t.Fatalf("String() = %q, want %q", got, tc.in)
		}
	}
}

func TestParseValidWeekly(t *testing.T) {
	// SCD-002
	days := []struct {
		name string
		wd   time.Weekday
	}{
		{"mon", time.Monday},
		{"tue", time.Tuesday},
		{"wed", time.Wednesday},
		{"thu", time.Thursday},
		{"fri", time.Friday},
		{"sat", time.Saturday},
		{"sun", time.Sunday},
	}
	for _, d := range days {
		in := "weekly " + d.name + " 06:00"
		sp, err := Parse(in)
		if err != nil {
			t.Fatalf("Parse(%q) unexpected err: %v", in, err)
		}
		if sp.Kind != "weekly" || sp.Weekday != d.wd || sp.Hour != 6 || sp.Minute != 0 {
			t.Fatalf("Parse(%q) = %+v", in, sp)
		}
		if got := sp.String(); got != in {
			t.Fatalf("String() = %q, want %q", got, in)
		}
	}
}

func TestParseValidMonthly(t *testing.T) {
	// SCD-003
	cases := []struct {
		in   string
		day  int
		hour int
		min  int
	}{
		{"monthly 1 08:30", 1, 8, 30},
		{"monthly 28 23:59", 28, 23, 59},
	}
	for _, tc := range cases {
		sp, err := Parse(tc.in)
		if err != nil {
			t.Fatalf("Parse(%q) unexpected err: %v", tc.in, err)
		}
		if sp.Kind != "monthly" || sp.Day != tc.day || sp.Hour != tc.hour || sp.Minute != tc.min {
			t.Fatalf("Parse(%q) = %+v", tc.in, sp)
		}
		if got := sp.String(); got != tc.in {
			t.Fatalf("String() = %q, want %q", got, tc.in)
		}
	}
}

func TestParseErrors(t *testing.T) {
	// SCD-004..012
	cases := []struct {
		id      string
		in      string
		want    string
		contain string
	}{
		{"SCD-004", "", `invalid schedule: schedule is empty: use "daily HH:MM", "weekly <day> HH:MM" or "monthly <1-28> HH:MM"`, ""},
		{"SCD-005a", "Daily 01:00", `invalid schedule: schedule "Daily 01:00": use lowercase letters, for example "daily 01:00"`, ""},
		{"SCD-005b", "weekly SUN 06:00", `invalid schedule: schedule "weekly SUN 06:00": use lowercase letters, for example "daily 01:00"`, ""},
		{"SCD-006a", " daily 01:00", "", "use single spaces between the parts and no spaces at the start or end"},
		{"SCD-006b", "daily 01:00 ", "", "use single spaces between the parts and no spaces at the start or end"},
		{"SCD-006c", "daily  01:00", "", "use single spaces between the parts and no spaces at the start or end"},
		{"SCD-006d", "daily\t01:00", "", "use single spaces between the parts and no spaces at the start or end"},
		{"SCD-006e", "daily 01.00", "", "use single spaces between the parts and no spaces at the start or end"},
		{"SCD-007a", "hourly 01:00", "", `must be "daily HH:MM", "weekly <mon|tue|wed|thu|fri|sat|sun> HH:MM" or "monthly <1-28> HH:MM"`},
		{"SCD-007b", "daily", "", `must be "daily HH:MM"`},
		{"SCD-007c", "daily 01:00 x", "", `must be "daily HH:MM"`},
		{"SCD-007d", "weekly 06:00", "", `must be "daily HH:MM"`},
		{"SCD-007e", "monthly 1", "", `must be "daily HH:MM"`},
		{"SCD-008a", "weekly sunday 06:00", "", `unknown day "sunday": use mon, tue, wed, thu, fri, sat or sun`},
		{"SCD-008b", "weekly su 06:00", "", `unknown day "su": use mon, tue, wed, thu, fri, sat or sun`},
		{"SCD-009a", "monthly 0 08:00", "", `day of month must be 1 to 28 (no leading zero), got "0"`},
		{"SCD-009b", "monthly 29 08:00", "", `day of month must be 1 to 28 (no leading zero), got "29"`},
		{"SCD-009c", "monthly 01 08:00", "", `day of month must be 1 to 28 (no leading zero), got "01"`},
		{"SCD-009d", "monthly 100 08:00", "", `day of month must be 1 to 28 (no leading zero), got "100"`},
		{"SCD-010a", "daily 1:00", "", `time must be HH:MM with two digits each (24-hour clock), got "1:00"`},
		{"SCD-010b", "daily 01:0", "", `time must be HH:MM with two digits each (24-hour clock), got "01:0"`},
		{"SCD-010c", "daily 0100", "", `time must be HH:MM with two digits each (24-hour clock), got "0100"`},
		{"SCD-010d", "daily 01:000", "", `time must be HH:MM with two digits each (24-hour clock), got "01:000"`},
		{"SCD-011a", "daily 24:00", "", `hour must be 00 to 23, got "24"`},
		{"SCD-011b", "daily 23:60", "", `minute must be 00 to 59, got "60"`},
	}

	for _, tc := range cases {
		_, err := Parse(tc.in)
		if err == nil {
			t.Fatalf("%s Parse(%q) succeeded, expected error", tc.id, tc.in)
		}
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s Parse(%q) err = %v, does not wrap ErrInvalid", tc.id, tc.in, err)
		}
		if tc.want != "" && err.Error() != tc.want {
			t.Fatalf("%s Parse(%q) err = %q, want %q", tc.id, tc.in, err.Error(), tc.want)
		}
		if tc.contain != "" && !strings.Contains(err.Error(), tc.contain) {
			t.Fatalf("%s Parse(%q) err = %q, want substring %q", tc.id, tc.in, err.Error(), tc.contain)
		}
	}

	// SCD-012: long input truncation to 40 runes + "..."
	longIn := strings.Repeat("a", 100)
	_, err := Parse(longIn)
	if err == nil || !errors.Is(err, ErrInvalid) {
		t.Fatalf("SCD-012 expected ErrInvalid, got %v", err)
	}
	wantQuoted := `"` + strings.Repeat("a", 40) + `..."`
	if !strings.Contains(err.Error(), wantQuoted) {
		t.Fatalf("SCD-012 err = %q, want quoted 40 runes + ... (%s)", err.Error(), wantQuoted)
	}
}

func TestConstantsParse(t *testing.T) {
	// SCD-030
	for _, s := range []string{
		"weekly mon 08:00", // WeeklyReportSchedule
		"monthly 1 08:30",  // MonthlyReportSchedule
		"daily 06:00",      // MaintenanceSchedule
		"daily 18:00",      // cloud.schedule default
		"daily 01:00",      // nas.schedule default
		"weekly sun 06:00", // jobs.weekly_audit default
	} {
		if _, err := Parse(s); err != nil {
			t.Fatalf("Parse(%q) failed: %v", s, err)
		}
	}
}
