package web

// ---------------------------------------------------------------------------
// M5-C12 tests: settings page and its POST handlers (17 s6.11; spec s13.7 settings rows).
// Requests go through routeTable(d) with the production gate, against the real SQLite (tempenv),
// the real secrets store (tempenv cipher), and the real config file on disk.
//
// ID scheme (the report lists it; D-102 left the choice open):
//   - M5.md row C12 lists WEB-801..804, 851..856 and 861..865. In spec 17 s13.7 those numbers are
//     the restore, health and runs rows, not settings rows. The IDs are kept as M5.md lists them:
//       WEB-801..804  secrets and the Gmail app password: the settings rows 712..715 of spec s13.7.
//                     08_TRACEABILITY maps WEB-801..804 to H14, DD-1.2.2 and DD-1.6.2 (secret rows).
//       WEB-851..856  GET /health, the spec rows of the same numbers (h_health.go).
//       WEB-861..865  GET /runs and GET /runs/{id}, the spec rows of the same numbers (h_runs.go).
//   - The settings rows of spec s13.7 that are not secrets keep their spec numbers with the "SET-"
//     prefix: SET-701..711 (page and save), SET-716..718 (admin password), SET-212/213 (gate),
//     SET-707 and SET-709..710 (save rules). The "SET-" prefix keeps them apart from the login IDs
//     (WEB-701..706) and the status IDs (WEB-707..712) of M5.md.
//   - Not in this file: POST /settings/restart (spec 719, 720) is route row M5-C13 in routes.go.
//   - Not in this file, needs C14: WEB-705, 706, 708 (risky keys while a heavy row runs; needs
//     store.HeavyBusy and config.RiskyKeys), the config_changes row and schedule_changed_at (needs
//     store.RecordConfigChange through config.Save(ctx, path, old, new, actor, rec, now)). The
//     current config.Save(path, cfg) writes the file only. The handler needs the risky check too,
//     so the 409 rows are not tested here.
//
// Design this file assumes (the report lists each one):
//   - Form field names are the dotted TOML key names ("cloud.max_hours", "firm_name"). Checkboxes are
//     sent with value "on" when true and omitted when false (17 s6.11). List fields are one value per
//     line. shForm builds the full editable form from a config, so no test relies on the HTML page.
//   - A POST /settings with no changed key answers 303 /settings?done=nochange. A saved change answers
//     303 /settings?done=saved, or /settings?done=restart_needed when a changed key has Restart.
//   - A validation error answers 422 with the submitted value in the input and the Problem text.
//   - A failed config write answers 500 with "AAM could not save the settings file". Save failure is made
//     real: a directory sits at config.toml.tmp, so config.Save cannot write it.
//   - POST /settings/secret answers 200 with the spec text on success (the test also accepts 303). A
//     failed validation answers 422, an unknown or session_key name answers 400.
//   - POST /settings/password on success answers 303 /login?done=password_changed and clears aam_s.
//   - The settings page uses <input type="password"> for secrets and shows "set" or "not set" text
//     nodes (">set<", ">not set<"). The test reads those forms of the page.
//
// Until h_settings.go lands, every answer is the 501 placeholder and the tests fail on assertions.
// ---------------------------------------------------------------------------

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/sched"
	"aam/internal/core/status"
	"aam/internal/password"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// ---- fixtures -------------------------------------------------------------

const (
	shSMTPStored = "abcdefghijklmnop" // a 16-letter Gmail app password as the store keeps it
	shAdminPW    = "admin password 2026"
	shViewerPW   = "viewer password 2026"
	shGCSEmail   = "aam-backup@example-project.iam.gserviceaccount.com"
	shPrivateKey = "-----BEGIN PRIVATE KEY-----\nMIIBVQIBADANBgkqhkiG9w0BAQEFAASC\n-----END PRIVATE KEY-----\n"
)

// shInputRe matches an <input> of the given name with the given value, in either attribute order.
func shInputRe(name, value string) *regexp.Regexp {
	n, v := regexp.QuoteMeta(name), regexp.QuoteMeta(value)
	// D-138: list fields are a <textarea> (spec s6.11); a single-line list value sits at its start.
	return regexp.MustCompile(`(?s)<input[^>]*name="` + n + `"[^>]*value="` + v + `"|<input[^>]*value="` + v + `"[^>]*name="` + n + `"|<textarea[^>]*name="` + n + `"[^>]*>\s*` + v + `\s*</textarea>|<select[^>]*name="` + n + `"[^>]*>(?:<option[^>]*>[^<]*</option>|<optgroup[^>]*>|</optgroup>)*?<option value="` + v + `" selected>`)
}

var (
	shPasswordInputRe = regexp.MustCompile(`(?i)<input[^>]*type="password"[^>]*>`)
	shNonEmptyValueRe = regexp.MustCompile(`value="[^"]+"`)
	shSetTextRe       = regexp.MustCompile(`(?i)>\s*set\s*<`)
	shNotSetTextRe    = regexp.MustCompile(`(?i)>\s*not set\s*<`)
)

// shE is the settings server over a real temp environment. cur is what ServerDeps.Config returns;
// SetConfig swaps it and counts the calls. restartN counts ServerDeps.Restart calls.
type shE struct {
	*hdE
	cur      *config.Config
	sets     int
	restartN int
}

// shEnv builds the server with routeTable(d) at clock now, with configTOML on disk, the secrets in
// secretValues already set, and admin_hash set (the server is set up). The runner is the fake of
// server_test.go: no settings route enqueues a run.
func shEnv(t *testing.T, configTOML string, now time.Time, secretValues map[string]string) *shE {
	t.Helper()
	return shEnvHook(t, configTOML, now, secretValues, nil)
}

// shEnvHook is shEnv with onSet, when not nil, called inside every SetConfig (R4-11 overlap test).
func shEnvHook(t *testing.T, configTOML string, now time.Time, secretValues map[string]string, onSet func()) *shE {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: now, ConfigTOML: configTOML})
	if err := env.Secrets.Create(); err != nil {
		t.Fatalf("secrets.Create: %v", err)
	}
	for name, v := range secretValues {
		if _, err := env.Secrets.Set(name, []byte(v)); err != nil {
			t.Fatalf("secrets.Set(%s): %v", name, err)
		}
	}
	key, err := env.Secrets.SessionKey()
	if err != nil {
		t.Fatalf("SessionKey: %v", err)
	}
	logger, logs := tlsLogger()
	e := &shE{cur: env.Config}
	d := ServerDeps{
		Paths:  env.Paths,
		Store:  env.DB,
		Config: func() *config.Config { return e.cur },
		SetConfig: func(c *config.Config) {
			if onSet != nil {
				onSet()
			}
			e.cur = c
			e.sets++
		},
		Secrets: env.Secrets,
		Runner:  &srvRunner{},
		Jobs:    sched.Jobs,
		Restart: func() error { e.restartN++; return nil },
		Now:     func() time.Time { return now },
		Log:     logger,
		Rand:    rand.Reader,
	}
	srv, err := newServer(d, routeTable(d))
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	e.hdE = &hdE{srvEnv: &srvEnv{env: env, srv: srv, key: key, logs: logs}, now: now}
	e.ready(t)
	return e
}

