package winsys_test

import (
	"runtime"
	"testing"

	"aam/internal/winsys"
)

func TestWIN015_016_JobAndHideWindow(t *testing.T) {
	job, err := winsys.NewKillOnCloseJob()
	if err != nil {
		t.Fatalf("NewKillOnCloseJob: %v", err)
	}
	if err := job.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := job.Close(); err != nil {
		t.Fatalf("second Close (idempotent): %v", err)
	}

	attr := winsys.HideWindowAttr()
	if runtime.GOOS == "windows" {
		if attr == nil || !attr.HideWindow {
			t.Fatalf("HideWindowAttr() = %+v, want HideWindow=true", attr)
		}
	} else if attr != nil {
		t.Fatalf("HideWindowAttr() on non-Windows = %+v, want nil", attr)
	}
}

func TestParseFirewallRule(t *testing.T) {
	sample := `
Rule Name:                            AAM Backup Dashboard
----------------------------------------------------------------------
Enabled:                              Yes
Direction:                            In
Profiles:                             Domain,Private,Public
RemoteIP:                             LocalSubnet
Protocol:                             TCP
LocalPort:                            8443
`
	got := winsys.ParseFirewallRule(sample)
	if !got.Exists || !got.Enabled || got.Protocol != "TCP" || got.LocalPort != "8443" || got.RemoteIP != "LocalSubnet" {
		t.Fatalf("ParseFirewallRule = %+v", got)
	}
}
