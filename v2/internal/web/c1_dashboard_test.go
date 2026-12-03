package web

import (
	"context"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
)

// C1: a warning is dashboard-only. Raised through the real notifier it sends no mail, and the dashboard still
// shows it: the destination's year row turns amber and the overall answer says something needs attention.
func TestC1_DashboardOnlyWarningShownOnDashboard(t *testing.T) {
	for _, code := range []string{faults.CodeRUN02, faults.CodeRUN03, faults.CodeRUN06, faults.CodeAUD02} {
		t.Run(code, func(t *testing.T) {
			env := vwSetup(t, vwNow)
			attAddRun(t, env, attRun{vwRun: vwRun{Status: "SUCCESS", FY: vwFY, Started: vwNow.Add(-20 * time.Hour)}})
			if got := vwHero(t, env, vwNow, vwTargets()).Overall; got != overallAllGreen {
				t.Fatalf("before: overall = %q", got)
			}

			cfg := config.Default()
			cfg.Notifications.Alerts = []string{"ops@example.test"}
			sends := 0
			n := notify.New(notify.Deps{
				DB:      env.DB,
				Config:  func() *config.Config { return &cfg },
				Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "pw"}, nil },
				Send: func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
					sends++
					return mail.Result{Outcome: mail.SENT, Attempts: 1}
				},
				Paths: env.Paths,
				Now:   env.Clock.Now,
			})
			if err := n.Raise(context.Background(), notify.Event{Code: code, Target: "cloud", FY: vwFY}); err != nil {
				t.Fatal(err)
			}
			if err := n.Flush(context.Background()); err != nil {
				t.Fatal(err)
			}
			if sends != 0 {
				t.Fatalf("%s mailed %d times; C1 says dashboard only", code, sends)
			}

			h := vwHero(t, env, vwNow, vwTargets())
			if row := vwFYRow(t, h, "cloud", vwFY); row.Colour != ColourAmber {
				t.Errorf("cloud %s row colour = %q, want amber", vwFY, row.Colour)
			}
			if h.Overall != overallAmber {
				t.Errorf("overall = %q, want %q", h.Overall, overallAmber)
			}
		})
	}
}
