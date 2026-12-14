package rclone

import "testing"

// Only a bare \\host\share root needs the extra backslash (D-242).
func TestIsUNCShareRoot(t *testing.T) {
	for p, want := range map[string]bool{
		`\\nas\share`: true, `\\nas\share\`: false, `\\nas\share\sub`: false, `C:\data`: false, `ab\c`: false, `gcs:bkt`: false,
	} {
		if got := isUNCShareRoot(p); got != want {
			t.Errorf("isUNCShareRoot(%q) = %v, want %v", p, got, want)
		}
	}
}
