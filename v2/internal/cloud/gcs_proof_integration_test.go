//go:build integration

// INT-CLD-006: the product's core cloud path against a real GCS bucket (proofs 14 and 17, P174 renames).
//
// How to run (trial box or the dev PC, never CI, never a production key):
//
//	AAM_TEST_GCS_KEY_FILE  a service-account key file kept OUTSIDE the repository (from the owner, or the trial
//	                       box's old install). Never committed, printed or logged.
//	AAM_TEST_GCS_BUCKET    aam-backup-demo-innovizta
//	AAM_TEST_GCS_PREFIX    must start with "aam-v2-test" (e.g. aam-v2-test-proof-20261204). The 14-night test's
//	                       `v2trial/` prefix is never touched: the test refuses any other prefix.
//	AAM_TEST_RCLONE        the pinned rclone.exe v1.76.0 (v2\third_party\rclone\v1.76.0\rclone.exe)
//
//	go test -tags integration -run TestINT_CLD_006 ./internal/cloud/ -v
//
// Everything is written under <AAM_TEST_GCS_PREFIX>/proof-<timestamp>/ and that sub-prefix is purged and checked
// empty at the end, also when the test fails (t.Cleanup). Upload is a few KB (well under 100 KB).
//
// The steps use the product's own pieces in the runner's order: target env (cloud.GCS.Prepare), BuildMarkerWrite
// and BuildMarkerRead, BuildTransfer + Tool.Run + ParseRunEvidence + ClassifyPass (S7a), CountDeletions,
// BuildCheckList with --no-traverse (A1) + ParseCombined + verify.DecideDaily (S7d), BuildFullCheck +
// verify.DecideRepair + BuildRepair + the second BuildCheckList + verify.DecideFullCheck (S7e). Only the
// out-of-band damage and the object listings use rclone directly (runRclone), as an outside party would.

package cloud_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"aam/internal/cloud"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/core/verify"
	"aam/internal/rclone"
)

const proofFY = "FY2025-26"

// proofRig holds the state shared by the steps.
type proofRig struct {
	t      *testing.T
	e      itEnv
	g      *cloud.GCS
	tool   *rclone.Tool
	env    []string // the product env plus a config path that does not exist
	work   string
	src    string // the local FY folder (the pass's read path; live drive, no snapshot)
	remote string // the FY folder in the bucket
	n      int
}

func (r *proofRig) runDir(tag string) string {
	r.t.Helper()
	r.n++
	d := filepath.Join(r.work, fmt.Sprintf("run%02d_%s", r.n, tag))
	if err := os.MkdirAll(d, 0o755); err != nil {
		r.t.Fatal(err)
	}
	return d
}

func (r *proofRig) run(step string, args []string, runDir string, stall bool) rclone.Result {
	r.t.Helper()
	res, err := r.tool.Run(context.Background(), rclone.Request{Step: step, Args: args, Env: r.env, RunDir: runDir,
		Limit: 10 * time.Minute, StallWatch: stall, Redact: r.g.RedactValues()})
	if err != nil {
		r.t.Fatalf("%s: run: %v", step, err)
	}
	if res.SpawnErr != nil || res.Killed != "" {
		r.t.Fatalf("%s: spawn=%v killed=%q", step, res.SpawnErr, res.Killed)
	}
	return res
}

