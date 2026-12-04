//go:build sim

package timeline

import (
	"reflect"
	"strings"
	"testing"
)

// F9: the year-state oracle judges folders by the harness's own listing and states by the product's store.
func TestCompareYears(t *testing.T) {
	src := []string{"FY25-26", "FY26-27", "FY 27-28", "Misc"}
	obs := YearObs{
		Folders: map[string][]string{
			"source": src,
			"nas":    {"FY26-27", "FY 27-28"},
			"cloud":  {"FY26-27"},
		},
		States: map[string]string{"FY26-27/cloud": "retired", "FY26-27/nas": "held"},
	}
	cases := []struct {
		name string
		exp  map[string]string
		obs  YearObs
		want string // "", "match" or a fragment of the diff
	}{
		{"nothing expected", nil, obs, ""},
		{"next year once at source, other style counts", map[string]string{"FY27-28/source": "folder"}, obs, "match"},
		{"next year at the NAS", map[string]string{"FY27-28/nas": "folder"}, obs, "match"},
		{"next year missing at the cloud", map[string]string{"FY27-28/cloud": "folder"}, obs, "cloud: 0 folders of FY27-28"},
		{"two folders for one year", map[string]string{"FY27-28/source": "folder"},
			YearObs{Folders: map[string][]string{"source": {"FY 27-28", "FY2027-28"}}}, "source: 2 folders of FY27-28"},
		{"a renamed year folder does not count", map[string]string{"FY27-28/source": "folder"},
			YearObs{Folders: map[string][]string{"source": {"FY 27-28 old"}}}, "source: 0 folders"},
		{"state retired", map[string]string{"FY26-27/cloud": "retired"}, obs, "match"},
		{"state held, expected active", map[string]string{"FY26-27/nas": "active"}, obs, `nas FY26-27: state "held", expected "active"`},
		{"no state stored, expected retired", map[string]string{"FY27-28/nas": "retired"}, obs, `nas FY27-28: no state stored, expected "retired"`},
		{"unset holds", map[string]string{"FY27-28/cloud": "unset"}, obs, "match"},
		{"unset fails when stored", map[string]string{"FY26-27/cloud": "unset"}, obs, "expected none stored"},
		{"folder and state together", map[string]string{"FY26-27/nas": "folder held"}, obs, "match"},
		{"every failure is listed", map[string]string{"FY26-27/nas": "folder retired", "FY27-28/cloud": "folder"}, obs, "; "},
	}
	for _, c := range cases {
		got := CompareYears(c.exp, c.obs)
		switch c.want {
		case "", "match":
			if got != c.want {
				t.Errorf("%s: got %q, want %q", c.name, got, c.want)
			}
		default:
			if !strings.HasPrefix(got, "diff: ") || !strings.Contains(got, c.want) {
				t.Errorf("%s: got %q, want a diff with %q", c.name, got, c.want)
			}
		}
	}
}

// F6 (P70): every file locked across the run is named as skipped by that destination on that night.
func TestCompareSkipped(t *testing.T) {
	named := []Named{
		{Target: "nas", FY: "FY26-27", Path: "Pillai + Co/GST/a.pdf", LastNight: "2027-02-01"},
		{Target: "cloud", FY: "FY26-27", Path: "Pillai + Co/GST/a.pdf", LastNight: "2027-01-31"},
		{Target: "nas", FY: "FY27-28", Path: "Tally/Data/x.900", LastNight: "2027-02-01"},
	}
	cases := []struct {
		name, target string
		held         []string
		want         string // "match" or a fragment of the diff
	}{
		{"named, other year style and case", "nas", []string{"FY 26-27/pillai + co/GST/a.pdf"}, "match"},
		{"two held, both named", "nas", []string{"FY26-27/Pillai + Co/GST/a.pdf", "FY 27-28/Tally/Data/x.900"}, "match"},
		{"named on an earlier night only", "cloud", []string{"FY26-27/Pillai + Co/GST/a.pdf"}, "cloud did not name"},
		{"not named", "nas", []string{"FY26-27/Other/b.pdf"}, "FY26-27/Other/b.pdf"},
		{"nothing held", "nas", nil, "not checked"},
		{"outside a year folder", "nas", []string{"Misc/c.pdf"}, "Misc/c.pdf"},
	}
	for _, c := range cases {
		got := CompareSkipped(c.target, "2027-02-01", c.held, named)
		if c.want == "not checked" {
			if !strings.HasPrefix(got, "not checked") {
				t.Errorf("%s: got %q", c.name, got)
			}
			continue
		}
		if c.want == "match" {
			if got != "match" {
				t.Errorf("%s: got %q", c.name, got)
			}
			continue
		}
		if !strings.HasPrefix(got, "diff: ") || !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want a diff with %q", c.name, got, c.want)
		}
	}
}

