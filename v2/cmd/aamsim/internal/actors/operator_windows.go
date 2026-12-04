//go:build sim && windows

package actors

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"aam/internal/sim/labfile"
	"aam/internal/sim/scenario"
)

// Operator is a person at the dashboard (HTTPS on localhost) and at the command line of the lab binary.
// Every action goes to the journal as a human action. Routes are those of internal/web/routes.go:
// POST /login (password), GET /status, POST /trigger/{backup|weekly_audit} (target). No Origin or
// Sec-Fetch-Site header is sent, as with any non-browser client, so the dashboard's cross-origin
// protection lets the form posts through.
type Operator struct {
	e      *Env
	client *http.Client
	base   string
	// LastStatus is the text of the last status page read (for the morning record).
	LastStatus string
}

// NewOperator returns the operator.
func NewOperator(e *Env) *Operator {
	jar, _ := cookiejar.New(nil)
	return &Operator{e: e, base: fmt.Sprintf("https://127.0.0.1:%d", e.Plan.DashboardPort), client: &http.Client{
		Jar:     jar,
		Timeout: 60 * time.Second,
		// The lab dashboard's certificate is its own self-signed one; a person clicks through the warning.
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (o *Operator) human(text string) { o.e.Note("operator", text) }

func (o *Operator) post(path string, form url.Values) (*http.Response, string, error) {
	req, err := http.NewRequest(http.MethodPost, o.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := o.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp, string(b), nil
}

// Login logs in with the admin password from the lane's secrets.
func (o *Operator) Login() error {
	resp, _, err := o.post("/login", url.Values{"password": {o.e.Secrets.DashboardPass}, "next": {"/status"}})
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusSeeOther {
		return fmt.Errorf("login: HTTP %d", resp.StatusCode)
	}
	o.human("logged in to the dashboard")
	return nil
}

var tagRe = regexp.MustCompile(`<[^>]*>`)
var spaceRe = regexp.MustCompile(`\s+`)

// Status reads the status page and keeps its text.
func (o *Operator) Status() (string, error) {
	resp, err := o.client.Get(o.base + "/status")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusSeeOther {
		return "", fmt.Errorf("status: not logged in (redirect to %s)", resp.Header.Get("Location"))
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	text := strings.TrimSpace(spaceRe.ReplaceAllString(tagRe.ReplaceAllString(string(b), " "), " "))
	o.LastStatus = text
	if len(text) > 300 {
		text = text[:300] + "..."
	}
	o.human("read the status page: " + text)
	return o.LastStatus, nil
}

// Trigger presses Run now (job backup) or Verify now (job weekly_audit) for a target.
func (o *Operator) Trigger(job, target string) error {
	resp, body, err := o.post("/trigger/"+job, url.Values{"target": {target}})
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusSeeOther:
		if strings.Contains(resp.Header.Get("Location"), "/login") {
			return fmt.Errorf("%s %s: the session is not fresh enough (sent to %s)", job, target, resp.Header.Get("Location"))
		}
		o.human(fmt.Sprintf("pressed %s for %s: accepted", map[string]string{"backup": "Run now", "weekly_audit": "Verify now"}[job], target))
		return nil
	default:
		text := strings.TrimSpace(spaceRe.ReplaceAllString(tagRe.ReplaceAllString(body, " "), " "))
		if len(text) > 200 {
			text = text[:200]
		}
		o.human(fmt.Sprintf("pressed %s for %s: HTTP %d %s", job, target, resp.StatusCode, text))
		// F1: the press did not start the job: the planned effect did not happen.
		return fmt.Errorf("%s %s refused: HTTP %d %s", job, target, resp.StatusCode, text)
	}
}

// SetSettings opens the settings page, changes the given fields and saves the whole form, as a person does.
func (o *Operator) SetSettings(kv map[string]string) error {
	resp, err := o.client.Get(o.base + "/settings")
	if err != nil {
		return err
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("settings page: HTTP %d (%s)", resp.StatusCode, resp.Header.Get("Location"))
	}
	page := string(b)
	form, err := SettingsForm(page)
	if err != nil {
		return err
	}
	var what []string
	for k, v := range kv {
		if err := SetField(form, page, k, v); err != nil {
			return err
		}
		what = append(what, k+" = "+v)
	}
	r, body, err := o.post("/settings", form)
	if err != nil {
		return err
	}
	loc := r.Header.Get("Location")
	text := strings.TrimSpace(spaceRe.ReplaceAllString(tagRe.ReplaceAllString(body, " "), " "))
	if len(text) > 300 {
		text = text[:300]
	}
	if r.StatusCode == http.StatusSeeOther && strings.Contains(loc, "done=") {
		o.human(fmt.Sprintf("changed settings %s: saved (%s)", strings.Join(what, ", "), loc))
		return nil
	}
	o.human(fmt.Sprintf("changed settings %s: NOT saved, HTTP %d %s %s", strings.Join(what, ", "), r.StatusCode, loc, text))
	return fmt.Errorf("settings not saved: HTTP %d %s", r.StatusCode, text)
}

// CLI runs a verb of the lab binary with the lab file named, as a person at the command line would.
func (o *Operator) CLI(args ...string) (string, error) {
	exe := filepath.Join(o.e.Plan.Bin, "aam.exe")
	if _, err := os.Stat(exe); err != nil {
		return "", fmt.Errorf("the lab binary %s is not installed", exe)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = append(os.Environ(), labfile.EnvVar+"="+o.e.Plan.LabFile)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	text := strings.TrimSpace(out.String())
	short := text
	if len(short) > 300 {
		short = short[:300] + "..."
	}
	o.human(fmt.Sprintf("ran `aam %s`: %v %s", strings.Join(args, " "), errText(err), short))
	return text, err
}

func errText(err error) string {
	if err == nil {
		return "exit 0"
	}
	return err.Error()
}

// Do carries out one scenario operator action.
func (o *Operator) Do(a scenario.OperatorAction) error {
	sp := scenario.Operators[a.Action]
	// F1: an action that was not carried out is an error (the day is invalid), never a note only.
	if sp.Via == "" {
		o.human(fmt.Sprintf("%s: not available yet (%s)", a.Action, sp.Note))
		return fmt.Errorf("%s: not available yet (%s)", a.Action, sp.Note)
	}
	if o.e.Dry {
		o.human(fmt.Sprintf("%s: %v", a.Action, ErrNeedsProduct))
		return ErrNeedsProduct
	}
	ps := func(k, def string) string {
		if v, ok := a.Params[k].(string); ok {
			return v
		}
		return def
	}
	switch a.Action {
	case "login":
		return o.Login()
	case "status":
		if err := o.Login(); err != nil {
			return err
		}
		_, err := o.Status()
		return err
	case "run_now", "verify_now":
		job := map[string]string{"run_now": "backup", "verify_now": "weekly_audit"}[a.Action]
		if err := o.Login(); err != nil { // admin-fresh: log in just before
			return err
		}
		return o.Trigger(job, ps("target", "nas"))
	case "more_days", "accept_retire", "accept_destination":
		kind := map[string]string{"more_days": "extend_final", "accept_retire": "retire_folder", "accept_destination": "adopt_target"}[a.Action]
		args := []string{"decide", kind, "--target", ps("target", "nas"), "--yes"}
		if fy := ps("fy", ""); fy != "" {
			args = append(args, "--fy", fy)
		}
		_, err := o.CLI(args...)
		return err
	case "set_schedule", "set_budget", "set_setting":
		if err := o.Login(); err != nil { // the settings page needs a fresh admin login
			return err
		}
		kv := map[string]string{}
		switch a.Action {
		case "set_schedule":
			kv[ps("target", "nas")+".schedule"] = ps("schedule", "")
		case "set_budget":
			h := 0
			if f, ok := a.Params["hours"].(int64); ok {
				h = int(f)
			}
			kv[ps("target", "nas")+".max_hours"] = fmt.Sprint(h)
		case "set_setting":
			kv[ps("key", "")] = ps("value", "")
		}
		return o.SetSettings(kv)
	case "doctor", "cli_status":
		// The verb ran and its answer is in the journal: a non-zero exit is the product's report (doctor exits
		// non-zero on findings), not an action that did not happen. A verb that could not run is an error.
		_, err := o.CLI(map[string]string{"doctor": "doctor", "cli_status": "status"}[a.Action])
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return nil
		}
		return err
	}
	return fmt.Errorf("operator action %q not handled", a.Action)
}
