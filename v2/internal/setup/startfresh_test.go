package setup

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// SCM recovery race: a pending SCM restart starts the old exe between Stop and the swap. The service is then
// running when the upgrade reaches start; it must be stopped and started again, never accepted as is.
func TestUpgradeRestartsServiceStartedBySCMDuringSwap(t *testing.T) {
	p, newBin := upgradeFixture(t)
	fw := &lifecycleFakeWin{elevated: true, running: true}
	res := doUpgrade(p, fw, newBin)
	if res.Exit != 0 {
		t.Fatalf("exit %d; report:\n%s", res.Exit, res.Report)
	}
	want := "stop_service,stop_service,start_service"
	var got []string
	for _, o := range fw.ops {
		if o == "stop_service" || o == "start_service" {
			got = append(got, o)
		}
	}
	if strings.Join(got, ",") != want {
		t.Errorf("service ops = %v, want %s (second stop = re-stop of the SCM-started old exe)", got, want)
	}
	if got := readStr(t, p.AamExe()); got != "new-aam" {
		t.Errorf("aam.exe = %q, want new-aam", got)
	}
}

func TestStartFreshStoppedServiceJustStarts(t *testing.T) {
	fw := &lifecycleFakeWin{}
	if err := startFresh(fw, time.Second); err != nil {
		t.Fatal(err)
	}
	if strings.Join(fw.ops, ",") != "start_service" {
		t.Errorf("ops = %v", fw.ops)
	}
}

func TestStartFreshStopFailureIsReported(t *testing.T) {
	fw := &lifecycleFakeWin{running: true, stopErr: errors.New("stuck")}
	if err := startFresh(fw, time.Second); err == nil || !strings.Contains(err.Error(), "stuck") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(strings.Join(fw.ops, ","), "start_service") {
		t.Errorf("must not start after a failed re-stop: %v", fw.ops)
	}
}
