//go:build sim

// Package judge decides whether a backup is right from the harness's own journal and its own hashes of
// the destination (HARNESS.md section 5). It never asks the product or rclone. H1 has the checks
// "Main copy", "Deletions", "Nothing lost" and "Never backed up" for a destination that is a folder,
// with an optional `_versions` folder.
package judge

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/sim/journal"
)

// Check names.
const (
	MainCopy      = "main_copy"
	Deletions     = "deletions"
	NothingLost   = "nothing_lost"
	NeverBackedUp = "never_backed_up"
)

// Statuses.
const (
	Pass         = "pass"
	Fail         = "fail"
	NotEvaluated = "not_evaluated"
)

// MarkerName is the harness root marker; it is not staff data and is ignored at the destination.
const MarkerName = "_aamsim_root.json"

// Options are the judge's inputs.
type Options struct {
	Journal  *journal.Journal
	Dest     string // the main copy root (mirrors the source root)
	Versions string // the `_versions` root, "" if this destination has none
	Start    time.Time
	End      time.Time
	// Skipped are the paths the product reported as skipped (journal form, "/" or "\" separators).
	Skipped []string
	// Mode "whole" (default) or "year": in year mode only year folders are backed up.
	Mode string
	// Ledger holds what earlier judgments saw in main; nil means no history (Nothing lost not evaluated).
	Ledger        *Ledger
	RetentionDays int // 0: versions are kept for ever
	// ClosedBefore, in year mode, is the starting calendar year of the first financial year the program
	// backs up (the current year when the lane starts). Older year folders are closed years: they reach a
	// destination only by the hand first upload (P191, P194; the install floor retires the previous year at
	// first use, 05 s6.5), so the judge neither expects them nor flags them. 0: none are closed.
	ClosedBefore int
	MaxList      int // offenders listed per check, default 20
}

// Offender is one wrong file.
type Offender struct {
	Path     string   `json:"path"`
	Problem  string   `json:"problem"`
	Expected []string `json:"expected,omitempty"` // sha256 values that would be right
	Found    string   `json:"found,omitempty"`    // sha256 found, or where
}

// Check is the result of one check.
type Check struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Checked int    `json:"checked"`
	Failed  int    `json:"failed"`
	Exempt  int    `json:"exempt,omitempty"`
	// StaleOpen counts files held open across the run whose copy is an earlier known version: a pass, kept visible (P158).
	StaleOpen int        `json:"stale_open_p158,omitempty"`
	Note      string     `json:"note,omitempty"`
	Offenders []Offender `json:"offenders,omitempty"`
}

// Result is the judgment of one run at one destination.
type Result struct {
	Start        time.Time `json:"start"`
	End          time.Time `json:"end"`
	Dest         string    `json:"dest"`
	Versions     string    `json:"versions,omitempty"`
	Mode         string    `json:"mode"`
	Pass         bool      `json:"pass"`
	DestFiles    int       `json:"dest_files"`
	VersionFiles int       `json:"version_files"`
	Checks       []Check   `json:"checks"`
	Notes        []string  `json:"notes,omitempty"`
}

// Check returns the named check.
func (r *Result) Check(name string) *Check {
	for i := range r.Checks {
		if r.Checks[i].Name == name {
			return &r.Checks[i]
		}
	}
	return nil
}

