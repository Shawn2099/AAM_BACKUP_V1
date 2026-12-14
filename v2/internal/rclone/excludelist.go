package rclone

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// ErrBadExcludePath is returned by BuildExcludeList for a path it will not turn into a rule.
var ErrBadExcludePath = errors.New("rclone: path cannot be an exclude rule")

// BuildExcludeList builds the content of an `--exclude-from` file for the skip rerun.
//
// One rule per line, anchored at the sync root: `/path` for a file, `/path/**` for a folder. The glob
// characters `\ * ? [ ] { }` are escaped with a backslash. Slashes are '/', the text is UTF-8 without BOM,
// lines end with LF. Order is by path (then kind), so the same input gives the same bytes. Exact duplicates
// and paths below an excluded folder are dropped (folder matching ignores case, as the rerun runs with
// --ignore-case).
//
// It refuses (error, no output) an empty list and any path that is empty, has a NUL, CR, LF or other control
// character, a backslash (rclone objects use '/'), a "." or ".." segment, an empty segment or invalid UTF-8.
// A file name ending in a space ends its rule with "[ ]" ("--exclude-from" trims line ends, P159).
// A refused path means no rerun: it is better to end the pass PARTIAL than to exclude the wrong thing.
func BuildExcludeList(paths []SkipCandidate) ([]byte, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("%w: empty list", ErrBadExcludePath)
	}
	type item struct {
		path string
		kind SkipKind
	}
	items := make([]item, 0, len(paths))
	for _, c := range paths {
		p, err := cleanExcludePath(c.Path)
		if err != nil {
			return nil, err
		}
		if c.Kind != SkipFile && c.Kind != SkipFolder {
			return nil, fmt.Errorf("%w: kind %q of %q", ErrBadExcludePath, c.Kind, c.Path)
		}
		items = append(items, item{p, c.Kind})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].path != items[j].path {
			return items[i].path < items[j].path
		}
		return items[i].kind < items[j].kind
	})
	var folders []string // lowercase, in order
	for _, it := range items {
		if it.kind == SkipFolder {
			folders = append(folders, strings.ToLower(it.path))
		}
	}
	covered := func(p string) bool {
		lp := strings.ToLower(p)
		for _, f := range folders {
			if strings.HasPrefix(lp, f+"/") {
				return true
			}
		}
		return false
	}
	var out strings.Builder
	var prev item
	for i, it := range items {
		if i > 0 && it == prev {
			continue
		}
		prev = it
		if covered(it.path) {
			continue
		}
		out.WriteByte('/')
		if it.kind == SkipFolder {
			out.WriteString(escapeGlob(it.path))
			out.WriteString("/**")
		} else {
			out.WriteString(fileRule(it.path))
		}
		out.WriteByte('\n')
	}
	return []byte(out.String()), nil
}

func cleanExcludePath(p string) (string, error) {
	if !utf8.ValidString(p) {
		return "", fmt.Errorf("%w: invalid UTF-8 in %q", ErrBadExcludePath, p)
	}
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return "", fmt.Errorf("%w: empty path", ErrBadExcludePath)
	}
	for _, r := range p {
		switch {
		case r == '\\':
			return "", fmt.Errorf("%w: backslash in %q", ErrBadExcludePath, p)
		case r < 0x20 || r == 0x7f:
			return "", fmt.Errorf("%w: control character %U in %q", ErrBadExcludePath, r, p)
		case r == 0x85 || r == 0x2028 || r == 0x2029 || r == 0xFEFF:
			return "", fmt.Errorf("%w: line-break or BOM character %U in %q", ErrBadExcludePath, r, p)
		}
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: bad segment %q in %q", ErrBadExcludePath, seg, p)
		}
	}
	return p, nil
}

// fileRule is the escaped rule text of a file path. A final space becomes the class "[ ]": --exclude-from trims
// the end of each line, so a bare trailing space would be lost and the rule would not match (P159, E4).
func fileRule(p string) string {
	if strings.HasSuffix(p, " ") {
		return escapeGlob(p[:len(p)-1]) + "[ ]"
	}
	return escapeGlob(p)
}

// escapeGlob puts a backslash before every rclone glob metacharacter.
func escapeGlob(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\', '*', '?', '[', ']', '{', '}':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
