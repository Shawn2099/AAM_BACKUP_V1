package schedule

import (
	"reflect"
	"testing"
	"time"

	"aam/internal/buildinfo"
)

func ist(y int, m time.Month, d, h, mi, s int) time.Time {
	return time.Date(y, m, d, h, mi, s, 0, buildinfo.IST())
}

func TestInWindow(t *testing.T) {
	def := DefaultWindow()
	day := NightWindow{StartHour: 9, EndHour: 17}
	tests := []struct {
		name string
		w    NightWindow
		at   time.Time
		want bool
	}{
		{"exactly 23:00:00", def, ist(2026, 5, 4, 23, 0, 0), true},
		{"22:59:59", def, ist(2026, 5, 4, 22, 59, 59), false},
		{"05:59:59", def, ist(2026, 5, 5, 5, 59, 59), true},
		{"06:00:00", def, ist(2026, 5, 5, 6, 0, 0), false},
		{"midnight", def, ist(2026, 5, 5, 0, 0, 0), true},
		{"noon", def, ist(2026, 5, 5, 12, 0, 0), false},
		{"UTC input 17:30Z = 23:00 IST", def, time.Date(2026, 5, 4, 17, 30, 0, 0, time.UTC), true},
		{"UTC input 17:29:59Z = 22:59:59 IST", def, time.Date(2026, 5, 4, 17, 29, 59, 0, time.UTC), false},
		{"UTC date differs: 00:30Z = 06:00 IST", def, time.Date(2026, 5, 5, 0, 30, 0, 0, time.UTC), false},
		{"New York input", def, time.Date(2026, 5, 4, 13, 30, 0, 0, time.FixedZone("EDT", -4*3600)), true},
		{"day window start", day, ist(2026, 5, 4, 9, 0, 0), true},
		{"day window before", day, ist(2026, 5, 4, 8, 59, 59), false},
		{"day window last", day, ist(2026, 5, 4, 16, 59, 59), true},
		{"day window end", day, ist(2026, 5, 4, 17, 0, 0), false},
		{"day window midnight", day, ist(2026, 5, 4, 0, 0, 0), false},
		{"empty window", NightWindow{StartHour: 6, EndHour: 6}, ist(2026, 5, 4, 6, 0, 0), false},
		{"minutes honoured start", NightWindow{StartHour: 22, StartMin: 30, EndHour: 5, EndMin: 45}, ist(2026, 5, 4, 22, 30, 0), true},
		{"minutes honoured end", NightWindow{StartHour: 22, StartMin: 30, EndHour: 5, EndMin: 45}, ist(2026, 5, 5, 5, 45, 0), false},
	}
	for _, tc := range tests {
		if got := InWindow(tc.w, tc.at); got != tc.want {
			t.Errorf("%s: InWindow = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestWindowEndAndNextStart(t *testing.T) {
	def := DefaultWindow()
	day := NightWindow{StartHour: 9, EndHour: 17}
	tests := []struct {
		name      string
		w         NightWindow
		at        time.Time
		wantEnd   time.Time
		wantOK    bool
		wantStart time.Time
	}{
		{"evening of 4 May", def, ist(2026, 5, 4, 23, 30, 0), ist(2026, 5, 5, 6, 0, 0), true, ist(2026, 5, 5, 23, 0, 0)},
		{"02:00 on 5 May", def, ist(2026, 5, 5, 2, 0, 0), ist(2026, 5, 5, 6, 0, 0), true, ist(2026, 5, 5, 23, 0, 0)},
		{"30 Apr night ends 1 May", def, ist(2026, 4, 30, 23, 0, 0), ist(2026, 5, 1, 6, 0, 0), true, ist(2026, 5, 1, 23, 0, 0)},
		{"31 Dec to 1 Jan", def, ist(2026, 12, 31, 23, 59, 59), ist(2027, 1, 1, 6, 0, 0), true, ist(2027, 1, 1, 23, 0, 0)},
		{"31 Mar to 1 Apr", def, ist(2027, 3, 31, 23, 15, 0), ist(2027, 4, 1, 6, 0, 0), true, ist(2027, 4, 1, 23, 0, 0)},
		{"after midnight 1 Jan", def, ist(2027, 1, 1, 0, 0, 0), ist(2027, 1, 1, 6, 0, 0), true, ist(2027, 1, 1, 23, 0, 0)},
		{"outside: noon", def, ist(2026, 5, 4, 12, 0, 0), time.Time{}, false, ist(2026, 5, 4, 23, 0, 0)},
		{"outside: 06:00", def, ist(2026, 5, 4, 6, 0, 0), time.Time{}, false, ist(2026, 5, 4, 23, 0, 0)},
		{"outside: 22:59:59", def, ist(2026, 5, 4, 22, 59, 59), time.Time{}, false, ist(2026, 5, 4, 23, 0, 0)},
		{"outside: 31 Dec noon", def, ist(2026, 12, 31, 12, 0, 0), time.Time{}, false, ist(2026, 12, 31, 23, 0, 0)},
		{"UTC input", def, time.Date(2026, 5, 4, 20, 0, 0, 0, time.UTC), ist(2026, 5, 5, 6, 0, 0), true, ist(2026, 5, 5, 23, 0, 0)},
		{"day window inside", day, ist(2026, 5, 4, 10, 0, 0), ist(2026, 5, 4, 17, 0, 0), true, ist(2026, 5, 5, 9, 0, 0)},
		{"day window before start", day, ist(2026, 5, 4, 8, 0, 0), time.Time{}, false, ist(2026, 5, 4, 9, 0, 0)},
		{"day window after end", day, ist(2026, 5, 4, 18, 0, 0), time.Time{}, false, ist(2026, 5, 5, 9, 0, 0)},
	}
	for _, tc := range tests {
		end, ok := WindowEnd(tc.w, tc.at)
		if ok != tc.wantOK || (ok && !end.Equal(tc.wantEnd)) {
			t.Errorf("%s: WindowEnd = %v,%v want %v,%v", tc.name, end, ok, tc.wantEnd, tc.wantOK)
		}
		if got := NextStart(tc.w, tc.at); !got.Equal(tc.wantStart) {
			t.Errorf("%s: NextStart = %v want %v", tc.name, got, tc.wantStart)
		}
	}
}

func TestNightOf(t *testing.T) {
	def := DefaultWindow()
	day := NightWindow{StartHour: 9, EndHour: 17}
	n := func(y int, m time.Month, d int) Night { return Night{y, m, d} }
	tests := []struct {
		name string
		w    NightWindow
		at   time.Time
		want Night
	}{
		{"23:00 on 4 May", def, ist(2026, 5, 4, 23, 0, 0), n(2026, 5, 4)},
		{"02:00 on 5 May", def, ist(2026, 5, 5, 2, 0, 0), n(2026, 5, 4)},
		{"05:59:59 on 5 May", def, ist(2026, 5, 5, 5, 59, 59), n(2026, 5, 4)},
		{"midnight", def, ist(2026, 5, 5, 0, 0, 0), n(2026, 5, 4)},
		{"06:00 is outside: next night", def, ist(2026, 5, 5, 6, 0, 0), n(2026, 5, 5)},
		{"1 May 06:00 inside 30 Apr night", def, ist(2026, 5, 1, 5, 59, 59), n(2026, 4, 30)},
		{"1 Jan 01:00 is night of 31 Dec", def, ist(2027, 1, 1, 1, 0, 0), n(2026, 12, 31)},
		{"1 Apr 03:00 is night of 31 Mar", def, ist(2027, 4, 1, 3, 0, 0), n(2027, 3, 31)},
		{"1 Mar 02:00 leap year", def, ist(2028, 3, 1, 2, 0, 0), n(2028, 2, 29)},
		{"1 Mar 02:00 non-leap", def, ist(2027, 3, 1, 2, 0, 0), n(2027, 2, 28)},
		{"UTC input 20:00Z 4 May = 01:30 IST 5 May", def, time.Date(2026, 5, 4, 20, 0, 0, 0, time.UTC), n(2026, 5, 4)},
		{"UTC input 19:00Z 4 May = 00:30 IST 5 May", def, time.Date(2026, 5, 4, 19, 0, 0, 0, time.UTC), n(2026, 5, 4)},
		{"day window", day, ist(2026, 5, 4, 10, 0, 0), n(2026, 5, 4)},
		{"daytime manual run", def, ist(2026, 5, 4, 14, 0, 0), n(2026, 5, 4)},
	}
	for _, tc := range tests {
		if got := NightOf(tc.w, tc.at); got != tc.want {
			t.Errorf("%s: NightOf = %v want %v", tc.name, got, tc.want)
		}
	}
	// Saturday night: 2026-05-02 is a Saturday; 02:00 on Sunday 3 May is still Saturday night.
	if got := NightOf(def, ist(2026, 5, 3, 2, 0, 0)).Weekday(); got != time.Saturday {
		t.Errorf("Saturday night weekday = %v", got)
	}
}

func TestRunLimit(t *testing.T) {
	def := DefaultWindow()
	h := time.Hour
	tests := []struct {
		name   string
		at     time.Time
		budget time.Duration
		want   time.Duration
	}{
		{"budget smaller than time left", ist(2026, 5, 4, 23, 0, 0), 3 * h, 3 * h},
		{"budget larger than time left", ist(2026, 5, 5, 4, 0, 0), 3 * h, 2 * h},
		{"budget equals time left", ist(2026, 5, 5, 3, 0, 0), 3 * h, 3 * h},
		{"full window budget", ist(2026, 5, 4, 23, 0, 0), 7 * h, 7 * h},
		{"cloud rest of window from 02:00", ist(2026, 5, 5, 2, 0, 0), 7 * h, 4 * h},
		{"one second left", ist(2026, 5, 5, 5, 59, 59), 3 * h, time.Second},
		{"manual run in the day: budget only", ist(2026, 5, 4, 14, 0, 0), 3 * h, 3 * h},
		{"06:00 exactly: outside, budget", ist(2026, 5, 5, 6, 0, 0), 3 * h, 3 * h},
		{"UTC input", time.Date(2026, 5, 4, 22, 30, 0, 0, time.UTC), 5 * h, 2 * h}, // 22:30Z = 04:00 IST, 2h left
		{"year end", ist(2026, 12, 31, 23, 30, 0), 10 * h, 6*h + 30*time.Minute},
		{"zero budget", ist(2026, 5, 4, 23, 0, 0), 0, 0},
		{"negative budget", ist(2026, 5, 4, 23, 0, 0), -time.Minute, -time.Minute},
	}
	for _, tc := range tests {
		if got := RunLimit(def, tc.at, tc.budget); got != tc.want {
			t.Errorf("%s: RunLimit = %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestPassShare(t *testing.T) {
	h := time.Hour
	tests := []struct {
		rem     time.Duration
		left    int
		want    time.Duration
		wantErr bool
	}{
		{4 * h, 2, 2 * h, false},
		{4 * h, 1, 4 * h, false},
		{3 * h, 3, h, false},
		{0, 2, 0, false},
		{-h, 2, 0, false},
		{h, 3, 20 * time.Minute, false},
		{h, 0, 0, true},
		{h, -1, 0, true},
	}
	for _, tc := range tests {
		got, err := PassShare(tc.rem, tc.left)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("PassShare(%v,%d) = %v,%v want %v,err=%v", tc.rem, tc.left, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestPassLimit(t *testing.T) {
	h := time.Hour
	tests := []struct {
		name    string
		cap     time.Duration
		rem     time.Duration
		left    int
		want    time.Duration
		wantErr bool
	}{
		{"two years share the night", 6 * h, 6 * h, 2, 3 * h, false},
		{"last pass gets what is left", 6 * h, 2*h + 30*time.Minute, 1, 2*h + 30*time.Minute, false},
		{"cap smaller than share", h, 6 * h, 2, h, false},
		{"three years", 0, 3 * h, 3, h, false},
		{"whole seconds", 0, 3*time.Second + 500*time.Millisecond, 2, time.Second, false},
		{"nothing left", 6 * h, 0, 2, 0, false},
		{"past the deadline", 6 * h, -h, 1, 0, false},
		{"no pass left", 6 * h, h, 0, 0, true},
	}
	for _, tc := range tests {
		got, err := PassLimit(tc.cap, tc.rem, tc.left)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("%s: PassLimit(%v,%v,%d) = %v,%v want %v,err=%v", tc.name, tc.cap, tc.rem, tc.left, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestPassOrder(t *testing.T) {
	in := []string{"FY26-27", "FY27-28"}
	orig := append([]string(nil), in...)
	rev := []string{"FY27-28", "FY26-27"}
	var prev []string
	// Consecutive nights across the 30 April / 1 May and 31 Dec / 1 Jan ends.
	for _, start := range []Night{{2026, 4, 28}, {2026, 12, 29}, {2027, 2, 26}} {
		d := time.Date(start.Year, start.Month, start.Day, 0, 0, 0, 0, time.UTC)
		prev = nil
		for i := 0; i < 6; i++ {
			dd := d.AddDate(0, 0, i)
			night := Night{dd.Year(), dd.Month(), dd.Day()}
			got := PassOrder(in, night)
			if !reflect.DeepEqual(got, in) && !reflect.DeepEqual(got, rev) {
				t.Fatalf("bad order %v", got)
			}
			if prev != nil && reflect.DeepEqual(prev, got) {
				t.Errorf("night %v has same order as the night before: %v", night, got)
			}
			if again := PassOrder(in, night); !reflect.DeepEqual(again, got) {
				t.Errorf("not deterministic on %v", night)
			}
			prev = got
		}
	}
	if !reflect.DeepEqual(in, orig) {
		t.Errorf("input mutated: %v", in)
	}
	if got := PassOrder([]string{"only"}, Night{2026, 5, 4}); !reflect.DeepEqual(got, []string{"only"}) {
		t.Errorf("single = %v", got)
	}
	if got := PassOrder(nil, Night{2026, 5, 4}); len(got) != 0 {
		t.Errorf("nil = %v", got)
	}
	// Result is a copy.
	one := []string{"a"}
	r := PassOrder(one, Night{2026, 5, 4})
	r[0] = "z"
	if one[0] != "a" {
		t.Error("result aliases input")
	}
	// Three names: each appears first once in three nights.
	three := []string{"a", "b", "c"}
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		seen[PassOrder(three, Night{2026, 4, 29 + i})[0]] = true
	}
	if len(seen) != 3 {
		t.Errorf("three names did not rotate: %v", seen)
	}
}
