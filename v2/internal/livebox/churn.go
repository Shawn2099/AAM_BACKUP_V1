//go:build livebox

// Package livebox: deterministic per-day source churn for the live-box lanes.
// Port of tools/livebox/churn.py (plan section 3). Standard library only.
//
// Every random choice comes from math/rand/v2 ChaCha8 seeded with
// sha256("<seed>:<date>"), so the same (seed, day) on the same starting tree
// gives the same operations and the same bytes. Every written file gets its
// mtime set to 00:30 IST of the simulated day. Nothing is read or written
// outside the root that is passed in (SafePath enforces it).
package livebox

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Role values for ApplyDay.
const (
	RoleConfigured = "C"      // configured FY
	RoleNext       = "N"      // next FY
	RoleClosed     = "closed" // closed FY: only the Apr 2 late edit
)

const (
	largeDir       = "Large"
	largePrefix    = "large_"
	lateDir        = "Late"
	sharedRel      = "Clients/shared.txt"
	renameMaxShare = 0.10 // a folder rename may touch at most this share of the tree's files
	largeChunk     = 1024 * 1024
)

// GuardKinds lists the guard events ApplyGuardEvent accepts.
var GuardKinds = []string{"mass_delete", "shrink", "wipe"}

var guardFraction = map[string]float64{"mass_delete": 0.15, "shrink": 0.25}

var (
	typesList   = []string{"Invoices", "Returns", "Statements", "Correspondence", "Workpapers"}
	unicodeTags = []string{"résumé", "Übersicht", "ക്ലയിന്റ്", "報告"}
	extWeights  = []struct {
		ext string
		w   float64
	}{{"pdf", 55}, {"txt", 15}, {"xlsx", 20}, {"bin", 10}}
	specialTop = map[string]bool{"Clients": true, largeDir: true, lateDir: true}
	istZone    = time.FixedZone("IST", 5*3600+30*60)
	seedDay    = time.Date(2000, 1, 1, 0, 30, 0, 0, istZone)
)

// ErrChurnPath is returned (wrapped) when a relative path would leave the churn root.
var ErrChurnPath = errors.New("churn: path refused")

// Op is one operation applied by churn. Kind is e.g. "add", "modify", "delete",
// "rename", "large_add", "shared_add", "late_edit", "idle", or a guard kind.
type Op struct {
	Kind string
	Path string // slash-separated, relative to the root
}

// SimTime returns 00:30 IST on the calendar date of day (only y/m/d are used).
func SimTime(day time.Time) time.Time {
	y, m, d := day.Date()
	return time.Date(y, m, d, 0, 30, 0, 0, istZone)
}

// SafePath joins rel under root and refuses anything that would leave it:
// absolute paths, drive letters, leading slashes, ".." escapes, or a path that
// passes through a symlink or junction. It returns the absolute path.
func SafePath(root, rel string) (string, error) {
	base, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" ||
		strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", fmt.Errorf("%w: absolute path not allowed: %q", ErrChurnPath, rel)
	}
	full := filepath.Clean(filepath.Join(base, rel))
	inside, err := filepath.Rel(base, full)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: path %q escapes %s", ErrChurnPath, rel, base)
	}
	// Walk the existing components below the root; refuse any link or junction.
	if inside != "." {
		cur := base
		for _, part := range strings.Split(inside, string(filepath.Separator)) {
			cur = filepath.Join(cur, part)
			fi, lerr := os.Lstat(cur)
			if lerr != nil {
				if os.IsNotExist(lerr) {
					break
				}
				return "", lerr
			}
			if isLinkInfo(fi) {
				return "", fmt.Errorf("%w: path %q goes through a link", ErrChurnPath, rel)
			}
		}
	}
	return full, nil
}

func isLinkInfo(fi fs.FileInfo) bool {
	return fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0
}

func isLinkEntry(e fs.DirEntry) bool {
	return e.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0
}

