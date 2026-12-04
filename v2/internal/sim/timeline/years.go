//go:build sim

package timeline

import (
	"fmt"
	"sort"
	"strings"

	"aam/internal/sim/scenario"
)

// The year-state oracle (audit F9). A calendar row may say, per year and place, what must be true at that
// morning's judgment (scenario.Expectation.Years, "FY27-28/source" = "folder", "FY26-27/nas" = "retired"):
//   - "folder": exactly one top-level folder of that year at the place (source, NAS main, cloud root), counted
//     by the harness's own year-name rule (scenario.YearStartOf), so "FY 27-28" and "FY2027-28" both count;
//   - "active", "held", "retired": the product's stored state of that previous year for the destination;
//   - "unset": the product has stored no state for that year and destination.
// The folders are listed by the harness itself; only the states are the product's word (read-only).

// YearObs is what the harness saw: the top-level folder names per place, and the stored states by
// "FY/target" (a key the product has not written is absent).
type YearObs struct {
	Folders map[string][]string
	States  map[string]string
}

// YearReads lists what the expectation needs: the places whose folders must be listed and the (FY, target)
// pairs whose state must be read.
func YearReads(exp map[string]string) (places []string, states [][2]string) {
	seen := map[string]bool{}
	for _, k := range yearKeys(exp) {
		fy, place, _ := strings.Cut(k, "/")
		for _, w := range strings.Fields(exp[k]) {
			if w == "folder" {
				if !seen[place] {
					seen[place] = true
					places = append(places, place)
				}
				continue
			}
			states = append(states, [2]string{fy, place})
			break
		}
	}
	return places, states
}

// CompareYears returns "" when nothing is expected, "match", or "diff: ..." listing every failed expectation.
func CompareYears(exp map[string]string, obs YearObs) string {
	if len(exp) == 0 {
		return ""
	}
	var diffs []string
	for _, k := range yearKeys(exp) {
		fy, place, _ := strings.Cut(k, "/")
		start := scenario.YearStartOf(fy)
		for _, w := range strings.Fields(exp[k]) {
			switch w {
			case "folder":
				var got []string
				for _, name := range obs.Folders[place] {
					if start != 0 && scenario.YearStartOf(name) == start {
						got = append(got, name)
					}
				}
				if len(got) != 1 {
					diffs = append(diffs, fmt.Sprintf("%s: %d folders of %s %q, expected exactly one", place, len(got), fy, got))
				}
			default:
				st, ok := obs.States[fy+"/"+place]
				switch {
				case w == "unset" && ok:
					diffs = append(diffs, fmt.Sprintf("%s %s: state %q, expected none stored", place, fy, st))
				case w != "unset" && !ok:
					diffs = append(diffs, fmt.Sprintf("%s %s: no state stored, expected %q", place, fy, w))
				case w != "unset" && st != w:
					diffs = append(diffs, fmt.Sprintf("%s %s: state %q, expected %q", place, fy, st, w))
				}
			}
		}
	}
	if len(diffs) == 0 {
		return "match"
	}
	return "diff: " + strings.Join(diffs, "; ")
}

// Named is one path the product recorded as skipped (store skipped_paths): its destination, year, path
// relative to the year folder, and the last night it was skipped (YYYY-MM-DD).
type Named struct {
	Target, FY, Path, LastNight string
}

// CompareSkipped checks P70's "skipped and named" on a night expected SKIPPED_FILES: every file the journal
// shows locked across the target's run (held, journal paths "FY 26-27/Client/a.pdf") must be among the paths the
// product recorded as skipped for that target on that night. More names are not judged here (audit F10).
// It returns "match", "diff: ..." or, when no file was held (a night skipped for another reason, such as a name
// ending in a dot, which the product does not keep in skipped_paths), "not checked: ..."; the status comparison
// still judges such a night.
func CompareSkipped(target, night string, held []string, named []Named) string {
	if len(held) == 0 {
		return "not checked: no file was held locked across the run"
	}
	have := map[string]bool{}
	for _, s := range named {
		if s.Target == target && s.LastNight == night {
			have[strings.ToLower(s.FY+"/"+s.Path)] = true
		}
	}
	var missing []string
	for _, p := range held {
		top, rest, _ := strings.Cut(p, "/")
		start := scenario.YearStartOf(top)
		if start == 0 || !have[strings.ToLower(scenario.FYName(start)+"/"+rest)] {
			missing = append(missing, p)
		}
	}
	if len(missing) == 0 {
		return "match"
	}
	sort.Strings(missing)
	return fmt.Sprintf("diff: %s did not name as skipped on the night of %s: %s", target, night, strings.Join(missing, ", "))
}

func yearKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
