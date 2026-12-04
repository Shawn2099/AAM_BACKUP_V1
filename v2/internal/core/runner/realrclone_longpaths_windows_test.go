//go:build windows

package runner_test

// Long paths end to end with the real rclone 1.76.0 (gated: AAM_TEST_RCLONE=<path to rclone.exe>).
// Write-up: docs/experiments/2026-12-04_long_paths.md.
//
// The client's folders reach 202 characters and 14 levels, and a file name on top can pass 260
// (docs/experiments/2026-12-04_client_shape.md); the client has long paths disabled in Windows (P167). This test
// builds a source year folder with folders 14 levels deep, a folder of 200 characters, folders past 248 and past
// 260, full file paths of 259, 260, 261, 300 and 400 characters (UTF-16 units, the unit Windows counts), names with
// spaces, inner dots and Malayalam, and the harness's case pair (Notice.pdf / NOTICE.pdf in two client folders).
//
// It runs the real runner (guards on, the test write, the sync, the quick check, the row) from the live drive
// (no snapshot manager: the from-drive lease), to a NAS stand-in folder (NAS flags, `_versions`) and a bucket
// stand-in folder (cloud flags), over three nights:
//   1. first copy: SUCCESS, every file copied and quick-checked, same bytes at the destination;
//   2. the 300 file deleted, the 400 file edited, the 261 file held open with no sharing: SKIPPED_FILES naming the
//      261 file (P70), the deletion and the edit applied, the old copies in `_versions` (longer paths still);
//   3. the file released, a check night: SUCCESS, the full check compares every file and finds no difference;
// then the restore copy (rclone.BuildRestore and the success rule of `aam restore`) into a new folder, and every
// restored file is compared by SHA-256 with the source.
//
// Two modes of the test process (rclone is always its own process, see below):
//   - as_is: the process as Go starts it on this Windows (build 15063 or later: Go marks the process long-path
//     aware in its PEB and does not add the \\?\ prefix).
//   - go_prefix_mode: the test process's PEB long-path bit is cleared and Go's CanUseLongPaths is false, which is
//     how a Go program runs on Windows Server 2016 (build 14393, below 15063): Win32 calls without \\?\ are limited
//     to 260 again (checked below), and the os package adds \\?\ itself. The product's own Go code (guard walk, the
//     source probe, the quick-check lists, the tree helpers) runs this way here.
// rclone's local backend turns every local path into a \\?\ path itself (its --local-nounc is off; the product
// never sets it), so its file access does not rest on either setting.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
	_ "unsafe" // go:linkname

	"golang.org/x/sys/windows"

	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// goCanUseLongPaths is the os package's switch: true means "the process is long-path aware, add no \\?\".
// If a later Go refuses this link, the runner test binary will not link: drop lpGoPrefixMode and the
// go_prefix_mode runs (or put them behind a build tag).
//
//go:linkname goCanUseLongPaths internal/syscall/windows.CanUseLongPaths
var goCanUseLongPaths bool

const pebLongPathAware = 0x80 // IsLongPathAwareProcess in the PEB bit field

// u16 is the length Windows counts: UTF-16 code units.
func u16(s string) int { return len(utf16.Encode([]rune(s))) }

// lpPad returns n characters of a readable filler with no dot or space at its end.
func lpPad(n int) string {
	const f = "abcdefghij"
	return strings.Repeat(f, n/len(f)+1)[:n]
}

