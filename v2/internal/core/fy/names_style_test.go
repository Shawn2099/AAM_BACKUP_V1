package fy

import (
	"reflect"
	"testing"
)

// P182: the next year's folder is written in the style of the current year's folder. Every style
// MatchFolder accepts (prefix case, first separator, middle separator, two- or four-digit groups)
// is kept, and the result reads back as the target year.
func TestStyledName(t *testing.T) {
	next := FY{StartYear: 2027}
	for _, tc := range []struct{ template, want string }{
		{"FY26-27", "FY27-28"},
		{"fy26-27", "fy27-28"},
		{"Fy26-27", "Fy27-28"},
		{"fY26-27", "fY27-28"},
		{"FY 26-27", "FY 27-28"},
		{"fy 26-27", "fy 27-28"},
		{"FY_26_27", "FY_27_28"},
		{"FY-26-27", "FY-27-28"},
		{"FY26_27", "FY27_28"},
		{"FY26 27", "FY27 28"},
		{"FY 26 27", "FY 27 28"},
		{"Fy 26 - 27", "Fy 27 - 28"},
		{"FY26 -27", "FY27 -28"},
		{"FY26- 27", "FY27- 28"},
		{"FY26 _ 27", "FY27 _ 28"},
		{"FY2026-27", "FY2027-28"},
		{"FY 2026-27", "FY 2027-28"},
		{"FY26-2027", "FY27-2028"},
		{"FY2026-2027", "FY2027-2028"},
		{"FY 2026 - 2027", "FY 2027 - 2028"},
		{"fy_2026_2027", "fy_2027_2028"},
		{"  FY 26-27  ", "FY 27-28"}, // outer spaces are dropped
	} {
		got, ok := StyledName(tc.template, next)
		if !ok || got != tc.want {
			t.Errorf("StyledName(%q, 2027) = %q,%v want %q,true", tc.template, got, ok, tc.want)
			continue
		}
		if y, ok := MatchFolder(got); !ok || y != next {
			t.Errorf("StyledName(%q) = %q does not read back as 2027 (%v,%v)", tc.template, got, y, ok)
		}
	}
}

func TestStyledNameRolloverAndFallback(t *testing.T) {
	for _, tc := range []struct {
		template string
		f        FY
		want     string
		ok       bool
	}{
		// Century rollover of four-digit styles keeps working.
		{"FY 2099-2100", FY{StartYear: 2100}, "FY 2100-2101", true},
		{"FY1999-2000", FY{StartYear: 2000}, "FY2000-2001", true},
		{"FY 99-00", FY{StartYear: 2000}, "FY 00-01", true},
		{"FY 2098-99", FY{StartYear: 2099}, "FY 2099-00", true},
		// "99-00" in two digits reads back as 1999 (twoDigitPivot), so 2099 falls back to canonical.
		{"FY 98-99", FY{StartYear: 2099}, "FY99-00", false},
		// A template that is not a year folder gives the canonical name.
		{"Archive", FY{StartYear: 2027}, "FY27-28", false},
		{"", FY{StartYear: 2027}, "FY27-28", false},
		{"FY26-27 old", FY{StartYear: 2027}, "FY27-28", false},
	} {
		got, ok := StyledName(tc.template, tc.f)
		if got != tc.want || ok != tc.ok {
			t.Errorf("StyledName(%q, %d) = %q,%v want %q,%v", tc.template, tc.f.StartYear, got, ok, tc.want, tc.ok)
		}
	}
}

func TestPlanFolder(t *testing.T) {
	next := FY{StartYear: 2027}
	for _, tc := range []struct {
		name string
		dirs []string
		want FolderPlan
	}{
		{"client style, next missing", []string{"Archive", "FY 26-27"}, FolderPlan{Name: "FY 27-28"}},
		{"lower case style", []string{"fy26-27", "Misc"}, FolderPlan{Name: "fy27-28"}},
		{"four-digit style", []string{"FY2026-27"}, FolderPlan{Name: "FY2027-28"}},
		{"no current folder: canonical", []string{"Archive", "FY 25-26"}, FolderPlan{Name: "FY27-28"}},
		{"empty source: canonical", nil, FolderPlan{Name: "FY27-28"}},
		{"staff already made it", []string{"FY 26-27", "FY 27-28"}, FolderPlan{Name: "FY 27-28", Exists: true}},
		{"exact canonical exists", []string{"FY 26-27", "FY27-28"}, FolderPlan{Name: "FY27-28", Exists: true}},
		{"other case exists", []string{"FY26-27", "fy27-28"}, FolderPlan{Name: "fy27-28", Exists: true}},
		{"two for one year", []string{"FY27-28", "FY 27-28", "FY 26-27"}, FolderPlan{Name: "FY 27-28", Exists: true, Others: []string{"FY27-28"}}},
		{"two current folders: first sorted is the style", []string{"FY26-27", "FY 26-27"}, FolderPlan{Name: "FY 27-28"}},
		{"look-alike is not a match", []string{"FY 26-27", "FY27-28 (copy)"}, FolderPlan{Name: "FY 27-28"}},
	} {
		got := PlanFolder(tc.dirs, next)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: PlanFolder(%q) = %+v want %+v", tc.name, tc.dirs, got, tc.want)
		}
	}
}
