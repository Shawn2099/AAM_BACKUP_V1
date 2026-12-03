package fy

import (
	"reflect"
	"strings"
	"testing"
)

func TestMatchFolder(t *testing.T) {
	match := map[string]int{
		"FY26-27": 2026, "fy26-27": 2026, "Fy26-27": 2026, "fY26-27": 2026,
		"FY 26-27": 2026, "FY_26_27": 2026, "FY-26-27": 2026, "FY 2026-27": 2026,
		"FY2026-2027": 2026, "Fy 26 - 27": 2026, "FY26_27": 2026, "FY26 27": 2026,
		"FY26 -27": 2026, "FY26- 27": 2026, "FY26 _ 27": 2026, "FY 26 27": 2026,
		"  FY26-27  ": 2026, " fy 26-27": 2026, "FY2026-27": 2026, "FY26-2027": 2026,
		"FY 2026 - 2027": 2026, "fy_2026_2027": 2026,
		"FY99-00": 1999, "FY 99-00": 1999, "FY1999-2000": 1999, "FY99-2000": 1999,
		"FY69-70": 2069, "FY70-71": 1970, "FY00-01": 2000, "FY25-26": 2025,
		"FY2099-2100": 2099, "FY2099-00": 2099,
	}
	for name, year := range match {
		got, ok := MatchFolder(name)
		if !ok || got.StartYear != year {
			t.Errorf("MatchFolder(%q) = %v,%v want %d", name, got, ok, year)
		}
	}
	noMatch := []string{
		"FY26-28", "FY26", "FY26-27 (new)", "FY26-27 backup", "Copy of FY26-27",
		"FY026-27", "F Y 26-27", "FY26--27", "", " ", "FY", "FY26-26", "FY27-26",
		"FY26-", "FY-26", "FY2026-2028", "FY2026-28", "FY26-2028", "FY26-2026",
		"FY99-01", "FY 2000-2000", "FY2026-027", "FY12345-12346", "FY261-27",
		"FY  26-27", "FY26  27", "FY26 - - 27",
		"FY\t26-27", "\tFY26-27", "FY26-27\t", "FY26\t27", "FY26 -27",
		" FY26-27", "FY26-27 ", "FY 26-27", "FY26-27\n",
		"FY２６-２７", "FY26-２７", "FY２６-27", "FY٢٦-٢٧", "FY26–27", "FY26—27", "FY26/27",
		"FY.26-27", "FY 2026-2027-", "xFY26-27", "FY26-27x", "ＦＹ26-27", "FY26-27\x00",
		"FY69-71", "FY  ", "FY- 26-27", "FY - 26-27", "FY_ 26_27",
	}
	for _, name := range noMatch {
		if got, ok := MatchFolder(name); ok {
			t.Errorf("MatchFolder(%q) matched %v, want no match", name, got)
		}
	}
	long := "FY26-27" + strings.Repeat(" ", 100000)
	if _, ok := MatchFolder(long); !ok { // surrounding spaces are ignored, however many
		t.Error("long space-padded input did not match")
	}
	if _, ok := MatchFolder(strings.Repeat("FY26-27", 50000)); ok {
		t.Error("very long input matched")
	}
	if _, ok := MatchFolder("FY" + strings.Repeat("9", 100000)); ok {
		t.Error("very long digits matched")
	}
}

func TestMatchFolderCanonicalRoundTrip(t *testing.T) {
	for y := 2000; y <= 2069; y++ {
		f := FY{StartYear: y}
		got, ok := MatchFolder(f.Name())
		if !ok || got != f {
			t.Errorf("round trip %d: %v %v", y, got, ok)
		}
		if p, err := Parse(f.Name()); err != nil || p != got {
			t.Errorf("disagrees with Parse for %d", y)
		}
	}
}

func TestLooksLikeYear(t *testing.T) {
	yes := []string{
		"FY26-28", "FY26", "FY26-27 (new)", "FY26-27 backup", "FY026-27", "FY26--27",
		"fy 2026", "FY_2026", "FY-26-28", "FY  26-27", "FY 26 - - 27", "FY2", "  FY26-28",
		"FY--26", "FY 99", "FY26-27\t", "FY\t26-27"[:2] + "9",
	}
	for _, n := range yes {
		if !LooksLikeYear(n) {
			t.Errorf("LooksLikeYear(%q) = false, want true", n)
		}
	}
	no := []string{
		"FY26-27", "fy 26-27", "FY2026-2027", "", "FY", "FY ", "Copy of FY26-27", "F Y 26-27",
		"Documents", "FYI 26", "FYx26", "xFY26", "2026", "FY 26", "FY２６", "FY-", "FY_ _",
		"fiscal 26", "F26-27",
	}
	for _, n := range no {
		if LooksLikeYear(n) {
			t.Errorf("LooksLikeYear(%q) = true, want false", n)
		}
	}
	if !LooksLikeYear("FY26-27" + strings.Repeat("x", 100000)) {
		t.Error("long non-match starting FY26 should look like a year")
	}
	// A match is never also "looks like".
	for _, n := range []string{"FY26-27", "fy_26_27", "FY 2026-27"} {
		if _, ok := MatchFolder(n); ok && LooksLikeYear(n) {
			t.Errorf("%q both matches and looks like", n)
		}
	}
}