// Owner rule 2026-12-04: only a missing alert mail is a day difference, and only a row late.
func TestJudgeMails(t *testing.T) {
	cases := []struct {
		name                            string
		expected, late, carried, actual []string
		want                            string // prefix "match" / "diff", and a fragment
		carry                           []string
	}{
		{"exact", []string{"AAM-NAS-01", "report:weekly"}, nil, nil, []string{"report:weekly", "AAM-NAS-01"}, "match", nil},
		{"duplicate is a note", []string{"AAM-NAS-01"}, nil, nil, []string{"AAM-NAS-01", "AAM-NAS-01"}, "match (notes: extra [AAM-NAS-01])", nil},
		{"unexpected alert is a note", nil, nil, nil, []string{"AAM-SYS-03"}, "match (notes: extra [AAM-SYS-03])", nil},
		{"missing alert waits a row", []string{"AAM-NAS-01"}, nil, nil, nil, "match (notes: expected in the next row", []string{"AAM-NAS-01"}},
		{"alert a row late is fine", nil, nil, []string{"AAM-NAS-01"}, []string{"AAM-NAS-01"}, "match", nil},
		{"alert still missing a row later", nil, nil, []string{"AAM-NAS-01"}, nil, "diff: missing alert [AAM-NAS-01 (expected a row ago)]", nil},
		{"missing report or resolved is a note", []string{"report:weekly", "RESOLVED:AAM-NAS-01"}, nil, nil, nil, "match (notes: missing report:weekly; missing RESOLVED:AAM-NAS-01", nil},
		{"~ label carried", nil, []string{"AAM-SYS-03"}, nil, nil, "match (notes: expected in the next row", []string{"AAM-SYS-03"}},
	}
	for _, c := range cases {
		v, carry := JudgeMails(c.expected, c.late, c.carried, c.actual)
		if !strings.HasPrefix(v, c.want) || !reflect.DeepEqual(carry, c.carry) {
			t.Errorf("%s: got %q carry %q, want %q carry %q", c.name, v, carry, c.want, c.carry)
		}
	}
}

// P8 on "?" rows: the CMOS boot row (2027-02-23) expects AAM-CLK-03; the next row (02-24) is "?". A CLK-03 that
// came on neither row is a difference; one that came a row late is not; and the lane's last row cannot carry.
func TestUnjudgedRowStillOwesCarriedAlerts(t *testing.T) {
	v, carry := JudgeMails([]string{"AAM-CLK-03"}, nil, nil, nil) // row 02-23: not sent yet
	if !strings.HasPrefix(v, "match") || len(carry) != 1 {
		t.Fatalf("row 02-23: %q %q", v, carry)
	}
	if got := UnjudgedRow(carry, nil); !strings.HasPrefix(got, "diff: missing alert [AAM-CLK-03") {
		t.Errorf("row 02-24 (?) without the mail: %q", got)
	}
	if got := UnjudgedRow(carry, []string{"AAM-CLK-03", "AAM-SYS-03"}); got != "not judged (scenario: ?)" {
		t.Errorf("row 02-24 (?) with the late mail: %q", got)
	}
	if got := UnjudgedRow(nil, nil); got != "not judged (scenario: ?)" {
		t.Errorf("nothing carried: %q", got)
	}
	if got := LaneEnd("match", []string{"AAM-NAS-01"}); !strings.HasPrefix(got, "diff: missing alert") {
		t.Errorf("lane end with a carried alert: %q", got)
	}
	if got := LaneEnd("match", []string{"RESOLVED:AAM-NAS-01"}); got != "match" {
		t.Errorf("lane end with a carried non-alert: %q", got)
	}
}

func TestYearReads(t *testing.T) {
	places, states := YearReads(map[string]string{
		"FY27-28/source": "folder", "FY27-28/nas": "folder", "FY26-27/nas": "held", "FY26-27/cloud": "folder retired",
	})
	if !reflect.DeepEqual(places, []string{"cloud", "nas", "source"}) {
		t.Errorf("places %q", places)
	}
	if !reflect.DeepEqual(states, [][2]string{{"FY26-27", "cloud"}, {"FY26-27", "nas"}}) {
		t.Errorf("states %q", states)
	}
}
