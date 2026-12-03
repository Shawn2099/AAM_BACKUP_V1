package winsys

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const w32tmSynced = "Leap Indicator: 0(no warning)\r\n" +
	"Stratum: 5 (secondary reference - syncd by (S)NTP)\r\n" +
	"Precision: -23 (119.209ns per tick)\r\n" +
	"ReferenceId: 0x28515E41 (source IP:  40.81.94.65)\r\n" +
	"Last Successful Sync Time: 03-12-2026 21:25:04\r\n" +
	"Source: time.windows.com,0x9 \r\n" +
	"Poll Interval: 11 (2048s)\r\n" +
	"\r\n" +
	"Phase Offset: 0.0033814s\r\n" +
	"State Machine: 2 (Sync)\r\n" +
	"Time Source Flags: 0 (None)\r\n" +
	"Server Role: 0 (None)\r\n" +
	"Last Sync Error: 2 (The computer did not resync because only stale time data was available.)\r\n" +
	"Time since Last Good Sync Time: 5262.7658930s\r\n"

const w32tmLocal = `Leap Indicator: 3(not synchronized)
Stratum: 0 (unspecified)
Last Successful Sync Time: unspecified
Source: Local CMOS Clock
Time Source Flags: 0 (None)
Time since Last Good Sync Time: 1234,5s
`

func TestParseTimeServiceStatus(t *testing.T) {
	s := ParseTimeServiceStatus(w32tmSynced)
	if !s.SourceKnown || s.Source != "time.windows.com,0x9" {
		t.Errorf("source = %q known=%v", s.Source, s.SourceKnown)
	}
	if !s.LeapKnown || s.Leap != 0 {
		t.Errorf("leap = %d known=%v", s.Leap, s.LeapKnown)
	}
	if !s.LastSyncKnown || s.LastSyncText != "03-12-2026 21:25:04" {
		t.Errorf("last sync = %q known=%v", s.LastSyncText, s.LastSyncKnown)
	}
	if !s.SinceLastGoodSyncKnown || s.SinceLastGoodSync.Round(time.Second) != 5263*time.Second {
		t.Errorf("since last good = %v known=%v", s.SinceLastGoodSync, s.SinceLastGoodSyncKnown)
	}
	if s.LocalSource() {
		t.Error("external source reported as local")
	}
	if synced, known := s.Synchronised(); !synced || !known {
		t.Errorf("Synchronised = %v,%v", synced, known)
	}

	l := ParseTimeServiceStatus(w32tmLocal)
	if !l.LeapKnown || l.Leap != 3 {
		t.Errorf("local leap = %d known=%v", l.Leap, l.LeapKnown)
	}
	if l.LastSyncKnown {
		t.Errorf("unspecified last sync read as known: %q", l.LastSyncText)
	}
	if !l.LocalSource() {
		t.Error("Local CMOS Clock not reported as local")
	}
	if synced, known := l.Synchronised(); synced || !known {
		t.Errorf("local Synchronised = %v,%v", synced, known)
	}
	if !l.SinceLastGoodSyncKnown || l.SinceLastGoodSync != 1234500*time.Millisecond {
		t.Errorf("decimal comma: %v known=%v", l.SinceLastGoodSync, l.SinceLastGoodSyncKnown)
	}

	free := ParseTimeServiceStatus("Leap Indicator: 0(no warning)\nSource: Free-running System Clock\n")
	if synced, known := free.Synchronised(); synced || !known || !free.LocalSource() {
		t.Errorf("free-running: synced=%v known=%v local=%v", synced, known, free.LocalSource())
	}
}

func TestParseTimeServiceStatusMissingIsUnknown(t *testing.T) {
	for name, out := range map[string]string{
		"empty":       "",
		"not started": "The following error occurred: The service has not been started. (0x80070426)\r\n",
		// Look-alike labels must not be read as the fields.
		"look-alikes":    "Time Source Flags: 0 (None)\nTime since Last Good Sync Time: 10.0s\nServer Role: 0 (None)\n",
		"leap no number": "Leap Indicator: (no warning)\n",
		"empty values":   "Source:\nLeap Indicator:\nLast Successful Sync Time:   \n",
	} {
		t.Run(name, func(t *testing.T) {
			s := ParseTimeServiceStatus(out)
			if s.SourceKnown || s.LeapKnown || s.LastSyncKnown {
				t.Errorf("unknown fields read as known: %+v", s)
			}
			if synced, known := s.Synchronised(); synced || known {
				t.Errorf("Synchronised = %v,%v, want unknown", synced, known)
			}
			if s.LocalSource() {
				t.Error("unknown source reported as local")
			}
		})
	}
	// Leap known but source missing: synchronisation stays unknown.
	s := ParseTimeServiceStatus("Leap Indicator: 0(no warning)\n")
	if synced, known := s.Synchronised(); synced || known {
		t.Errorf("leap only: Synchronised = %v,%v", synced, known)
	}
}