func TestResolveFolders(t *testing.T) {
	y26, y27, y28 := FY{2026}, FY{2027}, FY{2028}
	tests := []struct {
		name  string
		names []string
		years []FY
		want  map[FY][]string
	}{
		{"none", []string{"Docs", "FY26-28"}, []FY{y26, y27}, map[FY][]string{y26: nil, y27: nil}},
		{"one each", []string{"FY27-28", "FY26-27", "Docs"}, []FY{y26, y27},
			map[FY][]string{y26: {"FY26-27"}, y27: {"FY27-28"}}},
		{"several for one year", []string{"fy 26-27", "FY26-27", "FY_26_27", "FY27-28"}, []FY{y26, y27},
			map[FY][]string{y26: {"FY26-27", "FY_26_27", "fy 26-27"}, y27: {"FY27-28"}}},
		{"closed year ignored", []string{"FY26-27", "FY27-28"}, []FY{y27},
			map[FY][]string{y27: {"FY27-28"}}},
		{"duplicate names once", []string{"FY26-27", "FY26-27"}, []FY{y26},
			map[FY][]string{y26: {"FY26-27"}}},
		{"future year not open", []string{"FY29-30"}, []FY{y26, y27, y28},
			map[FY][]string{y26: nil, y27: nil, y28: nil}},
		{"no years", []string{"FY26-27"}, nil, map[FY][]string{}},
		{"nil names", nil, []FY{y26}, map[FY][]string{y26: nil}},
	}
	for _, tc := range tests {
		got := ResolveFolders(tc.names, tc.years)
		if len(got) != len(tc.want) {
			t.Errorf("%s: %d entries, want %d", tc.name, len(got), len(tc.want))
		}
		for y, w := range tc.want {
			g, ok := got[y]
			if !ok {
				t.Errorf("%s: no entry for %v", tc.name, y)
				continue
			}
			if len(g.Names) != len(w) || (len(w) > 0 && !reflect.DeepEqual(g.Names, w)) {
				t.Errorf("%s: %v = %v, want %v", tc.name, y, g.Names, w)
			}
			if g.None() != (len(w) == 0) || g.One() != (len(w) == 1) || g.Several() != (len(w) > 1) {
				t.Errorf("%s: %v predicates wrong", tc.name, y)
			}
		}
	}
	// Stable regardless of listing order.
	a := ResolveFolders([]string{"FY26-27", "fy26-27", "FY 26-27"}, []FY{y26})
	b := ResolveFolders([]string{"FY 26-27", "FY26-27", "fy26-27"}, []FY{y26})
	if !reflect.DeepEqual(a, b) {
		t.Errorf("order dependent: %v vs %v", a, b)
	}
	// Input not mutated.
	in := []string{"FY27-28", "FY26-27"}
	ResolveFolders(in, []FY{y26, y27})
	if in[0] != "FY27-28" || in[1] != "FY26-27" {
		t.Errorf("input mutated: %v", in)
	}
}

func TestDestName(t *testing.T) {
	tests := []struct{ remembered, source, want string }{
		{"", "FY26-27", "FY26-27"},
		{"FY26-27", "fy 26-27", "FY26-27"},
		{"FY 26-27", "FY26-27", "FY 26-27"},
		{"", "fy 26-27", "fy 26-27"},
		{"", "  FY26-27 ", "  FY26-27 "},
	}
	for _, tc := range tests {
		if got := DestName(tc.remembered, tc.source); got != tc.want {
			t.Errorf("DestName(%q,%q) = %q want %q", tc.remembered, tc.source, got, tc.want)
		}
	}
}

func TestSameYearFolder(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"FY26-27", "FY26-27", true},
		{"FY26-27", "fy26-27", true},
		{"FY26-27", "FY 26-27", true},
		{"FY26-27", "FY_2026_2027", true},
		{"Fy 26 - 27", "FY26-27", true},
		{"FY26-27", "FY27-28", false},
		{"FY26-27", "FY26-28", false},
		{"FY26-27", "FY26-27 backup", false},
		{"FY26-27 backup", "FY26-27 backup", false},
		{"", "", false},
		{"FY26-27", "", false},
		{"FY99-00", "FY1999-2000", true},
		{"FY00-01", "FY99-00", false},
		{"FY26-27", "FY２６-２７", false},
	}
	for _, tc := range tests {
		if got := SameYearFolder(tc.a, tc.b); got != tc.want {
			t.Errorf("SameYearFolder(%q,%q) = %v want %v", tc.a, tc.b, got, tc.want)
		}
		if got := SameYearFolder(tc.b, tc.a); got != tc.want {
			t.Errorf("SameYearFolder(%q,%q) not symmetric", tc.b, tc.a)
		}
	}
}