// sync is S7a: one product sync attempt, its evidence and its pass status.
func (r *proofRig) sync(tag string) (rclone.Evidence, rclone.PassOutcome, time.Time) {
	r.t.Helper()
	dir := r.runDir(tag)
	args, err := rclone.BuildTransfer(rclone.TransferArgs{Kind: rclone.KindGCS, Src: r.src, Remote: r.remote, RunDir: dir, MaxDuration: 10 * time.Minute})
	if err != nil {
		r.t.Fatal(err)
	}
	started := time.Now()
	res := r.run("transfer", args, dir, true)
	f, err := os.Open(rclone.LogPath(dir, "transfer"))
	if err != nil {
		r.t.Fatalf("%s: log: %v", tag, err)
	}
	defer f.Close()
	ev, err := rclone.ParseRunEvidence(f)
	if err != nil {
		r.t.Fatalf("%s: evidence: %v", tag, err)
	}
	ev.SourceRoot = r.src
	out := rclone.ClassifyPass(rclone.PassInput{First: rclone.AttemptResult{Exit: res.Exit, Killed: res.Killed, SpawnErr: res.SpawnErr, Evidence: ev}})
	r.t.Logf("%s: exit=%d status=%s reason=%q fault=%q copied=%d deleted=%v renames=%v", tag, res.Exit, out.Status, out.Reason, out.Fault, len(ev.Copied), ev.CloudDeleted, ev.Renames)
	return ev, out, started
}

// quickCheck is S7d for an explicit list: BuildCheckList (--no-traverse) and DecideDaily, live drive.
func (r *proofRig) quickCheck(tag string, list []string, syncStarted time.Time) (verify.DailyVerdict, []verify.Entry) {
	r.t.Helper()
	dir := r.runDir(tag)
	listPath := filepath.Join(dir, "copied.txt")
	writeLines(r.t, listPath, list)
	diff := filepath.Join(dir, "diff.txt")
	args, err := rclone.BuildCheckList(rclone.KindGCS, r.src, r.remote, dir, listPath, "check", diff)
	if err != nil {
		r.t.Fatal(err)
	}
	if !contains(args, "--no-traverse") {
		r.t.Fatalf("quick check argv lacks --no-traverse (A1): %v", args)
	}
	res := r.run("check", args, dir, false)
	entries, parsed := readEntries(diff)
	var need []string
	for _, e := range entries {
		if e.Sym == '+' || e.Sym == '*' {
			need = append(need, e.Path)
		}
	}
	srcTimes := map[string]verify.TimeInfo{}
	for _, p := range need {
		if fi, err := os.Stat(filepath.Join(r.src, filepath.FromSlash(p))); err == nil {
			srcTimes[verify.NormPath(p)] = verify.TimeInfo{T: fi.ModTime(), Known: true}
		}
	}
	v := verify.DecideDaily(verify.DailyInput{Exit: res.Exit, Killed: res.Killed, DiffParsed: parsed, Entries: entries,
		SourceTimes: srcTimes, SyncStartedAt: syncStarted, Now: time.Now(), Listed: list})
	r.t.Logf("%s: exit=%d verdict=%+v entries=%v", tag, res.Exit, v, entries)
	return v, entries
}

// fullCheck is S7e: BuildFullCheck, DecideRepair, BuildRepair, the second check, DecideFullCheck.
func (r *proofRig) fullCheck(tag string) (verify.FullCheckVerdict, verify.CheckRun, []string) {
	r.t.Helper()
	dir := r.runDir(tag)
	diff := filepath.Join(dir, "full_diff.txt")
	args, err := rclone.BuildFullCheck(rclone.KindGCS, r.src, r.remote, dir, diff, rclone.TreeOpts{})
	if err != nil {
		r.t.Fatal(err)
	}
	res := r.run("full_check", args, dir, false)
	cr := verify.CheckRun{Ran: true, Exit: res.Exit, Killed: res.Killed}
	cr.Entries, cr.DiffParsed = readEntries(diff)
	in := verify.FullCheckInput{Check: cr}
	var list []string
	if cr.DiffParsed && (cr.Exit == 0 || cr.Exit == 1) {
		same, missing, different, _, errs := verify.CountEntries(cr.Entries)
		in.Repair = verify.DecideRepair(verify.RepairInput{Compared: same + different, Repairable: missing + different,
			ClockConfirmed: true, MarkerOK: true, SourceReadable: errs == 0})
	}
	if in.Repair.Allowed {
		for _, e := range cr.Entries {
			if e.Sym == '+' || e.Sym == '*' {
				list = append(list, e.Path)
			}
		}
		listPath := filepath.Join(dir, "repair.txt")
		writeLines(r.t, listPath, list)
		rargs, err := rclone.BuildRepair(rclone.KindGCS, r.src, r.remote, dir, listPath, "")
		if err != nil {
			r.t.Fatal(err)
		}
		rres := r.run("repair", rargs, dir, false)
		in.Repaired = rres.Exit == 0
		if in.Repaired {
			rdiff := filepath.Join(dir, "recheck_diff.txt")
			cargs, err := rclone.BuildCheckList(rclone.KindGCS, r.src, r.remote, dir, listPath, "recheck", rdiff)
			if err != nil {
				r.t.Fatal(err)
			}
			cres := r.run("recheck", cargs, dir, false)
			in.Recheck = verify.CheckRun{Ran: true, Exit: cres.Exit, Killed: cres.Killed}
			in.Recheck.Entries, in.Recheck.DiffParsed = readEntries(rdiff)
		}
	}
	v := verify.DecideFullCheck(in)
	r.t.Logf("%s: exit=%d entries=%v repair=%+v repaired=%v verdict=%+v", tag, cr.Exit, cr.Entries, in.Repair, list, v)
	return v, cr, list
}

