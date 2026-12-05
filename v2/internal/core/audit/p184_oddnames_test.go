package audit

import (
	"os"
	"testing"
	"time"

	"aam/internal/rclone"
)

func excludeFileOf(argv []string) string {
	for i, a := range argv {
		if a == "--exclude-from" && i+1 < len(argv) {
			return argv[i+1]
		}
	}
	return ""
}

// P184: the weekly check skips names ending in a dot or a space with the same exclude list as the nightly rerun,
// so they do not fail it every week.
func TestP184_AuditSkipsOddNames(t *testing.T) {
	odd := []rclone.SkipCandidate{
		{Path: "Clients/report.", Kind: rclone.SkipFile, Unsupported: true},
		{Path: "Old ", Kind: rclone.SkipFolder, Unsupported: true},
		{Path: "note ", Kind: rclone.SkipFile, Unsupported: true},
	}
	want, err := rclone.BuildExcludeList(odd)
	if err != nil {
		t.Fatal(err)
	}
	fx := newFixture(t, fixtureOpt{})
	fx.odd = odd
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	calls := fx.checksFor(row.ID)
	if len(calls) != 1 {
		t.Fatalf("check calls = %d, want 1", len(calls))
	}
	file := excludeFileOf(calls[0].Argv)
	if file == "" {
		t.Fatalf("check argv has no --exclude-from: %v", calls[0].Argv)
	}
	got, err := os.ReadFile(file)
	if err != nil || string(got) != string(want) {
		t.Fatalf("exclude file %q (%v), want %q", got, err, want)
	}
	if final := fx.finalOf(row.ID); final.Status != "VERIFIED" {
		t.Fatalf("final = %s, want VERIFIED", final.Status)
	}
}

// With odd names a real difference still fails the audit; without odd names the check has no exclude.
func TestP184_AuditRealDifferenceAndNoOdd(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	fx.odd = []rclone.SkipCandidate{{Path: "Old ", Kind: rclone.SkipFolder, Unsupported: true}}
	row := fx.addAuditRow("nas", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 1, "= a.txt\n+ new.txt\n")
	fx.mustRun(row)
	if s := fx.finalOf(row.ID).Status; s != "AUDIT_FAILED" {
		t.Fatalf("status with odd names and a real difference = %s, want AUDIT_FAILED", s)
	}

	fx2 := newFixture(t, fixtureOpt{})
	row2 := fx2.addAuditRow("cloud", auditFY, 1, fx2.deadline(6*time.Hour))
	fx2.checkRule(row2, 0, cleanDiff)
	fx2.mustRun(row2)
	if calls := fx2.checksFor(row2.ID); len(calls) != 1 || excludeFileOf(calls[0].Argv) != "" {
		t.Fatalf("check argv without odd names = %v", calls)
	}
}

// #97: a bare device name such as NUL is a bad name on a NAS only (#62: the share refuses it; the cloud takes it).
// The weekly check asks for the bad names with its destination's kind, so the NAS check skips NUL and the cloud
// check compares it.
func TestW1FU_97_AuditOddNamesKnowsTheDestination(t *testing.T) {
	for _, c := range []struct {
		target string
		nas    bool
	}{{"nas", true}, {"cloud", false}} {
		fx := newFixture(t, fixtureOpt{})
		row := fx.addAuditRow(c.target, auditFY, 1, fx.deadline(6*time.Hour))
		fx.checkRule(row, 0, cleanDiff)
		fx.mustRun(row)
		if len(fx.oddNAS) != 1 || fx.oddNAS[0] != c.nas {
			t.Fatalf("%s: OddNames nas flags %v, want [%v]", c.target, fx.oddNAS, c.nas)
		}
	}
}
