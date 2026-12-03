//go:build sim

// Package labinstall drives the install of the real lab build of the product (aam.exe built with -tags
// testseams) by its production commands, under the lane's lab file (HARNESS.md section 1, "The lab settings
// contract"):
//
//  1. lab build check: `aam.exe --lab-file <lab file> version` must succeed. A release build takes
//     "--lab-file" for an unknown command and fails, so it is refused before anything is installed.
//  2. secrets: `set-secret gcs_key_json|smtp_password|nas_password --file <file>` (values never on a command
//     line). The bucket key is the harness's fake key (internal/sim/fakekey).
//  3. `install --answers <file> --quiet` on a first install; `install --quiet` when the lab home already
//     has a config.toml (resume: the cleanup on the way out removed the Windows objects, not the data).
//  4. `set-password admin`, the password twice on standard input.
//
// Every command runs as `aam.exe --lab-file <lab file> <verb> ...` with AAM_LAB_FILE set as well, so a
// release build can never act on production names. The product itself gives the watchdog task its
// "--lab-file <path> watchdog" arguments and the service its AAM_LAB_FILE environment (setup.EnsureService,
// setup.EnsureWatchdogTask).
//
// The package runs nothing itself: the caller passes a Runner, so the sequence is tested without Windows.
package labinstall

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"aam/internal/sim/labfile"
	"aam/internal/sim/scenario"
)

// EnvVar names the lab file (internal/lab EnvVar).
const EnvVar = labfile.EnvVar

// Cmd is one product command.
type Cmd struct {
	Step  string   // short name for logs: "lab build check", "set-secret gcs_key_json", ...
	Exe   string   // the lab aam.exe
	Args  []string // without argv[0]
	Env   []string // extra NAME=value entries
	Stdin []byte
}

// String is the command line for logs (stdin is never shown).
func (c Cmd) String() string { return filepath.Base(c.Exe) + " " + strings.Join(c.Args, " ") }

// Result is a finished command.
type Result struct {
	Exit   int
	Output string // stdout and stderr
}

// Runner runs one command. err is for a command that could not be started; a non-zero exit is in Result.
type Runner func(Cmd) (Result, error)

// Inputs are what the install needs from the lane.
type Inputs struct {
	Plan     labfile.Plan
	Scenario *scenario.Scenario
	Exe      string // the lab aam.exe; must be <Plan.Bin>\aam.exe

	MailUser      string // the mail actor's login, an email address
	MailPassword  string
	NASPassword   string
	AdminPassword string
	Alerts        []string
}

// Hooks are called around `aam install`, the step that makes the Windows objects (the caller records them
// in the cleanup ledger before, and marks them after).
type Hooks struct {
	BeforeInstall func() error
	AfterInstall  func(err error)
	Log           func(format string, a ...any)
}

// Exe is where the lab aam.exe of a plan lives.
func Exe(p labfile.Plan) string { return filepath.Join(p.Bin, "aam.exe") }

// SecretFile is the file a secret value is passed in (in the lane's admin-only secrets folder).
func SecretFile(p labfile.Plan, name string) string {
	return filepath.Join(p.Secrets, "set_"+name+".txt")
}

// AnswersFile is the answers file of a first install (the product shreds it after reading).
func AnswersFile(p labfile.Plan) string { return filepath.Join(p.Secrets, "answers.json") }

// HasNAS reports whether the lane's program backs up to the NAS (a nas schedule).
func HasNAS(sc *scenario.Scenario) bool {
	for _, s := range sc.Program.Schedules {
		if s.Target == "nas" {
			return true
		}
	}
	return false
}

