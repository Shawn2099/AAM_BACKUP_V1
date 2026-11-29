package rclone_test

import (
	"testing"

	"aam/internal/rclone"
)

// TestGCSMissingBucketRealOutput feeds the real rclone v1.76.0 stderr for a missing GCS bucket
// (lsjson/lsd exit 3: "error listing: directory not found") and expects AAM-CLD-06.
func TestGCSMissingBucketRealOutput(t *testing.T) {
	stderr := []string{
		"ERROR : error listing: directory not found",
		"NOTICE: Failed to lsjson with 2 errors: last error was: error in ListJSON: directory not found",
	}
	f := rclone.TransportFault(rclone.KindGCS, nil, stderr)
	if f.Code != "AAM-CLD-06" {
		t.Fatalf("missing bucket output: fault code %q, want AAM-CLD-06 (phrase %q)", f.Code, f.Phrase)
	}
	if f.Retryable {
		t.Fatalf("missing bucket must not be retryable")
	}
}