type objInfo struct {
	Size int64
	MD5  string
}

// listObjects lists the FY folder's objects with their MD5 (an outside view, not a product step).
func (r *proofRig) listObjects() map[string]objInfo {
	r.t.Helper()
	res, err := runRclone(r.e, r.g, "lsjson", "-R", "--files-only", "--hash", "--hash-type", "md5", r.remote)
	if err != nil || res.Exit != 0 {
		r.t.Fatalf("lsjson: err=%v exit=%d\n%s", err, res.Exit, res.Out)
	}
	var items []struct {
		Path   string
		Size   int64
		Hashes map[string]string
	}
	start := strings.Index(res.Out, "[")
	if start < 0 || json.Unmarshal([]byte(res.Out[start:strings.LastIndex(res.Out, "]")+1]), &items) != nil {
		r.t.Fatalf("lsjson output not parsable:\n%s", res.Out)
	}
	out := map[string]objInfo{}
	for _, it := range items {
		out[it.Path] = objInfo{Size: it.Size, MD5: it.Hashes["md5"]}
	}
	return out
}

func writeLines(t *testing.T, p string, lines []string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readEntries(p string) ([]verify.Entry, bool) {
	f, err := os.Open(p)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	c, err := rclone.ParseCombined(f)
	if err != nil {
		return nil, false
	}
	out := make([]verify.Entry, 0, len(c.Entries))
	for _, e := range c.Entries {
		out = append(out, verify.Entry{Sym: verify.Sym(e.Sym), Path: e.Path})
	}
	return out, true
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func symOf(es []verify.Entry, path string) byte {
	for _, e := range es {
		if e.Path == path {
			return byte(e.Sym)
		}
	}
	return 0
}

// sourceFiles lists the local FY folder (slash paths, sorted).
func sourceFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// content makes n bytes of text unique to name and seed.
func content(name string, seed, n int) []byte {
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, "%s|%d|line %04d|AAM Backup real-bucket proof\n", name, seed, i)
	}
	return []byte(b.String()[:n])
}