func (in Inputs) check() error {
	p := in.Plan
	if in.Scenario == nil {
		return errors.New("labinstall: no scenario")
	}
	if remote := in.Scenario.Lab.NAS == "remote"; remote != p.NASRemote {
		return fmt.Errorf("labinstall: the scenario's NAS is remote=%v but the plan's is remote=%v (labfile.Plan.UseRemoteNAS)", remote, p.NASRemote)
	}
	if p.NASRemote && (in.Scenario.Program.Wake || in.Scenario.Program.Shutdown) {
		return errors.New("labinstall: a real other machine as the NAS needs wake and shutdown off")
	}
	if !strings.EqualFold(filepath.Clean(in.Exe), filepath.Clean(Exe(p))) {
		return fmt.Errorf("labinstall: the product must run from the lane's bin folder (%s), not %s", Exe(p), in.Exe)
	}
	if strings.ContainsAny(p.LabFile, " \t\"") {
		return fmt.Errorf("labinstall: lab file path %q may not contain spaces or quotes", p.LabFile)
	}
	if !strings.Contains(in.MailUser, "@") {
		return fmt.Errorf("labinstall: the mail login %q is not an email address (remove the lane's lab_secrets.json to make new secrets)", in.MailUser)
	}
	if in.MailPassword == "" || in.AdminPassword == "" || (HasNAS(in.Scenario) && in.NASPassword == "") {
		return errors.New("labinstall: a secret is empty")
	}
	if strings.ContainsAny(in.AdminPassword, "\r\n") {
		return errors.New("labinstall: the admin password has a line break")
	}
	return nil
}

// sourceMode maps the scenario's mode to config's source.mode.
func sourceMode(m string) string {
	if m == "year" {
		return "fy"
	}
	return "whole_drive"
}

// maxHours turns a budget in minutes into config's max_hours (whole hours, 1..23); 0 when unset.
func maxHours(minutes int) int {
	if minutes <= 0 {
		return 0
	}
	return max(1, min(23, int(math.Ceil(float64(minutes)/60))))
}

// windowHours is the run budget that makes a run starting at "HH:MM" stop at the window end "HH:MM"
// (config has no window key: a run's end is its start plus max_hours). Whole hours, rounded up, 1..23; 0
// when the lane sets no window or a time does not parse. A window end at or before the start wraps past
// midnight.
func windowHours(at, end string) int {
	var ah, am, eh, em int
	if end == "" {
		return 0
	}
	if _, err := fmt.Sscanf(at, "%d:%d", &ah, &am); err != nil {
		return 0
	}
	if _, err := fmt.Sscanf(end, "%d:%d", &eh, &em); err != nil {
		return 0
	}
	d := (eh*60 + em) - (ah*60 + am)
	if d <= 0 {
		d += 24 * 60
	}
	return maxHours(d)
}

// Answers returns the answers file of the lane (setup.Answers keys; no secrets: they go by set-secret).
func Answers(in Inputs) ([]byte, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	p, sc := in.Plan, in.Scenario
	a := map[string]any{
		"firm_name":        "AAM Lab " + p.Lane,
		"source_mode":      sourceMode(sc.Program.Mode),
		"source_path":      p.Source,
		"cloud_bucket":     "aamsim-lab-" + strings.ToLower(p.Short),
		"smtp_host":        "127.0.0.1",
		"smtp_port":        p.MailPort,
		"smtp_username":    in.MailUser,
		"sender":           in.MailUser,
		"alerts":           in.Alerts,
		"admin_password":   in.AdminPassword, // P198: required on a first install (the file is shredded after reading)
		"dashboard_listen": fmt.Sprintf("0.0.0.0:%d", p.DashboardPort),
	}
	for _, s := range sc.Program.Schedules {
		switch s.Target {
		case "cloud":
			a["cloud_schedule"] = "daily " + s.At
			if h := maxHours(sc.Program.BudgetsMin.Cloud); h > 0 {
				a["cloud_max_hours"] = h
			} else if h := windowHours(s.At, sc.Program.Window.End); h > 0 {
				a["cloud_max_hours"] = h
			}
		case "nas":
			a["nas_path"] = p.NASMainUNC() // stand-in: \\<lab address>\<share>\main; remote: <lane folder>\main
			a["nas_username"] = p.NASUser
			a["nas_schedule"] = "daily " + s.At
			if h := maxHours(sc.Program.BudgetsMin.NAS); h > 0 {
				a["nas_max_hours"] = h
			} else if h := windowHours(s.At, sc.Program.Window.End); h > 0 {
				a["nas_max_hours"] = h
			}
			// Retention: config's own default (nas.versions_retention_days) unless the lane sets it.
			if sc.Program.RetentionDays > 0 {
				a["nas_retention_days"] = sc.Program.RetentionDays
			}
			if sc.Program.Wake {
				// The lab build sends every wake packet to wake_addr (loopback), never to this broadcast.
				a["nas_wake_mac"] = sc.NASMAC()
				a["nas_wake_broadcast"] = "192.0.2.255"
			}
			a["nas_shutdown_after_backup"] = sc.Program.Shutdown
		}
	}
	return json.MarshalIndent(a, "", "  ")
}

