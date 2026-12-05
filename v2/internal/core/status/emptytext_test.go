package status_test

import (
	"testing"

	"aam/internal/core/status"
)

// #36, #98: the empty-folder line names the year, or the source folder for a whole-folder row (no year).
func TestEmptyYearText(t *testing.T) {
	for _, c := range []struct{ year, want string }{
		{"FY26-27", "Nothing to back up yet. The folder FY26-27 is empty. Make sure that the source folder is the correct one."},
		{"", "Nothing to back up yet. The source folder is empty. Make sure that the source folder is the correct one."},
	} {
		if got := status.EmptyYearText(c.year); got != c.want {
			t.Errorf("EmptyYearText(%q) = %q, want %q", c.year, got, c.want)
		}
	}
}
