package web

// Every button and form as the Admin and as a User, over the real route table, a real store and the real runner
// without workers: the HTTP result, the rows written, the audit entry with the person's name and the message.

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/core/runner"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/report"
	"aam/internal/setup"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

func reportRunner(db *store.DB, cfg func() *config.Config, nt *notify.Notifier, now func() time.Time) runner.ReportRunner {
	return func(ctx context.Context, kind report.Kind, at time.Time) (string, string, string) {
		return report.RunNoted(ctx, report.Deps{Store: db, Config: cfg, Sender: nt, Env: notify.URLEnv{}, Now: now,
			AppVersion: buildinfo.Version}, kind, at)
	}
}

type e2eWorld struct {
	*hdE
	mu     sync.Mutex
	outbox []mail.Mail
}

func e2eNew(t *testing.T) *e2eWorld {
	t.Helper()
	w := &e2eWorld{}
	toml, _ := hstConfig(t, "fy", false)
	w.hdE = hdEnv(t, toml, srvNow, func(env *tempenv.Env, n *notify.Deps, r *runner.Deps, d *ServerDeps) {
		n.Send = func(_ context.Context, _ mail.Settings, _ string, m mail.Mail) mail.Result {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.outbox = append(w.outbox, m)
			return mail.Result{Outcome: mail.SENT}
		}
		r.Report = func(context.Context, report.Kind, time.Time) (string, string, string) { return "", "", "" } // hdEnv binds the real one
		d.SetConfig = func(c *config.Config) { *env.Config = *c }
		d.CheckNow = func(context.Context) []setup.CheckResult { return nil }
		d.SendTestMail = func(context.Context) []setup.CheckResult { return nil }
	})
	return w
}

// do sends a form (or a page view) and wants the status code and a text in the answer.
func (w *e2eWorld) do(t *testing.T, s hdSess, method, path string, form url.Values, code int, want string) string {
	t.Helper()
	rec := hdDo(t, w.hdE, s, method, path, hdFormHdr, form.Encode())
	if rec.Code != code {
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, rec.Code, code, rec.Body.String())
	}
	if code == http.StatusSeeOther {
		got := rec.Header().Get("Location")
		if !strings.HasPrefix(got, want) {
			t.Fatalf("%s %s: goes to %q, want %q", method, path, got, want)
		}
		return got
	}
	if !strings.Contains(rec.Body.String(), want) {
		t.Fatalf("%s %s: the answer lacks %q: %s", method, path, want, rec.Body.String())
	}
	return rec.Body.String()
}

// audited wants the newest audit entry of action to name who.
func (w *e2eWorld) audited(t *testing.T, action, who string) {
	t.Helper()
	events, err := w.env.DB.AuditForPeriod(context.Background(), w.now.Add(-time.Hour*24*400), time.Now().Add(time.Hour*24*400))
	if err != nil {
		t.Fatal(err)
	}
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Action == action {
			if events[i].ActorName != who {
				t.Errorf("audit %s names %q, want %q", action, events[i].ActorName, who)
			}
			return
		}
	}
	t.Errorf("no audit entry %s", action)
}

