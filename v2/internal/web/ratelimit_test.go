package web

// Double press and rate limits: a second press of a test button waits, and Restart is asked for once.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/setup"
)

func TestTestButtonsHaveACooldown(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	for _, c := range []struct {
		name     string
		cooldown time.Duration
	}{{"check_now", checkNowCooldown}, {"test_mail", testMailCooldown}} {
		now, runs := srvNow, 0
		h := checkHandler(ServerDeps{
			Config: func() *config.Config { return e.env.Config },
			Now:    func() time.Time { return now },
		}, c.name, "Check Now", c.cooldown, func(context.Context) []setup.CheckResult { runs++; return nil })
		press := func(after time.Duration) int {
			now = now.Add(after)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
			return rec.Code
		}
		if got := press(0); got != http.StatusOK {
			t.Fatalf("%s first press: %d", c.name, got)
		}
		if got := press(c.cooldown - time.Second); got != http.StatusTooManyRequests || runs != 1 {
			t.Errorf("%s press inside the cooldown: %d, %d runs", c.name, got, runs)
		}
		if got := press(time.Second); got != http.StatusOK || runs != 2 {
			t.Errorf("%s press after the cooldown: %d, %d runs", c.name, got, runs)
		}
	}
}
