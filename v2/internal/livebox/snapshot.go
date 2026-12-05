//go:build livebox

package livebox

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Snapshot file names inside one lane's evidence directory.
const (
	EvSnapshots     = "snapshots.jsonl"
	EvManifests     = "manifests"
	EvSnapshotErrs  = "snapshot_errors.log"
	snapDiffFile    = "diff.txt"
	snapDiffCap     = 500
	snapRootTopName = "(root)"
)

// SnapPlace is one folder tree to describe. SkipTop names top-level folders that belong to another place
// (for example "_versions" inside the NAS mirror).
type SnapPlace struct {
	Name    string
	Root    string
	SkipTop []string
}

// SnapFile is one manifest row.
type SnapFile struct {
	Rel   string
	Size  int64
	MTime time.Time
	SHA   string
}

// SnapTop is the count and size of one top-level folder.
type SnapTop struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// SnapPlaceInfo is the per-place part of one snapshots.jsonl line.
type SnapPlaceInfo struct {
	Files   int                `json:"files"`
	Bytes   int64              `json:"bytes"`
	Folders map[string]SnapTop `json:"folders"`
	Error   string             `json:"error,omitempty"`
}

// SnapLine is one line of snapshots.jsonl. It holds facts only: no verdict.
type SnapLine struct {
	Day    string                   `json:"day"`
	At     string                   `json:"at"`
	Places map[string]SnapPlaceInfo `json:"places"`
	Diff   map[string]int           `json:"diff"`
	// ExtraTopFolders lists, per target, top-level folders that exist there but not on src.
	ExtraTopFolders map[string]map[string]SnapTop `json:"extra_top_folders,omitempty"`
}

// SnapTopOf returns the top-level folder of a slash-relative path.
func SnapTopOf(rel string) string {
	if i := strings.IndexByte(rel, '/'); i > 0 {
		return rel[:i]
	}
	return snapRootTopName
}

