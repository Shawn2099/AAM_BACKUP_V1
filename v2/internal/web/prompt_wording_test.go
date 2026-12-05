package web

import (
	"strings"
	"testing"
)

// The decision card on /status names the destination in words and shows the date in the normal format.
func TestPromptWordingOnStatus(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	hdHeld(t, e, "cloud", hdPrev, "2027-04-30")

	rec := hstGet(t, e.srvEnv, "/status")
	hstWantCode(t, rec, "/status", 200)
	body := rec.Body.String()
	hstWantContains(t, body, "The cloud · "+hdPrev, "Deadline for the final backup: 30 Apr 2027")
	for _, bad := range []string{"2027-04-30", "cloud " + hdPrev} {
		if strings.Contains(body, bad) {
			t.Errorf("page contains raw %q", bad)
		}
	}
}
