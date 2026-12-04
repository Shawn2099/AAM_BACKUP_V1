package rclone

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func flagVal(argv []string, flag string) (string, bool) {
	i := slices.Index(argv, flag)
	if i < 0 || i+1 >= len(argv) {
		return "", false
	}
	return argv[i+1], true
}

func allBuilt(t *testing.T) map[string][]string {
	t.Helper()
	d := t.TempDir()
	tr := TreeOpts{}
	out := map[string][]string{}
	add := func(name string, a []string, err error) {
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out[name] = a
	}
	for _, k := range []Kind{KindGCS, KindSMB} {
		root, bk := "aam_gcs:b/p", ""
		if k == KindSMB {
			root, bk = `\\nas\b\Data`, `\\nas\b\Data\_versions\s1`
		}
		n := string(k) + "/"
		a, err := BuildProbe(k, root, d)
		add(n+"probe", a, err)
		a, err = BuildProbeObjectWrite(k, `C:\e`, root+"/p", d)
		add(n+"probe_object", a, err)
		a, err = BuildProbeObjectDelete(k, root+"/p", d)
		add(n+"probe_object_delete", a, err)
		a, err = BuildMarkerRead(k, root, d)
		add(n+"marker_read", a, err)
		a, err = BuildMarkerWrite(k, root, d)
		add(n+"marker_write", a, err)
		a, err = BuildSize(k, root, d, tr)
		add(n+"size", a, err)
		a, err = BuildTransfer(TransferArgs{Kind: k, Src: `E:\S`, Remote: root, RunDir: d, MaxDuration: time.Hour, BackupDir: bk})
		add(n+"transfer", a, err)
		a, err = BuildCheck(k, `E:\S`, root, d, tr)
		add(n+"check", a, err)
		a, err = BuildAudit(k, `E:\S`, root, d, tr, false, "")
		add(n+"audit", a, err)
		a, err = BuildRestore(k, root, "", `D:\R`, d, tr)
		add(n+"restore", a, err)
		a, err = BuildRestoreList(k, root, d)
		add(n+"restore_list", a, err)
	}
	return out
}

func TestNoModifyWindowAnywhere(t *testing.T) {
	for name, a := range allBuilt(t) {
		if slices.Contains(a, "--modify-window") {
			t.Errorf("%s still has --modify-window: %q", name, a)
		}
	}
}

func TestRetriesPerCommand(t *testing.T) {
	one := []string{"transfer", "check", "audit", "restore"}
	three := []string{"probe", "probe_object", "probe_object_delete", "marker_read", "marker_write", "size", "restore_list"}
	for name, a := range allBuilt(t) {
		step := name[strings.Index(name, "/")+1:]
		r, _ := flagVal(a, "--retries")
		s, _ := flagVal(a, "--retries-sleep")
		switch {
		case slices.Contains(one, step):
			if r != "1" || s != "5s" {
				t.Errorf("%s: retries %s sleep %s, want 1 and 5s", name, r, s)
			}
		case slices.Contains(three, step):
			if r != "3" || s != "30s" {
				t.Errorf("%s: retries %s sleep %s, want 3 and 30s (cheap probe)", name, r, s)
			}
		default:
			t.Errorf("unclassified step %s", name)
		}
		// untouched on purpose (a trial-box experiment decides): timeouts and low-level retries
		if v, _ := flagVal(a, "--timeout"); v != "5m" {
			t.Errorf("%s: --timeout %q", name, v)
		}
		if v, _ := flagVal(a, "--low-level-retries"); v != "10" {
			t.Errorf("%s: --low-level-retries %q", name, v)
		}
		if slices.Contains(a, "--config") {
			t.Errorf("%s: --config added", name)
		}
	}
}

