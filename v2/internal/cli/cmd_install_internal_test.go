package cli

import (
	"context"
	"strings"
	"testing"

	"aam/internal/setup"
)

// TestInstallAnswersRequiredIsUsage: a first install without --answers exits with the CLI's usage code.
func TestInstallAnswersRequiredIsUsage(t *testing.T) {
	if setup.ExitAnswersRequired != ExitUsage {
		t.Fatalf("setup.ExitAnswersRequired = %d, want ExitUsage %d", setup.ExitAnswersRequired, ExitUsage)
	}
}

type upgradeDoctor struct {
	checks []DoctorCheck
	quick  []bool
}

func (d *upgradeDoctor) Run(_ context.Context, quick bool) []DoctorCheck {
	d.quick = append(d.quick, quick)
	return d.checks
}

// TestI4_UpgradeRunsQuickDoctor (finding I4, follow-up check half): `aam install --upgrade` hands setup.Upgrade a
// quick-doctor step, so the follow-up check of spec 20 s6.7 step 8 runs after the new service has started. On the
// old code the options had no DoctorQuick and the upgrade report ended at start_service. A FAIL row comes back as an
// error naming the check (setup.Upgrade shows it as a warning step; nothing is rolled back).
func TestI4_UpgradeRunsQuickDoctor(t *testing.T) {
	doc := &upgradeDoctor{checks: []DoctorCheck{
		{Name: "service", Result: "PASS", Detail: "running"},
		{Name: "heartbeat", Result: "WARN", Detail: "old"},
	}}
	opts := upgradeOptions(Env{Doctor: doc}, `C:\stage`, true)
	if opts.NewBinDir != `C:\stage` || !opts.Quiet {
		t.Fatalf("options = %+v", opts)
	}
	if opts.DoctorQuick == nil {
		t.Fatal("upgrade options have no quick doctor: the follow-up check never runs (I4)")
	}
	out, err := opts.DoctorQuick(context.Background())
	if err != nil {
		t.Fatalf("quick doctor with no FAIL: %v", err)
	}
	if len(doc.quick) != 1 || !doc.quick[0] {
		t.Fatalf("doctor runs %v, want one quick run", doc.quick)
	}
	if !strings.Contains(out, "PASS  service  running") || !strings.Contains(out, "WARN  heartbeat  old") {
		t.Fatalf("report text %q", out)
	}

	doc.checks = append(doc.checks, DoctorCheck{Name: "database", Result: "FAIL", Detail: "cannot open"})
	if _, err := opts.DoctorQuick(context.Background()); err == nil || !strings.Contains(err.Error(), "database") ||
		!strings.Contains(err.Error(), "FAIL  database  cannot open") {
		t.Fatalf("quick doctor with a FAIL row: err = %v", err)
	}

	// No doctor wired (a test Env): no step, as before.
	if o := upgradeOptions(Env{}, `C:\stage`, false); o.DoctorQuick != nil {
		t.Fatal("DoctorQuick set without a doctor")
	}
}
