package rclone

import "testing"

func TestCountDeletionsNASReal(t *testing.T) {
	for _, tc := range []struct {
		log, truth string
		wantStats  int64
	}{
		{"e2_nas_small.jsonl", "e2_nas_small.truth.json", 5},
		{"e2_nas_cut.jsonl", "e2_nas_cut.truth.json", 10},
	} {
		e := realLog(t, tc.log)
		d := CountDeletions(e, KindSMB)
		tf := realTruth(t, tc.truth)
		if d.Files != len(tf.D) || !sameSet(e.NASDeleted, tf.D) {
			t.Errorf("%s: counted %d %v, truth %v", tc.log, d.Files, e.NASDeleted, tf.D)
		}
		if !d.StatsKnown || d.StatsDeletes != tc.wantStats || !d.Consistent || d.IncludesRenames {
			t.Errorf("%s: %+v", tc.log, d)
		}
	}
}

// The cut-off night is where the two "obvious" rules over-count; the exact rule must not.
func TestCountDeletionsNASCutOffNight(t *testing.T) {
	e := realLog(t, "e2_nas_cut.jsonl")
	tf := realTruth(t, "e2_nas_cut.truth.json")
	if len(tf.C) == 0 {
		t.Fatal("truth has no changed files")
	}
	if d := CountDeletions(e, KindSMB); d.Files != 10 {
		t.Errorf("deleted = %d, want 10 (changed and queued files are not deletions)", d.Files)
	}
	if e.Stats == nil || e.Stats.Renames <= int64(len(tf.D)) {
		t.Errorf("stats.renames = %+v: expected it to over-count (it includes every move)", e.Stats)
	}
}

func TestCountDeletionsCloudReal(t *testing.T) {
	for _, tc := range []struct{ log, truth string }{
		{"e2_cloud_small.jsonl", "e2_cloud_small.truth.json"},
		{"e2_cloud_cut.jsonl", "e2_cloud_cut.truth.json"},
	} {
		e := realLog(t, tc.log)
		tf := realTruth(t, tc.truth)
		want := append([]string(nil), tf.D...)
		for _, r := range tf.R {
			want = append(want, r[0]) // a renamed-away name is a delete on the cloud
		}
		d := CountDeletions(e, KindGCS)
		if d.Files != len(want) || !sameSet(e.CloudDeleted, want) {
			t.Errorf("%s: counted %d %v, want D+R %v", tc.log, d.Files, e.CloudDeleted, want)
		}
		if !d.IncludesRenames || !d.Consistent {
			t.Errorf("%s: %+v", tc.log, d)
		}
		if n := len(CountDeletions(e, KindSMB).Folders); n != 0 {
			t.Errorf("%s: counting a cloud log as NAS found %d folders; the kinds must not mix", tc.log, n)
		}
	}
}

func TestCountDeletionsDirsReal(t *testing.T) {
	e := realLog(t, "e2_dirs.jsonl")
	d := CountDeletions(e, KindSMB)
	if d.Files != 4 || d.RemovedDirs != 2 || !d.Consistent {
		t.Errorf("%+v", d)
	}
	got := map[string]int{}
	for _, f := range d.Folders {
		got[f.Folder] = f.Files
	}
	if got["gone"] != 3 || got["keep"] != 1 {
		t.Errorf("folders = %v", got)
	}
	if d.Folders[0].Folder != "gone" || len(d.Top(1)) != 1 || len(d.Top(99)) != len(d.Folders) {
		t.Errorf("order or Top: %+v", d.Folders)
	}
}

func TestCountDeletionsEdgeCases(t *testing.T) {
	// no stats (killed run): the count is a lower bound, never "consistent"
	e := ev(
		`{"level":"info","msg":"Moved into backup dir","object":"top.txt"}`,
		`{"level":"info","msg":"Moved into backup dir","object":"a/b/c.txt"}`,
		`{"level":"info","msg":"Moved into backup dir","object":"a/b/c.txt"}`, // repeated line: one object
		`{"level":"info","msg":"Moved (server-side)","object":"changed.txt"}`,
		`{"level":"info","msg":"Moved (server-side) to: x","object":"old.txt"}`,
		`{"level":"warning","msg":"Moved into backup dir","object":"warn.txt"}`,
		`{"level":"info","msg":"Moved into backup dir (extra)","object":"near.txt"}`,
	)
	d := CountDeletions(e, KindSMB)
	if d.Files != 2 || d.StatsKnown || d.Consistent {
		t.Errorf("%+v", d)
	}
	if d.Folders[0].Folder != "." && d.Folders[0].Folder != "a" {
		t.Errorf("folders = %+v", d.Folders)
	}
	// inconsistent: stats say 3, lines say 2
	e = ev(
		`{"level":"info","msg":"Moved into backup dir","object":"x"}`,
		`{"level":"info","msg":"Moved into backup dir","object":"y"}`,
		`{"level":"notice","msg":"s","stats":{"deletes":3}}`,
	)
	if d := CountDeletions(e, KindSMB); d.Files != 2 || !d.StatsKnown || d.Consistent || d.StatsDeletes != 3 {
		t.Errorf("%+v", d)
	}
	if d := CountDeletions(e, Kind("other")); d.Files != 0 {
		t.Errorf("unknown kind counted %d", d.Files)
	}
}
