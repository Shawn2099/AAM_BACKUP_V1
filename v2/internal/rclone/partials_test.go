package rclone

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// The pattern matches rclone's AAM partial names only (docs/experiments/2026-12-04_partial_leftovers.md).
func TestIsPartialLeftover(t *testing.T) {
	yes := []string{
		"Ledger Nov.pdf.e460d254.aampartial",
		"LinkMgr.900.1cb17fce.aampartial",
		"a.bin.896cbb0e.aampartial",
		"x.00000000.aampartial",
	}
	no := []string{
		"real.partial",                        // a client file named .partial
		"x.deadbeef.partial",                  // rclone's default suffix: old leftovers are not deleted (they go to _versions)
		"Ledger Nov.pdf.e460d254.partial",     // idem
		"x.aampartial",                        // no fingerprint
		"y.1234567.aampartial",                // 7 hex
		"z.123456789.aampartial",              // 9 hex
		"w.ABCDEF01.aampartial",               // upper case: rclone writes lower case
		"p.896cbb0g.aampartial",               // not hex
		"q.896cbb0e.aampartial.txt",           // suffix not at the end
		"q.896cbb0e.AAMPARTIAL",               // case of the suffix
		"Ledger Nov.pdf",                      // ordinary
		"_versions",                           // ordinary
		"a.bin.896cbb0e.aampartial/inner.txt", // a path, not a name
	}
	for _, n := range yes {
		if !IsPartialLeftover(n) {
			t.Errorf("IsPartialLeftover(%q) = false, want true", n)
		}
	}
	for _, n := range no {
		if IsPartialLeftover(n) {
			t.Errorf("IsPartialLeftover(%q) = true, want false", n)
		}
	}
}

func TestBuildPartialCleanup(t *testing.T) {
	d := t.TempDir()
	got, err := BuildPartialCleanup(KindSMB, `\\nas\b\main\FY26-27`, d, PartialCleanupStep)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"delete", `\\nas\b\main\FY26-27`, "--include", "*.{{[0-9a-f]{8}}}.aampartial",
		"--use-json-log", "--log-file", LogPath(d, "partials"), "--log-level", "INFO",
		"--retries", "1", "--retries-sleep", "5s", "--low-level-retries", "10", "--timeout", "5m", "--contimeout", "60s",
		"--skip-links", "--checkers", "4"}
	if !slices.Equal(got, want) {
		t.Fatalf("argv\n got  %q\n want %q", got, want)
	}
	// Never case-insensitive (the filter must not match upper-case look-alikes), never --rmdirs, never a backup dir.
	for _, bad := range []string{"--ignore-case", "--rmdirs", "--backup-dir", "--exclude", "--exclude-from"} {
		if slices.Contains(got, bad) {
			t.Errorf("cleanup argv has %s", bad)
		}
	}
	if r, err := BuildPartialCleanup(KindSMB, `\\nas\b\main\FY26-27`, d, PartialCleanupRetryStep); err != nil || !slices.Contains(r, LogPath(d, "live_retry_partials")) {
		t.Errorf("retry cleanup log: %q %v", r, err)
	}
	if _, err := BuildPartialCleanup(KindSMB, `\\nas\b`, d, "transfer"); !errors.Is(err, ErrBadArgs) {
		t.Errorf("other step: err = %v, want ErrBadArgs", err)
	}
	if _, err := BuildPartialCleanup(KindGCS, "gcs:b/FY26-27", d, PartialCleanupStep); !errors.Is(err, ErrBadArgs) {
		t.Errorf("gcs cleanup: err = %v, want ErrBadArgs", err)
	}
	if _, err := BuildPartialCleanup(KindSMB, "", d, PartialCleanupStep); !errors.Is(err, ErrBadArgs) {
		t.Errorf("empty remote: err = %v, want ErrBadArgs", err)
	}
	if _, err := BuildPartialCleanup(KindSMB, `\\nas\b`, "", PartialCleanupStep); !errors.Is(err, ErrBadArgs) {
		t.Errorf("empty run dir: err = %v, want ErrBadArgs", err)
	}
}