func TestOfficeTempExcludesAndIgnoreCase(t *testing.T) {
	built := allBuilt(t)
	filtered := []string{"transfer", "size", "audit", "restore"}
	for _, k := range []string{"gcs", "smb"} {
		for _, step := range filtered {
			a := built[k+"/"+step]
			var excl []string
			for i, x := range a {
				if x == "--exclude" {
					excl = append(excl, a[i+1])
				}
			}
			want := []string{"/.AAM_TARGET_MOUNTED", "/.aam_write_test_*", "/.aam-install-canary-*", "/.aam-install-probe", "~$*", "~WRL*.tmp", "Thumbs.db", "desktop.ini"}
			if !slices.Equal(excl, want) {
				t.Errorf("%s/%s: excludes %q, want %q", k, step, excl, want)
			}
			if !slices.Contains(a, "--ignore-case") {
				t.Errorf("%s/%s: no --ignore-case", k, step)
			}
			if i, j := slices.Index(a, "--ignore-case"), slices.Index(a, "--ignore-case-sync"); j >= 0 && i >= j {
				t.Errorf("%s/%s: --ignore-case after --ignore-case-sync", k, step)
			}
		}
		// the daily check reads copied.txt: no filter of any kind, so no excludes and no --ignore-case
		c := built[k+"/check"]
		for _, f := range []string{"--exclude", "--ignore-case", "--exclude-from", "--size-only", "--modify-window"} {
			if slices.Contains(c, f) {
				t.Errorf("%s/check has %s: %q", k, f, c)
			}
		}
		if v, _ := flagVal(c, "--files-from-raw"); !strings.HasSuffix(v, "copied.txt") {
			t.Errorf("%s/check: --files-from-raw = %q", k, v)
		}
	}
	// whole-drive adds its excludes after the office names
	d := t.TempDir()
	a, _ := BuildTransfer(TransferArgs{Kind: KindGCS, Src: `E:\`, Remote: "aam_gcs:b", RunDir: d, MaxDuration: time.Hour, Tree: TreeOpts{WholeDrive: true}})
	if !slices.Contains(a, "/$RECYCLE.BIN/**") || !slices.Contains(a, "desktop.ini") || !slices.Contains(a, "--ignore-case") {
		t.Errorf("whole drive: %q", a)
	}
}

func TestTransferExcludeFrom(t *testing.T) {
	d := t.TempDir()
	base := TransferArgs{Kind: KindSMB, Src: `E:\S`, Remote: `\\nas\b`, RunDir: d, MaxDuration: time.Hour, BackupDir: `\\nas\b\_versions\s1`}
	plain, err := BuildTransfer(base)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(plain, "--exclude-from") {
		t.Errorf("--exclude-from without ExcludeFrom: %q", plain)
	}
	base.ExcludeFrom = filepathJoin(d, "skip.txt")
	rerun, err := BuildTransfer(base)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := flagVal(rerun, "--exclude-from"); !ok || v != base.ExcludeFrom {
		t.Errorf("--exclude-from = %q", v)
	}
	// the rerun differs from the first attempt only by that pair, and uses the same --backup-dir
	without := slices.DeleteFunc(slices.Clone(rerun), func(string) bool { return false })
	i := slices.Index(without, "--exclude-from")
	without = slices.Delete(without, i, i+2)
	if !slices.Equal(without, plain) {
		t.Errorf("rerun argv differs beyond --exclude-from:\n%q\n%q", without, plain)
	}
	if v, _ := flagVal(rerun, "--backup-dir"); v != `\\nas\b\_versions\s1` {
		t.Errorf("backup dir %q", v)
	}
}

func TestCloudCheckExact(t *testing.T) {
	d := t.TempDir()
	got, err := BuildCheck(KindGCS, `E:\S`, "aam_gcs:b/p", d, TreeOpts{})
	if err != nil {
		t.Fatal(err)
	}
	want := c04Concat(
		[]string{"check", `E:\S`, "aam_gcs:b/p", "--one-way", "--files-from-raw", filepathJoin(d, "copied.txt"), "--combined", filepathJoin(d, "diff.txt")},
		c04Log(d, "check"), c04Stats, c04NetTransfer, []string{"--skip-links"}, c04CloudX,
	)
	c04AssertArgv(t, "cloud check", got, want)
}

func filepathJoin(a, b string) string { return filepath.Join(a, b) }
