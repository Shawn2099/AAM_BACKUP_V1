package runner

import (
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/rclone"
	"aam/internal/store"
)

func TestTransferHoursPerTarget(t *testing.T) {
	cfg := config.Default()
	cfg.Cloud.MaxHours = 3
	cfg.NAS = &config.NAS{MaxHours: 7}
	deadline := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		row  store.Run
		kind rclone.Kind
		want time.Duration
	}{
		{"cloud uses cloud.max_hours", store.Run{}, rclone.KindGCS, 3 * time.Hour},
		{"nas uses nas.max_hours", store.Run{}, rclone.KindSMB, 7 * time.Hour},
		{"nas first upload gets the session budget", store.Run{DeadlineAt: &deadline, DetailJSON: `{"first_upload":{}}`}, rclone.KindSMB, FirstUploadSessionHours * time.Hour},
	} {
		if got := transferHours(tc.row, tc.kind, &cfg); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