// ScanPlace walks the place read-only and returns its files sorted by path, with SHA-256 of each file. The
// target marker file is not listed. A file that cannot be read is skipped and named in the returned error
// (joined); the other files are still returned.
func ScanPlace(p SnapPlace) ([]SnapFile, error) {
	if _, err := os.Stat(p.Root); err != nil {
		return nil, err // nil slice: root unreadable
	}
	skip := map[string]bool{}
	for _, s := range p.SkipTop {
		skip[strings.ToLower(s)] = true
	}
	out := []SnapFile{} // non-nil: an empty place is readable, not missing
	var errs []error
	werr := filepath.WalkDir(p.Root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			errs = append(errs, err)
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(p.Root, path)
		if rerr != nil {
			errs = append(errs, rerr)
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && !strings.Contains(rel, "/") && skip[strings.ToLower(rel)] {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == TreeIgnoreName {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			errs = append(errs, ierr)
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		sum, herr := snapHash(path)
		if herr != nil {
			errs = append(errs, herr)
			return nil
		}
		out = append(out, SnapFile{Rel: rel, Size: info.Size(), MTime: info.ModTime().UTC(), SHA: sum})
		return nil
	})
	if werr != nil {
		errs = append(errs, werr)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out, errors.Join(errs...)
}

func snapHash(path string) (string, error) {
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

func snapSummarize(files []SnapFile) SnapPlaceInfo {
	info := SnapPlaceInfo{Folders: map[string]SnapTop{}}
	for _, f := range files {
		info.Files++
		info.Bytes += f.Size
		t := info.Folders[SnapTopOf(f.Rel)]
		t.Files++
		t.Bytes += f.Size
		info.Folders[SnapTopOf(f.Rel)] = t
	}
	return info
}

func snapWriteCSV(path string, files []SnapFile) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	_ = w.Write([]string{"relpath", "size", "mtime_utc", "sha256"})
	for _, x := range files {
		_ = w.Write([]string{x.Rel, strconv.FormatInt(x.Size, 10), x.MTime.Format(time.RFC3339), x.SHA})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// SnapDiff compares target to src, only inside the top-level folders that exist on src. Files in top-level
// folders of the target that src lacks are not listed as extra: they are counted in extraTop.
func SnapDiff(src, target []SnapFile) (missing, differ, extra []string, extraTop map[string]SnapTop) {
	srcTops := map[string]bool{}
	srcBy := map[string]string{}
	for _, f := range src {
		srcTops[SnapTopOf(f.Rel)] = true
		srcBy[f.Rel] = f.SHA
	}
	tgtBy := map[string]string{}
	extraTop = map[string]SnapTop{}
	for _, f := range target {
		top := SnapTopOf(f.Rel)
		if !srcTops[top] {
			t := extraTop[top]
			t.Files++
			t.Bytes += f.Size
			extraTop[top] = t
			continue
		}
		tgtBy[f.Rel] = f.SHA
		if s, ok := srcBy[f.Rel]; !ok {
			extra = append(extra, f.Rel)
		} else if s != f.SHA {
			differ = append(differ, f.Rel)
		}
	}
	for _, f := range src {
		if _, ok := tgtBy[f.Rel]; !ok {
			missing = append(missing, f.Rel)
		}
	}
	sort.Strings(missing)
	sort.Strings(differ)
	sort.Strings(extra)
	return
}

// WriteDaySnapshot writes the fact files of one simulated day under evDir: manifests\<day>\<place>.csv,
// manifests\<day>\diff.txt and one line in snapshots.jsonl. src is the reference; targets are compared to it.
// Places named "nas" and "cloud" are diffed; other places (nas_versions) only get counts and a manifest.
// It never gives a verdict. The returned error joins every problem met; the files that could be written are
// written anyway.
func WriteDaySnapshot(evDir, day string, now time.Time, src SnapPlace, others []SnapPlace) error {
	if err := evCheckDay(day); err != nil {
		return err
	}
	var errs []error
	dayDir := filepath.Join(evDir, EvManifests, day)
	if err := os.MkdirAll(dayDir, 0o755); err != nil {
		return err
	}
	line := SnapLine{Day: day, At: now.UTC().Format(time.RFC3339), Places: map[string]SnapPlaceInfo{}, Diff: map[string]int{}}
	scan := func(p SnapPlace) ([]SnapFile, bool) {
		files, err := ScanPlace(p)
		info := snapSummarize(files)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.Name, err))
			info.Error = err.Error()
			if len(info.Error) > 300 {
				info.Error = info.Error[:300]
			}
		}
		line.Places[p.Name] = info
		if files != nil { // nil only when the root itself cannot be read
			if werr := snapWriteCSV(filepath.Join(dayDir, p.Name+".csv"), files); werr != nil {
				errs = append(errs, werr)
			}
		}
		return files, files != nil
	}
	srcFiles, srcOK := scan(src)
	var diffTxt strings.Builder
	for _, p := range others {
		files, ok := scan(p)
		if !ok || !srcOK || (p.Name != "nas" && p.Name != "cloud") {
			continue
		}
		missing, differ, extra, extraTop := SnapDiff(srcFiles, files)
		line.Diff["missing_on_"+p.Name] = len(missing)
		line.Diff["differ_on_"+p.Name] = len(differ)
		line.Diff["extra_on_"+p.Name] = len(extra)
		if len(extraTop) > 0 {
			if line.ExtraTopFolders == nil {
				line.ExtraTopFolders = map[string]map[string]SnapTop{}
			}
			line.ExtraTopFolders[p.Name] = extraTop
		}
		snapSection(&diffTxt, "missing_on_"+p.Name, missing)
		snapSection(&diffTxt, "differ_on_"+p.Name, differ)
		snapSection(&diffTxt, "extra_on_"+p.Name, extra)
		var tops []string
		for k, v := range extraTop {
			tops = append(tops, fmt.Sprintf("%s (%d files, %d bytes)", k, v.Files, v.Bytes))
		}
		sort.Strings(tops)
		snapSection(&diffTxt, "extra_top_folders_on_"+p.Name, tops)
	}
	if err := os.WriteFile(filepath.Join(dayDir, snapDiffFile), []byte(diffTxt.String()), 0o644); err != nil {
		errs = append(errs, err)
	}
	b, err := json.Marshal(line)
	if err != nil {
		errs = append(errs, err)
	} else {
		f, oerr := os.OpenFile(filepath.Join(evDir, EvSnapshots), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if oerr != nil {
			errs = append(errs, oerr)
		} else {
			if _, werr := f.Write(append(b, '\n')); werr != nil {
				errs = append(errs, werr)
			}
			if cerr := f.Close(); cerr != nil {
				errs = append(errs, cerr)
			}
		}
	}
	return errors.Join(errs...)
}

func snapSection(sb *strings.Builder, name string, items []string) {
	fmt.Fprintf(sb, "== %s (%d) ==\n", name, len(items))
	for i, it := range items {
		if i >= snapDiffCap {
			fmt.Fprintf(sb, "... %d more\n", len(items)-snapDiffCap)
			break
		}
		sb.WriteString(it + "\n")
	}
	sb.WriteString("\n")
}

// LogSnapshotError appends one line to snapshot_errors.log in evDir. It never fails the caller.
func LogSnapshotError(evDir, day string, err error) {
	f, oerr := os.OpenFile(filepath.Join(evDir, EvSnapshotErrs), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if oerr != nil {
		return
	}
	defer f.Close()
	msg := strings.ReplaceAll(err.Error(), "\n", " | ")
	fmt.Fprintf(f, "%s day=%s %s\n", time.Now().Format(time.RFC3339), day, msg)
}
