package setup_test

import (
	"strings"
	"testing"

	"aam/internal/setup"
)

// P227: a re-run that changes config.toml while the service keeps running says to restart from the
// dashboard; a re-run that changes nothing does not. The installer never restarts the service.
func TestP227_InstallRerunSaysRestart(t *testing.T) {
	f := newInstallFixture(t)
	a := f.minimalAnswers()
	first := f.install(t, a, okProbes)
	if first.Exit != 0 {
		t.Fatalf("first install exit %d: %s", first.Exit, first.Report)
	}
	if strings.Contains(first.Report, setup.RestartNeededNote) {
		t.Errorf("first install must not carry the restart note:\n%s", first.Report)
	}
	same := f.install(t, a, okProbes)
	if strings.Contains(same.Report, setup.RestartNeededNote) {
		t.Errorf("re-run without a change carries the restart note:\n%s", same.Report)
	}
	a.CloudBucket = "aam-test-2"
	res := f.install(t, a, okProbes)
	if res.Exit != 0 {
		t.Fatalf("re-run exit %d: %s", res.Exit, res.Report)
	}
	if !strings.Contains(res.Report, "start_service: unchanged") || !strings.Contains(res.Report, setup.RestartNeededNote) {
		t.Errorf("re-run report lacks the restart note:\n%s", res.Report)
	}
}
