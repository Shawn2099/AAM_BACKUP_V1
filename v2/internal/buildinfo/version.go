package buildinfo

import (
	"strconv"
	"strings"
)

// ParseBanner returns the version in the first line of `aam version` output ("aam 2.1.0 (commit ...)").
func ParseBanner(out string) (string, bool) {
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	f := strings.Fields(line)
	if len(f) < 2 || f[0] != "aam" {
		return "", false
	}
	return f[1], true
}

// AtLeast tells whether version v ("2.1.0", "2.1.3-rc1") is at least major.minor. A text that does not start
// with two numbers (for example the "0.0.0-dev" of an unstamped build) is not "at least" anything but 0.0.
func AtLeast(v string, major, minor int) bool {
	core := v
	if i := strings.IndexAny(core, "-+"); i >= 0 {
		core = core[:i]
	}
	p := strings.Split(core, ".")
	if len(p) < 2 {
		return false
	}
	ma, err1 := strconv.Atoi(p[0])
	mi, err2 := strconv.Atoi(p[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return ma > major || (ma == major && mi >= minor)
}
