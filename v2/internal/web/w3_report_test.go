package web

// W3: the report email page.

import "testing"

func TestW3ReportMailChip(t *testing.T) {
	for state, class := range map[string]string{"Waiting": "idle", "Sending": "run", "Sent": "ok", "Not Sent": "bad"} {
		if c := reportMailChip(state); c.Class != class || c.Word != state {
			t.Errorf("%s: chip %+v, want class %s", state, c, class)
		}
	}
}
