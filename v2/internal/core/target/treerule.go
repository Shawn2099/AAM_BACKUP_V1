package target

import (
	"path"
	"strings"
)

// MatchTreeRule reports whether one rclone --exclude rule of the backup tree filter (rclone.appendTree) matches the
// entry rel, a '/'-separated path relative to the sync root, as rclone v1.76.0 with --ignore-case reads it:
//
//   - a rule without '/' ("~$*", "Thumbs.db") matches a file whose name matches, at any depth;
//   - "/x" matches the file x at the root only;
//   - "/x/**" matches the folder x at the root (and so everything below it).
//
// A file rule never matches a folder: rclone still lists a folder named "~$x" and copies what is in it. Matching
// ignores letter case. The source walk of the empty-source guard (G1) uses it so that a file the sync would not
// copy is not counted as a real file (review R1-1).
func MatchTreeRule(rule, rel string, isDir bool) bool {
	rule = strings.ToLower(rule)
	rel = strings.ToLower(strings.Trim(rel, "/"))
	anchored := strings.HasPrefix(rule, "/")
	body := strings.TrimPrefix(rule, "/")
	if dir, ok := strings.CutSuffix(body, "/**"); ok {
		if !anchored || !isDir {
			return false
		}
		m, err := path.Match(dir, rel)
		return err == nil && m
	}
	if isDir {
		return false
	}
	if anchored {
		m, err := path.Match(body, rel)
		return err == nil && m
	}
	if strings.Contains(body, "/") {
		return false
	}
	m, err := path.Match(body, path.Base(rel))
	return err == nil && m
}