// shForm is the full editable form of cfg (17 s6.11 table). Every editable key is sent, so a save
// that changes one key changes only that key. FY keys are sent in fy mode only; the NAS keys only
// when the [nas] table exists. A checkbox is sent as "on" when true and not sent when false.
func shForm(c *config.Config) url.Values {
	v := url.Values{}
	put := func(k, s string) { v.Set(k, s) }
	box := func(k string, b bool) {
		if b {
			v.Set(k, "on")
		}
	}
	put("firm_name", c.FirmName)
	put("source.path", c.Source.Path)
	if c.Source.Mode == "fy" {
		put("fy.overlap_activate_on", shDate(c.FY.OverlapActivateOn))
		put("fy.old_year_deadline", shDate(c.FY.OldYearDeadline))
	}
	put("cloud.bucket", c.Cloud.Bucket)
	put("cloud.prefix", c.Cloud.Prefix)
	shSchedule(v, "cloud.schedule", c.Cloud.Schedule)
	put("cloud.max_hours", strconv.Itoa(c.Cloud.MaxHours))
	put("cloud.bwlimit", c.Cloud.BWLimit)
	if n := c.NAS; n != nil {
		put("nas.path", n.Path)
		put("nas.username", n.Username)
		shSchedule(v, "nas.schedule", n.Schedule)
		put("nas.max_hours", strconv.Itoa(n.MaxHours))
		put("nas.bwlimit", n.BWLimit)
		put("nas.versions_retention_days", strconv.Itoa(n.VersionsRetentionDays))
		box("nas.wol.enabled", n.WOL.Enabled)
		put("nas.wol.mac", n.WOL.MAC)
		put("nas.wol.broadcast", n.WOL.Broadcast)
		box("nas.shutdown_after_backup", n.ShutdownAfterBackup)
	}
	put("jobs.audit_max_hours", strconv.Itoa(c.Jobs.AuditMaxHours))
	box("jobs.weekly_report", c.Jobs.WeeklyReport)
	box("jobs.monthly_report", c.Jobs.MonthlyReport)
	put("notifications.smtp_host", c.Notifications.SMTPHost)
	put("notifications.smtp_port", strconv.Itoa(c.Notifications.SMTPPort))
	put("notifications.smtp_username", c.Notifications.SMTPUsername)
	put("notifications.sender", c.Notifications.Sender)
	put("notifications.alerts", strings.Join(c.Notifications.Alerts, "\n"))
	put("notifications.reports", strings.Join(c.Notifications.Reports, "\n"))
	put("notifications.healthcheck_url", c.Notifications.HealthcheckURL)
	put("notifications.time_limit_nights", strconv.Itoa(c.Notifications.TimeLimitNights))
	put("window.start", c.NightWindow.Start)
	put("window.end", c.NightWindow.End)
	put("network.proxy", c.Network.Proxy)
	put("dashboard.listen", c.Dashboard.Listen)
	put("dashboard.public_url", c.Dashboard.PublicURL)
	return v
}

// shWith returns a copy of base with the key/value pairs kv set.
func shWith(base url.Values, kv ...string) url.Values {
	out := url.Values{}
	for k, vs := range base {
		out[k] = append([]string(nil), vs...)
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out.Set(kv[i], kv[i+1])
	}
	return out
}

// shSave is the admin POST /settings with the form f.
func shSave(t *testing.T, e *shE, f url.Values) *httptest.ResponseRecorder {
	t.Helper()
	return hdDo(t, e.hdE, hdAdmin, http.MethodPost, "/settings", hdFormHdr, f.Encode())
}

// shFile is the config file on disk, byte for byte.
func shFile(t *testing.T, e *shE) []byte {
	t.Helper()
	b, err := os.ReadFile(e.env.Paths.Config())
	if err != nil {
		t.Fatalf("read config file: %v", err)
	}
	return b
}

// shLoad is the config file on disk, read back with the production loader.
func shLoad(t *testing.T, e *shE) *config.Config {
	t.Helper()
	c, err := config.Load(e.env.Paths.Config())
	if err != nil {
		t.Fatalf("config.Load of the saved file: %v", err)
	}
	return c
}

// shLogLine is the first log record with msg=<msg>, "" when there is none.
func shLogLine(e *shE, msg string) string {
	for _, line := range strings.Split(e.logs.String(), "\n") {
		if strings.Contains(line, "msg="+msg+" ") || strings.HasSuffix(line, "msg="+msg) {
			return line
		}
	}
	return ""
}

// shWantLoc checks a 303 and its exact Location.
func shWantLoc(t *testing.T, rec *httptest.ResponseRecorder, loc string) {
	t.Helper()
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != loc {
		t.Fatalf("answer = %d Location %q, want 303 %q; body starts %.200q",
			rec.Code, rec.Header().Get("Location"), loc, rec.Body.String())
	}
}

// shWantCode checks the status of an answer and shows the body start on failure.
func shWantCode(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("answer = %d, want %d; body starts %.200q", rec.Code, want, rec.Body.String())
	}
}

// shSetting reads one settings key ("" and false when absent).
func shSetting(t *testing.T, e *shE, key string) (string, bool) {
	t.Helper()
	v, ok, err := e.env.DB.GetSetting(context.Background(), key)
	if err != nil {
		t.Fatalf("GetSetting(%s): %v", key, err)
	}
	return v, ok
}

// shHash is a real argon2id hash of pw.
func shHash(t *testing.T, pw string) string {
	t.Helper()
	h, err := password.Hash(pw, rand.Reader)
	if err != nil {
		t.Fatalf("password.Hash: %v", err)
	}
	return h
}

// shAdminCookie is an admin cookie fresh at e.now whose fingerprint is the current password pair
// (hdCookie fixes the fingerprint to srvAdminHash, which the password tests change).
func shAdminCookie(t *testing.T, e *shE) *http.Cookie {
	t.Helper()
	admin, _ := shSetting(t, e, store.KeyAdminHash)
	viewer, _ := shSetting(t, e, store.KeyViewerHash)
	now := e.now.Unix()
	c := sessionClaims{Role: roleAdmin, Issued: now, AdminUnix: now, FP: password.Fingerprint(admin, viewer)}
	return &http.Cookie{Name: sessionCookieName, Value: encodeSession(e.key, c)}
}

