package schedule

import (
	"testing"
	"time"

	"aam/internal/buildinfo"
)

func mustParse(t *testing.T, s string) Spec {
	t.Helper()
	sp, err := Parse(s)
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return sp
}

func istTime(y int, m time.Month, d, hh, mm, ss, ns int) time.Time {
	return time.Date(y, m, d, hh, mm, ss, ns, buildinfo.IST())
}

func TestLatestAndNext(t *testing.T) {
	// SCD-020: Latest exactly at occurrence
	daily18 := mustParse(t, "daily 18:00")
	exact := istTime(2027, 4, 1, 18, 0, 0, 0)
	if got := Latest(daily18, exact); !got.Equal(exact) {
		t.Fatalf("SCD-020 Latest = %v, want %v", got, exact)
	}

	// SCD-021: Latest 1 ns before
	before1ns := istTime(2027, 4, 1, 17, 59, 59, 999999999)
	wantYest := istTime(2027, 3, 31, 18, 0, 0, 0)
	if got := Latest(daily18, before1ns); !got.Equal(wantYest) {
		t.Fatalf("SCD-021 Latest = %v, want %v", got, wantYest)
	}

	// SCD-022: Latest weekly same day before/after
	weeklySun := mustParse(t, "weekly sun 06:00")
	// 2027-04-04 is Sunday
	sunBefore := istTime(2027, 4, 4, 5, 59, 0, 0)
	sunAfter := istTime(2027, 4, 4, 6, 1, 0, 0)
	if got := Latest(weeklySun, sunBefore); !got.Equal(istTime(2027, 3, 28, 6, 0, 0, 0)) {
		t.Fatalf("SCD-022 before: got %v", got)
	}
	if got := Latest(weeklySun, sunAfter); !got.Equal(istTime(2027, 4, 4, 6, 0, 0, 0)) {
		t.Fatalf("SCD-022 after: got %v", got)
	}

	// SCD-023: Latest monthly across year
	monthly1 := mustParse(t, "monthly 1 08:30")
	jan1Before := istTime(2027, 1, 1, 8, 29, 0, 0)
	if got := Latest(monthly1, jan1Before); !got.Equal(istTime(2026, 12, 1, 8, 30, 0, 0)) {
		t.Fatalf("SCD-023 got %v", got)
	}

	// SCD-024: Latest with now in UTC near IST midnight
	daily01 := mustParse(t, "daily 01:00")
	utcNow := time.Date(2027, 3, 31, 19, 0, 0, 0, time.UTC) // 2027-04-01 00:30 IST
	if got := Latest(daily01, utcNow); !got.Equal(istTime(2027, 3, 31, 1, 0, 0, 0)) {
		t.Fatalf("SCD-024 got %v", got)
	}

	// SCD-025: Next for each kind
	if got := Next(daily18, exact); !got.Equal(istTime(2027, 4, 2, 18, 0, 0, 0)) {
		t.Fatalf("SCD-025 daily at: got %v", got)
	}
	if got := Next(daily18, before1ns); !got.Equal(exact) {
		t.Fatalf("SCD-025 daily before: got %v", got)
	}
	if got := Next(weeklySun, istTime(2027, 4, 4, 6, 0, 0, 0)); !got.Equal(istTime(2027, 4, 11, 6, 0, 0, 0)) {
		t.Fatalf("SCD-025 weekly at: got %v", got)
	}
	if got := Next(monthly1, istTime(2027, 12, 1, 8, 30, 0, 0)); !got.Equal(istTime(2028, 1, 1, 8, 30, 0, 0)) {
		t.Fatalf("SCD-025 monthly year wrap: got %v", got)
	}
}

