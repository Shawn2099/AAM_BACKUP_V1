package web

// W3: forms show each error once and the password rule before the person types.

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"aam/internal/password"
)

func TestW3FormsShowErrorOnceAndRuleFirst(t *testing.T) {
	e := p281Env(t)
	seedUser(t, e.env.DB, "Admin", roleAdmin, shHash(t, shAdminPW))
	seedUser(t, e.env.DB, "Priya", roleViewer, shHash(t, p281PW))
	rule := fmt.Sprintf("At least %d characters.", password.PasswordMinLength)
	if rule != "At least 10 characters." {
		t.Fatalf("the template text and password.PasswordMinLength differ: %q", rule)
	}
	short := fmt.Sprintf("The password is too short. Type at least %d characters.", password.PasswordMinLength)

	// Add User.
	body := p281Do(t, e, http.MethodGet, "/users", nil).Body.String()
	if !strings.Contains(body, rule) || !strings.Contains(body, "Type It Again") {
		t.Error("Add User: the rule or the label is missing before the person types")
	}
	rec := p281Do(t, e, http.MethodPost, "/users/add", url.Values{"token": {p281Token(t, e, "/users")}, "name": {"Ravi"}, "password": {"short"}, "confirm": {"short"}})
	if n := strings.Count(rec.Body.String(), short); n != 1 {
		t.Errorf("Add User shows the error %d times, want 1", n)
	}

	// Reset Password.
	u, _ := p281User(t, e, "Priya")
	path := fmt.Sprintf("/users/%d/reset", u.ID)
	if body := p281Do(t, e, http.MethodGet, path, nil).Body.String(); !strings.Contains(body, rule) {
		t.Error("Reset Password: the rule is missing")
	}
	rec = p281Do(t, e, http.MethodPost, path, url.Values{"token": {p281Token(t, e, path)}, "password": {"short"}, "confirm": {"short"}})
	if n := strings.Count(rec.Body.String(), short); n != 1 {
		t.Errorf("Reset Password shows the error %d times, want 1", n)
	}

	// Remove User: the confirm button has a red outline.
	rm := p281Do(t, e, http.MethodGet, fmt.Sprintf("/users/%d/remove", u.ID), nil).Body.String()
	if !strings.Contains(rm, `class="btn-danger"`) {
		t.Error("Remove User: the button has no btn-danger class")
	}

	// Account.
	acc := shDo(t, e, shAdminCookie(t, e), http.MethodGet, "/account", nil).Body.String()
	if !strings.Contains(acc, rule) || !strings.Contains(acc, "Type It Again") || !strings.Contains(acc, "You are logged in as <strong>Admin</strong>.") {
		t.Errorf("Account: rule, label or the name line is missing")
	}
	if strings.Contains(acc, "(Admin)") {
		t.Error("Account repeats the role when it equals the name")
	}
	rec = shDo(t, e, shAdminCookie(t, e), http.MethodPost, "/account/password", url.Values{"current": {shAdminPW}, "new": {"short"}, "confirm": {"short"}})
	if n := strings.Count(rec.Body.String(), short); n != 1 {
		t.Errorf("Account shows the error %d times, want 1", n)
	}
}

func TestW3SettingsSevenSections(t *testing.T) {
	e := c14Env(t)
	body := u1Page(t, e)
	var titles []string
	for _, m := range regexp.MustCompile(`<div class="set-section" id="[a-z-]+">\s*<h2>([^<]+)</h2>`).FindAllStringSubmatch(body, -1) {
		titles = append(titles, m[1])
	}
	want := []string{"Files To Back Up", "NAS", "Cloud", "Email", "Reports And Weekly Check", "Advanced", "Check And Restart"}
	if strings.Join(titles, "|") != strings.Join(want, "|") {
		t.Errorf("sections = %v, want %v", titles, want)
	}
	hstWantContains(t, body, `class="set-nav"`, `href="#check"`, `class="actions save-bar"`, "AAM Backup uses this name in emails and reports.", "AAM Backup saves the settings only when every field is correct.",
		"Changes in fields marked Restart work after you press Restart AAM Backup.")
	if strings.Contains(body, "Look At These Settings") && !strings.Contains(body, "starts outside the night window") {
		t.Error("the list shows with no problem and no warning")
	}
}

func TestW3CheckSummary(t *testing.T) {
	rows := []checkRow{{Word: "Passed"}, {Word: "Passed"}, {Word: "Failed"}, {Word: "Not Tested"}}
	if got := checkSummary(rows); got != "2 Passed, 1 Failed, 1 Not Tested." {
		t.Errorf("summary = %q", got)
	}
	if got := checkSummary(nil); got != "" {
		t.Errorf("summary of no rows = %q", got)
	}
}

func TestW3RestoreStepsFirstAuditNoRole(t *testing.T) {
	e := hdEnv(t, pgConfig(t, "fy", `\\nas\b\Data`, 45), srvNow)
	body := pgRestore(t, e)
	steps, paths := strings.Index(body, "How To Restore"), strings.Index(body, "Where The Files Are")
	if steps < 0 || paths < 0 || steps > paths || strings.Index(body, `class="rs-path"`) < steps {
		t.Errorf("the steps must come before the paths: %d %d", steps, paths)
	}
	rec := hdDo(t, e, hdAdmin, http.MethodGet, "/audit", nil, "")
	if strings.Contains(rec.Body.String(), `>Role</th>`) || !strings.Contains(rec.Body.String(), ">Person</th>") {
		t.Error("the Audit Trail has a Role column, or lost Person")
	}
}

func TestW3EmailAndURLInputsAreText(t *testing.T) {
	body := u1Page(t, c14Env(t))
	if strings.Contains(body, `type="email"`) || strings.Contains(body, `type="url"`) {
		t.Error("an email or URL box has a browser type: the browser would check it in its own words")
	}
	hstWantContains(t, body, `type="text" inputmode="email"`, `type="text" inputmode="url"`)
}