func (w *e2eWorld) runs(t *testing.T, job string) []store.Run {
	t.Helper()
	runs, err := w.env.DB.ListRuns(context.Background(), store.RunFilter{Job: &job, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func TestEveryButtonAsAdminAndUser(t *testing.T) {
	get, post := http.MethodGet, http.MethodPost
	cloud := url.Values{"target": {"cloud"}}
	for _, p := range []struct {
		sess hdSess
		name string
	}{{hdViewer, "User"}, {hdAdmin, "Admin"}} {
		t.Run(p.name, func(t *testing.T) {
			w := e2eNew(t)
			// Run Backup Now and Verify Now, then the same press again.
			for _, job := range []struct{ job, action, done, msg string }{
				{"backup", auditRunBackup, "run_now", "AAM Backup started the run."},
				{"weekly_audit", auditRunVerify, "verify_now", "AAM Backup started the weekly check."},
			} {
				w.do(t, p.sess, post, "/trigger/"+job.job, cloud, http.StatusSeeOther, "/status?done="+job.done)
				w.do(t, p.sess, get, "/status?done="+job.done, nil, http.StatusOK, job.msg)
				rows := len(w.runs(t, job.job))
				if rows == 0 {
					t.Fatalf("%s wrote no run", job.job)
				}
				w.audited(t, job.action, p.name)
				w.do(t, p.sess, post, "/trigger/"+job.job, cloud, http.StatusConflict, "is already waiting or running")
				if len(w.runs(t, job.job)) != rows {
					t.Errorf("the second press of %s wrote a run", job.job)
				}
			}
			w.do(t, p.sess, post, "/trigger/backup", url.Values{"target": {"tape"}}, http.StatusBadRequest, "did not accept the run")

			// Email a report: the row, the double press, then the real send path into the outbox.
			w.do(t, p.sess, post, "/report-email/weekly", nil, http.StatusSeeOther, "/report-email/weekly")
			w.audited(t, auditReportEm, p.name)
			w.do(t, p.sess, get, "/report-email/weekly", nil, http.StatusOK, "Waiting")
			w.do(t, p.sess, post, "/report-email/weekly", nil, http.StatusConflict, "already waiting or being sent")
			if n := len(w.runs(t, "weekly_report")); n != 1 {
				t.Errorf("weekly_report rows = %d, want 1", n)
			}

			// A decision: the confirm page, the approval, and the same form again.
			cur := fy.Of(w.now).Prev().Name()
			hdHeld(t, w.hdE, "cloud", cur, "2026-12-31")
			w.do(t, p.sess, get, "/decisions", nil, http.StatusOK, "Try For 7 More Days")
			w.do(t, p.sess, get, "/decisions/confirm?kind=extend_final&target=cloud&fy="+cur, nil, http.StatusOK, "Approve")
			form := hdForm("extend_final", "cloud", cur, "", "false")
			w.do(t, p.sess, post, "/decisions", form, http.StatusSeeOther, "/status?done=extend_final")
			w.audited(t, auditDecision, p.name)
			if rec := hdDo(t, w.hdE, p.sess, post, "/decisions", hdFormHdr, form.Encode()); rec.Code < 400 {
				t.Errorf("the same decision again: status %d, want a refusal", rec.Code)
			}
			if rec := hdDo(t, w.hdE, p.sess, post, "/decisions", hdFormHdr, form.Encode()+"&confirm_token=wrong"); rec.Code < 400 {
				t.Errorf("a wrong confirm token: status %d, want a refusal", rec.Code)
			}

			// Reports and history open.
			w.do(t, p.sess, get, "/reports", nil, http.StatusOK, "Reports")
			w.do(t, p.sess, get, "/runs", nil, http.StatusOK, "Backup History")

			// Account: a wrong current password, then Log Out, which ends the cookie.
			w.do(t, p.sess, post, "/account/password", url.Values{"current": {"x"}, "new": {"y"}, "confirm": {"y"}},
				http.StatusUnprocessableEntity, "The current password is wrong.")
			cookie := hdCookie(w.hdE, p.sess)
			w.withCookie(t, cookie, post, "/logout", http.StatusSeeOther, "/login")
			w.audited(t, auditLogout, p.name)
			w.withCookie(t, cookie, get, "/status", http.StatusSeeOther, "/login")
		})
	}

	t.Run("report email reaches the outbox", func(t *testing.T) {
		w := e2eNew(t)
		w.do(t, hdViewer, post, "/report-email/weekly", nil, http.StatusSeeOther, "/report-email/weekly")
		// Now the queue runs: the real report job builds the report and hands the email to the (fake) sender.
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); _ = w.run.Runner.Run(ctx) }()
		for i := 0; i < 200 && w.runs(t, "weekly_report")[0].Status != "SUCCESS" && w.runs(t, "weekly_report")[0].Status != "FAILED"; i++ {
			time.Sleep(50 * time.Millisecond)
		}
		cancel()
		<-done
		w.mu.Lock()
		sent := len(w.outbox)
		w.mu.Unlock()
		if st := w.runs(t, "weekly_report")[0].Status; st != "SUCCESS" || sent != 1 {
			t.Fatalf("report run %s, %d emails sent; want SUCCESS and 1", st, sent)
		}
		w.do(t, hdViewer, get, "/report-email/weekly", nil, http.StatusOK, "Sent to ")
		if got := w.runs(t, "weekly_report")[0].DetailJSON; !strings.Contains(got, `"report_recipients"`) {
			t.Errorf("the run does not record its recipients: %s", got)
		}
		w.do(t, hdViewer, post, "/report-email/weekly", nil, http.StatusConflict, "less than 10 minutes ago")
	})

	t.Run("no recipients, removed user", func(t *testing.T) {
		w := e2eNew(t)
		w.env.Config.Notifications.Reports, w.env.Config.Notifications.Alerts = nil, nil
		w.do(t, hdAdmin, post, "/report-email/monthly", nil, http.StatusUnprocessableEntity, "There is no email address for reports.")
		u, err := w.env.DB.UserByNameKey(context.Background(), "User")
		if err != nil {
			t.Fatal(err)
		}
		cookie := hdCookie(w.hdE, hdViewer)
		token := p281TokenRe.FindStringSubmatch(w.do(t, hdAdmin, get, "/users/"+hdID(u.ID)+"/remove", nil, http.StatusOK, "token"))
		if token == nil {
			t.Fatal("no form token")
		}
		f := url.Values{"token": {token[1]}}
		w.do(t, hdAdmin, post, "/users/"+hdID(u.ID)+"/remove", f, http.StatusSeeOther, "/users?done=")
		if rec := hdDo(t, w.hdE, hdAdmin, post, "/users/"+hdID(u.ID)+"/remove", hdFormHdr, f.Encode()); rec.Code < 400 {
			t.Errorf("the same form again: status %d", rec.Code)
		}
		req := httptest.NewRequest(get, "https://"+srvHost+"/status", nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		w.srv.Handler().ServeHTTP(rec, req)
		if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || !strings.Contains(loc, "why=ended") {
			t.Errorf("a removed user's cookie: %d %q", rec.Code, loc)
		}
	})

	t.Run("users, reset cookie, password, folder", func(t *testing.T) {
		w := e2eNew(t)
		token := func(path string) string {
			m := p281TokenRe.FindStringSubmatch(w.do(t, hdAdmin, get, path, nil, http.StatusOK, "token"))
			if m == nil {
				t.Fatalf("%s: no form token", path)
			}
			return m[1]
		}
		const pw = "button test words 41"
		w.do(t, hdAdmin, post, "/users/add", url.Values{"token": {token("/users")}, "name": {"Meera"},
			"password": {pw}, "confirm": {pw}}, http.StatusSeeOther, "/users?done=added")
		w.do(t, hdAdmin, get, "/users?done=added", nil, http.StatusOK, `class="done"`)
		w.audited(t, store.ActionUserCreate, "Admin")
		u, err := w.env.DB.UserByNameKey(context.Background(), "User")
		if err != nil {
			t.Fatal(err)
		}
		base := "/users/" + hdID(u.ID)
		old := hdCookie(w.hdE, hdViewer)
		w.do(t, hdAdmin, post, base+"/reset", url.Values{"token": {token(base + "/reset")}, "password": {pw}, "confirm": {pw}},
			http.StatusSeeOther, "/users?done=reset")
		w.audited(t, store.ActionUserPassword, "Admin")
		w.withCookie(t, old, get, "/status", http.StatusSeeOther, "why=ended")
		w.do(t, hdAdmin, post, base+"/rename", url.Values{"token": {token(base + "/rename")}, "name": {"Anil"}},
			http.StatusSeeOther, "/users?done=renamed")
		w.audited(t, store.ActionUserRename, "Admin")
		if _, err := w.env.DB.UserByNameKey(context.Background(), "Anil"); err != nil {
			t.Errorf("the renamed user is not stored: %v", err)
		}

		w.do(t, hdAdmin, get, "/settings?use_source="+url.QueryEscape(t.TempDir()), nil, http.StatusOK, "Source Folder")

		_, userHash := intWebPHCs(t)
		seedUser(t, w.env.DB, "Ravi", roleViewer, userHash)
		ravi := userCookie(w.env.DB, w.key, "Ravi", w.now)
		w.withCookie(t, ravi, post, "/account/password", http.StatusSeeOther, "/login?done=password_changed",
			url.Values{"current": {intWebViewerPW}, "new": {pw}, "confirm": {pw}})
		w.audited(t, store.ActionUserPassword, "Ravi")
		w.withCookie(t, ravi, get, "/status", http.StatusSeeOther, "/login")
	})

	t.Run("Admin only", func(t *testing.T) {
		w := e2eNew(t)
		for _, path := range []string{"/settings", "/settings/secret", "/settings/restart", "/settings/check",
			"/settings/testmail", "/users/add"} {
			w.do(t, hdViewer, post, path, nil, http.StatusForbidden, "AAM Backup did not change anything.")
			w.do(t, hdNone, post, path, nil, http.StatusSeeOther, "/login")
			w.do(t, hdStale, post, path, nil, http.StatusSeeOther, "/login?reauth=1")
		}
		w.do(t, hdViewer, get, "/audit", nil, http.StatusForbidden, "An Admin is needed to open this page.")

		f := shForm(w.env.Config)
		f.Set("firm_name", "Button Firm")
		w.do(t, hdAdmin, post, "/settings", f, http.StatusSeeOther, "/settings?done=")
		w.audited(t, auditSettings, "Admin")
		if w.env.Config.FirmName != "Button Firm" {
			t.Error("the saved firm name is not live")
		}
		w.do(t, hdAdmin, get, "/settings?done=saved", nil, http.StatusOK, `class="done"`)

		w.do(t, hdAdmin, post, "/settings/secret", url.Values{"name": {"smtp_password"}, "value": {"abcd efgh ijkl mnop"}},
			http.StatusOK, "AAM Backup saved the password.")
		w.audited(t, auditSecret, "Admin")
		w.do(t, hdAdmin, post, "/settings/check", nil, http.StatusOK, "Check Now")
		w.audited(t, auditCheckNow, "Admin")
		w.do(t, hdAdmin, post, "/settings/check", nil, http.StatusTooManyRequests, "Wait 30 seconds")
		w.do(t, hdAdmin, post, "/settings/testmail", nil, http.StatusOK, "Send Test Email")
		w.audited(t, auditTestMail, "Admin")
		w.do(t, hdAdmin, post, "/settings/testmail", nil, http.StatusTooManyRequests, "Wait 60 seconds")
		w.do(t, hdAdmin, post, "/settings/restart", nil, http.StatusSeeOther, restartingPath)
		w.audited(t, auditRestart, "Admin")
		w.do(t, hdAdmin, post, "/settings/restart", nil, http.StatusSeeOther, restartingPath)
	})
}

// withCookie sends a request with exactly this session cookie and wants the status and the target of the redirect.
func (w *e2eWorld) withCookie(t *testing.T, c *http.Cookie, method, path string, code int, want string, form ...url.Values) {
	t.Helper()
	var body io.Reader
	if len(form) > 0 {
		body = strings.NewReader(form[0].Encode())
	}
	req := httptest.NewRequest(method, "https://"+srvHost+path, body)
	req.AddCookie(c)
	if method == http.MethodPost {
		for k, v := range hdFormHdr {
			req.Header.Set(k, v)
		}
	}
	rec := httptest.NewRecorder()
	w.srv.Handler().ServeHTTP(rec, req)
	if loc := rec.Header().Get("Location"); rec.Code != code || !strings.Contains(loc, want) {
		t.Errorf("%s %s with the cookie: %d %q, want %d %q", method, path, rec.Code, loc, code, want)
	}
}