// lpFile returns dir\stem<pad>ext whose full length is total.
func lpFile(t *testing.T, dir, stem, ext string, total int) string {
	t.Helper()
	n := total - u16(dir) - 1 - u16(stem) - u16(ext)
	if n < 0 || u16(stem)+n+u16(ext) > 255 {
		t.Fatalf("cannot make a %d-character file in %q (%d) with stem %q", total, dir, u16(dir), stem)
	}
	p := dir + `\` + stem + lpPad(n) + ext
	if u16(p) != total {
		t.Fatalf("built %d characters, want %d", u16(p), total)
	}
	return p
}

// lpDir returns parent\part...\<last padded> whose full length is total.
func lpDir(t *testing.T, parent string, parts []string, last string, total int) string {
	t.Helper()
	d := parent
	for _, p := range parts {
		d += `\` + p
	}
	n := total - u16(d) - 1 - u16(last)
	if n < 0 || u16(last)+n > 255 {
		t.Fatalf("cannot make a %d-character folder under %q (%d)", total, d, u16(d))
	}
	d += `\` + last + lpPad(n)
	if u16(d) != total {
		t.Fatalf("built folder %d characters, want %d", u16(d), total)
	}
	return d
}

func lpContent(name string, gen int) []byte {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s#%d", name, gen)))
	return []byte(strings.Repeat(hex.EncodeToString(h[:]), 64+int(h[0]))) // 4 to 20 KB
}

// lpHashes returns relative path ('/' separated) -> sha256 of every file under root, `_versions` and the
// program's own root files left out.
func lpHashes(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "_versions" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.Contains(rel, "/") && (rel == target.MarkerName || strings.HasPrefix(rel, ".aam")) {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		h := sha256.Sum256(b)
		out[rel] = hex.EncodeToString(h[:])
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return out
}

func lpSameTree(t *testing.T, what string, want, got map[string]string) {
	t.Helper()
	for rel, h := range want {
		switch g, ok := got[rel]; {
		case !ok:
			t.Errorf("%s: %s missing", what, rel)
		case g != h:
			t.Errorf("%s: %s has other bytes", what, rel)
		}
	}
	for rel := range got {
		if _, ok := want[rel]; !ok {
			t.Errorf("%s: %s extra", what, rel)
		}
	}
}

// lpHold opens p with no sharing (Tally style) through \\?\, so it works in both modes; it returns the release.
func lpHold(t *testing.T, p string) func() {
	t.Helper()
	name, _ := windows.UTF16PtrFromString(`\\?\` + p)
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("hold %s: %v", p, err)
	}
	done := false
	release := func() {
		if !done {
			done = true
			_ = windows.CloseHandle(h)
		}
	}
	t.Cleanup(release)
	return release
}

// lpRawOpen opens p with a plain Win32 call, no \\?\ prefix.
func lpRawOpen(p string) error {
	name, _ := syscall.UTF16PtrFromString(p)
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err == nil {
		_ = syscall.CloseHandle(h)
	}
	return err
}

// lpGoPrefixMode makes the test process run as a Go program runs on Server 2016 until the test ends.
func lpGoPrefixMode(t *testing.T) {
	peb := windows.RtlGetCurrentPeb()
	oldBits, oldCan := peb.BitField, goCanUseLongPaths
	peb.BitField &^= pebLongPathAware
	goCanUseLongPaths = false
	t.Cleanup(func() { peb.BitField, goCanUseLongPaths = oldBits, oldCan })
}

type lpTree struct {
	fy    string            // the source year folder
	files map[string]string // label -> absolute source path
	order []string
}

func (lt *lpTree) add(t *testing.T, label, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir for %s (%d): %v", label, u16(p), err)
	}
	if err := os.WriteFile(p, lpContent(label, 1), 0o644); err != nil {
		t.Fatalf("write %s (%d): %v", label, u16(p), err)
	}
	lt.files[label] = p
	lt.order = append(lt.order, label)
}

func (lt *lpTree) rel(label string) string {
	r, _ := filepath.Rel(lt.fy, lt.files[label])
	return filepath.ToSlash(r)
}

func lpBuild(t *testing.T, fy string) *lpTree {
	t.Helper()
	lt := &lpTree{fy: fy, files: map[string]string{}}
	if u16(fy) > 130 {
		t.Fatalf("source year folder too long for the plan: %d characters", u16(fy))
	}
	gst := fy + `\Clients\Client A (Kochi)\GST\മലയാളം രേഖകൾ 2026.04`
	lt.add(t, "short", fy+`\Clients\Client A (Kochi)\readme.txt`)
	lt.add(t, "259", lpFile(t, gst, "Bank Stmt. 2026.04 v1.2 ", ".pdf", 259))
	lt.add(t, "260", lpFile(t, gst, "GST Return R1 ", ".xlsx", 260))
	lt.add(t, "261", lpFile(t, gst, "നോട്ടീസ് reply ", ".docx", 261))

	// 14 folder levels below the year folder, the folder 200 characters long.
	var parts []string
	for i := 1; i <= 13; i++ {
		parts = append(parts, fmt.Sprintf("%d.b", i))
	}
	deep := lpDir(t, fy, parts, "L14 ", 200)
	if n := strings.Count(deep, `\`) - strings.Count(fy, `\`); n != 14 {
		t.Fatalf("deep folder is %d levels below the year folder, want 14", n)
	}
	lt.add(t, "deep14_230", lpFile(t, deep, "Notice 31.03.2026 ", ".pdf", 230))

	d250 := lpDir(t, fy, []string{"Clients", "Client B", "Audit 2025.26"}, "Working papers ", 250)
	lt.add(t, "dir250_270", lpFile(t, d250, "Note ", ".txt", 270))
	lt.add(t, "300", lpFile(t, d250, "Reply to notice dated 31.03.2026 ", ".pdf", 300))
	d270 := lpDir(t, fy, []string{"Clients", "Client B", "Dept. of GST - 2026.03"}, "Notices and replies ", 270)
	lt.add(t, "dir270_285", lpFile(t, d270, "Note ", ".txt", 285))
	d330 := lpDir(t, fy, []string{"Clients", "Client C", "Ledgers " + lpPad(150)}, "ലെഡ്ജർ ", 330)
	lt.add(t, "400", lpFile(t, d330, "ലെഡ്ജർ Final v2.1 ", ".xlsx", 400))

	// The harness's case pair (sim/office seed.go): names that differ only in case, in two client folders,
	// here past 260.
	caseA := lpDir(t, fy, []string{"Clients", "Client A (Kochi)", "GST"}, "Notices 2026.04 ", 280)
	caseB := lpDir(t, fy, []string{"Clients", "Client B", "GST"}, "Notices 2026.04 ", 280)
	lt.add(t, "case_Notice", caseA+`\Notice.pdf`)
	lt.add(t, "case_NOTICE", caseB+`\NOTICE.pdf`)
	return lt
}

// lpRunner builds a runner over g with the live drive (no snapshot manager), guards on.
func lpRunner(t *testing.T, g *realRig, checkNight bool) *runner.Runner {
	return rebuildWith(t, g, func(d *runner.Deps) {
		d.Snapshots = nil
		if checkNight {
			d.CheckNight = func(string, time.Time) bool { return true }
			d.Clock = fcChecker(t, time.Now())
		}
	})
}

func newLongPathRig(t *testing.T, exe string) *realRig {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	base := t.TempDir()
	g := &realRig{t: t, env: env, src: filepath.Join(base, "src"), nasRoot: filepath.Join(base, "nas"),
		cldRoot: filepath.Join(base, "cld"), trace: filepath.Join(env.Paths.Root, "trace")}
	for _, d := range []string{filepath.Join(g.src, "FY26-27"), g.nasRoot, g.cldRoot} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	marker, _ := json.Marshal(target.MarkerInfo{MarkerID: "m1"})
	for _, root := range []string{g.nasRoot, g.cldRoot} {
		writeFile(t, filepath.Join(root, target.MarkerName), string(marker))
	}
	for _, n := range []string{"nas", "cloud"} {
		if err := env.DB.SetSetting(context.Background(), store.KeyAdoptedMarkerID(n), "m1"); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func TestRealRclone_LongPaths(t *testing.T) {
	exe := os.Getenv("AAM_TEST_RCLONE")
	if exe == "" {
		t.Skip("needs real rclone v1.76.0: set AAM_TEST_RCLONE to its rclone.exe path")
	}
	for _, mode := range []string{"as_is", "go_prefix_mode"} {
		for _, tg := range []string{"nas", "cloud"} {
			t.Run(mode+"/"+tg, func(t *testing.T) {
				if mode == "go_prefix_mode" {
					lpGoPrefixMode(t) // before any temp folder, so the cleanup also runs in this mode
				}
				g := newLongPathRig(t, exe)
				fy := filepath.Join(g.src, "FY26-27")
				lt := lpBuild(t, fy)
				root := map[string]string{"nas": g.nasRoot, "cloud": g.cldRoot}[tg]
				kind := map[string]rclone.Kind{"nas": rclone.KindSMB, "cloud": rclone.KindGCS}[tg]
				for _, l := range lt.order {
					t.Logf("%-12s source %3d characters: %s", l, u16(lt.files[l]), lt.rel(l))
				}
				if mode == "go_prefix_mode" {
					// The mode is real: a plain Win32 open of a path past 260 now fails, one of 259 still works.
					if err := lpRawOpen(lt.files["261"]); err == nil {
						t.Fatal("go_prefix_mode: a plain open of the 261 path worked; the process is still long-path aware")
					} else {
						t.Logf("go_prefix_mode: plain open of the 261 path: %v", err)
					}
					if err := lpRawOpen(lt.files["259"]); err != nil {
						t.Fatalf("go_prefix_mode: a plain open of the 259 path failed: %v", err)
					}
				}

				// Night 1: the first copy.
				g.r = lpRunner(t, g, false)
				row := g.night(tg)
				wantRow(t, row, "SUCCESS")
				d := detailOf(t, row)
				v, _ := d["verify"].(map[string]any)
				if v["Pass"] != true || v["skipped"] != nil || v["Uncompared"] != nil {
					t.Fatalf("night 1 quick check = %v", v)
				}
				if row.FilesTransferred == nil || *row.FilesTransferred != int64(len(lt.order)) {
					t.Fatalf("night 1 files transferred = %v, want %d", row.FilesTransferred, len(lt.order))
				}
				t.Logf("night 1: %s, %d files, quick check %v, guards %v", row.Status, *row.FilesTransferred, v, d["verdicts"])
				lpSameTree(t, "night 1 "+tg, lpHashes(t, fy), lpHashes(t, filepath.Join(root, "FY26-27")))

				// Night 2: the 300 file deleted, the 400 file edited, the 261 file held with no sharing.
				if err := os.Remove(lt.files["300"]); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(lt.files["400"], lpContent("400", 2), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(lt.files["261"], lpContent("261", 2), 0o644); err != nil {
					t.Fatal(err)
				}
				release := lpHold(t, lt.files["261"])
				row = g.night(tg)
				wantRow(t, row, "SKIPPED_FILES")
				sk, err := g.env.DB.SkippedPaths(context.Background(), tg, "FY26-27")
				if err != nil {
					t.Fatal(err)
				}
				var skipped []string
				for _, s := range sk {
					skipped = append(skipped, s.Path)
				}
				sort.Strings(skipped)
				if len(skipped) != 1 || skipped[0] != lt.rel("261") {
					t.Fatalf("night 2 skipped = %q, want only %q", skipped, lt.rel("261"))
				}
				if row.FilesDeleted == nil || *row.FilesDeleted != 1 {
					t.Fatalf("night 2 files deleted = %v, want 1", row.FilesDeleted)
				}
				dst := filepath.Join(root, "FY26-27")
				if _, err := os.Stat(filepath.Join(dst, filepath.FromSlash(lt.rel("300")))); !os.IsNotExist(err) {
					t.Fatalf("night 2: the deleted 300 file is still at the destination (%v)", err)
				}
				got400, err := os.ReadFile(filepath.Join(dst, filepath.FromSlash(lt.rel("400"))))
				if err != nil || string(got400) != string(lpContent("400", 2)) {
					t.Fatalf("night 2: the edited 400 file was not copied (%v)", err)
				}
				t.Logf("night 2: %s, skipped %q, deleted %d, detail.verify %v", row.Status, skipped, *row.FilesDeleted, detailOf(t, row)["verify"])
				if tg == "nas" {
					// The old copies went to `_versions`, at longer paths still.
					found := map[string]int{}
					_ = filepath.WalkDir(filepath.Join(root, "_versions"), func(p string, de fs.DirEntry, err error) error {
						if err == nil && !de.IsDir() {
							for _, l := range []string{"300", "400"} {
								if de.Name() == filepath.Base(lt.files[l]) {
									found[l] = u16(p)
								}
							}
						}
						return nil
					})
					if found["300"] == 0 || found["400"] == 0 {
						t.Fatalf("night 2: old copies in _versions = %v, want the 300 and the 400 file", found)
					}
					t.Logf("night 2: _versions paths: 300 file %d characters, 400 file %d characters", found["300"], found["400"])
				}

				// Night 3: released; a check night compares every file.
				release()
				g.r = lpRunner(t, g, true)
				row = g.night(tg)
				wantRow(t, row, "SUCCESS")
				d = detailOf(t, row)
				fc, _ := d["full_check"].(map[string]any)
				if fc == nil || fc["ran"] != true || fc["check_fails"] != false || fc["remaining"] != float64(0) ||
					fc["compared"] != float64(len(lt.order)-1) {
					t.Fatalf("night 3 full check = %v (want %d compared, no difference)", fc, len(lt.order)-1)
				}
				t.Logf("night 3: %s, full check %v", row.Status, fc)
				srcHashes := lpHashes(t, fy)
				lpSameTree(t, "night 3 "+tg, srcHashes, lpHashes(t, dst))

				// Restore: the whole year folder into a new folder, as `aam restore` copies it.
				rst := filepath.Join(filepath.Dir(g.src), "rs"+tg[:1])
				runDir := filepath.Join(filepath.Dir(g.src), "restore_log")
				if err := os.MkdirAll(runDir, 0o755); err != nil {
					t.Fatal(err)
				}
				args, err := rclone.BuildRestore(kind, root, "FY26-27", rst, runDir, rclone.TreeOpts{})
				if err != nil {
					t.Fatal(err)
				}
				tool := rclone.NewTool(exe, time.Now, 2*time.Second, nil)
				res, err := tool.Run(context.Background(), rclone.Request{Step: "restore", Args: args, RunDir: runDir,
					Env: []string{"RCLONE_CONFIG=" + filepath.Join(runDir, "none.conf")}, StallWatch: true, NoOutputLimit: 5 * time.Minute})
				if err != nil || res.SpawnErr != nil || res.Exit != 0 || res.Summary.FinalErrorCount != 0 {
					t.Fatalf("restore: err %v spawn %v exit %d errors %d %v", err, res.SpawnErr, res.Exit, res.Summary.FinalErrorCount, res.Summary.FinalAttemptErrors)
				}
				if res.Summary.CopiedCount != int64(len(srcHashes)) {
					t.Errorf("restore copied %d files, want %d", res.Summary.CopiedCount, len(srcHashes))
				}
				rfy := filepath.Join(rst, "FY26-27")
				lpSameTree(t, "restore "+tg, srcHashes, lpHashes(t, rfy))
				longest := 0
				for rel := range srcHashes {
					if n := u16(filepath.Join(rfy, filepath.FromSlash(rel))); n > longest {
						longest = n
					}
				}
				t.Logf("restore: %d files restored with the same SHA-256; longest restored path %d characters", res.Summary.CopiedCount, longest)
			})
		}
	}
}
