package audit

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
)

// The audit reads the year's folder by the same rule as the backup (fy.PlanPass): a client-style name is checked
// as it is named (P17, FY-3); a backed-up year whose folder is gone, or two folders for the year, stop the check
// with the backup's fault (P78, P192).
func TestAuditYearFolderResolution(t *testing.T) {
	t.Run("client style name is read", func(t *testing.T) {
		fx := newFixture(t, fixtureOpt{})
		if err := os.Rename(filepath.Join(fx.cfg.Source.Path, auditFY), filepath.Join(fx.cfg.Source.Path, "FY 26-27")); err != nil {
			t.Fatal(err)
		}
		fx.seedBackup("cloud", auditFY, goodSync)
		if err := fx.env.DB.RememberYearDestName(context.Background(), "cloud", auditFY, "FY 26-27"); err != nil {
			t.Fatal(err)
		}
		row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
		fx.checkRule(row, 0, cleanDiff)
		fx.mustRun(row)
		calls := fx.checksFor(row.ID)
		if len(calls) != 1 || !strings.Contains(strings.Join(calls[0].Argv, "\n"), filepath.Join(fx.cfg.Source.Path, "FY 26-27")) {
			t.Fatalf("check argv = %v, want the source folder FY 26-27", calls)
		}
	})
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, src string)
		fault string
	}{
		{"backed-up folder gone", func(t *testing.T, src string) {
			if err := os.Rename(filepath.Join(src, auditFY), filepath.Join(src, "old year")); err != nil {
				t.Fatal(err)
			}
		}, faults.CodeFY05},
		{"two folders for the year", func(t *testing.T, src string) {
			if err := os.Mkdir(filepath.Join(src, "FY 26-27"), 0o750); err != nil {
				t.Fatal(err)
			}
		}, faults.CodeFY06},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t, fixtureOpt{})
			fx.seedBackup("cloud", auditFY, goodSync)
			tc.setup(t, fx.cfg.Source.Path)
			row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
			fx.checkRule(row, 0, cleanDiff)
			fx.mustRun(row)
			if n := len(fx.checksFor(row.ID)); n != 0 {
				t.Fatalf("check calls = %d, want 0", n)
			}
			if f := fx.finalOf(row.ID); f.Status != statusFailed || f.Fault != tc.fault {
				t.Fatalf("final = %s %s, want FAILED %s", f.Status, f.Fault, tc.fault)
			}
		})
	}
}
