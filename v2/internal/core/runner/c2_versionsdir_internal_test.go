package runner

import (
	"testing"
	"time"
)

// minuteNAS stamps `_versions` folders to the minute, as the real NAS target does (nas.VersionsDir).
type minuteNAS struct{}

func (minuteNAS) VersionsDir(fy string, at time.Time) string {
	return `\nas\aam\_versions\` + at.UTC().Format("2006-01-02_1504") + "_" + fy
}

// #54 (P255 (1)): an attempt's `_versions` folder never equals an earlier attempt's folder of the same night.
func TestC2OwnVersionsDirTable(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 18, 0, 10, 0, time.UTC)
	first := minuteNAS{}.VersionsDir("FY26-27", t0)
	cases := []struct {
		name string
		at   time.Time
		want time.Time // the stamp the folder must carry
	}{
		{"ten minutes later: its own stamp", t0.Add(10 * time.Minute), t0.Add(10 * time.Minute)},
		{"same minute: one minute on", t0.Add(30 * time.Second), t0.Add(90 * time.Second)},
		{"same second: one minute on", t0, t0.Add(time.Minute)},
	}
	for _, tc := range cases {
		got := ownVersionsDir(minuteNAS{}, "FY26-27", tc.at, first)
		if got == first || got != (minuteNAS{}).VersionsDir("FY26-27", tc.want) {
			t.Errorf("%s: %q (first %q)", tc.name, got, first)
		}
	}
}
