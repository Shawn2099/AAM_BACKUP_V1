package doctor

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/winsys"
)

// TestDOC001_CheckListContractC24a: a full run returns the C24a rows once each, in spec s6.2 order, all PASS on a
// healthy box. The cloud and mail rows of the same list are C24b and are not asserted here.
func TestDOC001_CheckListContractC24a(t *testing.T) {
	f := newFixture(t)
	cs := f.run(false)

	got := c24aOnly(cs)
	if len(got) != len(c24aQuickOrder) {
		t.Fatalf("C24a rows = %d, want %d", len(got), len(c24aQuickOrder))
	}
	for i, id := range c24aQuickOrder {
		if got[i].ID != id {
			t.Fatalf("row %d = %q, want %q (spec s6.2 order)", i, got[i].ID, id)
		}
		if got[i].State != Pass {
			t.Errorf("%s: state = %s on a healthy box (message %q)", id, got[i].State, got[i].Message)
		}
		if got[i].Target != "" {
			t.Errorf("%s: target = %q, want global", id, got[i].Target)
		}
	}
}

// TestDOC002_QuickListNoNetwork: quick mode returns only the quick rows of C24a and makes no clock or HTTP call.
func TestDOC002_QuickListNoNetwork(t *testing.T) {
	f := newFixture(t)
	cs := f.run(true)

	for _, c := range cs {
		if !c.Quick {
			t.Errorf("%s returned in quick mode with Quick=false", c.ID)
		}
	}
	got := c24aOnly(cs)
	if len(got) != len(c24aQuickOrder) {
		t.Fatalf("quick C24a rows = %d, want %d", len(got), len(c24aQuickOrder))
	}
	for i, id := range c24aQuickOrder {
		if got[i].ID != id {
			t.Fatalf("quick row %d = %q, want %q", i, got[i].ID, id)
		}
	}
	if n := f.clockCalls.Load(); n != 0 {
		t.Errorf("Deps.Clock called %d times in quick mode, want 0", n)
	}
	if n := f.httpCalls.Load(); n != 0 {
		t.Errorf("Deps.HTTP called %d times in quick mode, want 0", n)
	}
}

// TestDOC003_FormatLineResultWords: FormatLine prints the state word first, then the id and the message.
func TestDOC003_FormatLineResultWords(t *testing.T) {
	for _, s := range []State{Pass, Warn, Fail, Skipped} {
		c := Check{ID: "nas_connect", State: s, Message: "detail text"}
		want := string(s) + "  nas_connect  detail text"
		if got := FormatLine(c); got != want {
			t.Errorf("FormatLine(%s) = %q, want %q", s, got, want)
		}
	}
}

// TestDOC004_SummarizeExitMapping: one FAIL, WARN and SKIPPED give (1,1,1); PASS and INFO are not counted.
func TestDOC004_SummarizeExitMapping(t *testing.T) {
	cs := []Check{
		{ID: "a", State: Fail},
		{ID: "b", State: Warn},
		{ID: "c", State: Skipped},
		{ID: "d", State: Pass},
		{ID: "e", State: Info},
	}
	fail, warn, skipped := Summarize(cs)
	if fail != 1 || warn != 1 || skipped != 1 {
		t.Fatalf("Summarize = (%d,%d,%d), want (1,1,1)", fail, warn, skipped)
	}

	// Only WARN and SKIPPED: no FAIL, so the exit mapping (FAIL only -> exit 1) sees zero failures.
	fail, warn, skipped = Summarize([]Check{{ID: "b", State: Warn}, {ID: "c", State: Skipped}})
	if fail != 0 || warn != 1 || skipped != 1 {
		t.Fatalf("Summarize(WARN+SKIPPED) = (%d,%d,%d), want (0,1,1)", fail, warn, skipped)
	}
}

