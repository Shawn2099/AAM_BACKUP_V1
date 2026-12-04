//go:build sim

package scenario

import (
	"path/filepath"
	"testing"
)

// TestDestDownL20: the judge's gap counter (judge.Gap) excuses only nights the scenario really takes the
// destination away. L20 day 7 20:00 + 72 h: NAS unreachable for the nights of days 7, 8 and 9 only; day 13
// 22:00 + 10 h: the internet is down for the cloud run of night 13, and the NAS (on the office network) is up.
func TestDestDownL20(t *testing.T) {
	s, err := Load(filepath.Join("..", "scenarios", "L20_two_year_remote.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for n, want := range map[int]bool{6: false, 7: true, 8: true, 9: true, 10: false, 11: false} {
		if got := s.DestDown("nas", n); got != want {
			t.Errorf("nas night %d: down=%v, want %v", n, got, want)
		}
	}
	for n, want := range map[int]bool{12: false, 13: true, 14: false} {
		if got := s.DestDown("cloud", n); got != want {
			t.Errorf("cloud night %d: down=%v, want %v", n, got, want)
		}
	}
	if s.DestDown("nas", 13) {
		t.Error("internet_down must not take the NAS away")
	}
	if !s.DestDown("nas", 110+30) {
		t.Error("the 984-hour NAS outage of day 110 is not seen at night 140")
	}
	if s.DestDown("nas", 110+42) {
		t.Error("the 984-hour NAS outage of day 110 still seen at night 152 (ends after 41 days)")
	}
}

func TestIsCheckNight(t *testing.T) {
	s, err := Load(filepath.Join("..", "scenarios", "L20_two_year_remote.toml"))
	if err != nil {
		t.Fatal(err)
	}
	// 2026-12-04 is a Friday; check_days are sat and sun.
	for n, want := range map[int]bool{1: false, 2: true, 3: true, 4: false, 5: false} {
		if got := s.IsCheckNight(s.DayDate(n)); got != want {
			t.Errorf("day %d (%s): %v, want %v", n, s.DayDate(n).Weekday(), got, want)
		}
	}
}
