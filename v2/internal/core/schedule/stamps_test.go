package schedule

import (
	"testing"
	"time"
)

func TestParseClockState(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		raw     string
		want    ClockState
		wantErr bool
	}{
		"empty is the zero state": {raw: ""},
		"closed with last good":   {raw: `{"last_good":"2026-12-04T12:00:00Z","episode":{"open":false,"since":"0001-01-01T00:00:00Z","mailed":false}}`, want: ClockState{LastGood: now}},
		"open episode": {raw: `{"last_good":"2026-12-04T12:00:00Z","episode":{"open":true,"since":"2026-12-04T12:00:00Z","reason":"behind_last_good","mailed":true}}`,
			want: ClockState{LastGood: now, Episode: ClockEpisode{Open: true, Since: now, Reason: ReasonBehindLastGood, Mailed: true}}},
		"corrupt": {raw: `{not json`, wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ParseClockState(tc.raw)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %v", err, tc.wantErr)
			}
			if !got.LastGood.Equal(tc.want.LastGood) || got.Episode.Open != tc.want.Episode.Open ||
				got.Episode.Reason != tc.want.Episode.Reason || got.Episode.Mailed != tc.want.Episode.Mailed {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// PB2: the read-site tolerance applies only when no episode is open and the clock is not behind last good.
func TestToleratesFutureStamps(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		st   ClockState
		want bool
	}{
		"nothing stored":                   {st: ClockState{}, want: true},
		"last good in the past":            {st: ClockState{LastGood: now.Add(-time.Hour)}, want: true},
		"last good ahead within 5 min":     {st: ClockState{LastGood: now.Add(ClockTolerance)}, want: true},
		"clock behind last good (boot)":    {st: ClockState{LastGood: now.Add(ClockTolerance + time.Second)}, want: false},
		"clock years behind (dead CMOS)":   {st: ClockState{LastGood: now.AddDate(7, 0, 0)}, want: false},
		"episode open":                     {st: ClockState{LastGood: now.Add(-time.Hour), Episode: ClockEpisode{Open: true}}, want: false},
		"episode open, nothing else known": {st: ClockState{Episode: ClockEpisode{Open: true}}, want: false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := tc.st.ToleratesFutureStamps(now); got != tc.want {
				t.Fatalf("ToleratesFutureStamps = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestIgnoreFutureStamp(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		t        time.Time
		tolerate bool
		want     bool
	}{
		"zero stamp":                       {t: time.Time{}, tolerate: true, want: false},
		"past stamp":                       {t: now.Add(-48 * time.Hour), tolerate: true, want: false},
		"now":                              {t: now, tolerate: true, want: false},
		"1 h ahead exactly still counts":   {t: now.Add(FutureTolerance), tolerate: true, want: false},
		"just over 1 h ahead":              {t: now.Add(FutureTolerance + time.Second), tolerate: true, want: true},
		"30 days ahead":                    {t: now.AddDate(0, 0, 30), tolerate: true, want: true},
		"30 days ahead, not tolerated":     {t: now.AddDate(0, 0, 30), tolerate: false, want: false},
		"2 days ahead of a backward clock": {t: now.AddDate(0, 0, 2), tolerate: false, want: false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := IgnoreFutureStamp(tc.t, now, tc.tolerate); got != tc.want {
				t.Fatalf("IgnoreFutureStamp = %v, want %v", got, tc.want)
			}
		})
	}
}