// shDo sends a same-origin form request with cookie c.
func shDo(t *testing.T, e *shE, c *http.Cookie, method, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "https://"+srvHost+path, strings.NewReader(form.Encode()))
	if c != nil {
		req.AddCookie(c)
	}
	for k, v := range hdFormHdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	return rec
}

// shSecret is the admin POST /settings/secret with the urlencoded form f.
func shSecret(t *testing.T, e *shE, f url.Values) *httptest.ResponseRecorder {
	t.Helper()
	return hdDo(t, e.hdE, hdAdmin, http.MethodPost, "/settings/secret", hdFormHdr, f.Encode())
}

// shUpload is the admin POST /settings/secret as multipart/form-data: field name and file "file".
func shUpload(t *testing.T, e *shE, name string, file []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("name", name); err != nil {
		t.Fatalf("multipart name: %v", err)
	}
	fw, err := mw.CreateFormFile("file", "key.json")
	if err != nil {
		t.Fatalf("multipart file: %v", err)
	}
	if _, err := fw.Write(file); err != nil {
		t.Fatalf("multipart write: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("multipart close: %v", err)
	}
	hdr := map[string]string{"Sec-Fetch-Site": "same-origin", "Content-Type": mw.FormDataContentType()}
	return hdDo(t, e.hdE, hdAdmin, http.MethodPost, "/settings/secret", hdr, buf.String())
}

// shGCSKey is a service-account key JSON with the given fields.
func shGCSKey(t *testing.T, typ, email, privateKey string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]string{"type": typ, "client_email": email, "private_key": privateKey})
	if err != nil {
		t.Fatalf("json: %v", err)
	}
	return b
}

// shPassword is the admin POST /settings/password with the form f. The cookie is built from the
// current password pair, so the request passes the gate after a viewer password is set.
func shPassword(t *testing.T, e *shE, f url.Values) *httptest.ResponseRecorder {
	t.Helper()
	return shDo(t, e, shAdminCookie(t, e), http.MethodPost, "/settings/password", f)
}

// shWantNoSecretEcho checks that none of the given values is in the answer or in the log.
func shWantNoSecretEcho(t *testing.T, e *shE, rec *httptest.ResponseRecorder, values ...string) {
	t.Helper()
	for _, v := range values {
		if v == "" {
			continue
		}
		if strings.Contains(rec.Body.String(), v) {
			t.Errorf("the answer shows the secret value %q", v)
		}
		if strings.Contains(e.logs.String(), v) {
			t.Errorf("the log shows the secret value %q", v)
		}
	}
}

// shHeartbeat writes run\heartbeat with the "at" of at (the JSON of 17 s6.14).
func shHeartbeat(t *testing.T, e *hdE, at time.Time) string {
	t.Helper()
	p := e.env.Paths.Heartbeat()
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatalf("mkdir run: %v", err)
	}
	if err := os.WriteFile(p, []byte(fmt.Sprintf(`{"at":%q}`, buildinfo.TS(at))), 0o600); err != nil {
		t.Fatalf("write heartbeat: %v", err)
	}
	return p
}

// ---- SET-701: GET /settings -------------------------------------------------

// SET-701 (spec s13.7 WEB-701): the admin page shows one input per editable key with its current
// value; the secret inputs are empty password fields; "set" or "not set" stands for each secret;
// the page has no refresh tag; the NAS note is shown.
func TestSET701_SettingsGET(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := shEnv(t, cfg, srvNow, map[string]string{secrets.NameSMTPPassword: shSMTPStored})
	rec := hdDo(t, e.hdE, hdAdmin, http.MethodGet, "/settings", nil, "")
	shWantCode(t, rec, http.StatusOK)
	body := rec.Body.String()

	// Every editable key of the table is a named input, with its current value where it has one.
	cur := shLoad(t, e)
	for name, value := range shForm(cur) {
		if !strings.Contains(body, `name="`+name+`"`) {
			t.Errorf("no input named %q on the page", name)
		}
		want := value[0]
		if strings.HasPrefix(name, "fy.") { // a calendar shows the next occurrence of the stored month and day
			want = calendarValue(want[len("2027-"):], srvNow.In(buildinfo.IST()))
		}
		if len(value) == 1 && want != "" && want != "on" && !shInputRe(name, want).MatchString(body) {
			t.Errorf("input %q does not hold its current value %q", name, want)
		}
	}

	// Secrets: password inputs are empty; the stored smtp password is never shown.
	if n := len(shPasswordInputRe.FindAllString(body, -1)); n < 2 {
		t.Errorf("%d password inputs for the secrets, want at least 2 (smtp, nas)", n)
	}
	for _, in := range shPasswordInputRe.FindAllString(body, -1) {
		if shNonEmptyValueRe.MatchString(in) {
			t.Errorf("secret input carries a value: %s", in)
		}
	}
	if strings.Contains(body, shSMTPStored) {
		t.Errorf("the stored smtp password is on the page")
	}
	// smtp is set; the NAS password and the GCS key are not.
	if !shSetTextRe.MatchString(body) {
		t.Errorf(`no "set" text for the stored smtp password`)
	}
	if n := len(shNotSetTextRe.FindAllString(body, -1)); n != 2 {
		t.Errorf(`%d "not set" texts, want 2 (nas_password, gcs_key_json)`, n)
	}

	// No refresh tag on the settings page (17 s6.11, WEB-227).
	if got := hstRefreshContents(body); len(got) != 0 {
		t.Errorf("refresh tags %v, want none", got)
	}
	// The NAS table is shown read-only with the installer note (17 s6.11).
	if !strings.Contains(body, "To add or remove the NAS backup, or to change the backup mode, run the AAM Backup installer again.") {
		t.Errorf("the installer note for the NAS table is missing")
	}
}

// ---- SET-702..704, 707, 709..711: POST /settings -----------------------------

