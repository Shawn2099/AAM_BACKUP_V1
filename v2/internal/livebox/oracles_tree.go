//go:build livebox

package livebox

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/nas"
)

// TreeMode is the depth of a tree comparison (GO-TREE-01, GO-TREE-03).
type TreeMode string

const (
	// TreeCheap compares the file count, total bytes and newest mtime. Ordinary days.
	TreeCheap TreeMode = "cheap"
	// TreeFull compares the sha256 of every file. Special days.
	TreeFull TreeMode = "full"
)

// TreeIgnoreName is the marker file the target folders carry. Every tree comparison skips it.
const TreeIgnoreName = ".AAM_TARGET_MOUNTED"

// TreeSnapshot is the state of one tree at one moment. Hashes is filled only in TreeFull mode.
type TreeSnapshot struct {
	Mode   TreeMode
	Files  int
	Bytes  int64
	Newest time.Time
	Hashes map[string]string // slash-relative path -> sha256 hex
}

// TakeTreeSnapshot reads root in the given mode. A missing or unreadable root is an error.
func TakeTreeSnapshot(root string, mode TreeMode) (TreeSnapshot, error) {
	if mode != TreeCheap && mode != TreeFull {
		return TreeSnapshot{}, fmt.Errorf("tree mode %q unknown", mode)
	}
	snap := TreeSnapshot{Mode: mode}
	if mode == TreeFull {
		snap.Hashes = map[string]string{}
	}
	err := treeWalkFiles(root, func(rel, full string, info fs.FileInfo) error {
		snap.Files++
		snap.Bytes += info.Size()
		if info.ModTime().After(snap.Newest) {
			snap.Newest = info.ModTime()
		}
		if mode == TreeFull {
			h, err := treeSHA256(full)
			if err != nil {
				return err
			}
			snap.Hashes[rel] = h
		}
		return nil
	})
	if err != nil {
		return TreeSnapshot{}, err
	}
	return snap, nil
}

// differs describes how o differs from s, or returns "" when they are the same in s.Mode.
func (s TreeSnapshot) differs(o TreeSnapshot) string {
	if s.Mode == TreeFull {
		missing, extra, differing := treeDiffHashes(s.Hashes, o.Hashes)
		if len(missing)+len(extra)+len(differing) == 0 {
			return ""
		}
		return fmt.Sprintf("missing=%v extra=%v differing=%v", missing, extra, differing)
	}
	var parts []string
	if s.Files != o.Files {
		parts = append(parts, fmt.Sprintf("files %d (want %d)", o.Files, s.Files))
	}
	if s.Bytes != o.Bytes {
		parts = append(parts, fmt.Sprintf("bytes %d (want %d)", o.Bytes, s.Bytes))
	}
	if !s.Newest.Equal(o.Newest) {
		parts = append(parts, fmt.Sprintf("newest mtime %s (want %s)",
			o.Newest.Format(time.RFC3339), s.Newest.Format(time.RFC3339)))
	}
	return strings.Join(parts, "; ")
}

// CheckTreeMatch (GO-TREE-01): after a SUCCESS pass, the source FY folder equals every copy of it
// (bucket and NAS). copies holds the FY folder of each mirror that the pass wrote to.
func CheckTreeMatch(source string, copies []string, mode TreeMode) Check {
	c := Check{
		ID:       "GO-TREE-01",
		Expected: fmt.Sprintf("%s equals %v (mode %s, %s ignored)", source, copies, mode, TreeIgnoreName),
	}
	src, err := TakeTreeSnapshot(source, mode)
	if err != nil {
		return treeFail(c, fmt.Sprintf("source unreadable: %v", err))
	}
	var problems []string
	if len(copies) == 0 {
		problems = append(problems, "no copies supplied to compare (fail closed)")
	}
	for _, cp := range copies {
		got, err := TakeTreeSnapshot(cp, mode)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s unreadable: %v", cp, err))
			continue
		}
		if d := src.differs(got); d != "" {
			problems = append(problems, fmt.Sprintf("%s: %s", cp, d))
		}
	}
	c.Observed = fmt.Sprintf("%d copies compared in mode %s", len(copies), mode)
	return treeVerdict(c, problems)
}