func relSlash(base, p string) string {
	r, err := filepath.Rel(base, p)
	if err != nil {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(r)
}

// newRNG is the seeded generator: ChaCha8 keyed by sha256 of the key string.
func newRNG(key string) *rand.Rand {
	return rand.New(rand.NewChaCha8(sha256.Sum256([]byte(key))))
}

func isoDay(day time.Time) string {
	y, m, d := day.Date()
	return fmt.Sprintf("%04d-%02d-%02d", y, int(m), d)
}

func dayRNG(seed string, day time.Time) *rand.Rand {
	return newRNG(seed + ":" + isoDay(day))
}

// randint returns an integer in [a, b] inclusive.
func randint(r *rand.Rand, a, b int) int {
	return a + r.IntN(b-a+1)
}

func randBytes(r *rand.Rand, n int) []byte {
	b := make([]byte, n)
	for i := 0; i < n; i += 8 {
		v := r.Uint64()
		for j := 0; j < 8 && i+j < n; j++ {
			b[i+j] = byte(v >> (8 * j))
		}
	}
	return b
}

func pickExt(r *rand.Rand) string {
	n := r.Float64() * 100
	for _, ew := range extWeights {
		n -= ew.w
		if n <= 0 {
			return ew.ext
		}
	}
	return "pdf"
}

func sizeFor(r *rand.Rand, ext string) int {
	switch ext {
	case "txt":
		return randint(r, 200, 6000)
	case "xlsx":
		return randint(r, 8000, 90000)
	case "bin":
		return randint(r, 1000, 40000)
	default:
		return randint(r, 15000, 220000)
	}
}

// walkFiles lists regular files under dir in os.walk order: a directory's
// files first (sorted), then its subdirectories (sorted). Links are skipped.
func walkFiles(dir string, out *[]string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var subdirs []string
	for _, e := range entries {
		if isLinkEntry(e) {
			continue
		}
		full := filepath.Join(dir, e.Name())
		if e.IsDir() {
			subdirs = append(subdirs, full)
		} else {
			*out = append(*out, full)
		}
	}
	for _, s := range subdirs {
		if err := walkFiles(s, out); err != nil {
			return err
		}
	}
	return nil
}

// regularFilesIn returns the files under base (slash paths relative to base),
// skipping the special top-level folders (Clients, Large, Late).
func regularFilesIn(base string) ([]string, error) {
	var all []string
	if err := walkFiles(base, &all); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(all))
	for _, p := range all {
		rel := relSlash(base, p)
		top := strings.SplitN(rel, "/", 2)[0]
		if specialTop[top] {
			continue
		}
		out = append(out, rel)
	}
	return out, nil
}

// typeDirs returns the depth-2 folders Client_*/<Type>, sorted.
func typeDirs(root string) ([]string, error) {
	var out []string
	clients, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	for _, c := range clients {
		if isLinkEntry(c) || !c.IsDir() || specialTop[c.Name()] {
			continue
		}
		cp := filepath.Join(root, c.Name())
		types, err := os.ReadDir(cp)
		if err != nil {
			return nil, err
		}
		for _, t := range types {
			if isLinkEntry(t) || !t.IsDir() {
				continue
			}
			out = append(out, filepath.Join(cp, t.Name()))
		}
	}
	return out, nil
}