// LedgerEntry is one version the judge has seen in main.
type LedgerEntry struct {
	Path      string    `json:"path"`
	SHA256    string    `json:"sha256"`
	Size      int64     `json:"size"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	// SeenFrom is the start of the run that last saw this version. What a run finds in main comes from the
	// snapshot taken at its start, so a source rename between SeenFrom and LastSeen (the run's end) still
	// moved this version. Empty in ledgers written before it existed: LastSeen is used then.
	SeenFrom time.Time `json:"seen_from,omitempty"`
}

// renameFrom is where to start following the source renames of this version (journal.RenamedTo).
func (e LedgerEntry) renameFrom() time.Time {
	if !e.SeenFrom.IsZero() {
		return e.SeenFrom
	}
	return e.LastSeen
}

// Ledger is the judge's own record of what was backed up, kept between judgments.
type Ledger struct {
	Entries []LedgerEntry `json:"entries"`
}

// LoadLedger reads a ledger; a missing file is an empty ledger.
func LoadLedger(p string) (*Ledger, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return &Ledger{}, nil
	}
	if err != nil {
		return nil, err
	}
	var l Ledger
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, fmt.Errorf("ledger %s: %w", p, err)
	}
	return &l, nil
}

// Save writes the ledger atomically.
func (l *Ledger) Save(p string) error {
	b, err := json.MarshalIndent(l, "", " ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (l *Ledger) clone() *Ledger {
	if l == nil {
		return &Ledger{}
	}
	return &Ledger{Entries: append([]LedgerEntry(nil), l.Entries...)}
}

// IsProductControlFile reports whether rel (slash form, relative to the destination root) is a file the
// product itself writes at the destination root, not staff data: the target marker (core/target.MarkerName),
// the setup write canary (".aam-install-canary-*.tmp", internal/setup) and the cloud install probe
// (".aam-install-probe"). The names are copied, as the harness does not import product packages that make
// decisions. Only the root is exempt; a file of that name inside a folder is staff data.
func IsProductControlFile(rel string) bool {
	if strings.Contains(rel, "/") {
		return false
	}
	n := strings.ToLower(rel)
	return n == ".aam_target_mounted" || n == ".aam-install-probe" ||
		(strings.HasPrefix(n, ".aam-install-canary-") && strings.HasSuffix(n, ".tmp"))
}

// HasUncopiableName reports a path with a part ending in a dot or a space (P159): the program cannot copy
// it, skips it and names it in a mail, so it is never expected at a destination.
func HasUncopiableName(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if part != "" && strings.TrimRight(part, " .") != part {
			return true
		}
	}
	return false
}

// IsNeverBackedUp reports names that must never be at a destination (CORE-11): `~$*`, `~WRL*.tmp`,
// `Thumbs.db`, `desktop.ini`, in any case.
func IsNeverBackedUp(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, "~$") || (strings.HasPrefix(n, "~wrl") && strings.HasSuffix(n, ".tmp")) ||
		n == "thumbs.db" || n == "desktop.ini"
}

var yearRe = regexp.MustCompile(`(?i)^FY[ _-]?([0-9]{2}|[0-9]{4})(?: ?[-_] ?| )([0-9]{2}|[0-9]{4})$`)

// yearStart returns the starting calendar year of the year folder named by the first element of rel, 0 if
// there is none.
func yearStart(rel string) int {
	i := strings.IndexByte(rel, '/')
	if i <= 0 {
		return 0
	}
	m := yearRe.FindStringSubmatch(strings.TrimSpace(rel[:i]))
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	if len(m[1]) == 2 {
		n += 2000
	}
	return n
}

func inYearFolder(rel string) bool {
	i := strings.IndexByte(rel, '/')
	return i > 0 && yearRe.MatchString(strings.TrimSpace(rel[:i]))
}

type destFile struct {
	rel  string
	sha  string
	size int64
	err  error
}

type tree struct {
	exact  map[string]*destFile
	folded map[string][]*destFile
}

func (t *tree) lookup(p string) (*destFile, bool) {
	if f, ok := t.exact[p]; ok {
		return f, true
	}
	if fs := t.folded[strings.ToLower(p)]; len(fs) == 1 {
		return fs[0], true
	}
	return nil, false
}

// walk hashes every file under root. skip is an absolute folder not to enter.
func walk(root, skip string) (*tree, error) {
	t := &tree{exact: map[string]*destFile{}, folded: map[string][]*destFile{}}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			f := &destFile{rel: filepath.ToSlash(rel), err: err}
			t.exact[f.rel] = f
			return nil
		}
		if d.IsDir() {
			if skip != "" && strings.EqualFold(filepath.Clean(p), filepath.Clean(skip)) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		f := &destFile{rel: filepath.ToSlash(rel)}
		if d.Type()&fs.ModeType != 0 {
			f.err = fmt.Errorf("not a regular file (%v)", d.Type())
		} else {
			fh, oerr := os.Open(p)
			if oerr != nil {
				f.err = oerr
			} else {
				f.sha, f.size, f.err = journal.HashReader(fh)
				_ = fh.Close()
			}
		}
		t.exact[f.rel] = f
		t.folded[strings.ToLower(f.rel)] = append(t.folded[strings.ToLower(f.rel)], f)
		return nil
	})
	return t, err
}

type versionFile struct {
	stamp string
	destFile
}

var fyStampRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}_\d{4}_(FY\d{2}-\d{2})$`)