// TestDOC005_TargetsReady: a FAIL in another target does not block cloud; a FAIL in a global row blocks it.
func TestDOC005_TargetsReady(t *testing.T) {
	cs := []Check{
		{ID: "config", State: Pass},
		{ID: "gcs_access", State: Pass, Target: "cloud"},
		{ID: "nas_connect", State: Fail, Target: "nas"},
	}
	if !TargetsReady(cs, "cloud") {
		t.Error("cloud not ready although the only FAIL is in nas_connect")
	}
	if TargetsReady(cs, "nas") {
		t.Error("nas ready although nas_connect is FAIL")
	}

	cs = []Check{
		{ID: "config", State: Fail},
		{ID: "gcs_access", State: Pass, Target: "cloud"},
	}
	if TargetsReady(cs, "cloud") {
		t.Error("cloud ready although the global config row is FAIL (a global FAIL blocks every target)")
	}
}

// TestDOC052_NotElevated: the elevation-dependent rows are SKIPPED and the elevated row is WARN.
func TestDOC052_NotElevated(t *testing.T) {
	f := newFixture(t)
	f.win.elevated = false
	cs := f.run(true)

	wantRow(t, cs, "elevated", Warn)
	for _, id := range []string{
		"service", "backup_privilege", "watchdog_task", "firewall", "root_acl",
		"event_source", "secrets", "database", "log_folders",
	} {
		c := wantRow(t, cs, id, Skipped)
		wantContains(t, c, "administrator rights")
	}
}

// TestDOC053_PanicInCheck: a panicking probe is one FAIL "internal error" row; every other row is still present.
func TestDOC053_PanicInCheck(t *testing.T) {
	f := newFixture(t)
	f.win.panicOn = "QueryTask"
	cs := f.run(true)

	c := wantRow(t, cs, "watchdog_task", Fail)
	wantContains(t, c, "inside AAM Backup")
	if got := c24aOnly(cs); len(got) != len(c24aIDs) {
		t.Fatalf("rows after panic = %d, want %d (every check of the mode is returned)", len(got), len(c24aIDs))
	}
	wantRow(t, cs, "service", Pass)
	wantRow(t, cs, "event_source", Pass)
}

// TestDOC054_PerCheckTimeout: a probe that never returns is cut at PerCheck; a non-network row becomes SKIPPED
// "timed out" and the whole run stays bounded.
func TestDOC054_PerCheckTimeout(t *testing.T) {
	f := newFixture(t)
	f.timeouts = Timeouts{PerCheck: 200 * time.Millisecond, Total: 10 * time.Second}
	block := make(chan struct{})
	f.win.block["QueryFirewall"] = block
	t.Cleanup(func() { close(block) })

	start := time.Now()
	cs := f.run(true)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("run took %v with PerCheck=200ms; per-check timeout not enforced", elapsed)
	}
	c := wantRow(t, cs, "firewall", Skipped)
	wantContains(t, c, "timed out")
}

// TestDOC055_TotalDeadline: after Total, the remaining rows are SKIPPED "total time limit" and all rows are listed.
func TestDOC055_TotalDeadline(t *testing.T) {
	f := newFixture(t)
	f.win.delay = 50 * time.Millisecond
	f.timeouts = Timeouts{PerCheck: 5 * time.Second, Total: 300 * time.Millisecond}

	start := time.Now()
	cs := f.run(true)
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("run took %v with Total=300ms", elapsed)
	}
	got := c24aOnly(cs)
	if len(got) != len(c24aIDs) {
		t.Fatalf("rows = %d, want %d", len(got), len(c24aIDs))
	}
	limited := 0
	for _, c := range got {
		if c.State == Skipped && strings.Contains(c.Message, "time limit for all checks") {
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("no row SKIPPED with 'total time limit' although the total deadline was hit")
	}
}

