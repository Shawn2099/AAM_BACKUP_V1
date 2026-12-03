package fy

// P13, P30, P71, P179: a retired (or held) previous year is never a pass, on any day of the year, and a
// pass set never names a year before the previous one.

import (
	"testing"
	"time"

	"aam/internal/buildinfo"
)

func TestExpectedPasses_RetiredYearNeverAPass(t *testing.T) {
	cfg := Config{Mode: ModeFY, OverlapActivateOn: MonthDay{Month: time.January, Day: 1}, OldYearDeadline: MonthDay{Month: time.April, Day: 30}}
	start := time.Date(2026, 4, 1, 12, 0, 0, 0, buildinfo.IST())
	for _, state := range []State{StateRetired, StateHeld} {
		for d := 0; d < 365; d++ {
			now := start.AddDate(0, 0, d)
			prev := Effective{FY: Of(now).Prev(), State: state}
			passes, err := ExpectedPasses(cfg, now, prev)
			if err != nil {
				t.Fatalf("%s %s: %v", state, now.Format("2006-01-02"), err)
			}
			for _, p := range passes {
				if p.FY == prev.FY.Name() || p.Order == PassOrderPrevious {
					t.Fatalf("%s %s: pass %+v for a %s year", state, now.Format("2006-01-02"), p, state)
				}
			}
		}
	}
}