// SET-702 (spec s13.7 WEB-702): a hot key change is saved to config.toml, SetConfig gets the new
// config, db_restored_from is cleared, the answer is 303 done=saved, and the INFO line names the
// changed key without its value.
func TestSET702_SaveHotKey(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	if err := e.env.DB.SetSetting(context.Background(), store.KeyDBRestoredFrom, "backup-2026-11-01.db"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	rec := shSave(t, e, shWith(shForm(e.cur), "cloud.max_hours", "7"))
	shWantLoc(t, rec, "/settings?done=saved")

	if got := shLoad(t, e).Cloud.MaxHours; got != 7 {
		t.Errorf("saved cloud.max_hours = %d, want 7", got)
	}
	if e.sets != 1 || e.cur.Cloud.MaxHours != 7 {
		t.Errorf("SetConfig calls %d, live cloud.max_hours %d; want 1 call with 7", e.sets, e.cur.Cloud.MaxHours)
	}
	if v, _ := shSetting(t, e, store.KeyDBRestoredFrom); v != "" {
		t.Errorf("db_restored_from = %q after a config save, want empty", v)
	}
	line := shLogLine(e, "config_saved")
	if line == "" {
		t.Fatalf("no msg=config_saved record")
	}
	if !strings.Contains(line, "cloud.max_hours") || !strings.Contains(line, "level=INFO") {
		t.Errorf("config_saved line %q lacks the INFO level or the key name", line)
	}
}

// SET-703 (spec s13.7 WEB-703): the same values answer 303 done=nochange; the file and the live
// config are not touched and nothing is logged as saved.
func TestSET703_NoChange(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	before := shFile(t, e)
	rec := shSave(t, e, shForm(e.cur))
	shWantLoc(t, rec, "/settings?done=nochange")
	if !bytes.Equal(before, shFile(t, e)) {
		t.Errorf("config file changed on a no-change save")
	}
	if e.sets != 0 {
		t.Errorf("SetConfig called %d times, want 0", e.sets)
	}
	if shLogLine(e, "config_saved") != "" {
		t.Errorf("config_saved logged on a no-change save")
	}
}

// SET-704 (spec s13.7 WEB-704): cloud.max_hours=24 answers 422, shows the submitted 24 in its
// input and the Problem text of config.Validate; nothing is saved.
func TestSET704_ValidationError(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	before := shFile(t, e)

	bad := shLoad(t, e)
	bad.Cloud.MaxHours = 24
	var want string
	for _, p := range config.Validate(bad, config.DefaultEnv()) {
		if p.Key == "cloud.max_hours" && p.Severity == config.SevError {
			want = settingsFieldWords(p.Key, p.Msg) // the field label, not the raw key (UI-L6)
		}
	}
	if want == "" {
		t.Fatalf("config.Validate gives no error for cloud.max_hours=24; the fixture is wrong")
	}

	rec := shSave(t, e, shWith(shForm(e.cur), "cloud.max_hours", "24"))
	shWantCode(t, rec, http.StatusUnprocessableEntity)
	if !strings.Contains(rec.Body.String(), want) {
		t.Errorf("answer lacks the Problem text %q", want)
	}
	if !shInputRe("cloud.max_hours", "24").MatchString(rec.Body.String()) {
		t.Errorf("the re-rendered form does not show the submitted 24")
	}
	if !bytes.Equal(before, shFile(t, e)) {
		t.Errorf("config file changed on a 422")
	}
	if e.sets != 0 || e.cur.Cloud.MaxHours != 6 {
		t.Errorf("SetConfig calls %d, live max_hours %d; want none and 6", e.sets, e.cur.Cloud.MaxHours)
	}
}

// SET-707 (spec s13.7 WEB-707): a key that is not risky is saved while a backup is RUNNING.
func TestSET707_NonRiskyWhileRunning(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	hstAddRun(t, e.env, hstRun{Status: string(status.Running), Started: srvNow.Add(-time.Hour)})
	rec := shSave(t, e, shWith(shForm(e.cur), "firm_name", "Renamed Firm"))
	shWantLoc(t, rec, "/settings?done=saved")
	if got := shLoad(t, e).FirmName; got != "Renamed Firm" {
		t.Errorf("saved firm_name = %q, want %q", got, "Renamed Firm")
	}
}

// A saved SMTP port outside the 587/465 pick list (legal: 1-65535) must not block every save. The page
// posts the saved port back; changing only firm_name saves and keeps the port.
func TestSET707b_CustomSMTPPortKept(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	cfg = strings.Replace(cfg, "smtp_port = 587", "smtp_port = 2525", 1)
	e := shEnv(t, cfg, srvNow, nil)
	page := hdDo(t, e.hdE, hdAdmin, http.MethodGet, "/settings", nil, "").Body.String()
	if !regexp.MustCompile(`<option value="2525"[^>]*selected`).MatchString(page) {
		t.Errorf("GET /settings has no selected 2525 option for notifications.smtp_port")
	}
	rec := shSave(t, e, shWith(shForm(e.cur), "firm_name", "Renamed Firm"))
	shWantLoc(t, rec, "/settings?done=saved")
	got := shLoad(t, e)
	if got.FirmName != "Renamed Firm" || got.Notifications.SMTPPort != 2525 {
		t.Errorf("saved firm_name %q smtp_port %d, want Renamed Firm and 2525", got.FirmName, got.Notifications.SMTPPort)
	}
}

// SET-709 (spec s13.7 WEB-709): source.mode is not editable on the web. A submitted value is ignored
// and logged at WARN; the mode stays "fy". The other change of the same form is saved.
func TestSET709_NonEditableIgnored(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	rec := shSave(t, e, shWith(shForm(e.cur), "source.mode", "whole_drive", "firm_name", "Renamed Firm"))
	shWantLoc(t, rec, "/settings?done=saved")
	saved := shLoad(t, e)
	if saved.Source.Mode != "fy" {
		t.Errorf("source.mode = %q after a web save, want fy", saved.Source.Mode)
	}
	if saved.FirmName != "Renamed Firm" {
		t.Errorf("firm_name = %q, want the other change saved", saved.FirmName)
	}
	warn := false
	for _, line := range strings.Split(e.logs.String(), "\n") {
		if strings.Contains(line, "level=WARN") && strings.Contains(line, "source.mode") {
			warn = true
		}
	}
	if !warn {
		t.Errorf("no WARN record names source.mode")
	}
}

// SET-710 (spec s13.7 WEB-710): dashboard.listen is a restart key. The save answers
// 303 done=restart_needed and does not call Restart.
func TestSET710_RestartKey(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	rec := shSave(t, e, shWith(shForm(e.cur), "dashboard.listen", "0.0.0.0:9443"))
	shWantLoc(t, rec, "/settings?done=restart_needed")
	if got := shLoad(t, e).Dashboard.Listen; got != "0.0.0.0:9443" {
		t.Errorf("saved dashboard.listen = %q, want 0.0.0.0:9443", got)
	}
	if e.restartN != 0 {
		t.Errorf("Restart called %d times by a save, want 0", e.restartN)
	}
}

// SET-711 (spec s13.7 WEB-711): a failed write answers 500 with the save message; SetConfig is not
// called and the file is unchanged. The failure is real: a directory at config.toml.tmp.
func TestSET711_SaveFailure(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	before := shFile(t, e)
	if err := os.Mkdir(e.env.Paths.Config()+".tmp", 0o750); err != nil {
		t.Fatalf("mkdir tmp blocker: %v", err)
	}
	rec := shSave(t, e, shWith(shForm(e.cur), "cloud.max_hours", "7"))
	shWantCode(t, rec, http.StatusInternalServerError)
	if !strings.Contains(rec.Body.String(), "AAM Backup could not save the settings file") {
		t.Errorf("500 page lacks the save message")
	}
	if e.sets != 0 {
		t.Errorf("SetConfig called %d times after a failed save, want 0", e.sets)
	}
	if !bytes.Equal(before, shFile(t, e)) {
		t.Errorf("config file changed after a failed save")
	}
}

// ---- SET-212/213: the gate on the real handlers -------------------------------

// SET-212 / SET-213 (spec s13.7 WEB-212, WEB-213 with the real handlers): no session goes to the
// login page, a viewer is refused, a stale admin is sent to reauth; a refused POST saves nothing.
func TestSET212_213_SettingsGate(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	before := shFile(t, e)

	t.Run("GET none and viewer and stale", func(t *testing.T) {
		srvCheckCell(t, hdDo(t, e.hdE, hdNone, http.MethodGet, "/settings", nil, ""), srvLoginGET("/settings"), "GET", "/settings")
		srvCheckCell(t, hdDo(t, e.hdE, hdViewer, http.MethodGet, "/settings", nil, ""), srvForbidden, "GET", "/settings")
		srvCheckCell(t, hdDo(t, e.hdE, hdStale, http.MethodGet, "/settings", nil, ""), srvReauth, "GET", "/settings")
	})
	t.Run("POST viewer and stale save nothing", func(t *testing.T) {
		f := shWith(shForm(e.cur), "firm_name", "Gate Firm")
		srvCheckCell(t, hdDo(t, e.hdE, hdViewer, http.MethodPost, "/settings", hdFormHdr, f.Encode()), srvForbidden, "POST", "/settings")
		srvCheckCell(t, hdDo(t, e.hdE, hdStale, http.MethodPost, "/settings", hdFormHdr, f.Encode()), srvReauth, "POST", "/settings")
		rec := hdDo(t, e.hdE, hdNone, http.MethodPost, "/settings", hdFormHdr, f.Encode())
		if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/login") {
			t.Errorf("no session: answer %d Location %q, want 303 to /login", rec.Code, rec.Header().Get("Location"))
		}
	})
	if !bytes.Equal(before, shFile(t, e)) || e.sets != 0 {
		t.Errorf("a refused POST saved the settings (sets %d)", e.sets)
	}
}