func TestBetween(t *testing.T) {
	daily18 := mustParse(t, "daily 18:00")

	// SCD-026: empty / inverted
	t0 := istTime(2027, 4, 1, 18, 0, 0, 0)
	if f, n := Between(daily18, t0, t0); !f.IsZero() || n != 0 {
		t.Fatalf("SCD-026 a==b: got (%v, %d)", f, n)
	}
	if f, n := Between(daily18, t0.Add(time.Hour), t0); !f.IsZero() || n != 0 {
		t.Fatalf("SCD-026 a>b: got (%v, %d)", f, n)
	}
	if f, n := Between(daily18, t0.Add(time.Minute), t0.Add(2*time.Hour)); !f.IsZero() || n != 0 {
		t.Fatalf("SCD-026 inside gap: got (%v, %d)", f, n)
	}

	// SCD-027: strictness
	d3 := istTime(2027, 4, 4, 18, 0, 0, 0)
	first, n := Between(daily18, t0, d3)
	if n != 2 || !first.Equal(istTime(2027, 4, 2, 18, 0, 0, 0)) {
		t.Fatalf("SCD-027 got (%v, %d), want (2027-04-02 18:00, 2)", first, n)
	}

	// SCD-028: leap February
	monthly28 := mustParse(t, "monthly 28 00:00")
	first, n = Between(monthly28, istTime(2028, 1, 1, 0, 0, 0, 0), istTime(2028, 4, 1, 0, 0, 0, 0))
	if n != 3 || !first.Equal(istTime(2028, 1, 28, 0, 0, 0, 0)) {
		t.Fatalf("SCD-028 got (%v, %d)", first, n)
	}

	// SCD-029: long span (10 years)
	start := istTime(2020, 1, 1, 0, 0, 0, 0)
	end := istTime(2030, 1, 1, 0, 0, 0, 0)
	_, n = Between(daily18, start, end)
	if n != 3653 { // 2020, 2024, 2028 are leap years -> 10*365 + 3 = 3653
		t.Fatalf("SCD-029 got %d, want 3653", n)
	}
}

func TestOverlap(t *testing.T) {
	// SCD-040: Windows half-open
	daily18 := mustParse(t, "daily 18:00")
	from := istTime(2027, 4, 1, 0, 0, 0, 0)
	to := istTime(2027, 4, 2, 0, 0, 0, 0)
	ws := Windows(daily18, 6, from, to)
	if len(ws) != 1 || !ws[0].Start.Equal(istTime(2027, 4, 1, 18, 0, 0, 0)) || !ws[0].End.Equal(istTime(2027, 4, 2, 0, 0, 0, 0)) {
		t.Fatalf("SCD-040 got %+v", ws)
	}

	// SCD-041: overlap defaults
	cloud := mustParse(t, "daily 18:00")
	nas := mustParse(t, "daily 01:00")
	audit := mustParse(t, "weekly sun 06:00")
	if _, ok := FirstOverlap(cloud, 6, nas, 4); ok {
		t.Fatalf("SCD-041 cloud vs nas overlapped")
	}
	if _, ok := FirstOverlap(cloud, 6, audit, 8); ok {
		t.Fatalf("SCD-041 cloud vs audit overlapped")
	}
	if _, ok := FirstOverlap(nas, 4, audit, 8); ok {
		t.Fatalf("SCD-041 nas vs audit overlapped")
	}

	// SCD-042: touching windows
	if _, ok := FirstOverlap(daily18, 7, nas, 4); ok {
		t.Fatalf("SCD-042 touching windows should not overlap")
	}

	// SCD-043: overlap 1 minute
	nas0059 := mustParse(t, "daily 00:59")
	ov, ok := FirstOverlap(daily18, 7, nas0059, 4)
	if !ok {
		t.Fatalf("SCD-043 expected overlap")
	}
	if ov.A.Start.Hour() != 18 || ov.B.Start.Hour() != 0 || ov.B.Start.Minute() != 59 {
		t.Fatalf("SCD-043 unexpected pair: %+v", ov)
	}

	// SCD-044: weekly vs monthly alignment
	if _, ok := FirstOverlap(mustParse(t, "weekly mon 06:00"), 8, mustParse(t, "monthly 5 10:00"), 2); !ok {
		t.Fatalf("SCD-044 expected overlap on a Monday 5th")
	}

	// SCD-045: window starting before ref
	if _, ok := FirstOverlap(mustParse(t, "daily 23:00"), 23, mustParse(t, "weekly mon 01:00"), 1); !ok {
		t.Fatalf("SCD-045 expected overlap with pre-ref window")
	}
}
