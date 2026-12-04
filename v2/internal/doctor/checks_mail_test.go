package doctor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/store"
)

// Tests for spec 19 s6.2 rows 32-35 (mail and healthcheck) and DOC-047..050. C24b-T: RED until C24b-C replaces the
// stubs in checks_mail.go. The SMTP probe and the healthcheck HTTP call are fakes at their Deps seams (no wire).

// fakeMail implements MailProbe and counts its calls.
type fakeMail struct {
	res   mail.ProbeResult
	calls atomic.Int32
}

// newGoodMail is a successful connect, STARTTLS, AUTH and QUIT.
func newGoodMail() *fakeMail {
	return &fakeMail{res: mail.ProbeResult{OK: true, Stage: ""}}
}

func (m *fakeMail) Probe(ctx context.Context) mail.ProbeResult {
	m.calls.Add(1)
	return m.res
}

// seedNotification inserts one notification row with the given outcome (newest by id).
func seedNotification(f *fixture, outcome string) {
	f.t.Helper()
	ctx := context.Background()
	_, err := f.env.DB.InsertNotification(ctx, store.Notification{
		Kind:      "ALERT",
		Audience:  "ops",
		Subject:   "test alert",
		Outcome:   outcome,
		CreatedAt: fixedNow.Add(-time.Hour),
	})
	must(f.t, err)
}

// TestDOC047_SMTP: a good probe PASS, a 535 rejection FAIL telling the owner to create a new app password, a timeout
// FAIL.
func TestDOC047_SMTP(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		f := newFixture(t)
		wantImplemented(t, f.run(false), "smtp", Pass)
	})
	t.Run("535 rejected", func(t *testing.T) {
		f := newFixture(t)
		f.mail.res = mail.ProbeResult{OK: false, Stage: "auth", Code: 535, Err: "535 authentication failed", AuthRejected: true}
		c := wantImplemented(t, f.run(false), "smtp", Fail)
		wantContains(t, c, "app password")
	})
	t.Run("timeout", func(t *testing.T) {
		f := newFixture(t)
		f.mail.res = mail.ProbeResult{OK: false, Stage: "connect", Err: "i/o timeout"}
		wantImplemented(t, f.run(false), "smtp", Fail)
	})
}

// TestDOC048_Recipients: alerts and reports PASS, only alerts WARN, neither list FAIL.
func TestDOC048_Recipients(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(f *fixture)
		want   State
	}{
		{"alerts and reports", func(f *fixture) {}, Pass},
		{"only alerts", func(f *fixture) {
			f.cfg.Notifications.Reports = nil
		}, Warn},
		{"none", func(f *fixture) {
			f.cfg.Notifications.Alerts = nil
			f.cfg.Notifications.Reports = nil
		}, Fail},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tc.mutate(f)
			wantImplemented(t, f.run(false), "recipients", tc.want)
		})
	}
}

// TestDOC049_MailHistory: the newest notification FAILED gives WARN (dashboard banner); no rows gives PASS.
func TestDOC049_MailHistory(t *testing.T) {
	t.Run("last mail failed", func(t *testing.T) {
		f := newFixture(t)
		seedNotification(f, string(mail.FAILED_PERM))
		wantImplemented(t, f.run(false), "mail_history", Warn)
	})
	t.Run("no rows", func(t *testing.T) {
		f := newFixture(t)
		wantImplemented(t, f.run(false), "mail_history", Pass)
	})
}

// TestDOC050_HealthcheckURL: empty URL PASS (feature off, no call), answers 200 PASS, 404 WARN, unreachable FAIL.
func TestDOC050_HealthcheckURL(t *testing.T) {
	const hcURL = "https://hc-ping.test/aam-test-uuid"

	t.Run("empty", func(t *testing.T) {
		f := newFixture(t)
		wantImplemented(t, f.run(false), "healthcheck_url", Pass)
		if n := f.httpCalls.Load(); n != 0 {
			t.Errorf("Deps.HTTP called %d times with no healthcheck_url, want 0", n)
		}
	})
	t.Run("ok", func(t *testing.T) {
		f := newFixture(t)
		f.cfg.Notifications.HealthcheckURL = hcURL
		f.httpStatus = 200
		c := wantImplemented(t, f.run(false), "healthcheck_url", Pass)
		if n := f.httpCalls.Load(); n != 1 {
			t.Errorf("Deps.HTTP called %d times, want 1", n)
		}
		if strings.Contains(c.Message, hcURL) {
			t.Errorf("healthcheck_url message leaks the ping URL: %q", c.Message)
		}
	})
	t.Run("404", func(t *testing.T) {
		f := newFixture(t)
		f.cfg.Notifications.HealthcheckURL = hcURL
		f.httpStatus = 404
		wantImplemented(t, f.run(false), "healthcheck_url", Warn)
	})
	t.Run("unreachable", func(t *testing.T) {
		f := newFixture(t)
		f.cfg.Notifications.HealthcheckURL = hcURL
		f.httpErr = errBoom
		wantImplemented(t, f.run(false), "healthcheck_url", Fail)
	})
}

// #49 through the real probe: a full run with notify.HealthcheckProbe wired as Deps.HTTP sends no request to the
// ping URL (a HEAD there counts as a success ping on healthchecks-style services), and the row passes.
func TestM1_DoctorDoesNotHitSuccessURL(t *testing.T) {
	var requests atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1) }))
	defer srv.Close()
	roots := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs

	f := newFixture(t)
	f.cfg.Notifications.HealthcheckURL = srv.URL + "/ping-token"
	d := f.deps()
	d.HTTP = notify.HealthcheckProbeTrusting("", roots)
	var row Check
	for _, c := range Run(context.Background(), d, false) {
		if c.ID == "healthcheck_url" {
			row = c
		}
	}
	if row.State != Pass {
		t.Fatalf("healthcheck_url = %s %q, want PASS", row.State, row.Message)
	}
	if requests.Load() != 0 {
		t.Fatalf("a full doctor run sent %d requests to the ping URL, want 0", requests.Load())
	}
}