// walkVersions reads `<versions>\<stamp>\...`. In the product's year layout a stamp folder is
// `<stamp>_FYxx-yy` and holds paths inside that year folder (internal/nas/versions.go); the year is put
// back in front so paths compare with the journal's.
func walkVersions(root string) (map[string][]versionFile, int, error) {
	out := map[string][]versionFile{}
	ents, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return out, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	n := 0
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		prefix := ""
		if m := fyStampRe.FindStringSubmatch(e.Name()); m != nil {
			prefix = m[1] + "/"
		}
		t, err := walk(filepath.Join(root, e.Name()), "")
		if err != nil {
			return nil, 0, err
		}
		for _, f := range t.exact {
			vf := versionFile{stamp: e.Name(), destFile: *f}
			vf.rel = prefix + f.rel
			k := strings.ToLower(vf.rel)
			out[k] = append(out[k], vf)
			n++
		}
	}
	return out, n, nil
}

func normPath(p string) string {
	return strings.Trim(strings.ReplaceAll(p, `\`, "/"), "/")
}

// ignoredFunc reports the paths that are never expected at a destination (control files, never-backed-up
// names, uncopiable names, closed years, files outside the year folders in year mode).
func (o Options) ignoredFunc() func(string) bool {
	return func(p string) bool {
		if p == MarkerName || IsProductControlFile(p) || IsNeverBackedUp(path.Base(p)) || HasUncopiableName(p) {
			return true
		}
		if o.Mode == "year" && o.ClosedBefore > 0 {
			if y := yearStart(p); y > 0 && y < o.ClosedBefore {
				return true
			}
		}
		return o.Mode == "year" && !inYearFolder(p)
	}
}

// FloorPercent is the judge floor (audit F7): a full judgment must have checked in main at least this share
// of the files the source holds at the morning, by the same ignore rules. The slack covers staff changes
// between the run and the morning; a judge that silently checked a fraction of the data falls below it.
const FloorPercent = 90

// BelowFloor counts the source files a full judgment must cover (walked now, by o's ignore rules) and returns
// a problem when the main copy check covered fewer than FloorPercent of them, or "" when it is above the floor.
func BelowFloor(o Options, source string, r *Result) (string, error) {
	live := 0
	ignored := o.ignoredFunc()
	err := filepath.WalkDir(source, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil // an unreadable folder lowers the floor, never raises it
		}
		rel, rerr := filepath.Rel(source, p)
		if rerr == nil && !ignored(filepath.ToSlash(rel)) {
			live++
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	mc := r.Check(MainCopy)
	got := 0
	if mc != nil {
		got = mc.Checked + mc.Exempt
	}
	if live == 0 {
		// A lane's source is seeded: none at all means it could not be read, and nothing proves the judgment.
		return fmt.Sprintf("judge floor: the source %s shows no file to back up (unreadable or empty); main copy checked %d", source, got), nil
	}
	if got*100 < live*FloorPercent {
		return fmt.Sprintf("judge floor: main copy checked %d files, the source holds %d (floor %d%%)", got, live, FloorPercent), nil
	}
	return "", nil
}

// Judge runs the checks.
func Judge(o Options) (*Result, *Ledger, error) {
	if o.Journal == nil {
		return nil, nil, errors.New("judge: no journal")
	}
	if o.End.Before(o.Start) {
		return nil, nil, errors.New("judge: run end is before run start")
	}
	if o.Mode == "" {
		o.Mode = "whole"
	}
	if o.Mode != "whole" && o.Mode != "year" {
		return nil, nil, fmt.Errorf("judge: mode %q (whole or year)", o.Mode)
	}
	if o.MaxList <= 0 {
		o.MaxList = 20
	}
	j := o.Journal
	dest, err := walk(o.Dest, o.Versions)
	if err != nil {
		return nil, nil, fmt.Errorf("judge: reading destination: %w", err)
	}
	var vers map[string][]versionFile
	nv := 0
	if o.Versions != "" {
		if vers, nv, err = walkVersions(o.Versions); err != nil {
			return nil, nil, fmt.Errorf("judge: reading versions: %w", err)
		}
	}
	skipped := map[string]bool{}
	for _, s := range o.Skipped {
		skipped[strings.ToLower(normPath(s))] = true
	}
	ignored := o.ignoredFunc()

	res := &Result{Start: o.Start, End: o.End, Dest: o.Dest, Versions: o.Versions, Mode: o.Mode, DestFiles: len(dest.exact), VersionFiles: nv}
	main := Check{Name: MainCopy}
	del := Check{Name: Deletions}
	lost := Check{Name: NothingLost}
	never := Check{Name: NeverBackedUp}
	add := func(c *Check, off Offender) {
		c.Failed++
		if len(c.Offenders) < o.MaxList {
			c.Offenders = append(c.Offenders, off)
		}
	}
	shas := func(st journal.State) []string {
		var out []string
		for _, v := range st.Versions {
			out = append(out, v.SHA256)
		}
		if st.Absent {
			out = append(out, "(absent)")
		}
		if st.Unknown {
			out = append(out, "(unknown content)")
		}
		return out
	}
	consumed := map[*destFile]bool{}
	caseNotes := 0

	// Ledger: the latest version of each path seen in main by earlier judgments.
	lastSeen := map[string]LedgerEntry{}
	if o.Ledger != nil {
		for _, e := range o.Ledger.Entries {
			k := strings.ToLower(e.Path)
			if cur, ok := lastSeen[k]; !ok || e.LastSeen.After(cur.LastSeen) {
				lastSeen[k] = e
			}
		}
	}
	// heldOpen: p is under an exclusive lock taken before the run start and not released before it. A
	// program that holds a file open and writes it in place (Tally) can be stale even in a VSS snapshot
	// (P158): the backup then holds the data as of the program's last save.
	heldOpen := func(p string) bool {
		for _, h := range j.Locks() {
			if h.Path == p && h.Kind == journal.LockExclusive && h.From.Before(o.Start) && (h.To.IsZero() || h.To.After(o.Start)) {
				return true
			}
		}
		return false
	}
	// staleOpen: a held-open file whose destination copy is an earlier version known to the journal or
	// the ledger's last backed-up version.
	staleOpen := func(p, sha string) bool {
		if !heldOpen(p) {
			return false
		}
		if j.Known(p, sha) {
			return true
		}
		e, ok := lastSeen[strings.ToLower(p)]
		return ok && e.SHA256 == sha
	}
	staleOpenCount := 0
	var staleOpenPaths []string

	// Main copy: every file that existed during the run.
	for _, p := range j.Paths() {
		if ignored(p) {
			continue
		}
		st := j.Between(p, o.Start, o.End)
		if st.Gone() {
			continue
		}
		f, found := dest.lookup(p)
		if found {
			consumed[f] = true
			if f.rel != p {
				caseNotes++
			}
		}
		if skipped[strings.ToLower(p)] {
			main.Exempt++
			continue
		}
		main.Checked++
		switch {
		case found && f.err != nil:
			add(&main, Offender{Path: p, Problem: "destination file cannot be read: " + f.err.Error(), Expected: shas(st)})
		case st.Stable() && !found:
			add(&main, Offender{Path: p, Problem: "missing from main (unchanged during the run)", Expected: shas(st)})
		case found && f.err == nil && !st.Has(f.sha) && !st.Unknown && staleOpen(p, f.sha):
			staleOpenCount++
			staleOpenPaths = append(staleOpenPaths, p)
		case st.Stable() && f.sha != st.Versions[0].SHA256:
			add(&main, Offender{Path: p, Problem: "wrong content (unchanged during the run)", Expected: shas(st), Found: f.sha})
		case st.Stable():
		case found && !st.Has(f.sha) && !st.Unknown:
			add(&main, Offender{Path: p, Problem: "content is not a version that existed during the run", Expected: shas(st), Found: f.sha})
		case !found && !st.Absent && !st.Unknown:
			add(&main, Offender{Path: p, Problem: "missing from main (changed during the run, never absent)", Expected: shas(st)})
		}
	}
	main.StaleOpen = staleOpenCount
	if staleOpenCount > 0 {
		sort.Strings(staleOpenPaths)
		list := staleOpenPaths
		if len(list) > 5 {
			list = append(list[:5:5], "...")
		}
		res.Notes = append(res.Notes, fmt.Sprintf("stale_open_p158: %d files held open under an exclusive lock across the run hold an earlier version (accepted, P158): %s", staleOpenCount, strings.Join(list, ", ")))
	}
	if caseNotes > 0 {
		res.Notes = append(res.Notes, fmt.Sprintf("%d destination paths differ from the source only in case", caseNotes))
	}

	inVersions := func(p, sha string) bool {
		for _, v := range vers[strings.ToLower(p)] {
			if v.sha == sha {
				return true
			}
		}
		return false
	}

	// keptByRename: p was renamed away at the source and the same content sits at its new name, in main
	// or in _versions there. The product renames on the destination (--track-renames, P174), so nothing
	// is copied and `_versions` stays empty.
	keptByRename := func(p, sha string, seen time.Time) bool {
		for _, to := range j.RenamedTo(p, seen, o.End) {
			if f, ok := dest.lookup(to); ok && f.sha == sha {
				return true
			}
			if inVersions(to, sha) {
				return true
			}
		}
		return false
	}

	// Deletions: deleted before the run, not back during it.
	for _, d := range j.DeletedBefore(o.Start) {
		if ignored(d.Path) || !j.Between(d.Path, o.Start, o.End).Gone() {
			continue
		}
		del.Checked++
		if f, found := dest.lookup(d.Path); found {
			consumed[f] = true
			add(&del, Offender{Path: d.Path, Problem: "deleted at the source before the run (" + buildinfo.TS(d.At) + ") but still in main", Found: f.sha})
			continue
		}
		if o.Versions != "" {
			e, ok := lastSeen[strings.ToLower(d.Path)]
			expired := ok && o.RetentionDays > 0 && e.LastSeen.Before(o.End.Add(-time.Duration(o.RetentionDays)*24*time.Hour))
			if ok && !expired && !inVersions(d.Path, e.SHA256) && !keptByRename(d.Path, e.SHA256, e.renameFrom()) {
				add(&del, Offender{Path: d.Path, Problem: "deleted file's last backed-up version is not in _versions", Expected: []string{e.SHA256}})
			}
		}
	}

	// Anything else in main.
	var rest []*destFile
	for _, f := range dest.exact {
		if !consumed[f] {
			rest = append(rest, f)
		}
	}
	sort.Slice(rest, func(a, b int) bool { return rest[a].rel < rest[b].rel })
	for _, f := range rest {
		switch {
		case f.rel == MarkerName || IsProductControlFile(f.rel):
		case o.Mode == "year" && o.ClosedBefore > 0 && yearStart(f.rel) > 0 && yearStart(f.rel) < o.ClosedBefore:
		case IsNeverBackedUp(path.Base(f.rel)):
			add(&never, Offender{Path: f.rel, Problem: "lock, temporary or system file in main", Found: f.sha})
		case o.Mode == "year" && !inYearFolder(f.rel):
			add(&never, Offender{Path: f.rel, Problem: "file outside the year folders in main (year mode)", Found: f.sha})
		default:
			add(&main, Offender{Path: f.rel, Problem: "in main but did not exist at the source during the run", Found: f.sha})
		}
	}
	never.Checked = len(dest.exact) + nv
	for _, vs := range vers {
		for _, v := range vs {
			if IsNeverBackedUp(path.Base(v.rel)) {
				add(&never, Offender{Path: v.rel, Problem: "lock, temporary or system file in _versions\\" + v.stamp, Found: v.sha})
			}
		}
	}

	// Nothing lost: every version seen in main earlier is still in main or in _versions.
	switch {
	case o.Ledger == nil:
		lost.Status, lost.Note = NotEvaluated, "no ledger of earlier judgments"
	case o.Versions == "":
		lost.Status, lost.Note = NotEvaluated, "this destination has no _versions"
	default:
		for _, e := range o.Ledger.Entries {
			if o.RetentionDays > 0 && e.LastSeen.Before(o.End.Add(-time.Duration(o.RetentionDays)*24*time.Hour)) {
				continue
			}
			// Only versions since changed or deleted at the source; a version still current during the
			// run belongs in main and is the main copy check's business.
			if j.Between(e.Path, o.Start, o.End).Has(e.SHA256) {
				continue
			}
			lost.Checked++
			if f, ok := dest.lookup(e.Path); ok && f.sha == e.SHA256 {
				continue
			}
			if inVersions(e.Path, e.SHA256) || keptByRename(e.Path, e.SHA256, e.renameFrom()) {
				continue
			}
			add(&lost, Offender{Path: e.Path, Problem: "a version backed up earlier (last seen " + buildinfo.TS(e.LastSeen) + ") is in neither main nor _versions", Expected: []string{e.SHA256}})
		}
	}

	for _, c := range []*Check{&main, &del, &lost, &never} {
		if c.Status == "" {
			c.Status = Pass
			if c.Failed > 0 {
				c.Status = Fail
			}
		}
		sort.SliceStable(c.Offenders, func(a, b int) bool { return c.Offenders[a].Path < c.Offenders[b].Path })
		res.Checks = append(res.Checks, *c)
	}
	res.Pass = main.Status == Pass && del.Status == Pass && never.Status == Pass && lost.Status != Fail
	if j.Torn {
		res.Notes = append(res.Notes, "the journal's last line was torn (harness killed while writing); changes without a done record are treated as possibly made")
	}

	// New ledger: every journal-known version found in main now.
	nl := o.Ledger.clone()
	idx := map[string]int{}
	for i, e := range nl.Entries {
		idx[e.Path+"\x00"+e.SHA256] = i
	}
	for _, f := range dest.exact {
		if f.err != nil || f.rel == MarkerName || IsProductControlFile(f.rel) || ignored(f.rel) {
			continue
		}
		p := f.rel
		if !j.Known(p, f.sha) {
			// The journal's exact-case path, if the destination differs only in case.
			found := false
			for _, q := range j.Paths() {
				if strings.EqualFold(q, p) && j.Known(q, f.sha) {
					p, found = q, true
					break
				}
			}
			if !found {
				continue
			}
		}
		k := p + "\x00" + f.sha
		if i, ok := idx[k]; ok {
			nl.Entries[i].LastSeen, nl.Entries[i].SeenFrom = o.End, o.Start
			continue
		}
		idx[k] = len(nl.Entries)
		nl.Entries = append(nl.Entries, LedgerEntry{Path: p, SHA256: f.sha, Size: f.size, FirstSeen: o.End, LastSeen: o.End, SeenFrom: o.Start})
	}
	sort.Slice(nl.Entries, func(a, b int) bool {
		if nl.Entries[a].Path != nl.Entries[b].Path {
			return nl.Entries[a].Path < nl.Entries[b].Path
		}
		return nl.Entries[a].FirstSeen.Before(nl.Entries[b].FirstSeen)
	})
	return res, nl, nil
}

// Summary is a short text form of the result.
func (r *Result) Summary() string {
	var b strings.Builder
	verdict := "PASS"
	if !r.Pass {
		verdict = "FAIL"
	}
	fmt.Fprintf(&b, "%s  run %s .. %s  dest %s (%d files", verdict, buildinfo.TS(r.Start), buildinfo.TS(r.End), r.Dest, r.DestFiles)
	if r.Versions != "" {
		fmt.Fprintf(&b, ", %d in _versions", r.VersionFiles)
	}
	fmt.Fprintf(&b, ", mode %s)\n", r.Mode)
	for _, c := range r.Checks {
		fmt.Fprintf(&b, "  %-16s %-13s checked %d, failed %d", c.Name, strings.ToUpper(c.Status), c.Checked, c.Failed)
		if c.Exempt > 0 {
			fmt.Fprintf(&b, ", exempt (skipped) %d", c.Exempt)
		}
		if c.StaleOpen > 0 {
			fmt.Fprintf(&b, ", stale_open_p158 %d", c.StaleOpen)
		}
		if c.Note != "" {
			fmt.Fprintf(&b, " (%s)", c.Note)
		}
		b.WriteString("\n")
		for _, o := range c.Offenders {
			fmt.Fprintf(&b, "    %s: %s", o.Path, o.Problem)
			if len(o.Expected) > 0 {
				fmt.Fprintf(&b, "; expected %s", short(o.Expected))
			}
			if o.Found != "" {
				fmt.Fprintf(&b, "; found %s", shortOne(o.Found))
			}
			b.WriteString("\n")
		}
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "  note: %s\n", n)
	}
	return b.String()
}

func shortOne(s string) string {
	if len(s) == 64 {
		return s[:12]
	}
	return s
}

func short(list []string) string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = shortOne(s)
	}
	return strings.Join(out, " or ")
}

// WriteJSON writes the result to a file.
func (r *Result) WriteJSON(p string) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}
