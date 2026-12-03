//go:build sim

package ledger

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLedgerOutstandingAndCrash(t *testing.T) {
	dir := t.TempDir()
	g := Guard{Prefix: "aam_sim_L00_", Roots: []string{filepath.Join(dir, "lab")}, LabService: "AamLab_L00"}
	p := filepath.Join(dir, "ledger.jsonl")
	l, err := Open(p, g)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := l.Intent(KindShare, "aam_sim_L00_nas", nil)
	_ = l.Mark(a, Done, "")
	b, _ := l.Intent(KindIP, "192.0.2.10", nil) // crash before done: still outstanding
	c, _ := l.Intent(KindUser, "aam_sim_nas_L00", nil)
	_ = l.Mark(c, Failed, "net user failed")
	d, _ := l.Intent(KindFirewall, "aam_sim_L00_off", nil)
	_ = l.Mark(d, Done, "")
	_ = l.Mark(d, Undone, "")
	_ = l.Close()
	// a torn line from a crash mid-write
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(`{"seq":99,"state":"int`)
	f.Close()

	es, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	out := Outstanding(es)
	if len(out) != 2 || out[0].Seq != b || out[1].Seq != a {
		t.Fatalf("outstanding: %+v", out)
	}
	// Reopen continues the sequence.
	l2, err := Open(p, g)
	if err != nil {
		t.Fatal(err)
	}
	defer l2.Close()
	e, _ := l2.Intent(KindTask, "aam_sim_L00_standin", nil)
	if e <= d {
		t.Fatalf("seq %d after %d", e, d)
	}
}

func TestGuardRefuses(t *testing.T) {
	g := Guard{Roots: []string{`C:\aam_sim\L00`, `F:\aam_sim\L00`}, LabService: "AamLab_L00"}
	bad := []struct{ kind, name string }{
		{KindShare, "aam_lab$"},
		{KindUser, "Administrator"},
		{KindFirewall, "Core Networking"},
		{KindTask, "aam_lab_x"},
		{KindIP, "10.10.153.208"},
		{KindSnapshot, "all"},
		{KindStartType, "AamBackup"},
		{KindLimit, "AamBackup"},
		{KindServiceStop, "AamBackup"},
		{KindACL, `C:\AAMBackup\x`},
		{KindMove, `C:\aam_sim\L00\..\..\Windows\x`},
		{KindFiller, `C:\aam_lab\x`},
		{KindNetUse, `\\10.10.151.53\share`},
		{"reboot", "now"},
	}
	for _, b := range bad {
		if err := g.Check(b.kind, b.name); err == nil {
			t.Errorf("%s %q accepted", b.kind, b.name)
		}
	}
	good := []struct{ kind, name string }{
		{KindShare, "aam_sim_L00_nas"},
		{KindIP, "192.0.2.10"},
		{KindSnapshot, "{8D6B3E42-0A1B-4C2D-9E8F-001122334455}"},
		{KindStartType, "VSS"},
		{KindLimit, "AamLab_L00"},
		{KindACL, `f:\AAM_SIM\L00\cloud`},
		{KindNetUse, `\\192.0.2.10\IPC$`},
	}
	for _, x := range good {
		if err := g.Check(x.kind, x.name); err != nil {
			t.Errorf("%s %q refused: %v", x.kind, x.name, err)
		}
	}
}

func TestGuardLabProductNames(t *testing.T) {
	g := Guard{Roots: []string{`C:\aam_sim\L00`}, LabService: "AamLab_L00", LabTask: "AamLabWatchdog_L00"}
	good := []struct{ kind, name string }{
		{KindLabService, "AamLab_L00"},
		{KindLabEventSource, "AamLab_L00"},
		{KindLabTask, "AamLabWatchdog_L00"},
		{KindLabFirewall, "AAM Lab Dashboard AamLab_L00"},
	}
	for _, x := range good {
		if err := g.Check(x.kind, x.name); err != nil {
			t.Errorf("%s %q refused: %v", x.kind, x.name, err)
		}
	}
	bad := []struct{ kind, name string }{
		// production
		{KindLabService, "AamBackup"},
		{KindLabService, "aambackup"},
		{KindLabEventSource, "AamBackup"},
		{KindLabTask, `\AAM\Watchdog`},
		{KindLabFirewall, "AAM Backup Dashboard"},
		{KindLabService, `.\AamBackupSvc`},
		// another lane
		{KindLabService, "AamLab_L01"},
		{KindLabTask, "AamLabWatchdog_L01"},
		{KindLabFirewall, "AAM Lab Dashboard AamLab_L01"},
		{KindLabEventSource, "AamLab_L01"},
		// case variants and near misses
		{KindLabService, "aamlab_l00"},
		{KindLabTask, "AAMLABWATCHDOG_L00"},
		{KindLabFirewall, "aam lab dashboard AamLab_L00"},
		{KindLabFirewall, "AAM Lab Dashboard"},
		{KindLabService, "AamLab_L00 "},
		{KindLabTask, "AamLab_L00"},
		{KindLabService, ""},
	}
	for _, b := range bad {
		if err := g.Check(b.kind, b.name); err == nil {
			t.Errorf("%s %q accepted", b.kind, b.name)
		}
	}
	// A guard whose own names are production (a broken plan) accepts nothing of these kinds.
	for _, pg := range []Guard{
		{LabService: "AamBackup", LabTask: `\AAM\Watchdog`},
		{LabService: "aamlab_L00", LabTask: "aamlabWatchdog_L00"},
		{},
	} {
		for _, x := range []struct{ kind, name string }{
			{KindLabService, pg.LabService}, {KindLabEventSource, pg.LabService},
			{KindLabTask, pg.LabTask}, {KindLabFirewall, LabFirewallRule(pg.LabService)},
		} {
			if err := pg.Check(x.kind, x.name); err == nil {
				t.Errorf("guard %+v accepted %s %q", pg, x.kind, x.name)
			}
		}
	}
	// The aam_sim_ kinds still refuse lab product names.
	if err := g.Check(KindTask, "AamLabWatchdog_L00"); err == nil {
		t.Error("KindTask accepted a product task name")
	}
}
