package winsys_test

import (
	"strings"
	"testing"
	"time"

	"aam/internal/winsys"
)

func TestWIN_PureHelpers(t *testing.T) {
	// ACLRootArgv order: grant first, inheritance:r, remove:g
	argvs := winsys.ACLRootArgv(`C:\ProgramData\AAM`)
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
}

// TestWIN_ACLArgvSystemAndAdminsOnly: no service ACL names any account except SYSTEM and Administrators (P52), and the
// source-parent grant is not inherited by subfolders (STATUS I6).
func TestWIN_ACLArgvSystemAndAdminsOnly(t *testing.T) {
	var all [][]string
	all = append(all, winsys.ACLRootArgv(`C:\AAM`)...)
	all = append(all, winsys.ACLRootRepairArgv(`C:\AAM`)...)
	all = append(all, winsys.ACLKeyArgv(`C:\AAM	ls.key`)...)
	all = append(all, winsys.ACLSourceParentArgv(`D:\Data`))
	for _, argv := range all {
		for i, a := range argv {
			if i >= 2 && strings.HasPrefix(argv[1], "/grant") && strings.Contains(a, ":") && !strings.HasPrefix(a, "/") {
				if !strings.HasPrefix(a, "*S-1-5-18:") && !strings.HasPrefix(a, "*S-1-5-32-544:") {
					t.Errorf("grant to a principal other than SYSTEM/Administrators: %v", argv)
				}
			}
		}
	}
	p := winsys.ACLSourceParentArgv(`D:\Data`)
	if p[len(p)-1] != "*S-1-5-18:(AD)" || strings.Contains(p[len(p)-1], "CI") || strings.Contains(p[len(p)-1], "OI") {
		t.Fatalf("source parent grant = %v, want SYSTEM (AD) with no inheritance flags", p)
	}
}

// TestWIN_BinaryPathName: a path with spaces is quoted (an unquoted C:\Program Files\... path is a service-path
// hijack risk, STATUS I6).
func TestWIN_BinaryPathName(t *testing.T) {
	cases := []struct {
		exe  string
		args []string
		want string
	}{
		{`C:\AAMBackupinam.exe`, nil, `C:\AAMBackupinam.exe`},
		{`C:\Program Files\AAMam.exe`, nil, `"C:\Program Files\AAMam.exe"`},
		{`C:\Program Files\AAMam.exe`, []string{"service", "--x=a b"}, `"C:\Program Files\AAMam.exe" service "--x=a b"`},
	}
	for _, c := range cases {
		if got := winsys.BinaryPathName(c.exe, c.args); got != c.want {
			t.Errorf("BinaryPathName(%q,%v) = %q, want %q", c.exe, c.args, got, c.want)
		}
	}
}
