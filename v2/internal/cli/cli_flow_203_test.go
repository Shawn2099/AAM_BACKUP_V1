package cli

// Tests of fix-batch-203 for the CLI flow findings of 2026-12-04 (docs/reviews/2026-12-04_cli_flow_findings.md):
// M1 (usage lists every verb), L1 (`aam help`), L2 (every verb's --help exits 0 with its usage, and parse errors
// print the usage instead of a bare "Usage of <verb>:"), L3 (no JSON log lines on the console for the plain-text
// verbs), L5 (mail-test names list and recipients) and L6 (watchdog summary wiring).

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"aam/internal/notify"
	"aam/internal/watchdog"
)

// dispatchedVerbs are the verbs the second switch of Run dispatches, plus version. Kept by hand on purpose: a verb
// added to the switch without a row in verbTable is unknown to Run and fails the test below.
var dispatchedVerbs = []string{
	"status", "run", "install", "uninstall", "rollback", "watchdog", "set-secret", "set-password", "users", "mail-test",
	"decide", "doctor", "restore", "support-bundle", "check", "version",
}

// M1: the usage text lists every verb, doctor, rollback and decide included.
func TestM1_UsageListsEveryVerb(t *testing.T) {
	var out bytes.Buffer
	printUsage(&out)
	for _, v := range dispatchedVerbs {
		if !strings.Contains(out.String(), "  "+v+" ") {
			t.Errorf("usage does not list %q:\n%s", v, out.String())
		}
		if _, ok := verbByName(v); !ok {
			t.Errorf("verb %q has no row in verbTable", v)
		}
	}
	if len(verbTable) != len(dispatchedVerbs) {
		t.Errorf("verbTable has %d rows, dispatched verbs are %d", len(verbTable), len(dispatchedVerbs))
	}
}

// L1: `aam help`, `aam /?`, `aam -h` print the usage on stdout and exit 0; `aam help <verb>` prints that verb's usage.
func TestL1_HelpWord(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"/?"}, {"-h"}, {"--help"}, {"help", "nonsense"}} {
		rig := newRestoreRig(t, false, "")
		if code := Run(rig.env, args); code != ExitOK {
			t.Errorf("%v: exit=%d, want 0 (stderr=%q)", args, code, rig.errb.String())
		}
		if !strings.Contains(rig.out.String(), "Usage: aam <command>") || !strings.Contains(rig.out.String(), "doctor") {
			t.Errorf("%v: stdout=%q, want the usage with the command list", args, rig.out.String())
		}
	}
	rig := newRestoreRig(t, false, "")
	if code := Run(rig.env, []string{"help", "run"}); code != ExitOK || !strings.Contains(rig.out.String(), runUsage) {
		t.Errorf("help run: exit=%d stdout=%q, want 0 and the run usage", code, rig.out.String())
	}
}

// L2: `<verb> --help` and `<verb> -h` print the verb's usage on stdout and exit 0 for every verb, without
// administrator rights, without opening the app log and without doing anything.
func TestL2_EveryVerbHelpExitsZero(t *testing.T) {
	for _, v := range dispatchedVerbs {
		for _, h := range []string{"--help", "-h"} {
			t.Run(v+" "+h, func(t *testing.T) {
				rig := newRestoreRig(t, false, "")
				code := Run(rig.env, []string{v, h})
				if code != ExitOK {
					t.Fatalf("exit=%d, want 0 (stdout=%q stderr=%q)", code, rig.out.String(), rig.errb.String())
				}
				if !strings.Contains(rig.out.String(), "Usage: aam "+v) {
					t.Errorf("stdout=%q, want the usage of %s", rig.out.String(), v)
				}
				if rig.errb.Len() != 0 {
					t.Errorf("stderr=%q, want nothing", rig.errb.String())
				}
				if logs := d231Logs(t, rig.p); len(logs) != 0 {
					t.Errorf("help opened app log(s) %v", logs)
				}
				if len(rig.win.eventIDs) != 0 {
					t.Errorf("help wrote Event Log entries %v", rig.win.eventIDs)
				}
			})
		}
	}
}

