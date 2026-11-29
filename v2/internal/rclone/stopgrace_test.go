package rclone_test

import (
	"testing"
	"time"

	"aam/internal/rclone"
)

// TestRclone_StopGrace checks that Tool.StopGrace returns the grace NewTool was given, unchanged, and
// that a nil logger and nil clock do not change it.
func TestRclone_StopGrace(t *testing.T) {
	cases := []time.Duration{0, 5 * time.Second, 200 * time.Millisecond, 10 * time.Minute}
	for _, want := range cases {
		tool := rclone.NewTool("rclone.exe", nil, want, nil)
		if got := tool.StopGrace(); got != want {
			t.Errorf("StopGrace() = %v, want %v", got, want)
		}
	}
}