// CheckEmptyDirs (GO-TREE-02): NAS only. The empty folders of the source must exist in the NAS copy and
// the other way round. --create-empty-src-dirs is on the SMB argv only, so no cloud check exists.
func CheckEmptyDirs(source, nasDir string) Check {
	c := Check{ID: "GO-TREE-02", Expected: fmt.Sprintf("empty folders of %s equal those of %s", source, nasDir)}
	src, err := treeEmptyDirs(source)
	if err != nil {
		return treeFail(c, fmt.Sprintf("source unreadable: %v", err))
	}
	dst, err := treeEmptyDirs(nasDir)
	if err != nil {
		return treeFail(c, fmt.Sprintf("nas unreadable: %v", err))
	}
	missing := treeKeysNotIn(src, dst)
	extra := treeKeysNotIn(dst, src)
	c.Observed = fmt.Sprintf("%d empty source folders, %d empty nas folders", len(src), len(dst))
	var problems []string
	if len(missing)+len(extra) > 0 {
		problems = append(problems, fmt.Sprintf("empty_dirs missing=%v extra=%v", missing, extra))
	}
	return treeVerdict(c, problems)
}

// CheckFrozen (GO-TREE-03): a tree that is no longer written (fy_state retired) still equals the
// snapshot taken when it was retired. label names the tree in the evidence.
func CheckFrozen(label string, snapshot TreeSnapshot, root string) Check {
	c := Check{
		ID:       "GO-TREE-03",
		Expected: fmt.Sprintf("%s unchanged since snapshot (mode %s)", label, snapshot.Mode),
	}
	now, err := TakeTreeSnapshot(root, snapshot.Mode)
	if err != nil {
		return treeFail(c, fmt.Sprintf("%s unreadable: %v", label, err))
	}
	c.Observed = fmt.Sprintf("%s: %d files, %d bytes", label, now.Files, now.Bytes)
	var problems []string
	if d := snapshot.differs(now); d != "" {
		problems = append(problems, fmt.Sprintf("%s changed since snapshot: %s", label, d))
	}
	return treeVerdict(c, problems)
}

// CheckVersionsPlacement (GO-TREE-04): every stamp folder sits under nas.VersionsRoot(root, fy), every
// child of that folder parses with nas.ParseStamp, and nothing named like the versions folder or like a
// stamp folder sits inside the mirror folder mirrorFY (root\<FY>).
func CheckVersionsPlacement(root, mirrorFY string) Check {
	vr := nas.VersionsRoot(root, nas.ModeFY)
	c := Check{
		ID:       "GO-TREE-04",
		Expected: fmt.Sprintf("stamp folders under %s only; none inside %s", vr, mirrorFY),
	}
	var problems []string

	children, err := os.ReadDir(vr)
	switch {
	case err == nil:
		for _, e := range children {
			if !e.IsDir() {
				problems = append(problems, fmt.Sprintf("file directly in versions root: %s", e.Name()))
				continue
			}
			if _, ok := nas.ParseStamp(e.Name(), nas.ModeFY); !ok {
				problems = append(problems, fmt.Sprintf("versions child does not parse as stamp: %s", e.Name()))
			}
		}
	case os.IsNotExist(err):
		// No versions folder yet: nothing can sit in the wrong place.
	default:
		return treeFail(c, fmt.Sprintf("versions root unreadable: %v", err))
	}

	versionsName := vr[strings.LastIndexAny(vr, `\/`)+1:]
	mirrorSeen := 0
	walkErr := filepath.WalkDir(mirrorFY, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() || p == mirrorFY {
			return nil
		}
		mirrorSeen++
		if strings.EqualFold(d.Name(), versionsName) {
			problems = append(problems, fmt.Sprintf("versions folder inside mirror: %s", p))
		} else if _, ok := nas.ParseStamp(d.Name(), nas.ModeFY); ok {
			problems = append(problems, fmt.Sprintf("stamp folder inside mirror: %s", p))
		}
		return nil
	})
	if walkErr != nil && !os.IsNotExist(walkErr) {
		return treeFail(c, fmt.Sprintf("mirror unreadable: %v", walkErr))
	}
	c.Observed = fmt.Sprintf("%d versions children, %d folders scanned in mirror", len(children), mirrorSeen)
	return treeVerdict(c, problems)
}