// ---- SET-716..718: POST /settings/password ------------------------------------

// SET-716 (spec s13.7 WEB-716): an admin password change stores a hash that verifies the new
// password, answers 303 /login?done=password_changed and clears aam_s. The old cookie is refused.
func TestSET716_PasswordChangeAdmin(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	rec := shPassword(t, e, url.Values{"which": {"admin"}, "new": {shAdminPW}, "confirm": {shAdminPW}})
	shWantLoc(t, rec, "/login?done=password_changed")

	cleared := false
	for _, c := range rec.Header().Values("Set-Cookie") {
		if strings.HasPrefix(c, sessionCookieName+"=") && strings.Contains(c, "Max-Age=0") {
			cleared = true
		}
	}
	if !cleared {
		t.Errorf("the answer does not clear %s (Set-Cookie %v)", sessionCookieName, rec.Header().Values("Set-Cookie"))
	}
	h, ok := shSetting(t, e, store.KeyAdminHash)
	if !ok || h == srvAdminHash {
		t.Fatalf("admin_hash not changed (ok %v)", ok)
	}
	if okv, err := password.Verify(h, shAdminPW); err != nil || !okv {
		t.Errorf("new admin_hash does not verify the new password (%v, %v)", okv, err)
	}
	// The fingerprint changed: the old cookie no longer gets in (17 s6.4 step 3).
	old := hdDo(t, e.hdE, hdAdmin, http.MethodGet, "/settings", nil, "")
	if old.Code != http.StatusSeeOther || !strings.HasPrefix(old.Header().Get("Location"), "/login") {
		t.Errorf("old cookie after a password change: answer %d Location %q, want 303 to /login",
			old.Code, old.Header().Get("Location"))
	}
}

// SET-717 (spec s13.7 WEB-717): a mismatch, a short password and a password equal to the other
// role's answer 422 with the spec text; the stored hash does not change.
func TestSET717_PasswordRefused(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)

	t.Run("mismatch", func(t *testing.T) {
		e := shEnv(t, cfg, srvNow, nil)
		rec := shPassword(t, e, url.Values{"which": {"admin"}, "new": {shAdminPW}, "confirm": {shAdminPW + "x"}})
		shWantCode(t, rec, http.StatusUnprocessableEntity)
		if !strings.Contains(rec.Body.String(), "The two passwords are not the same.") {
			t.Errorf("mismatch text missing")
		}
		if h, _ := shSetting(t, e, store.KeyAdminHash); h != srvAdminHash {
			t.Errorf("admin_hash changed on a refused password")
		}
	})
	t.Run("too short", func(t *testing.T) {
		e := shEnv(t, cfg, srvNow, nil)
		short := "short"
		want := password.CheckNew(short)
		if want == nil {
			t.Fatalf("CheckNew accepts %q; the fixture is wrong", short)
		}
		rec := shPassword(t, e, url.Values{"which": {"admin"}, "new": {short}, "confirm": {short}})
		shWantCode(t, rec, http.StatusUnprocessableEntity)
		if !strings.Contains(rec.Body.String(), want.Error()) {
			t.Errorf("answer lacks the CheckNew text %q", want.Error())
		}
		if h, _ := shSetting(t, e, store.KeyAdminHash); h != srvAdminHash {
			t.Errorf("admin_hash changed on a refused password")
		}
	})
	t.Run("equal to the viewer password", func(t *testing.T) {
		e := shEnv(t, cfg, srvNow, nil)
		if err := e.env.DB.SetSetting(context.Background(), store.KeyViewerHash, shHash(t, shViewerPW)); err != nil {
			t.Fatalf("SetSetting viewer: %v", err)
		}
		rec := shPassword(t, e, url.Values{"which": {"admin"}, "new": {shViewerPW}, "confirm": {shViewerPW}})
		shWantCode(t, rec, http.StatusUnprocessableEntity)
		if !strings.Contains(rec.Body.String(), "The admin password and the viewer password must be different.") {
			t.Errorf("equal-to-viewer text missing")
		}
		if h, _ := shSetting(t, e, store.KeyAdminHash); h != srvAdminHash {
			t.Errorf("admin_hash changed on a refused password")
		}
	})
	t.Run("viewer equal to the admin password", func(t *testing.T) {
		e := shEnv(t, cfg, srvNow, nil)
		adminHash := shHash(t, shAdminPW)
		e.setSetting(t, store.KeyAdminHash, adminHash)
		c := shAdminCookie(t, e)
		rec := shDo(t, e, c, http.MethodPost, "/settings/password",
			url.Values{"which": {"viewer"}, "new": {shAdminPW}, "confirm": {shAdminPW}})
		shWantCode(t, rec, http.StatusUnprocessableEntity)
		if !strings.Contains(rec.Body.String(), "The admin password and the viewer password must be different.") {
			t.Errorf("equal-to-admin text missing")
		}
		if h, _ := shSetting(t, e, store.KeyViewerHash); h != "" {
			t.Errorf("viewer_hash set on a refused password")
		}
	})
}

