package fy

import (
	"reflect"
	"testing"
)

// PlanPass is the one folder rule of a year's pass (P17, P78, P85, P115, P116, P117, P178, P182, P192, FY-3).
func TestPlanPass(t *testing.T) {
	cur := FY{StartYear: 2026}
	next := FY{StartYear: 2027}
	pf := func(src, dest string) PassFolder { return PassFolder{Source: src, Dest: dest} }
	for _, tc := range []struct {
		name string
		dirs []string
		f    FY
		rem  string
		any  bool // backed up to the other destination
		want PassPlan
	}{
		{
			name: "client style, first backup: the source name is used and remembered (FY-3)",
			dirs: []string{"Archive", "FY 26-27", "FY 27-28"}, f: cur,
			want: PassPlan{Folder: pf("FY 26-27", "FY 26-27"), Remember: "FY 26-27"},
		},
		{
			name: "next year beside it",
			dirs: []string{"Archive", "FY 26-27", "FY 27-28"}, f: next,
			want: PassPlan{Folder: pf("FY 27-28", "FY 27-28"), Remember: "FY 27-28"},
		},
		{
			name: "canonical name, first backup",
			dirs: []string{"FY26-27"}, f: cur,
			want: PassPlan{Folder: pf("FY26-27", "FY26-27"), Remember: "FY26-27"},
		},
		{
			name: "capitals and spacing changed after the first backup: same destination (P117)",
			dirs: []string{"Archive", "fy26-27"}, f: cur, rem: "FY 26-27",
			want: PassPlan{Folder: pf("fy26-27", "FY 26-27"), BackedUp: true},
		},
		{
			name: "remembered name unchanged",
			dirs: []string{"FY 26-27"}, f: cur, rem: "FY 26-27",
			want: PassPlan{Folder: pf("FY 26-27", "FY 26-27"), BackedUp: true},
		},
		{
			name: "backed-up folder renamed to something else: missing, looked for under its remembered name (P78, P115)",
			dirs: []string{"Archive", "FY 26-27 old", "FY 27-28"}, f: cur, rem: "FY 26-27",
			want: PassPlan{Folder: pf("FY 26-27", "FY 26-27"), Missing: true, BackedUp: true},
		},
		{
			name: "never backed-up next year deleted: the name a new folder would get, client style (P116, P182)",
			dirs: []string{"Archive", "FY 26-27"}, f: next,
			want: PassPlan{Folder: pf("FY 27-28", "FY 27-28"), Missing: true},
		},
		{
			name: "backed-up next year deleted: looked for, never planned for creation (P78)",
			dirs: []string{"Archive", "FY 26-27"}, f: next, rem: "FY 27-28",
			want: PassPlan{Folder: pf("FY 27-28", "FY 27-28"), Missing: true, BackedUp: true},
		},
		{
			name: "no folder and no style to copy: canonical",
			dirs: []string{"Archive"}, f: cur,
			want: PassPlan{Folder: pf("FY26-27", "FY26-27"), Missing: true},
		},
		{
			name: "other folders are not year folders (P178)",
			dirs: []string{"Archive", "Clients", "FY26-27 archive"}, f: cur,
			want: PassPlan{Folder: pf("FY26-27", "FY26-27"), Missing: true},
		},
		{
			name: "backed up to the other destination only, folder gone: stops here too, never planned for creation (P78)",
			dirs: []string{"Archive", "FY 26-27"}, f: next, any: true,
			want: PassPlan{Folder: pf("FY 27-28", "FY 27-28"), Missing: true, BackedUp: true},
		},
		{
			name: "backed up to the other destination only, folder present: first copy here uses its own name",
			dirs: []string{"FY 26-27"}, f: cur, any: true,
			want: PassPlan{Folder: pf("FY 26-27", "FY 26-27"), BackedUp: true, Remember: "FY 26-27"},
		},
		{
			name: "two folders for one year: the year stops (P192)",
			dirs: []string{"FY26-27", "FY 26-27", "Archive"}, f: cur,
			want: PassPlan{Folder: pf("FY 26-27", "FY 26-27"), Several: []string{"FY 26-27", "FY26-27"}, Remember: "FY 26-27"},
		},
		{
			name: "two folders for a backed-up year: the year stops (P192)",
			dirs: []string{"FY26-27", "FY 26-27"}, f: cur, rem: "FY26-27",
			want: PassPlan{Folder: pf("FY 26-27", "FY26-27"), Several: []string{"FY 26-27", "FY26-27"}, BackedUp: true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, dirs := range [][]string{tc.dirs, reversed(tc.dirs)} {
				if got := PlanPass(dirs, tc.f, tc.rem, tc.any || tc.rem != ""); !reflect.DeepEqual(got, tc.want) {
					t.Errorf("PlanPass(%q, %s, %q, %v)\n got %+v\nwant %+v", dirs, tc.f.Name(), tc.rem, tc.any, got, tc.want)
				}
			}
		})
	}
}

func TestRememberedOrLegacy(t *testing.T) {
	cur := FY{StartYear: 2026}
	for _, tc := range []struct {
		rem    string
		copied bool
		want   string
	}{
		{"", false, ""},
		{"", true, "FY26-27"}, // copied before P117: the old build always wrote the canonical name
		{"FY 26-27", true, "FY 26-27"},
		{"FY 26-27", false, "FY 26-27"},
	} {
		if got := RememberedOrLegacy(tc.rem, cur, tc.copied); got != tc.want {
			t.Errorf("RememberedOrLegacy(%q, %v) = %q, want %q", tc.rem, tc.copied, got, tc.want)
		}
	}
}

func reversed(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[len(in)-1-i] = s
	}
	return out
}
