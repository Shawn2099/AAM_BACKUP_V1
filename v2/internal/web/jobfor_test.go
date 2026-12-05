package web

import "testing"

func TestJobForHasNoStrayFor(t *testing.T) {
	for _, c := range []struct{ job, target, want string }{
		{"backup", "nas", "backup for the NAS"},
		{"weekly_audit", "cloud", "weekly check for the cloud"},
		{"weekly_report", "", "weekly report"},
		{"monthly_report", "", "monthly report"},
	} {
		if got := jobFor(c.job, c.target); got != c.want {
			t.Errorf("jobFor(%q,%q) = %q, want %q", c.job, c.target, got, c.want)
		}
	}
}