// writeChurnFile writes data to rel under root and sets its mtime to ts.
func writeChurnFile(root, rel string, data []byte, ts time.Time) (string, error) {
	p, err := SafePath(root, rel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Chtimes(p, ts, ts); err != nil {
		return "", err
	}
	return p, nil
}

// SeedTree builds scale files as Client_###/<Type>/file_####.<ext> with random
// bytes. now is the mtime of every file (zero means 2000-01-01 00:30 IST, so
// the tree is byte- and mtime-deterministic). It returns the sorted relative
// slash paths.
func SeedTree(root, seed string, scale int, now time.Time) ([]string, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(rootAbs, 0o755); err != nil {
		return nil, err
	}
	ts := now
	if ts.IsZero() {
		ts = seedDay
	}
	r := newRNG(seed + ":seed")
	nClients := max(3, scale/12)
	rels := make([]string, 0, scale)
	for i := 0; i < scale; i++ {
		client := fmt.Sprintf("Client_%03d", (i*7+r.IntN(nClients))%nClients)
		typ := typesList[r.IntN(len(typesList))]
		ext := pickExt(r)
		stem := fmt.Sprintf("file_%04d", i)
		if i%97 == 5 {
			stem += "_" + unicodeTags[(i/97)%len(unicodeTags)]
		} else if i%131 == 7 {
			stem += "_" + strings.Repeat("long_name_", 14)
		}
		rel := fmt.Sprintf("%s/%s/%s.%s", client, typ, stem, ext)
		data := randBytes(r, sizeFor(r, ext))
		if _, err := writeChurnFile(rootAbs, rel, data, ts); err != nil {
			return nil, err
		}
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	return rels, nil
}

// countsFor returns the [min, max] ranges for adds, modifies and deletes.
func countsFor(role string) (add, mod, del [2]int) {
	if role == RoleNext {
		return [2]int{2, 6}, [2]int{1, 3}, [2]int{0, 1}
	}
	return [2]int{3, 8}, [2]int{2, 5}, [2]int{0, 2}
}

// isIdle: Sundays and 1-7 August do no normal churn.
func isIdle(day time.Time) bool {
	_, m, d := day.Date()
	return day.Weekday() == time.Sunday || (m == time.August && d >= 1 && d <= 7)
}

// ApplyDay applies one simulated day of churn under root and returns the ops.
//
// role is RoleConfigured, RoleNext or RoleClosed. A non-empty adverse (one of
// GuardKinds) runs that guard event instead of normal churn. Normal days never
// emit guard events. largeFileMB is the size of the monthly large file.
func ApplyDay(root string, day time.Time, seed, role, adverse string, largeFileMB int) ([]Op, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if adverse != "" {
		return ApplyGuardEvent(rootAbs, day, seed, adverse)
	}
	y, mon, dom := day.Date()
	ts := SimTime(day)
	r := dayRNG(seed, day)
	var ops []Op

	if role == RoleClosed {
		if mon == time.April && dom == 2 {
			p, err := writeChurnFile(rootAbs, fmt.Sprintf("%s/late_edit_%d.txt", lateDir, y), randBytes(r, 2048), ts)
			if err != nil {
				return nil, err
			}
			ops = append(ops, Op{"late_edit", relSlash(rootAbs, p)})
		}
		return ops, nil
	}

	// Dated shared-path events run even on idle days.
	if mon == time.January && dom == 3 {
		p, err := writeChurnFile(rootAbs, sharedRel, []byte(fmt.Sprintf("shared %s %s\n", role, isoDay(day))), ts)
		if err != nil {
			return nil, err
		}
		ops = append(ops, Op{"shared_add", relSlash(rootAbs, p)})
	} else if mon == time.February && dom == 15 && role == RoleConfigured {
		p, err := SafePath(rootAbs, sharedRel)
		if err != nil {
			return nil, err
		}
		if _, statErr := os.Stat(p); statErr == nil {
			if err := os.Remove(p); err != nil {
				return nil, err
			}
			ops = append(ops, Op{"shared_delete", sharedRel})
		}
	}

	if isIdle(day) {
		if len(ops) == 0 {
			return []Op{{"idle", ""}}, nil
		}
		return ops, nil
	}

	addR, modR, delR := countsFor(role)

	// Deletes first so they cannot hit today's adds.
	files, err := regularFilesIn(rootAbs)
	if err != nil {
		return nil, err
	}
	nDel := min(randint(r, delR[0], delR[1]), len(files))
	for _, i := range r.Perm(len(files))[:nDel] {
		rel := files[i]
		p, err := SafePath(rootAbs, rel)
		if err != nil {
			return nil, err
		}
		ops = append(ops, Op{"delete", rel})
		if err := os.Remove(p); err != nil {
			return nil, err
		}
	}

	// Modifies: keep the old size half the time, otherwise draw a new size.
	files, err = regularFilesIn(rootAbs)
	if err != nil {
		return nil, err
	}
	nMod := min(randint(r, modR[0], modR[1]), len(files))
	for _, i := range r.Perm(len(files))[:nMod] {
		rel := files[i]
		p, err := SafePath(rootAbs, rel)
		if err != nil {
			return nil, err
		}
		fi, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		size := int(fi.Size())
		if r.Float64() >= 0.5 {
			size = sizeFor(r, strings.ToLower(strings.TrimPrefix(filepath.Ext(rel), ".")))
		}
		if _, err := writeChurnFile(rootAbs, rel, randBytes(r, max(size, 1)), ts); err != nil {
			return nil, err
		}
		ops = append(ops, Op{"modify", rel})
	}

	// Adds: new files with a day tag in a random Client/<Type> folder.
	dirs, err := typeDirs(rootAbs)
	if err != nil {
		return nil, err
	}
	if len(dirs) == 0 {
		dirs = []string{filepath.Join(rootAbs, "Client_000", typesList[0])}
	}
	tag := fmt.Sprintf("%02d%02d", int(mon), dom)
	nAdd := randint(r, addR[0], addR[1])
	for k := 0; k < nAdd; k++ {
		ext := pickExt(r)
		var p string
		found := false
		for try := 0; try < 100; try++ {
			d := dirs[r.IntN(len(dirs))]
			cand := filepath.Join(d, fmt.Sprintf("file_%s%04d.%s", tag, randint(r, 0, 9999), ext))
			if _, statErr := os.Stat(cand); os.IsNotExist(statErr) {
				p = cand
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("churn: no free file name in %s", rootAbs)
		}
		rel := relSlash(rootAbs, p)
		if _, err := writeChurnFile(rootAbs, rel, randBytes(r, sizeFor(r, ext)), ts); err != nil {
			return nil, err
		}
		ops = append(ops, Op{"add", rel})
	}

	// First Wednesday: rename one small client folder (never most of the tree).
	if role == RoleConfigured && day.Weekday() == time.Wednesday && dom <= 7 {
		entries, err := os.ReadDir(rootAbs)
		if err != nil {
			return nil, err
		}
		totalFiles, err := regularFilesIn(rootAbs)
		if err != nil {
			return nil, err
		}
		limit := renameMaxShare * float64(len(totalFiles))
		var clients []string
		for _, c := range entries {
			if isLinkEntry(c) || !c.IsDir() || specialTop[c.Name()] {
				continue
			}
			cp := filepath.Join(rootAbs, c.Name())
			cf, err := regularFilesIn(cp)
			if err != nil {
				return nil, err
			}
			if float64(len(cf)) <= limit {
				clients = append(clients, cp)
			}
		}
		if len(clients) > 0 {
			src := clients[r.IntN(len(clients))]
			dstRel := fmt.Sprintf("%s_r%02d%02d", filepath.Base(src), y%100, int(mon))
			dst, err := SafePath(rootAbs, dstRel)
			if err != nil {
				return nil, err
			}
			if _, statErr := os.Stat(dst); os.IsNotExist(statErr) {
				if err := os.Rename(src, dst); err != nil {
					return nil, err
				}
				if err := os.Chtimes(dst, ts, ts); err != nil {
					return nil, err
				}
				ops = append(ops, Op{"rename", relSlash(rootAbs, dst)})
			}
		}
	}

	largeOps, err := largeEvent(rootAbs, day, ts, largeFileMB, r)
	if err != nil {
		return nil, err
	}
	return append(ops, largeOps...), nil
}

// largeEvent: from the 15th on, once per month, delete last month's large file
// and add a new one of mb mebibytes.
func largeEvent(root string, day time.Time, ts time.Time, mb int, r *rand.Rand) ([]Op, error) {
	var ops []Op
	y, mon, dom := day.Date()
	if dom < 15 {
		return ops, nil
	}
	folder, err := SafePath(root, largeDir)
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("%s%04d%02d.bin", largePrefix, y, int(mon))
	if _, statErr := os.Stat(filepath.Join(folder, name)); statErr == nil {
		return ops, nil
	}
	if fi, statErr := os.Stat(folder); statErr == nil && fi.IsDir() {
		entries, err := os.ReadDir(folder)
		if err != nil {
			return nil, err
		}
		for _, old := range entries {
			if old.IsDir() || !strings.HasPrefix(old.Name(), largePrefix) {
				continue
			}
			op := filepath.Join(folder, old.Name())
			if err := os.Remove(op); err != nil {
				return nil, err
			}
			ops = append(ops, Op{"large_delete", relSlash(root, op)})
		}
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, err
	}
	p := filepath.Join(folder, name)
	chunk := randBytes(r, largeChunk)
	fh, err := os.Create(p)
	if err != nil {
		return nil, err
	}
	for i := 0; i < mb; i++ {
		if _, err := fh.Write(chunk); err != nil {
			fh.Close()
			return nil, err
		}
	}
	if err := fh.Close(); err != nil {
		return nil, err
	}
	if err := os.Chtimes(p, ts, ts); err != nil {
		return nil, err
	}
	ops = append(ops, Op{"large_add", relSlash(root, p)})
	return ops, nil
}

// ApplyGuardEvent runs one guard event: mass_delete (15 %), shrink (25 %) or
// wipe (all files). Folders stay in place. Only adverse lanes call it.
func ApplyGuardEvent(root string, day time.Time, seed, kind string) ([]Op, error) {
	if _, ok := guardFraction[kind]; !ok && kind != "wipe" {
		return nil, fmt.Errorf("churn: unknown guard event %q", kind)
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	var all []string
	if err := walkFiles(rootAbs, &all); err != nil {
		return nil, err
	}
	var victims []string
	if kind == "wipe" {
		victims = all
	} else {
		// Python round() is round-half-to-even.
		n := min(len(all), int(math.RoundToEven(float64(len(all))*guardFraction[kind])))
		r := newRNG(seed + ":" + kind + ":" + isoDay(day))
		for _, i := range r.Perm(len(all))[:n] {
			victims = append(victims, all[i])
		}
	}
	rels := make([]string, 0, len(victims))
	for _, v := range victims {
		rels = append(rels, relSlash(rootAbs, v))
	}
	sort.Strings(rels)
	ops := make([]Op, 0, len(rels))
	for _, rel := range rels {
		p, err := SafePath(rootAbs, rel)
		if err != nil {
			return nil, err
		}
		if err := os.Remove(p); err != nil {
			return nil, err
		}
		ops = append(ops, Op{kind, rel})
	}
	return ops, nil
}
