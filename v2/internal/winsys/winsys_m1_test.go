package winsys_test

import (
	"testing"
	"time"

	"aam/internal/winsys"
)

func TestWIN_PureHelpers(t *testing.T) {
	// ACLRootArgv order: grant first, inheritance:r, remove:g
	argvs := winsys.ACLRootArgv(`C:\ProgramData\AAM`, "S-1-5-21-100")
	if len(argvs) != 3 || argvs[0][1] != "/grant" || argvs[1][1] != "/inheritance:r" || argvs[2][1] != "/remove:g" {
		t.Fatalf("ACLRootArgv = %+v", argvs)
	}

	// BuildTaskXML + ParseTaskXML round-trip
	xmlBytes := winsys.BuildTaskXML(winsys.TaskSpec{
		Name:          winsys.TaskName,
		Exe:           `C:\Program Files\AAM\aam.exe`,
		Args:          []string{"watchdog"},
		Every:         5 * time.Minute,
		BootDelay:     5 * time.Minute,
		TimeLimit:     5 * time.Minute,
		StartBoundary: time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC),
	})
	info, err := winsys.ParseTaskXML(xmlBytes)
	if err != nil {
		t.Fatalf("ParseTaskXML: %v", err)
	}
	if !info.Exists || !info.Enabled || info.RepeatEvery != 5*time.Minute || info.BootDelay != 5*time.Minute || info.MultiplePolicy != "IgnoreNew" {
		t.Fatalf("TaskInfo = %+v", info)
	}

	// SameBoot
	if !winsys.SameBoot("2026-11-28T00:00:00+05:30", "2026-11-28T00:01:30+05:30") {
		t.Fatal("expected SameBoot true within 120s")
	}
	if winsys.SameBoot("2026-11-28T00:00:00+05:30", "2026-11-28T00:05:00+05:30") {
		t.Fatal("expected SameBoot false beyond 120s")
	}

	// RandomPassword
	pw, err := winsys.RandomPassword(24)
	if err != nil || len(pw) != 24 {
		t.Fatalf("RandomPassword = %q, err=%v", pw, err)
	}
}
