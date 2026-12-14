package schedule

import (
	"fmt"
	"math/rand"
	"testing"
	"time"

	"aam/internal/buildinfo"
)

func randomSpec(rng *rand.Rand) Spec {
	kind := rng.Intn(3)
	h := rng.Intn(24)
	m := rng.Intn(60)
	switch kind {
	case 0:
		return Spec{Kind: "daily", Hour: h, Minute: m}
	case 1:
		return Spec{Kind: "weekly", Weekday: time.Weekday(rng.Intn(7)), Hour: h, Minute: m}
	default:
		return Spec{Kind: "monthly", Day: 1 + rng.Intn(28), Hour: h, Minute: m}
	}
}

func TestPropertyLatestNextMonotonic(t *testing.T) {
	// SCD-050, SCD-051, SCD-053
	const seed = int64(20261128)
	t.Logf("property seed=%d", seed)
	rng := rand.New(rand.NewSource(seed))
	ist := buildinfo.IST()
	base := time.Date(2000, 1, 1, 0, 0, 0, 0, ist).Unix()
	span := time.Date(2100, 1, 1, 0, 0, 0, 0, ist).Unix() - base

	for i := 0; i < 10000; i++ {
		sp := randomSpec(rng)
		now := time.Unix(base+rng.Int63n(span), rng.Int63n(int64(time.Second))).In(ist)

		l := Latest(sp, now)
		if !sp.Matches(l) || l.After(now) || !Next(sp, l).After(now) || !Latest(sp, l).Equal(l) {
			t.Fatalf("SCD-050 failed for %v now=%v l=%v", sp, now, l)
		}

		n := Next(sp, now)
		if !sp.Matches(n) || !n.After(now) || !Latest(sp, n).Equal(n) || Latest(sp, n.Add(-time.Nanosecond)).After(now) {
			t.Fatalf("SCD-051 failed for %v now=%v n=%v", sp, now, n)
		}

		now2 := now.Add(time.Duration(rng.Int63n(int64(10 * 24 * time.Hour))))
		if Latest(sp, now).After(Latest(sp, now2)) {
			t.Fatalf("SCD-053 monotonic failed for %v now1=%v now2=%v", sp, now, now2)
		}
	}
}

func TestPropertyBetweenVsBruteForce(t *testing.T) {
	// SCD-052
	const seed = int64(20261129)
	t.Logf("between seed=%d", seed)
	rng := rand.New(rand.NewSource(seed))
	ist := buildinfo.IST()

	for i := 0; i < 200; i++ {
		sp := randomSpec(rng)
		a := time.Date(2027, 1, 1, 0, 0, 0, 0, ist).Add(time.Duration(rng.Intn(365*24*60)) * time.Minute)
		b := a.Add(time.Duration(rng.Intn(60*24*60)) * time.Minute)

		_, got := Between(sp, a, b)

		brute := 0
		cur := a.Truncate(time.Minute).Add(time.Minute)
		if !cur.After(a) {
			cur = cur.Add(time.Minute)
		}
		for cur.Before(b) {
			if sp.Matches(cur) {
				brute++
			}
			cur = cur.Add(time.Minute)
		}
		if got != brute {
			t.Fatalf("SCD-052 %v (%v, %v): Between=%d brute=%d", sp, a, b, got, brute)
		}
	}
}

func TestPropertyParseStringRoundTrip(t *testing.T) {
	// SCD-054: enumerate all valid specs
	days := []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}
	for h := 0; h < 24; h++ {
		for m := 0; m < 60; m++ {
			s := fmt.Sprintf("daily %02d:%02d", h, m)
			sp, err := Parse(s)
			if err != nil || sp.String() != s {
				t.Fatalf("daily round trip failed %q: %v", s, err)
			}
			for _, d := range days {
				ws := fmt.Sprintf("weekly %s %02d:%02d", d, h, m)
				wsp, err := Parse(ws)
				if err != nil || wsp.String() != ws {
					t.Fatalf("weekly round trip failed %q: %v", ws, err)
				}
			}
			for d := 1; d <= 28; d++ {
				ms := fmt.Sprintf("monthly %d %02d:%02d", d, h, m)
				msp, err := Parse(ms)
				if err != nil || msp.String() != ms {
					t.Fatalf("monthly round trip failed %q: %v", ms, err)
				}
			}
		}
	}
}

func FuzzParse(f *testing.F) {
	// SCD-055
	seeds := []string{
		"daily 00:00", "daily 23:59", "weekly sun 06:00", "monthly 1 08:30", "monthly 28 23:59",
		"", "Daily 01:00", " daily 01:00", "hourly 01:00", "weekly sunday 06:00",
		"monthly 29 08:00", "daily 1:00", "daily 24:00", "daily 23:60",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		sp, err := Parse(s)
		if err != nil {
			return
		}
		sp2, err2 := Parse(sp.String())
		if err2 != nil || sp2 != sp {
			t.Fatalf("valid parse %q -> %q failed round trip: %v", s, sp.String(), err2)
		}
	})
}
