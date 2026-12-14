package web

// P281: the Users page and the Audit Trail.

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/password"
	"aam/internal/store"
)

const p281PW = "a long enough passphrase 17"

var p281TokenRe = regexp.MustCompile(`name="token" value="([0-9a-f]{32})"`)

func p281Env(t *testing.T) *shE {
	t.Helper()
	cfg, _ := hstConfig(t, "fy", false)
	return shEnv(t, cfg, srvNow, nil)
}

func p281Do(t *testing.T, e *shE, method, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	return shDo(t, e, shAdminCookie(t, e), method, path, form)
}

func p281Token(t *testing.T, e *shE, path string) string {
	t.Helper()
	rec := p281Do(t, e, http.MethodGet, path, nil)
	m := p281TokenRe.FindStringSubmatch(rec.Body.String())
	if rec.Code != http.StatusOK || m == nil {
		t.Fatalf("GET %s: %d, no form token", path, rec.Code)
	}
	return m[1]
}

func p281Want(t *testing.T, rec *httptest.ResponseRecorder, code int, text string) {
	t.Helper()
	if rec.Code != code || !strings.Contains(rec.Body.String()+rec.Header().Get("Location"), text) {
		t.Errorf("answer %d %q, want %d with %q", rec.Code, rec.Header().Get("Location"), code, text)
	}
}

func p281User(t *testing.T, e *shE, name string) (store.User, bool) {
	t.Helper()
	u, err := e.env.DB.UserByNameKey(context.Background(), name)
	return u, err == nil
}

// Add, rename, reset and remove a user. Each change is recorded with the Admin's name. A form works once.
func TestP281_UsersPage(t *testing.T) {
	e := p281Env(t)
	add := url.Values{"token": {p281Token(t, e, "/users")}, "name": {"Priya"}, "password": {p281PW}, "confirm": {p281PW}}
	p281Want(t, p281Do(t, e, http.MethodPost, "/users/add", add), http.StatusSeeOther, "/users?done=added&name=Priya")
	p281Want(t, p281Do(t, e, http.MethodPost, "/users/add", add), http.StatusConflict, msgAlreadyDone)
	u, ok := p281User(t, e, "Priya")
	if !ok || u.Role != store.RoleUser || !u.MustChange || u.CreatedBy != "Admin" {
		t.Fatalf("added user = %+v, want a User who must change the password, added by Admin", u)
	}
	if ok, err := password.Verify(u.Hash, p281PW); err != nil || !ok {
		t.Errorf("hash does not verify (%v)", err)
	}

	for name, f := range map[string]url.Values{
		msgNameTaken: {"name": {"priya"}, "password": {p281PW}, "confirm": {p281PW}},
		msgMismatch:  {"name": {"Ravi"}, "password": {p281PW}, "confirm": {p281PW + "x"}},
	} {
		f.Set("token", p281Token(t, e, "/users"))
		p281Want(t, p281Do(t, e, http.MethodPost, "/users/add", f), http.StatusUnprocessableEntity, name)
	}
	short := url.Values{"token": {p281Token(t, e, "/users")}, "name": {"Ravi"}, "password": {"short"}, "confirm": {"short"}}
	p281Want(t, p281Do(t, e, http.MethodPost, "/users/add", short), http.StatusUnprocessableEntity, html.EscapeString(passwordWords(password.CheckNew("short"))))
	if _, ok := p281User(t, e, "Ravi"); ok {
		t.Error("a refused form added a user")
	}
	noToken := url.Values{"name": {"Ravi"}, "password": {p281PW}, "confirm": {p281PW}}
	p281Want(t, p281Do(t, e, http.MethodPost, "/users/add", noToken), http.StatusConflict, msgFormOld)

	base := "/users/" + strconv.FormatInt(u.ID, 10)
	f := url.Values{"token": {p281Token(t, e, base+"/rename")}, "name": {"Priya N"}}
	p281Want(t, p281Do(t, e, http.MethodPost, base+"/rename", f), http.StatusSeeOther, "/users?done=renamed&name=Priya+N")
	f = url.Values{"token": {p281Token(t, e, base+"/reset")}, "password": {p281PW + " two"}, "confirm": {p281PW + " two"}}
	p281Want(t, p281Do(t, e, http.MethodPost, base+"/reset", f), http.StatusSeeOther, "/users?done=reset&name=Priya+N")
	after, _ := p281User(t, e, "Priya N")
	if after.Epoch <= u.Epoch || !after.MustChange {
		t.Errorf("after reset = %+v, want a new epoch and must-change", after)
	}
	if body := p281Do(t, e, http.MethodGet, base+"/remove", nil).Body.String(); !strings.Contains(body, "Remove <strong>Priya N</strong>?") {
		t.Error("the remove page does not ask")
	}
	f = url.Values{"token": {p281Token(t, e, base+"/remove")}}
	if _, ok := p281User(t, e, "Priya N"); !ok {
		t.Fatal("the confirm page removed the user")
	}
	p281Want(t, p281Do(t, e, http.MethodPost, base+"/remove", f), http.StatusSeeOther, "/users?done=removed&name=Priya+N")
	p281Want(t, p281Do(t, e, http.MethodPost, base+"/remove", f), http.StatusConflict, msgAlreadyDone)
	if _, ok := p281User(t, e, "Priya N"); ok {
		t.Error("the user is not removed")
	}
	for _, action := range []string{store.ActionUserRename, store.ActionUserRemove} {
		if got := p281Audit(t, e.env.DB, action); len(got) != 1 || got[0].ActorName != "Admin" {
			t.Errorf("%s audit = %+v", action, got)
		}
	}

	admin, _ := p281User(t, e, "Admin")
	for _, action := range []string{"reset", "remove"} {
		path := "/users/" + strconv.FormatInt(admin.ID, 10) + "/" + action
		p281Want(t, p281Do(t, e, http.MethodGet, path, nil), http.StatusNotFound, "not possible")
		p281Want(t, p281Do(t, e, http.MethodPost, path, url.Values{}), http.StatusNotFound, "not possible")
	}
}

