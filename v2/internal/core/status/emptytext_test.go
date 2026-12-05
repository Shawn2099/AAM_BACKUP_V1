package status_test

import (
	"testing"

	"aam/internal/core/status"
)

// #36, #98: the empty-folder line names the year, or the source folder for a whole-folder row (no year).
func TestEmptyYearText(t *testing.T) {
	for _, c := range []struct{ year, want string }{
		{"FY26-27", "Nothing to back up yet: the folder FY26-27 is empty. Check that the source folder is the right one."},
		{"", "Nothing to back up yet: the source folder is empty. Check that the source folder is the right one."},
	} {
		if got := status.EmptyYearText(c.year); got != c.want {
			t.Errorf("EmptyYearText(%q) = %q, want %q", c.year, got, c.want)
		}
	}
}