// TestDOC056_ContextCancelled: cancelling inside the database row yields the full list, with the rest SKIPPED
// "cancelled".
func TestDOC056_ContextCancelled(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.onOpenDB = cancel

	cs := f.runCtx(ctx, true)
	got := c24aOnly(cs)
	if len(got) != len(c24aIDs) {
		t.Fatalf("rows after cancel = %d, want %d", len(got), len(c24aIDs))
	}
	c := wantRow(t, cs, "installed_state", Skipped)
	wantContains(t, c, "cancelled")
}

// TestDOC057_NoWrites: a quick run changes no file under Root, Bin or the source folder.
func TestDOC057_NoWrites(t *testing.T) {
	f := newFixture(t)
	roots := []string{f.env.Paths.Root, f.env.Paths.Bin, f.env.SourceDir}
	before := snapshotTree(t, roots...)

	f.run(true)

	after := snapshotTree(t, roots...)
	if len(before) != len(after) {
		t.Fatalf("file count changed: before %d, after %d\nbefore: %v\nafter: %v",
			len(before), len(after), sortedKeys(before), sortedKeys(after))
	}
	for p, b := range before {
		if a, ok := after[p]; !ok || a != b {
			t.Errorf("%s changed by doctor: before %q after %q", p, b, a)
		}
	}
}

// TestDOC058_NoSecretInOutput: no check message or printed line carries a secret value.
func TestDOC058_NoSecretInOutput(t *testing.T) {
	const smtpTok = "SMTPTOKEN7f3a9c"
	const nasTok = "NASTOKEN91d0"
	const keyTok = "KEYTOKEN5b2e"

	f := newFixture(t)
	pl := goodPayload()
	pl.SMTPPassword = smtpTok
	pl.NASPassword = nasTok
	pl.GCSKeyJSON = strings.Replace(goodGCSKey, "FAKEFAKEFAKE", keyTok, 1)
	f.writeSecrets(pl)
	f.cfg.NAS = &config.NAS{Path: `\\nas01\aam`, Username: "svc_aam"}

	for _, quick := range []bool{true, false} {
		cs := f.run(quick)
		for _, c := range cs {
			for _, tok := range []string{smtpTok, nasTok, keyTok} {
				if strings.Contains(c.Message, tok) || strings.Contains(FormatLine(c), tok) {
					t.Fatalf("quick=%v: %s leaks a secret value (%q)", quick, c.ID, c.Message)
				}
			}
		}
	}
}

// TestDOC060_DetailRules: every message is one ASCII line, at most 160 characters, with no trailing period,
// including for long and failing inputs.
func TestDOC060_DetailRules(t *testing.T) {
	cases := []struct {
		name  string
		setup func(f *fixture)
	}{
		{"healthy", func(f *fixture) {}},
		{"long config problem", func(f *fixture) {
			f.cfg = nil
			f.problems = []config.Problem{{
				Key: "dashboard.listen", Line: 3, Severity: config.SevError,
				Msg: strings.Repeat("value outside the allowed range, ", 12),
			}}
		}},
		{"service stopped", func(f *fixture) {
			f.win.svcInfo.State = winsys.StateStopped
		}},
		{"not elevated", func(f *fixture) {
			f.win.elevated = false
		}},
		{"version differs", func(f *fixture) {
			f.rcVer = "v1.75.0"
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tc.setup(f)
			for _, c := range f.run(true) {
				if len(c.Message) > 160 {
					t.Errorf("%s: message is %d chars, limit 160", c.ID, len(c.Message))
				}
				if strings.ContainsAny(c.Message, "\r\n") {
					t.Errorf("%s: message has a newline: %q", c.ID, c.Message)
				}
				for i := 0; i < len(c.Message); i++ {
					if c.Message[i] >= 0x80 {
						t.Errorf("%s: message is not ASCII: %q", c.ID, c.Message)
						break
					}
				}
				if strings.HasSuffix(c.Message, ".") {
					t.Errorf("%s: message ends with a period: %q", c.ID, c.Message)
				}
			}
		})
	}
}