// CheckVersionsPurge (GO-TREE-05): no stamp folder younger than retentionDays civil days (IST) is gone.
// before lists the stamp folder names that existed before the maintenance run; the current listing is
// read from nas.VersionsRoot(root, fy). A positive purge is only expected where the calendar says so.
func CheckVersionsPurge(root string, before []string, retentionDays int, now time.Time) Check {
	vr := nas.VersionsRoot(root, nas.ModeFY)
	c := Check{
		ID:       "GO-TREE-05",
		Expected: fmt.Sprintf("no stamp folder under %s younger than %d days is removed", vr, retentionDays),
	}
	present := map[string]bool{}
	entries, err := os.ReadDir(vr)
	switch {
	case err == nil:
		for _, e := range entries {
			if e.IsDir() {
				present[e.Name()] = true
			}
		}
	case os.IsNotExist(err):
	default:
		return treeFail(c, fmt.Sprintf("versions root unreadable: %v", err))
	}

	nowDay := treeCivilDay(now)
	var gone, problems []string
	for _, name := range before {
		if present[name] {
			continue
		}
		gone = append(gone, name)
		stamp, ok := nas.ParseStamp(name, nas.ModeFY)
		if !ok {
			problems = append(problems, fmt.Sprintf("removed folder does not parse as stamp: %s", name))
			continue
		}
		age := nowDay - treeCivilDay(stamp)
		if age < int64(retentionDays) {
			problems = append(problems, fmt.Sprintf("%s removed at age %d days (retention %d)", name, age, retentionDays))
		}
	}
	c.Observed = fmt.Sprintf("%d removed %v, %d kept", len(gone), gone, len(present))
	return treeVerdict(c, problems)
}

// treeWalkFiles calls fn for every regular file under root except the marker file. It fails when root
// cannot be walked, so a missing tree is never mistaken for an empty one.
func treeWalkFiles(root string, fn func(rel, full string, info fs.FileInfo) error) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Name() == TreeIgnoreName {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		return fn(filepath.ToSlash(rel), p, info)
	})
}

// treeEmptyDirs returns the slash-relative paths of folders under root that hold nothing but the marker.
func treeEmptyDirs(root string) (map[string]bool, error) {
	out := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() || p == root || d.Name() == TreeIgnoreName {
			return nil
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return err
		}
		live := 0
		for _, e := range entries {
			if e.Name() != TreeIgnoreName {
				live++
			}
		}
		if live == 0 {
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			out[filepath.ToSlash(rel)] = true
		}
		return nil
	})
	return out, err
}

func treeSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// treeDiffHashes compares two hash maps: a is the reference, b the copy.
func treeDiffHashes(a, b map[string]string) (missing, extra, differing []string) {
	for k, va := range a {
		vb, ok := b[k]
		switch {
		case !ok:
			missing = append(missing, k)
		case va != vb:
			differing = append(differing, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			extra = append(extra, k)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	sort.Strings(differing)
	return missing, extra, differing
}

// treeKeysNotIn returns the sorted keys of a that are not in b.
func treeKeysNotIn(a, b map[string]bool) []string {
	var out []string
	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// treeCivilDay is the IST calendar date of t as days since 1970-01-01.
func treeCivilDay(t time.Time) int64 {
	d := t.In(buildinfo.IST())
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400
}

// treeVerdict sets PASS when there are no problems, FAIL with the problems as evidence otherwise.
func treeVerdict(c Check, problems []string) Check {
	if len(problems) == 0 {
		c.Verdict = Pass
		return c
	}
	c.Verdict = Fail
	c.Evidence = problems
	return c
}

// treeFail is a FAIL with one reason, used when the trees cannot be read at all.
func treeFail(c Check, reason string) Check {
	c.Verdict = Fail
	c.Observed = reason
	c.Evidence = []string{reason}
	return c
}
