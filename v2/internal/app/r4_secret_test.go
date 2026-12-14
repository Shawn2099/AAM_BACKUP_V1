package app_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"testing"

	"aam/internal/app"
	"aam/internal/setup"
	"aam/internal/store"
	"aam/internal/winsys"
)

// r4AdminSession logs in as admin and returns the session cookie.
func r4AdminSession(t *testing.T, client *http.Client, base, pw string) *http.Cookie {
	t.Helper()
	login := wwPost(t, client, base+"/login", url.Values{"name": {"Admin"}, "password": {pw}, "next": {"/status"}}, nil)
	if login.code != http.StatusSeeOther {
		t.Fatalf("admin login: status %d, want 303", login.code)
	}
	for _, c := range login.cookies {
		if c.Name == "aam_s" {
			return c
		}
	}
	t.Fatal("admin login set no aam_s cookie")
	return nil
}

// TestR4_9_DashboardSecretSaveRefreshesLastGoodPassword: saving the Gmail app password on the dashboard rewrites
// last_good_alerts.json, so the watchdog's fallback mail holds the new password, not the old one.
func TestR4_9_DashboardSecretSaveRefreshesLastGoodPassword(t *testing.T) {
	p := wwPaths(t)
	addr := wwFreeAddr(t)
	wwWriteConfig(t, p, addr)
	const adminPW = "Admin-Pass-4417"
	wwCreateDB(t, p, map[string]string{
		store.KeyAdminHash:  wwHash(t, adminPW),
		store.KeyViewerHash: wwHash(t, "Viewer-Pass-9034"),
	})
	wwCreateSecrets(t, p)

	svc := wwStart(t, p)
	svc.waitRunning()
	wwWaitDialable(t, addr)
	client := wwClient(t, p)
	base := "https://" + addr
	session := r4AdminSession(t, client, base, adminPW)

	const newPW = "abcdefghijklmnop"
	rep := wwPost(t, client, base+"/settings/secret", url.Values{"name": {"smtp_password"}, "value": {newPW}}, session)
	if rep.code != http.StatusOK {
		t.Fatalf("POST /settings/secret: status %d, want 200: %s", rep.code, rep.body)
	}
	raw, err := os.ReadFile(p.LastGoodAlerts())
	if err != nil {
		t.Fatalf("last_good_alerts.json: %v", err)
	}
	var lg struct {
		Enc string `json:"smtp_password_dpapi"`
	}
	if err := json.Unmarshal(raw, &lg); err != nil {
		t.Fatal(err)
	}
	blob, err := base64.StdEncoding.DecodeString(lg.Enc)
	if err != nil || len(blob) == 0 {
		t.Fatalf("smtp_password_dpapi empty or not base64 (%v)", err)
	}
	plain, err := winsys.Unprotect(blob)
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != newPW {
		t.Fatalf("last_good_alerts.json holds a different SMTP password than the one just saved")
	}
}

// TestR4_10_PlannedRestartIsAnSCMRecoveryRestart pins the documented restart design (26 s6.8): the dashboard
// restart ends the service with the service-specific code 9, and the SCM recovery set (P94: three restarts, then
// none) is what starts it again. A planned restart therefore uses one of the three recovery slots; the RUNBOOK
// says so. This test fails if either half changes without the docs being revisited.
func TestR4_10_PlannedRestartIsAnSCMRecoveryRestart(t *testing.T) {
	if app.RestartExitCode != 9 {
		t.Fatalf("RestartExitCode = %d, want 9", app.RestartExitCode)
	}
	acts := setup.RecoveryActions()
	if len(acts) != 4 || acts[0].Type != "restart" || acts[2].Type != "restart" || acts[3].Type != "none" {
		t.Fatalf("recovery actions = %+v, want restart x3 then none (P94)", acts)
	}
}