func TestParseDomainRole(t *testing.T) {
	good := map[string]int{
		"AAMROLE:0\n":                    0,
		"AAMROLE:5\r\n":                  5,
		"noise\r\nAAMROLE:4\r\nmore\r\n": 4,
	}
	for in, want := range good {
		if got, err := ParseDomainRole(in); err != nil || got != want {
			t.Errorf("ParseDomainRole(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "4\n", "AAMROLE:\n", "AAMROLE:6\n", "AAMROLE:-1\n", "AAMROLE:04\n", "AAMROLE: 4x\n", "AAMROLE:4\nAAMROLE:4\n"} {
		if _, err := ParseDomainRole(in); !errors.Is(err, ErrTimeQuery) {
			t.Errorf("ParseDomainRole(%q) err = %v, want ErrTimeQuery", in, err)
		}
	}
	for role, dc := range map[int]bool{0: false, 1: false, 2: false, 3: false, 4: true, 5: true} {
		if IsDCRole(role) != dc {
			t.Errorf("IsDCRole(%d) = %v", role, !dc)
		}
	}
}

func TestTimeQueryScripted(t *testing.T) {
	ctx := context.Background()
	ps := func(out string, exit int, spawn error) func(context.Context, string, []string, time.Duration) ToolResult {
		return func(_ context.Context, script string, env []string, _ time.Duration) ToolResult {
			if !strings.Contains(script, "Win32_ComputerSystem") || len(env) != 0 {
				t.Errorf("unexpected script/env: %q %v", script, env)
			}
			return ToolResult{Stdout: out, Exit: exit, SpawnErr: spawn}
		}
	}
	if dc, err := (TimeQuery{PowerShell: ps("AAMROLE:5\n", 0, nil)}).IsDomainController(ctx); err != nil || !dc {
		t.Errorf("role 5: %v %v", dc, err)
	}
	if dc, err := (TimeQuery{PowerShell: ps("AAMROLE:3\n", 0, nil)}).IsDomainController(ctx); err != nil || dc {
		t.Errorf("role 3: %v %v", dc, err)
	}
	for name, q := range map[string]TimeQuery{
		"exit":    {PowerShell: ps("AAMROLE:5\n", 1, nil)},
		"spawn":   {PowerShell: ps("", -1, errors.New("no powershell"))},
		"garbage": {PowerShell: ps("hello\n", 0, nil)},
		"timeout": {PowerShell: func(context.Context, string, []string, time.Duration) ToolResult {
			return ToolResult{Exit: -1, TimedOut: true}
		}},
	} {
		if _, err := q.IsDomainController(ctx); !errors.Is(err, ErrTimeQuery) {
			t.Errorf("%s: err = %v", name, err)
		}
	}

	var gotName string
	var gotArgs []string
	tool := func(out string, exit int) func(context.Context, string, []string, time.Duration) ToolResult {
		return func(_ context.Context, name string, args []string, _ time.Duration) ToolResult {
			gotName, gotArgs = name, args
			return ToolResult{Stdout: out, Exit: exit}
		}
	}
	s, err := (TimeQuery{Tool: tool(w32tmSynced, 0)}).TimeServiceStatus(ctx)
	if err != nil || !s.SourceKnown || gotName != "w32tm" || strings.Join(gotArgs, " ") != "/query /status /verbose" {
		t.Errorf("status: %+v %v name=%q args=%v", s, err, gotName, gotArgs)
	}
	if _, err := (TimeQuery{Tool: tool("The following error occurred: The service has not been started. (0x80070426)", -2147023834)}).TimeServiceStatus(ctx); !errors.Is(err, ErrTimeQuery) {
		t.Errorf("stopped service: err = %v", err)
	}
}
