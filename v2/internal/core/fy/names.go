package fy

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// maxFolderName bounds the work done on absurdly long names.
const maxFolderName = 64

// twoDigitPivot decides the century of a two-digit year when nothing else
// says: 00-69 mean 2000-2069 and 70-99 mean 1970-1999. So "99-00" is
// 1999-2000, not 2099-2100. (Parse, the canonical form, always assumes 20xx;
// a 99-00 folder is not expected in real use, and this pivot only has to be
// fixed and documented.)
const twoDigitPivot = 70

// folderRe: "FY", an optional single space, "-" or "_", the start year (two or
// four ASCII digits), a separator ("-" or "_" optionally padded by single
// spaces, or one space), and the end year. Case is ignored. [0-9] is used
// because it is ASCII only; Unicode digits and spaces do not match.
var folderRe = regexp.MustCompile(`(?i)^FY[ _-]?([0-9]{4}|[0-9]{2})(?: ?[-_] ?| )([0-9]{4}|[0-9]{2})$`)

// likeYearRe: "FY", then any run of separators, then a digit.
var likeYearRe = regexp.MustCompile(`(?i)^FY[ _-]*[0-9]`)

// trimSpaces removes leading and trailing ASCII spaces only (not tabs, not
// non-breaking spaces).
func trimSpaces(s string) string { return strings.Trim(s, " ") }

// MatchFolder reports whether name is a variation of a year folder name that
// the program picks up (P113) and which year it is. Accepted: FY26-27, fy26-27,
// FY 26-27, FY_26_27, FY-26-27, FY 2026-27, FY2026-2027, "Fy 26 - 27". The two
// years must be one apart. Anything else, such as a suffix or prefix, does not match.
func MatchFolder(name string) (FY, bool) {
	s := trimSpaces(name)
	if len(s) > maxFolderName {
		return FY{}, false
	}
	m := folderRe.FindStringSubmatch(s)
	if m == nil {
		return FY{}, false
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	var start int
	switch {
	case len(m[1]) == 4:
		start = a
	case len(m[2]) == 4:
		start = b - 1
		if start%100 != a {
			return FY{}, false
		}
	case a < twoDigitPivot:
		start = 2000 + a
	default:
		start = 1900 + a
	}
	if len(m[2]) == 4 {
		if b != start+1 {
			return FY{}, false
		}
	} else if b != (start+1)%100 {
		return FY{}, false
	}
	return FY{StartYear: start}, true
}

// LooksLikeYear is true for a name that is not a match but starts with FY
// followed, after optional separators, by a digit. Such names are shown to
// the user as unrecognised year folders (FY-4).
func LooksLikeYear(name string) bool {
	s := trimSpaces(name)
	if len(s) > maxFolderName {
		s = s[:maxFolderName]
		return likeYearRe.MatchString(s)
	}
	if _, ok := MatchFolder(s); ok {
		return false
	}
	return likeYearRe.MatchString(s)
}

// Resolution is what was found in the source for one open year.
type Resolution struct {
	// Names are the matching folder names, sorted, without duplicates.
	Names []string
}

// None reports that no folder was found for the year.
func (r Resolution) None() bool { return len(r.Names) == 0 }

// One reports that exactly one folder was found.
func (r Resolution) One() bool { return len(r.Names) == 1 }

// Several reports more than one folder for the year: back up all and warn (SC-28).
func (r Resolution) Several() bool { return len(r.Names) > 1 }

// ResolveFolders gives, for each open year, the source folder names that
// match it. Every year in years has an entry, possibly empty. Names are
// sorted so the result does not depend on listing order.
func ResolveFolders(names []string, years []FY) map[FY]Resolution {
	out := make(map[FY]Resolution, len(years))
	for _, y := range years {
		out[y] = Resolution{}
	}
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n] {
			continue
		}
		seen[n] = true
		y, ok := MatchFolder(n)
		if !ok {
			continue
		}
		r, open := out[y]
		if !open {
			continue
		}
		r.Names = append(r.Names, n)
		out[y] = r
	}
	for y, r := range out {
		sort.Strings(r.Names)
		out[y] = r
	}
	return out
}

// DestName is the destination folder name for a year. It is fixed at the
// first backup (P117): a remembered name is returned unchanged, otherwise
// the source name as found.
func DestName(remembered, sourceName string) string {
	if remembered != "" {
		return remembered
	}
	return sourceName
}

// SameYearFolder reports whether both names match and are the same year (P85).
func SameYearFolder(a, b string) bool {
	ya, oka := MatchFolder(a)
	yb, okb := MatchFolder(b)
	return oka && okb && ya == yb
}

// StyledName gives the folder name of year f written in the naming style of template, a folder
// name that MatchFolder accepts (P182): everything around the two year groups is kept as it is
// (prefix case, the first separator, the middle separator) and each year group keeps its width
// of two or four digits. So "FY 26-27" gives "FY 27-28", "fy26-27" gives "fy27-28" and
// "FY2026-27" gives "FY2027-28". Leading and trailing spaces of template are dropped. When
// template does not match, or the styled name would not read back as f (a two-digit century
// rollover such as 2099-00, see twoDigitPivot), the canonical f.Name() is returned with false.
func StyledName(template string, f FY) (string, bool) {
	s := trimSpaces(template)
	if _, ok := MatchFolder(s); !ok {
		return f.Name(), false
	}
	ix := folderRe.FindStringSubmatchIndex(s)
	year := func(y, width int) string {
		if width == 4 {
			return fmt.Sprintf("%04d", y)
		}
		return fmt.Sprintf("%02d", y%100)
	}
	out := s[:ix[2]] + year(f.StartYear, ix[3]-ix[2]) + s[ix[3]:ix[4]] + year(f.StartYear+1, ix[5]-ix[4]) + s[ix[5]:]
	if got, ok := MatchFolder(out); !ok || got != f {
		return f.Name(), false
	}
	return out, true
}

// FolderPlan is what to do about the source folder of one year (P17, P182).
type FolderPlan struct {
	// Name is the folder to use: the existing match when Exists, else the name to create.
	Name string
	// Exists reports that a folder matching the year is already present; nothing is created.
	Exists bool
	// Others are further existing folders that match the same year (two folders for one year).
	Others []string
}

// PlanFolder decides the source folder of year f from the names of the source's direct
// subfolders (P17, P85, P182). Any folder that matches f is used as it is and nothing is
// created; with several, the first in sorted order is Name and the rest are Others. When none
// matches, Name is f in the naming style of the previous year's folder (the current year when f
// is the next one; StyledName), the first in sorted order if there are several, or the
// canonical FYyy-yy when there is no previous-year folder to copy.
func PlanFolder(dirs []string, f FY) FolderPlan {
	res := ResolveFolders(dirs, []FY{f, f.Prev()})
	if r := res[f]; !r.None() {
		p := FolderPlan{Name: r.Names[0], Exists: true}
		if r.Several() {
			p.Others = r.Names[1:]
		}
		return p
	}
	if r := res[f.Prev()]; !r.None() {
		name, _ := StyledName(r.Names[0], f)
		return FolderPlan{Name: name}
	}
	return FolderPlan{Name: f.Name()}
}