// Every NAS writer into a year folder uses the AAM suffix; the cloud argv is unchanged.
func TestPartialSuffixOnNASWritersOnly(t *testing.T) {
	d := t.TempDir()
	suffix := func(a []string) string {
		i := slices.Index(a, "--partial-suffix")
		if i < 0 || i+1 >= len(a) {
			return ""
		}
		return a[i+1]
	}
	smb, err := BuildTransfer(TransferArgs{Kind: KindSMB, Src: `E:\FY26-27`, Remote: `\\nas\b\main\FY26-27`, RunDir: d, MaxDuration: time.Hour, BackupDir: `\\nas\b\_versions\x`})
	if err != nil || suffix(smb) != PartialSuffix {
		t.Errorf("smb transfer: suffix %q err %v", suffix(smb), err)
	}
	gcs, err := BuildTransfer(TransferArgs{Kind: KindGCS, Src: `E:\FY26-27`, Remote: "gcs:b/FY26-27", RunDir: d, MaxDuration: time.Hour})
	if err != nil || slices.Contains(gcs, "--partial-suffix") {
		t.Errorf("gcs transfer has --partial-suffix: %v %v", gcs, err)
	}
	rs, err := BuildRepair(KindSMB, `E:\FY26-27`, `\\nas\b\main\FY26-27`, d, `C:\l.txt`, `\\nas\b\_versions\x`)
	if err != nil || suffix(rs) != PartialSuffix {
		t.Errorf("smb repair: suffix %q err %v", suffix(rs), err)
	}
	rg, err := BuildRepair(KindGCS, `E:\FY26-27`, "gcs:b/FY26-27", d, `C:\l.txt`, "")
	if err != nil || slices.Contains(rg, "--partial-suffix") {
		t.Errorf("gcs repair has --partial-suffix: %v %v", rg, err)
	}
	// The rclone filter and the Go pattern agree on the suffix.
	if !strings.HasSuffix(PartialFilter, PartialSuffix) || len(PartialSuffix) > 16 {
		t.Errorf("filter %q / suffix %q", PartialFilter, PartialSuffix)
	}
}

func TestReadPartialCleanup(t *testing.T) {
	d := t.TempDir()
	log := `{"level":"info","msg":"Deleted","object":"Ledger Nov.pdf.e460d254.aampartial"}
{"level":"info","msg":"Deleted","object":"Tally/Data/10000/LinkMgr.900.1cb17fce.aampartial"}
`
	if err := os.WriteFile(LogPath(d, PartialCleanupStep), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	r := ReadPartialCleanup(Result{Exit: 0}, d, PartialCleanupStep)
	if r.Err != "" || r.NoFolder || len(r.Deleted) != 2 || r.Deleted[1] != "Tally/Data/10000/LinkMgr.900.1cb17fce.aampartial" {
		t.Fatalf("ok case: %+v", r)
	}
	if r := ReadPartialCleanup(Result{Exit: 3}, t.TempDir(), PartialCleanupStep); !r.NoFolder || r.Err != "" {
		t.Errorf("exit 3: %+v", r)
	}
	if r := ReadPartialCleanup(Result{Exit: 1}, t.TempDir(), PartialCleanupStep); r.Err != "exit_1" {
		t.Errorf("exit 1: %+v", r)
	}
	if r := ReadPartialCleanup(Result{Killed: "limit"}, t.TempDir(), PartialCleanupStep); r.Err != "killed_limit" {
		t.Errorf("killed: %+v", r)
	}
	if r := ReadPartialCleanup(Result{SpawnErr: errors.New("x")}, t.TempDir(), PartialCleanupStep); !strings.HasPrefix(r.Err, "spawn") {
		t.Errorf("spawn: %+v", r)
	}
	// A deleted name outside the pattern is reported as an error, never silently accepted.
	d2 := t.TempDir()
	_ = os.WriteFile(LogPath(d2, PartialCleanupStep), []byte(`{"level":"info","msg":"Deleted","object":"real.partial"}`+"\n"), 0o600)
	if r := ReadPartialCleanup(Result{Exit: 0}, d2, PartialCleanupStep); !strings.Contains(r.Err, "outside the partial pattern") {
		t.Errorf("outside pattern: %+v", r)
	}
}
