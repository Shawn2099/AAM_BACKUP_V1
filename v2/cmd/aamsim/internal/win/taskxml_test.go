//go:build sim

package win

import (
	"strings"
	"testing"
	"time"

	"aam/internal/winsys"
)

// TestSetTimeTriggerEnabled works on the product's own task XML (winsys.BuildTaskXML): only the time trigger is
// switched off; the boot trigger, the 10-minute repetition and the task's Enabled stay.
func TestSetTimeTriggerEnabled(t *testing.T) {
	b := winsys.BuildTaskXML(winsys.TaskSpec{Name: "AamLabWatchdog_x", Exe: `C:\lab\aam.exe`, Args: []string{"--lab-file", `C:\lab\lab.toml`, "watchdog"},
		Every: 10 * time.Minute, BootDelay: 5 * time.Minute, TimeLimit: 5 * time.Minute, StartBoundary: time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)})
	// BuildTaskXML is UTF-16 with a BOM; schtasks /Query /XML prints text. Decode by hand for the test.
	var sb strings.Builder
	for i := 2; i+1 < len(b); i += 2 {
		sb.WriteRune(rune(uint16(b[i]) | uint16(b[i+1])<<8))
	}
	x := sb.String()
	off, err := SetTimeTriggerEnabled(x, false)
	if err != nil {
		t.Fatal(err)
	}
	info, err := winsys.ParseTaskXML([]byte(off))
	if err != nil {
		t.Fatal(err)
	}
	if !info.Enabled || info.RepeatEvery != 10*time.Minute || info.BootDelay != 5*time.Minute {
		t.Fatalf("task changed beyond the time trigger: %+v", info)
	}
	tt := timeTriggerRe.FindString(off)
	if !strings.Contains(tt, "<Enabled>false</Enabled>") || strings.Count(off, "<Enabled>false</Enabled>") != 1 {
		t.Fatalf("time trigger not disabled alone:\n%s", off)
	}
	on, _ := SetTimeTriggerEnabled(off, true)
	if on != x {
		t.Fatal("enabling again does not give the original XML")
	}
	// A time trigger without <Enabled> gets one.
	y, err := SetTimeTriggerEnabled("<Task><Triggers><TimeTrigger><StartBoundary>x</StartBoundary></TimeTrigger></Triggers></Task>", false)
	if err != nil || !strings.Contains(y, "<TimeTrigger>\r\n      <Enabled>false</Enabled><StartBoundary>") {
		t.Fatalf("%q %v", y, err)
	}
	if _, err := SetTimeTriggerEnabled("<Task/>", false); err == nil {
		t.Fatal("no time trigger must be an error")
	}
}