// SET-718 (spec s13.7 WEB-718): clearing the viewer password stores an empty hash and signs everyone out;
// clearing the admin password is 400, as is an unknown role.
func TestSET718_PasswordClear(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	if err := e.env.DB.SetSetting(context.Background(), store.KeyViewerHash, shHash(t, shViewerPW)); err != nil {
		t.Fatalf("SetSetting viewer: %v", err)
	}
	rec := shPassword(t, e, url.Values{"which": {"viewer"}, "clear": {"true"}})
	shWantLoc(t, rec, "/login?done=password_changed")
	if h, _ := shSetting(t, e, store.KeyViewerHash); h != "" {
		t.Errorf("viewer_hash = %q after clear, want empty", h)
	}

	before, _ := shSetting(t, e, store.KeyAdminHash)
	for _, f := range []url.Values{
		{"which": {"admin"}, "clear": {"true"}},
		{"which": {"root"}, "new": {shAdminPW}, "confirm": {shAdminPW}},
		{"new": {shAdminPW}, "confirm": {shAdminPW}},
	} {
		shWantCode(t, shPassword(t, e, f), http.StatusBadRequest)
	}
	if h, _ := shSetting(t, e, store.KeyAdminHash); h != before {
		t.Errorf("admin_hash changed by a refused clear")
	}
}

// ---- WEB-801..804: secrets and the Gmail app password ---------------------------

// WEB-801 (spec s13.7 WEB-712): the smtp password is saved with the spaces removed, and neither the
// answer nor the log shows it. The INFO secret_set line names the secret only.
func TestWEB801_SecretSMTPPassword(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	rec := shSecret(t, e, url.Values{"name": {secrets.NameSMTPPassword}, "value": {"abcd efgh ijkl mnop"}})
	if rec.Code != http.StatusOK && rec.Code != http.StatusSeeOther {
		t.Fatalf("answer = %d, want 200 or 303; body starts %.200q", rec.Code, rec.Body.String())
	}
	if rec.Code == http.StatusOK && !strings.Contains(rec.Body.String(), "AAM Backup saved the password. The next email uses it") {
		t.Errorf("200 answer lacks the H14 saved text")
	}
	got, err := e.env.Secrets.Get(secrets.NameSMTPPassword)
	if err != nil {
		t.Fatalf("Secrets.Get: %v", err)
	}
	if got != shSMTPStored {
		t.Errorf("stored smtp_password = %q, want %q (spaces removed)", got, shSMTPStored)
	}
	shWantNoSecretEcho(t, e, rec, "abcd efgh ijkl mnop", shSMTPStored)
	line := shLogLine(e, "secret_set")
	if line == "" || !strings.Contains(line, "name="+secrets.NameSMTPPassword) {
		t.Errorf("secret_set record %q does not name %s", line, secrets.NameSMTPPassword)
	}
}

// WEB-802 (spec s13.7 WEB-713 and the nas_password rules of s6.11): a smtp password that is blank
// after the strip answers 422 and the stored value stays; a nas password that is empty or holds a
// control character answers 422; a valid nas password is stored without trimming.
func TestWEB802_SecretValidation(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)

	t.Run("smtp blank after strip", func(t *testing.T) {
		e := shEnv(t, cfg, srvNow, map[string]string{secrets.NameSMTPPassword: shSMTPStored})
		rec := shSecret(t, e, url.Values{"name": {secrets.NameSMTPPassword}, "value": {"   "}})
		shWantCode(t, rec, http.StatusUnprocessableEntity)
		if got, _ := e.env.Secrets.Get(secrets.NameSMTPPassword); got != shSMTPStored {
			t.Errorf("stored smtp_password changed to %q on a refused save", got)
		}
	})
	t.Run("nas empty and control character", func(t *testing.T) {
		e := shEnv(t, cfg, srvNow, nil)
		for _, v := range []string{"", "tab\there"} {
			rec := shSecret(t, e, url.Values{"name": {secrets.NameNASPassword}, "value": {v}})
			shWantCode(t, rec, http.StatusUnprocessableEntity)
			shWantNoSecretEcho(t, e, rec, v)
		}
		if ok, _ := e.env.Secrets.IsSet(secrets.NameNASPassword); ok {
			t.Errorf("nas_password set after refused values")
		}
	})
	t.Run("nas valid value is not trimmed", func(t *testing.T) {
		e := shEnv(t, cfg, srvNow, nil)
		rec := shSecret(t, e, url.Values{"name": {secrets.NameNASPassword}, "value": {"  keep spaces "}})
		if rec.Code != http.StatusOK && rec.Code != http.StatusSeeOther {
			t.Fatalf("answer = %d, want 200 or 303", rec.Code)
		}
		if got, _ := e.env.Secrets.Get(secrets.NameNASPassword); got != "  keep spaces " {
			t.Errorf("stored nas_password = %q, want the value untrimmed", got)
		}
	})
}