// lab returns the command for a verb under the lab file.
func (in Inputs) lab(step string, args ...string) Cmd {
	return Cmd{
		Step: step, Exe: in.Exe,
		Args: append([]string{"--lab-file", in.Plan.LabFile}, args...),
		Env:  []string{EnvVar + "=" + in.Plan.LabFile},
	}
}

// Install runs the sequence. fresh is a first install (answers file written); otherwise the lab home's
// config.toml is reused. It stops at the first failing step.
func Install(run Runner, in Inputs, fresh bool, h Hooks) error {
	if err := in.check(); err != nil {
		return err
	}
	logf := h.Log
	if logf == nil {
		logf = func(string, ...any) {}
	}
	do := func(c Cmd) error {
		res, err := run(c)
		if err != nil {
			return fmt.Errorf("%s: %w", c.Step, err)
		}
		logf("lab install: %s: exit %d", c.Step, res.Exit)
		if res.Exit != 0 {
			return fmt.Errorf("%s (%s): exit %d: %s", c.Step, c.String(), res.Exit, lastLines(res.Output, 6))
		}
		return nil
	}

	// 1. Only a lab build may go on. No AAM_LAB_FILE here: the flag alone must be understood.
	chk := in.lab("lab build check", "version")
	chk.Env = nil
	if err := do(chk); err != nil {
		return fmt.Errorf("refusing to install: %s is not a lab build (or the lab file is refused): %w", in.Exe, err)
	}

	// 2. Secrets, by file.
	type sec struct{ name, file, value string }
	secs := []sec{
		{"gcs_key_json", in.Plan.CloudKey, ""},
		{"smtp_password", SecretFile(in.Plan, "smtp_password"), in.MailPassword},
	}
	if HasNAS(in.Scenario) {
		secs = append(secs, sec{"nas_password", SecretFile(in.Plan, "nas_password"), in.NASPassword})
	}
	for _, s := range secs {
		if s.value != "" {
			// No line end: set-secret --file stores the file's bytes.
			if err := writeSecret(s.file, s.value); err != nil {
				return err
			}
		}
		err := do(in.lab("set-secret "+s.name, "set-secret", s.name, "--file", s.file))
		if s.value != "" {
			_ = os.Remove(s.file)
		}
		if err != nil {
			return err
		}
	}

	// 3. Install: the Windows objects.
	args := []string{"install", "--quiet"}
	if fresh {
		b, err := Answers(in)
		if err != nil {
			return err
		}
		if err := writeSecret(AnswersFile(in.Plan), string(b)); err != nil {
			return err
		}
		args = append(args, "--answers", AnswersFile(in.Plan))
	}
	if h.BeforeInstall != nil {
		if err := h.BeforeInstall(); err != nil {
			return err
		}
	}
	err := do(in.lab("install", args...))
	if h.AfterInstall != nil {
		h.AfterInstall(err)
	}
	if err != nil {
		return err
	}

	// 4. The dashboard admin password, twice on standard input.
	pw := in.lab("set-password admin", "set-password", "admin")
	pw.Stdin = []byte(in.AdminPassword + "\n" + in.AdminPassword + "\n")
	return do(pw)
}

func writeSecret(path, v string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(v), 0o600)
}

func lastLines(s string, n int) string {
	ls := strings.Split(strings.TrimRight(s, "\r\n"), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, " | ")
}
