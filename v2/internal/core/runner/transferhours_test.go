package runner

import (
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/rclone"
)

// TestTransferHoursPerTarget: each target uses its own max_hours. The first-upload session budget is
// gone (P58), so a NAS first upload gets nas.max_hours too.
func TestTransferHoursPerTarget(t *testing.T) {
	cfg := config.Default()
	cfg.Cloud.MaxHours = 3
	cfg.NAS = &config.NAS{MaxHours: 7}
	for _, tc := range []struct {
		name string
		kind rclone.Kind
		want time.Duration
	}{
		{"cloud uses cloud.max_hours", rclone.KindGCS, 3 * time.Hour},
		{"nas uses nas.max_hours", rclone.KindSMB, 7 * time.Hour},
	} {
		if got := transferHours(tc.kind, &cfg); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