// WEB-803 (spec s13.7 WEB-714): the GCS key is uploaded as a file. A valid service-account key is
// stored and the answer names client_email; a bad JSON, a key of another type and a key without a
// private key answer 422 and store nothing. The key text is never shown.
func TestWEB803_SecretGCSKey(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)

	t.Run("valid key stored", func(t *testing.T) {
		e := shEnv(t, cfg, srvNow, nil)
		key := shGCSKey(t, "service_account", shGCSEmail, shPrivateKey)
		rec := shUpload(t, e, secrets.NameGCSKeyJSON, key)
		if rec.Code != http.StatusOK && rec.Code != http.StatusSeeOther {
			t.Fatalf("answer = %d, want 200 or 303; body starts %.200q", rec.Code, rec.Body.String())
		}
		if rec.Code == http.StatusOK && !strings.Contains(rec.Body.String(), "AAM Backup saved the key for "+shGCSEmail) {
			t.Errorf("200 answer lacks %q", "AAM Backup saved the key for "+shGCSEmail)
		}
		got, err := e.env.Secrets.Get(secrets.NameGCSKeyJSON)
		if err != nil || !strings.Contains(got, shGCSEmail) {
			t.Errorf("stored gcs_key_json does not hold the key (err %v)", err)
		}
		shWantNoSecretEcho(t, e, rec, shPrivateKey)
	})
	t.Run("invalid keys refused", func(t *testing.T) {
		bad := map[string][]byte{
			"not json":        []byte("{not json"),
			"other type":      shGCSKey(t, "authorized_user", shGCSEmail, shPrivateKey),
			"no private key":  shGCSKey(t, "service_account", shGCSEmail, "not a pem"),
			"no client email": shGCSKey(t, "service_account", "", shPrivateKey),
		}
		for name, file := range bad {
			e := shEnv(t, cfg, srvNow, nil)
			rec := shUpload(t, e, secrets.NameGCSKeyJSON, file)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Errorf("%s: answer = %d, want 422", name, rec.Code)
			}
			shWantNoSecretEcho(t, e, rec, shPrivateKey)
			if ok, _ := e.env.Secrets.IsSet(secrets.NameGCSKeyJSON); ok {
				t.Errorf("%s: gcs_key_json stored after a refused key", name)
			}
		}
	})
}

// WEB-804 (spec s13.7 WEB-715): a name that is not a settings secret answers 400 and changes
// nothing. session_key is never settable on the web (only aam set-secret --rotate-session-key).
func TestWEB804_SecretBadName(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	before := append([]byte(nil), e.key...)
	for _, name := range []string{"session_key", "", "bogus"} {
		rec := shSecret(t, e, url.Values{"name": {name}, "value": {"0123456789abcdef"}})
		shWantCode(t, rec, http.StatusBadRequest)
	}
	after, err := e.env.Secrets.SessionKey()
	if err != nil {
		t.Fatalf("SessionKey: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("session key changed by a settings secret save")
	}
}

// ---- WEB-851..856: GET /health ---------------------------------------------------
// Spec rows of the same numbers (s13.7). The handler is h_health.go; the public route needs no
// session and is answered before setup and when the database is down.

// WEB-851 (spec row WEB-851): a heartbeat 10 s old and a working database answer 200 with the exact
// JSON of 17 s6.14.
func TestWEB851_HealthOK(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	shHeartbeat(t, e, srvNow.Add(-10*time.Second))
	rec := hdDo(t, e, hdNone, http.MethodGet, "/health", nil, "")
	shWantCode(t, rec, http.StatusOK)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"service":"ok","heartbeat_age_s":10,"db":"ok"}` {
		t.Errorf("body = %s", got)
	}
}

// WEB-852 (spec row WEB-852): the heartbeat boundary is 300 s: 299 s is healthy (200), 300 s is not (503).
func TestWEB852_HealthBoundary(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	shHeartbeat(t, e, srvNow.Add(-299*time.Second))
	shWantCode(t, hdDo(t, e, hdNone, http.MethodGet, "/health", nil, ""), http.StatusOK)
	shHeartbeat(t, e, srvNow.Add(-300*time.Second))
	shWantCode(t, hdDo(t, e, hdNone, http.MethodGet, "/health", nil, ""), http.StatusServiceUnavailable)
}

// WEB-853 (spec row WEB-853): a heartbeat file that is not JSON is aged by its mtime (20 s), and the
// answer is 200.
func TestWEB853_HealthBrokenJSON(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	p := shHeartbeat(t, e, srvNow)
	if err := os.WriteFile(p, []byte("not json"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	mt := srvNow.Add(-20 * time.Second)
	if err := os.Chtimes(p, mt, mt); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
	rec := hdDo(t, e, hdNone, http.MethodGet, "/health", nil, "")
	shWantCode(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"heartbeat_age_s":20`) {
		t.Errorf("body %q does not age the heartbeat by its mtime (20 s)", rec.Body.String())
	}
}

// WEB-854 (spec row WEB-854): no heartbeat file answers 503 with heartbeat_age_s -1.
func TestWEB854_HealthNoHeartbeat(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	rec := hdDo(t, e, hdNone, http.MethodGet, "/health", nil, "")
	shWantCode(t, rec, http.StatusServiceUnavailable)
	if !strings.Contains(rec.Body.String(), `"heartbeat_age_s":-1`) {
		t.Errorf("body %q lacks heartbeat_age_s -1", rec.Body.String())
	}
}

// WEB-855 (spec row WEB-855): a database that does not answer a ping gives db "error" and 503.
func TestWEB855_HealthDBError(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	shHeartbeat(t, e, srvNow.Add(-10*time.Second))
	if err := e.env.DB.Close(); err != nil {
		t.Fatalf("DB.Close: %v", err)
	}
	rec := hdDo(t, e, hdNone, http.MethodGet, "/health", nil, "")
	shWantCode(t, rec, http.StatusServiceUnavailable)
	if !strings.Contains(rec.Body.String(), `"db":"error"`) {
		t.Errorf("body %q lacks db error", rec.Body.String())
	}
}

// WEB-856 (spec row WEB-856): with no admin password the health answer is still the JSON of
// /health, never the not-set-up page; the other pages answer 503 (the gate).
func TestWEB856_HealthNotSetUp(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	e.setSetting(t, store.KeyAdminHash, "")
	shHeartbeat(t, e, srvNow.Add(-10*time.Second))
	rec := hdDo(t, e, hdNone, http.MethodGet, "/health", nil, "")
	if rec.Code != http.StatusOK && rec.Code != http.StatusServiceUnavailable {
		t.Errorf("health answer = %d, want 200 or 503", rec.Code)
	}
	if !strings.HasPrefix(strings.TrimSpace(rec.Body.String()), "{") || !strings.Contains(rec.Body.String(), `"service":"ok"`) {
		t.Errorf("health body %q is not the health JSON", rec.Body.String())
	}
	shWantCode(t, hdDo(t, e, hdNone, http.MethodGet, "/status", nil, ""), http.StatusServiceUnavailable)
}

// ---- WEB-861..865: runs list and run detail --------------------------------------
// Spec rows of the same numbers (s13.7). The handlers are h_runs.go.