// At most 30 user changes in one hour.
func TestP281_UserChangeLimit(t *testing.T) {
	var f userForms
	now := srvNow
	for i := range userChangesPerHour + 1 {
		tok, err := f.issue(ServerDeps{}, 1)
		if err != nil {
			t.Fatal(err)
		}
		want := ""
		if i == userChangesPerHour {
			want = msgTooMany
		}
		if got := f.take(tok, 1, now); got != want {
			t.Fatalf("change %d: %q, want %q", i+1, got, want)
		}
	}
	tok, _ := f.issue(ServerDeps{}, 1)
	if got := f.take(tok, 2, now); got != msgFormOld {
		t.Errorf("another Admin's token: %q", got)
	}
	if got := f.take(tok, 1, now.Add(time.Hour)); got != "" {
		t.Errorf("after an hour: %q", got)
	}
}

// The Audit Trail shows who, what and when, filters by person and period, and has 25 rows per page. Actions of
// the dashboard are recorded with the person, and no secret value is in a row.
func TestP281_AuditTrail(t *testing.T) {
	e := p281Env(t)
	ctx := context.Background()
	priya := seedUser(t, e.env.DB, "Priya", roleViewer, srvUserHash)
	by := store.Actor{Kind: store.ActorWeb, ID: priya.ID, Name: "Priya", Role: store.RoleUser}
	add := func(a store.Actor, action, target string, at time.Time) {
		ev := a.Event(action, target, nil)
		ev.At = at
		if err := e.env.DB.AppendAudit(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 30 {
		add(by, auditRunBackup, "nas", srvNow.Add(-time.Duration(i+1)*time.Minute))
	}
	add(by, auditRunVerify, "cloud", srvNow.Add(-20*24*time.Hour))

	const secret = "abcdefghijklmnop"
	p281Do(t, e, http.MethodPost, "/settings/secret", url.Values{"name": {"smtp_password"}, "value": {secret}})
	rows := p281Audit(t, e.env.DB, auditSecret)
	if len(rows) != 1 || rows[0].ActorName != "Admin" || rows[0].Target != "smtp_password" || strings.Contains(rows[0].Detail, secret) {
		t.Errorf("secret audit = %+v", rows)
	}

	body := p281Do(t, e, http.MethodGet, "/audit?person=Priya", nil).Body.String()
	hstWantContains(t, body, "Audit Trail", "Showing 25 of 30 actions.", "Pressed Run Backup Now for the NAS", "page=2", `aria-current="true">Priya`)
	hstWantAbsent(t, body, "Pressed Verify Now", "Saved a new email password", secret)
	body = p281Do(t, e, http.MethodGet, "/audit?person=Priya&page=2", nil).Body.String()
	hstWantContains(t, body, "Showing 5 of 30 actions.", "Previous")
	body = p281Do(t, e, http.MethodGet, "/audit?person=Priya&period=30&page=2", nil).Body.String()
	hstWantContains(t, body, "Showing 6 of 31 actions.", "Pressed Verify Now for the cloud")
	body = p281Do(t, e, http.MethodGet, "/audit?period=all", nil).Body.String()
	hstWantContains(t, body, "Saved a new email password", "Added the user Priya", "Setup")
}

// The done line on /users names a person only when a user of that name exists. Other text in the name query is
// never shown.
func TestUsersNoticeOnlyKnownNames(t *testing.T) {
	e := p281Env(t)
	seedUser(t, e.env.DB, "Priya", store.RoleUser, "fake$x")
	body := p281Do(t, e, http.MethodGet, "/users?done=added&name=Priya", nil).Body.String()
	if !strings.Contains(body, "AAM Backup added Priya.") {
		t.Errorf("a known name is not shown")
	}
	body = p281Do(t, e, http.MethodGet, "/users?done=added&name="+url.QueryEscape("Call 99999 now"), nil).Body.String()
	if strings.Contains(body, "Call 99999") {
		t.Errorf("an unknown name is shown")
	}
	if !strings.Contains(body, "AAM Backup added the user.") {
		t.Errorf("the generic done line is missing")
	}
}