// L2: a parse error prints the error and the verb's usage, never the bare "Usage of <verb>:" of the flag package.
func TestL2_ParseErrorPrintsUsage(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"status", "--json"}, "Usage: aam status"},
		{[]string{"watchdog", "--foo"}, "Usage: aam watchdog"},
		{[]string{"mail-test", "--bogus"}, "Usage: aam mail-test"},
		{[]string{"install", "--bogus"}, "Usage: aam install"},
	} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			rig := newRestoreRig(t, true, "")
			code := Run(rig.env, c.args)
			if code != ExitUsage {
				t.Fatalf("exit=%d, want %d (stderr=%q)", code, ExitUsage, rig.errb.String())
			}
			errText := rig.errb.String()
			if !strings.Contains(errText, "flag provided but not defined") || !strings.Contains(errText, c.want) {
				t.Errorf("stderr=%q, want the flag error and %q", errText, c.want)
			}
			if strings.Contains(errText, "Usage of ") {
				t.Errorf("stderr=%q has the bare flag-package usage line", errText)
			}
		})
	}
}

// L3: doctor, mail-test, restore, support-bundle (and status) write their app log to the file only; the other verbs
// keep the console copy on stderr.
func TestL3_VerbLogConsole(t *testing.T) {
	rig := newRestoreRig(t, true, "")
	for _, v := range []string{"doctor", "mail-test", "restore", "support-bundle", "status"} {
		if w := verbLogConsole(rig.env, v); w != nil {
			t.Errorf("%s: console copy %T, want none", v, w)
		}
	}
	for _, v := range []string{"run", "install"} {
		if w := verbLogConsole(rig.env, v); w != rig.env.Stderr {
			t.Errorf("%s: console copy %v, want Stderr", v, w)
		}
	}

	log, closeLog := openVerbLog(rig.env, verbLogConsole(rig.env, "doctor"))
	log.Warn("nas_wake", "target", "nas")
	closeLog()
	if rig.errb.Len() != 0 {
		t.Errorf("stderr=%q, want no log line for doctor", rig.errb.String())
	}
	files := d231Logs(t, rig.p)
	if len(files) != 1 {
		t.Fatalf("log files %v, want one", files)
	}
	data, err := os.ReadFile(rig.p.LogsDir() + `\` + files[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "nas_wake") {
		t.Errorf("log file %s lacks the line: %q", files[0], data)
	}
}

// L5: each mail-test line names the list and the recipients.
func TestL5_MailTestLine(t *testing.T) {
	cases := []struct {
		in   notify.TestMail
		want string
	}{
		{notify.TestMail{List: "alerts", To: []string{"a@x.test", "b@x.test"}, Outcome: "SENT"},
			"Email to the alert list (a@x.test, b@x.test): SENT"},
		{notify.TestMail{List: "reports", To: []string{"r@x.test"}, Outcome: "FAILED"},
			"Email to the report list (r@x.test): FAILED"},
		{notify.TestMail{List: "alerts+reports", To: []string{"a@x.test"}, Outcome: "SENT"},
			"Email to the alert list and the report list (a@x.test): SENT"},
		{notify.TestMail{List: "alerts", To: []string{"a@x.test"}, Sample: "CRITICAL", Outcome: "SENT"},
			"Email to the alert list (a@x.test), sample CRITICAL: SENT"},
		{notify.TestMail{List: "alerts", Outcome: "SENT"},
			"Email to the alert list (no recipients): SENT"},
	}
	for _, c := range cases {
		if got := mailTestLine(c.in); got != c.want {
			t.Errorf("mailTestLine(%+v) = %q, want %q", c.in, got, c.want)
		}
	}
}

// L6: the verb passes a Report that prints the pass summary on stdout.
func TestL6_WatchdogReportsOnStdout(t *testing.T) {
	var got watchdog.Deps
	old := watchdogRun
	watchdogRun = func(_ context.Context, d watchdog.Deps) error {
		got = d
		if d.Report != nil {
			d.Report("Watchdog: service running, heartbeat 1 min old; nothing to do.")
		}
		return nil
	}
	t.Cleanup(func() { watchdogRun = old })

	env := testEnv(t, defaultWinOps{})
	if code := cmdWatchdog(env, nil); code != ExitOK {
		t.Fatalf("code = %d", code)
	}
	if got.Report == nil {
		t.Fatal("watchdog Deps.Report is nil: a hand run prints nothing (L6)")
	}
	if out := env.Stdout.(*bytes.Buffer).String(); !strings.Contains(out, "Watchdog: service running") {
		t.Errorf("stdout=%q, want the summary line", out)
	}
}