func TestINT_CLD_006_RealBucketCorePath(t *testing.T) {
	e := loadItEnv(t)
	if e.prefix == "v2trial" || strings.HasPrefix(e.prefix, "v2trial/") {
		t.Fatal("refusing the 14-night test's prefix")
	}
	sub := e.prefix + "/proof-" + time.Now().UTC().Format("20060102T150405Z")
	if !strings.HasPrefix(sub, "aam-v2-test") || strings.Count(sub, "/") < 1 {
		t.Fatalf("unsafe sub-prefix %q", sub)
	}
	g := newPrepared(t, e.bucket, sub, keyFileSecrets{e.keyFile})
	root := g.Root()
	t.Logf("sub-prefix: %s (bucket from env)", sub)

	// Cleanup: purge only the unique sub-prefix, then prove it is empty. Runs on failure too.
	t.Cleanup(func() {
		if !strings.HasSuffix(root, "/"+sub) {
			t.Errorf("cleanup refused: root %q is not the unique sub-prefix", root)
			return
		}
		if res, err := runRclone(e, g, "purge", root); err != nil {
			t.Errorf("cleanup purge: %v", err)
		} else {
			t.Logf("cleanup purge: exit=%d", res.Exit)
		}
		res, err := runRclone(e, g, "lsf", "-R", "-q", root) // -q: only the listing, not the config NOTICE
		if err != nil {
			t.Errorf("cleanup list: %v", err)
			return
		}
		empty := (res.Exit == 0 && strings.TrimSpace(res.Out) == "") ||
			(res.Exit != 0 && strings.Contains(strings.ToLower(res.Out), "directory not found"))
		if !empty {
			t.Errorf("cleanup: sub-prefix not empty (exit %d):\n%s", res.Exit, res.Out)
		} else {
			t.Logf("cleanup: sub-prefix empty")
		}
	})

	work := t.TempDir()
	srcRoot := filepath.Join(work, "src")
	r := &proofRig{t: t, e: e, g: g, work: work, src: filepath.Join(srcRoot, proofFY),
		remote: g.Remote(target.Pass{FY: proofFY})}
	r.tool = rclone.NewTool(e.rclone, nil, 10*time.Second, nil)
	r.env = append(g.Env(), "RCLONE_CONFIG="+filepath.Join(work, "absent.conf"))

	// The FY folder: a few KB, Unicode names, two levels.
	files := map[string]int{
		"Ledger 2025.txt": 3000,
		"ക്ലയന്റ്/ബാക്കപ്പ് റിപ്പോർട്ട്.txt":     2500,
		"Clients/Café Ünïcode résumé.txt":        2048,
		"Clients/日本語 ファイル.txt":                   1800,
		"Tally/Data/Company 10001/to-move.dat":   2200,
		"Tally/Data/Company 10001/to-delete.dat": 1500,
		"Tally/Data/Company 10001/keep.dat":      2600,
	}
	for name, n := range files {
		p := filepath.Join(r.src, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, content(name, 1, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Source times well before every sync, so no difference is excused as "changed during the run" (AF-12).
	old := time.Now().Add(-48 * time.Hour)
	for name := range files {
		_ = os.Chtimes(filepath.Join(r.src, filepath.FromSlash(name)), old, old)
	}

	// Step 1a: the marker, written and read back with the product argv (adopt "write", row 14 and row 3).
	t.Run("1_marker", func(t *testing.T) {
		r.t = t
		dir := r.runDir("marker")
		id := fmt.Sprintf("proof-%d", time.Now().UnixNano())
		b, _ := json.Marshal(target.MarkerInfo{MarkerID: id, Target: "cloud", AppVersion: "int-cld-006"})
		if err := os.WriteFile(filepath.Join(dir, "marker.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		args, err := rclone.BuildMarkerWrite(rclone.KindGCS, root, dir)
		if err != nil {
			t.Fatal(err)
		}
		if res := r.run("marker_write", args, dir, false); res.Exit != 0 {
			t.Fatalf("marker write exit %d", res.Exit)
		}
		args, err = rclone.BuildMarkerRead(rclone.KindGCS, root, dir)
		if err != nil {
			t.Fatal(err)
		}
		res := r.run("marker_read", args, dir, false)
		out, err := rclone.ReadStdout(res, 64*1024)
		var info target.MarkerInfo
		if res.Exit != 0 || err != nil || json.Unmarshal(out, &info) != nil || info.MarkerID != id {
			t.Fatalf("marker read back: exit=%d err=%v id=%q want %q", res.Exit, err, info.MarkerID, id)
		}
	})
	if t.Failed() {
		return
	}

	// Step 1b: first sync of the FY folder; every file copied and present with the source MD5; quick check passes.
	var before map[string]objInfo
	t.Run("1_first_sync", func(t *testing.T) {
		r.t = t
		ev, out, started := r.sync("sync1")
		if out.Status != status.Success {
			t.Fatalf("first sync status %s (%s %s), want SUCCESS", out.Status, out.Reason, out.Fault)
		}
		copied := append([]string(nil), ev.Copied...)
		sort.Strings(copied)
		if want := sourceFiles(t, r.src); strings.Join(copied, "\n") != strings.Join(want, "\n") {
			t.Fatalf("copied %v, want %v", copied, want)
		}
		before = r.listObjects()
		if len(before) != len(files) {
			t.Fatalf("bucket holds %d objects, want %d: %v", len(before), len(files), before)
		}
		for name, n := range files {
			o, ok := before[name]
			if !ok || o.Size != int64(n) || o.MD5 == "" {
				t.Errorf("object %q: %+v present=%t, want size %d with an MD5", name, o, ok, n)
			}
		}
		v, _ := r.quickCheck("check1", ev.Copied, started)
		if !v.Pass {
			t.Fatalf("quick check after the first sync: %+v, want pass", v)
		}
	})
	if t.Failed() {
		return
	}

	// Step 2: delete one source file and rename another; the sync deletes one object and renames one by
	// server-side copy (--track-renames, P174), uploads nothing, and leaves the rest as they were.
	const delName = "Tally/Data/Company 10001/to-delete.dat"
	const oldName = "Tally/Data/Company 10001/to-move.dat"
	const newName = "Tally/Data/Company 10001/moved ചലനം.dat"
	t.Run("2_delete_and_rename", func(t *testing.T) {
		r.t = t
		if err := os.Remove(filepath.Join(r.src, filepath.FromSlash(delName))); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(r.src, filepath.FromSlash(oldName)), filepath.Join(r.src, filepath.FromSlash(newName))); err != nil {
			t.Fatal(err)
		}
		ev, out, _ := r.sync("sync2")
		if out.Status != status.Success {
			t.Fatalf("second sync status %s (%s %s), want SUCCESS", out.Status, out.Reason, out.Fault)
		}
		if len(ev.Copied) != 0 {
			t.Errorf("second sync uploaded %v, want nothing (rename is a server-side copy)", ev.Copied)
		}
		if len(ev.Renames) != 1 || ev.Renames[0].From != oldName || ev.Renames[0].To != newName {
			t.Errorf("renames %+v, want %q -> %q", ev.Renames, oldName, newName)
		}
		d := rclone.CountDeletions(ev, rclone.KindGCS)
		if d.Files != 1 || d.RenamesExcluded != 1 {
			t.Errorf("deletion count %+v, want 1 file deleted and 1 rename excluded", d)
		}
		after := r.listObjects()
		if _, ok := after[delName]; ok {
			t.Errorf("deleted object %q still present", delName)
		}
		if _, ok := after[oldName]; ok {
			t.Errorf("renamed object's old name %q still present", oldName)
		}
		if got, ok := after[newName]; !ok || got != before[oldName] {
			t.Errorf("renamed object %q = %+v (present %t), want %+v (same hash)", newName, got, ok, before[oldName])
		}
		for name, o := range before {
			if name == delName || name == oldName {
				continue
			}
			if after[name] != o {
				t.Errorf("object %q changed: %+v -> %+v", name, o, after[name])
			}
		}
		if len(after) != len(before)-1 {
			t.Errorf("bucket holds %d objects, want %d", len(after), len(before)-1)
		}
	})
	if t.Failed() {
		return
	}

	// Step 3: the quick check (--no-traverse, A1) over the copied list of the current files.
	const changed = "Clients/Café Ünïcode résumé.txt"
	const gone = "ക്ലയന്റ്/ബാക്കപ്പ് റിപ്പോർട്ട്.txt"
	list := sourceFiles(t, r.src)
	syncStarted := time.Now()
	t.Run("3_quick_check", func(t *testing.T) {
		r.t = t
		if v, _ := r.quickCheck("check_good", list, syncStarted); !v.Pass {
			t.Fatalf("good copy: %+v, want pass", v)
		}

		// Out of band: same size, different bytes.
		tamper := filepath.Join(work, "tamper.bin")
		orig, err := os.ReadFile(filepath.Join(r.src, filepath.FromSlash(changed)))
		if err != nil {
			t.Fatal(err)
		}
		bad := content(changed, 2, len(orig))
		if string(bad) == string(orig) || len(bad) != len(orig) {
			t.Fatal("tamper content must differ at the same size")
		}
		if err := os.WriteFile(tamper, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		if res, err := runRclone(e, g, "copyto", tamper, r.remote+"/"+changed, "--gcs-no-check-bucket"); err != nil || res.Exit != 0 {
			t.Fatalf("out-of-band replace: err=%v exit=%d\n%s", err, res.Exit, res.Out)
		}
		if o := r.listObjects()[changed]; o.Size != int64(len(orig)) || o.MD5 == before[changed].MD5 {
			t.Fatalf("tampered object %+v: want same size %d, new MD5", o, len(orig))
		}
		v, es := r.quickCheck("check_changed", list, syncStarted)
		if v.Pass || v.Fault != faults.CodeCHK01 || v.Failing != 1 || symOf(es, changed) != '*' {
			t.Errorf("same-size change: %+v, want AAM-CHK-01 with %q '*'", v, changed)
		}

		// Out of band: one object deleted.
		if res, err := runRclone(e, g, "deletefile", r.remote+"/"+gone); err != nil || res.Exit != 0 {
			t.Fatalf("out-of-band delete: err=%v exit=%d\n%s", err, res.Exit, res.Out)
		}
		v, es = r.quickCheck("check_deleted", list, syncStarted)
		if v.Pass || v.Fault != faults.CodeCHK01 || v.Failing != 2 || symOf(es, gone) != '+' || symOf(es, changed) != '*' {
			t.Errorf("deleted object: %+v, want AAM-CHK-01 with %q '+' and %q '*'", v, gone, changed)
		}
	})
	if t.Failed() {
		return
	}

	// Step 4: the full check finds both (proof 14), the repair fixes them (proof 17), a second full check is clean.
	t.Run("4_full_check_repair", func(t *testing.T) {
		r.t = t
		v, cr, repaired := r.fullCheck("full1")
		if symOf(cr.Entries, changed) != '*' || symOf(cr.Entries, gone) != '+' {
			t.Errorf("full check entries %v: want %q '*' and %q '+'", cr.Entries, changed, gone)
		}
		sort.Strings(repaired)
		if want := []string{changed, gone}; strings.Join(repaired, "\n") != strings.Join(func() []string { sort.Strings(want); return want }(), "\n") {
			t.Errorf("repair list %v, want %v", repaired, want)
		}
		if v.Result != verify.FullRepaired || v.Different != 1 || v.Missing != 1 || v.CheckFails {
			t.Errorf("full check verdict %+v, want repaired (1 different, 1 missing)", v)
		}
		v2, _, again := r.fullCheck("full2")
		if v2.Result != verify.FullVerified || v2.Compared != len(list) || len(again) != 0 {
			t.Errorf("second full check %+v (repair list %v), want verified over %d files", v2, again, len(list))
		}
		now := r.listObjects()
		if now[changed].MD5 != before[changed].MD5 || now[gone] != before[gone] {
			t.Errorf("after repair: %q=%+v %q=%+v, want the original hashes", changed, now[changed], gone, now[gone])
		}
	})
	r.t = t
}