// WEB-861 (spec row WEB-861): target=nas lists only nas rows, at most RunsListLimit (200); an unknown
// target answers 400.
func TestWEB861_RunsFilter(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := shEnv(t, cfg, srvNow, nil)
	nasIDs := map[int64]bool{}
	for i := 0; i < RunsListLimit+1; i++ {
		id := hstAddRun(t, e.env, hstRun{Target: "nas", Status: string(status.Success), Started: srvNow.Add(-time.Duration(i+2) * time.Minute)})
		nasIDs[id] = true
	}
	cloudID := hstAddRun(t, e.env, hstRun{Target: "cloud", Status: string(status.Success), Started: srvNow.Add(-time.Hour)})

	rec := hstGet(t, e.srvEnv, "/runs?target=nas")
	hstWantCode(t, rec, "/runs?target=nas", http.StatusOK)
	ids := hstRunLinks(rec.Body.String())
	if len(ids) == 0 || len(ids) > RunsListLimit {
		t.Errorf("%d nas rows listed, want 1..%d", len(ids), RunsListLimit)
	}
	for _, id := range ids {
		if !nasIDs[id] {
			t.Errorf("row %d is listed under target=nas but is not a nas row", id)
		}
	}
	for _, id := range ids {
		if id == cloudID {
			t.Errorf("cloud row %d listed under target=nas", id)
		}
	}
	hstWantCode(t, hstGet(t, e.srvEnv, "/runs?target=bad"), "/runs?target=bad", http.StatusBadRequest)
}

// WEB-862 (spec row WEB-862): a run row with a fault, a plan and locked paths shows the row, its
// verdict, the locked paths and the four parts of the fault block (title, what, risk, steps).
func TestWEB862_RunDetail(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := shEnv(t, cfg, srvNow, nil)
	const code = "AAM-DST-07"
	detail := `{"verdicts":[{"guard":"G3","verdict":"BLOCK","code":"` + code + `"}],` +
		`"plan":{"raw":1234,"moves":567,"real":8189,"allowance":4545,"already_deleted":6006,"max_delete":7777},` +
		`"deletes_held":9317,"locked_count":2,"locked_paths":["Ledger 2026.xlsx","Cash Book.xls"]}`
	id := hstAddRun(t, e.env, hstRun{Status: string(status.Blocked), Reason: "g1", Fault: code, Detail: detail, Started: srvNow.Add(-3 * time.Hour)})

	rec := hstGet(t, e.srvEnv, "/runs/"+strconv.FormatInt(id, 10))
	hstWantCode(t, rec, "/runs/"+strconv.FormatInt(id, 10), http.StatusOK)
	body := rec.Body.String()
	f := faults.Render(code, nil)
	for _, want := range append([]string{f.Title, f.What, f.Risk, "Ledger 2026.xlsx", "Cash Book.xls"}, f.Steps...) {
		if want != "" && !strings.Contains(body, want) {
			t.Errorf("run detail lacks %q", want)
		}
	}
}

// WEB-863 (spec row WEB-863): an id that is not a row id (0, -1, abc, 20 digits, no id) answers 404.
func TestWEB863_RunIDInvalid(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := shEnv(t, cfg, srvNow, nil)
	id := hstAddRun(t, e.env, hstRun{Status: string(status.Success), Started: srvNow.Add(-3 * time.Hour)})
	hstWantCode(t, hstGet(t, e.srvEnv, "/runs/"+strconv.FormatInt(id, 10)), "/runs/id", http.StatusOK)
	for _, p := range []string{"/runs/0", "/runs/-1", "/runs/abc", "/runs/12345678901234567890", "/runs/"} {
		hstWantCode(t, hstGet(t, e.srvEnv, p), p, http.StatusNotFound)
	}
}

// WEB-864 (spec row WEB-864): a detail_json that does not parse shows "AAM could not read the details of this run." and the
// rest of the page (the run's status) still renders.
func TestWEB864_DetailUnreadable(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := shEnv(t, cfg, srvNow, nil)
	id := hstAddRun(t, e.env, hstRun{Status: string(status.Success), Started: srvNow.Add(-3 * time.Hour)})
	hstSQL(t, e.env, "UPDATE runs SET detail_json = ? WHERE id = ?", "{not json", id)
	rec := hstGet(t, e.srvEnv, "/runs/"+strconv.FormatInt(id, 10))
	hstWantCode(t, rec, "/runs/id", http.StatusOK)
	body := rec.Body.String()
	if !strings.Contains(body, "AAM Backup could not read the details of this backup.") {
		t.Errorf("page lacks %q", "AAM Backup could not read the details of this backup.")
	}
	if !strings.Contains(body, `href="/status"`) {
		t.Errorf("the rest of the page (the navigation) is missing")
	}
}

// WEB-865 (spec row WEB-865): a scheduled run that started more than CatchupThreshold (5 min) after
// its schedule shows the catch-up note; 5 min exactly does not, and a manual run never does.
func TestWEB865_CatchupNote(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := shEnv(t, cfg, srvNow, nil)
	sched := srvNow.Add(-3 * time.Hour)
	late := hstAddRun(t, e.env, hstRun{Status: string(status.Success), Sched: sched, Started: sched.Add(6 * time.Minute)})
	edge := hstAddRun(t, e.env, hstRun{Status: string(status.Success), Sched: sched.Add(-time.Hour), Started: sched.Add(-time.Hour).Add(5 * time.Minute)})
	manual := hstAddRun(t, e.env, hstRun{Status: string(status.Success), Trigger: "manual", Sched: sched.Add(-2 * time.Hour), Started: sched.Add(-2 * time.Hour).Add(6 * time.Minute)})

	const note = "catch-up"
	for _, c := range []struct {
		id   int64
		want bool
	}{{late, true}, {edge, false}, {manual, false}} {
		p := "/runs/" + strconv.FormatInt(c.id, 10)
		body := strings.ToLower(hstGet(t, e.srvEnv, p).Body.String())
		if got := strings.Contains(body, note); got != c.want {
			t.Errorf("%s: catch-up note present = %v, want %v", p, got, c.want)
		}
	}
}

// shDate is a calendar control's value for a stored month and day: the year is any year, the server keeps
// month and day only (2.1, B3).
func shDate(m config.MMDD) string { return "2027-" + m.String() }

// shSchedule puts the three controls of a schedule (key.kind, key.day, key.time) for the stored text spec.
func shSchedule(v url.Values, key, spec string) {
	kind, day, tm := splitSchedule(spec)
	v.Set(key+".kind", kind)
	v.Set(key+".day", day)
	v.Set(key+".time", tm)
}

// shWithSchedule returns a copy of base with the three schedule controls of key set for the text spec.
func shWithSchedule(base url.Values, key, spec string) url.Values {
	out := shWith(base)
	shSchedule(out, key, spec)
	return out
}
