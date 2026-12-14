//go:build sim && windows

package main

import "testing"

// faultTitles lists the destination forms of a TitleDest fault, so a DEL-01 mail subject maps to its code (H1).
func TestFaultTitlesDestinationForms(t *testing.T) {
	m := faultTitles()
	for _, d := range []string{" (NAS)", " (cloud)", " (NAS and cloud)"} {
		if got := m["Many files were deleted from the backup"+d]; got != "AAM-DEL-01" {
			t.Errorf("%q: got %q", d, got)
		}
	}
}
