package doctor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/store"
)

type fakeNAS struct {
	connectErr error
	writeRes   NASWriteResult
	writeErr   error
	connects   int
	writes     int
}

func (n *fakeNAS) Connect(context.Context) error { n.connects++; return n.connectErr }
func (n *fakeNAS) WriteProbe(context.Context) (NASWriteResult, error) {
	n.writes++
	return n.writeRes, n.writeErr
}

func nasFixture(t *testing.T, nas *config.NAS) (*fixture, *fakeNAS) {
	t.Helper()
	f := newFixture(t)
	f.cfg.NAS = nas
	return f, &fakeNAS{}
}

func goodNASConfig() *config.NAS {
	return &config.NAS{
		Path: `\\nas\backup`, ShutdownAfterBackup: true,
		WOL: config.WOL{Enabled: true, MAC: "AA:BB:CC:DD:EE:FF", Broadcast: "192.168.1.255"},
	}
}

func runNAS(f *fixture, n *fakeNAS) []Check {
	d := f.deps()
	if n != nil {
		d.NAS = n
	}
	return Run(context.Background(), d, false)
}

func TestNASConnectRow(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want State
		sub  string
	}{
		{"ok", nil, Pass, "reachable"},
		{"off", ErrNASOff, Warn, "switch the NAS on"},
		{"refused", ErrNASRefused, Fail, "set-secret nas_password"},
		{"other", errors.New(`boom \\nas\topsecret`), Fail, "check nas.path"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, n := nasFixture(t, goodNASConfig())
			n.connectErr = c.err
			cs := runNAS(f, n)
			got := wantRow(t, cs, "nas_connect", c.want)
			wantContains(t, got, c.sub)
			if got.Target != "nas" || got.Quick {
				t.Errorf("target/quick = %q/%v", got.Target, got.Quick)
			}
			if strings.Contains(got.Message, "topsecret") {
				t.Errorf("error text leaked: %q", got.Message)
			}
			if c.err != nil {
				wantRow(t, cs, "nas_write", Skipped)
				if n.writes != 0 {
					t.Errorf("write probe ran against an unreachable NAS")
				}
			}
			if n.connects != 1 {
				t.Errorf("connects = %d, want 1 (memoised)", n.connects)
			}
		})
	}
}

// F-7: nas_connect shows the login as WNet receives it: a bare nas.username qualified with the NAS host.
func TestF7_NASConnectShowsEffectiveLogin(t *testing.T) {
	for _, tc := range []struct {
		user, want string
		err        error
		state      State
	}{
		{"aambackup", `login nas\aambackup is accepted`, nil, Pass},
		{`NASBOX\aambackup`, `login NASBOX\aambackup is accepted`, nil, Pass},
		{"aambackup", `refused the backup login nas\aambackup`, ErrNASRefused, Fail},
		{"", "login of the service is accepted", nil, Pass},
	} {
		cfg := goodNASConfig()
		cfg.Username = tc.user
		f, n := nasFixture(t, cfg)
		n.connectErr = tc.err
		got := wantRow(t, runNAS(f, n), "nas_connect", tc.state)
		wantContains(t, got, tc.want)
	}
}

func TestNASWriteRow(t *testing.T) {
	cases := []struct {
		name string
		res  NASWriteResult
		err  error
		want State
		sub  string
	}{
		{"ok", NASWriteResult{File: "x.tmp"}, nil, Pass, "written and deleted"},
		{"leftover", NASWriteResult{File: "x.tmp", Leftover: "x.tmp"}, nil, Warn, "remove it"},
		{"refused", NASWriteResult{}, ErrNASRefused, Fail, "write rights"},
		{"other", NASWriteResult{}, errors.New("disk full"), Fail, "share has room"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, n := nasFixture(t, goodNASConfig())
			n.writeRes, n.writeErr = c.res, c.err
			got := wantRow(t, runNAS(f, n), "nas_write", c.want)
			wantContains(t, got, c.sub)
		})
	}
}

func TestNASWoLRow(t *testing.T) {
	cases := []struct {
		name string
		wol  config.WOL
		want State
		sub  string
	}{
		{"configured", config.WOL{Enabled: true, MAC: "AA:BB:CC:DD:EE:FF", Broadcast: "10.0.0.255"}, Pass, "never wakes"},
		{"no mac", config.WOL{Enabled: true, Broadcast: "10.0.0.255"}, Warn, "MAC"},
		{"no broadcast", config.WOL{Enabled: true, MAC: "AA:BB:CC:DD:EE:FF"}, Warn, "broadcast"},
		{"off", config.WOL{}, Info, "switched on at backup time"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			nc := goodNASConfig()
			nc.WOL = c.wol
			f, n := nasFixture(t, nc)
			wantContains(t, wantRow(t, runNAS(f, n), "nas_wol", c.want), c.sub)
		})
	}
}

func TestNASShutdownRow(t *testing.T) {
	cases := []struct {
		name     string
		shutdown bool
		wol      bool
		want     State
		sub      string
	}{
		{"on with wol", true, true, Pass, "only when it woke it"},
		{"on without wol", true, false, Warn, "cannot be woken"},
		{"off", false, true, Info, "stays on"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			nc := goodNASConfig()
			nc.ShutdownAfterBackup, nc.WOL.Enabled = c.shutdown, c.wol
			f, n := nasFixture(t, nc)
			wantContains(t, wantRow(t, runNAS(f, n), "nas_shutdown", c.want), c.sub)
		})
	}
}

// The report-only rows never call the probe: one connect and one write probe in a whole run.
func TestNASReportRowsDoNotProbe(t *testing.T) {
	f, n := nasFixture(t, goodNASConfig())
	cs := runNAS(f, n)
	_ = row(t, cs, "nas_wol")
	_ = row(t, cs, "nas_shutdown")
	if n.connects != 1 || n.writes != 1 {
		t.Errorf("connects/writes = %d/%d, want 1/1", n.connects, n.writes)
	}
}

func TestNASRowsSkippedWithoutNASOrProbe(t *testing.T) {
	f, _ := nasFixture(t, nil)
	cs := runNAS(f, &fakeNAS{})
	for _, id := range []string{"nas_connect", "nas_write", "nas_wol", "nas_shutdown"} {
		wantRow(t, cs, id, Skipped)
	}
	f2, _ := nasFixture(t, goodNASConfig())
	cs = runNAS(f2, nil) // Deps.NAS nil
	wantRow(t, cs, "nas_connect", Skipped)
	wantRow(t, cs, "nas_write", Skipped)
	for _, c := range f2.run(true) { // quick mode returns none of the NAS rows
		if strings.HasPrefix(c.ID, "nas_") {
			t.Errorf("quick mode returned %s", c.ID)
		}
	}
}

func TestNASRowOrder(t *testing.T) {
	f, n := nasFixture(t, goodNASConfig())
	var ids []string
	for _, c := range runNAS(f, n) {
		ids = append(ids, c.ID)
	}
	s := strings.Join(ids, ",")
	if !strings.Contains(s, "gcs_role,nas_connect,nas_write,nas_wol,nas_shutdown,smtp") || !strings.HasSuffix(s, "installed_state,first_upload") {
		t.Errorf("order = %s", s)
	}
}

func seedGoodRun(t *testing.T, f *fixture, target string) {
	t.Helper()
	ctx := context.Background()
	var id int64
	must(t, f.env.DB.Write(ctx, func(tx *store.Tx) error {
		var e error
		id, e = tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: target, FY: "FY26-27", PassOrder: 1, Trigger: "scheduled",
			ScheduledFor: fixedNow.Add(-time.Hour), Status: "SUCCESS", AppVersion: "v2",
		})
		return e
	}))
	must(t, f.env.DB.ExecWriterForTest(ctx, "UPDATE runs SET started_at = ? WHERE id = ?",
		buildinfo.TS(fixedNow.Add(-time.Hour)), id))
}

// seedTargetBlock inserts a BLOCKED run with reason "target": the stop at the destination check that
// `aam decide adopt_target` needs.
func seedTargetBlock(t *testing.T, f *fixture, target string) {
	t.Helper()
	ctx := context.Background()
	reason := "target"
	var id int64
	must(t, f.env.DB.Write(ctx, func(tx *store.Tx) error {
		var e error
		id, e = tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: target, FY: "FY26-27", PassOrder: 1, Trigger: "scheduled",
			ScheduledFor: fixedNow.Add(-time.Hour), Status: "BLOCKED", StatusReason: &reason, AppVersion: "v2",
		})
		return e
	}))
	_ = id
}

func TestFirstUploadRow(t *testing.T) {
	ctx := context.Background()
	t.Run("pending cloud only", func(t *testing.T) {
		f := newFixture(t)
		got := wantRow(t, f.run(true), "first_upload", Warn)
		wantContains(t, got, "cloud has no good backup", "upload by hand", "run a backup", "aam decide adopt_target --target cloud")
		if !got.Quick {
			t.Errorf("first_upload should be a quick row")
		}
	})
	t.Run("pending both", func(t *testing.T) {
		f, _ := nasFixture(t, goodNASConfig())
		got := wantRow(t, f.run(true), "first_upload", Warn)
		wantContains(t, got, "cloud and nas have no good backup", "aam decide adopt_target --target cloud, then --target nas")
		if strings.ContainsAny(got.Message, "|<>") {
			t.Errorf("message has shell characters: %q", got.Message)
		}
	})
	t.Run("blocked at target check is ready to accept", func(t *testing.T) {
		f, _ := nasFixture(t, goodNASConfig())
		seedTargetBlock(t, f, "nas")
		got := wantRow(t, f.run(true), "first_upload", Warn)
		wantContains(t, got, "nas: accept it with aam decide adopt_target --target nas", "cloud has no good backup")
	})
	t.Run("accepted waiting", func(t *testing.T) {
		f, _ := nasFixture(t, goodNASConfig())
		must(t, f.env.DB.SetSetting(ctx, store.KeyAdoptedMarkerID("nas"), "marker-1"))
		got := wantRow(t, f.run(true), "first_upload", Warn)
		wantContains(t, got, "cloud has no good backup", "nas accepted, waiting for the first good run")
	})
	t.Run("all done", func(t *testing.T) {
		f, _ := nasFixture(t, goodNASConfig())
		seedGoodRun(t, f, "cloud")
		seedGoodRun(t, f, "nas")
		wantContains(t, wantRow(t, f.run(true), "first_upload", Pass), "every destination")
	})
	t.Run("one done one pending", func(t *testing.T) {
		f, _ := nasFixture(t, goodNASConfig())
		seedGoodRun(t, f, "cloud")
		got := wantRow(t, f.run(true), "first_upload", Warn)
		wantContains(t, got, "nas has no good backup", "--target nas")
	})
	t.Run("no destination", func(t *testing.T) {
		f := newFixture(t)
		f.cfg.Cloud.Bucket = ""
		wantRow(t, f.run(true), "first_upload", Skipped)
	})
	t.Run("database unreadable", func(t *testing.T) {
		f := newFixture(t)
		f.openErr = errors.New("locked")
		wantRow(t, f.run(true), "first_upload", Skipped)
	})
}

// The 160 character limit of sanitize must never cut the command off: every combination of the two
// destinations keeps its full adopt command and stays within the limit.
func TestFirstUploadMessageLengths(t *testing.T) {
	type setup func(*testing.T, *fixture)
	none := func(*testing.T, *fixture) {}
	block := func(tg string) setup { return func(t *testing.T, f *fixture) { seedTargetBlock(t, f, tg) } }
	accept := func(tg string) setup {
		return func(t *testing.T, f *fixture) {
			must(t, f.env.DB.SetSetting(context.Background(), store.KeyAdoptedMarkerID(tg), "m"))
		}
	}
	combos := map[string][2]setup{
		"pending/pending":   {none, none},
		"blocked/blocked":   {block("cloud"), block("nas")},
		"blocked/pending":   {block("cloud"), none},
		"pending/blocked":   {none, block("nas")},
		"accepted/pending":  {accept("cloud"), none},
		"pending/accepted":  {none, accept("nas")},
		"blocked/accepted":  {block("cloud"), accept("nas")},
		"accepted/accepted": {accept("cloud"), accept("nas")},
	}
	for name, c := range combos {
		t.Run(name, func(t *testing.T) {
			f, _ := nasFixture(t, goodNASConfig())
			c[0](t, f)
			c[1](t, f)
			got := wantRow(t, f.run(true), "first_upload", Warn)
			if len(got.Message) > maxMessageLen {
				t.Fatalf("message is %d characters: %q", len(got.Message), got.Message)
			}
			for _, tg := range []string{"cloud", "nas"} {
				// a destination that still needs a command must show it in full
				if i := strings.Index(got.Message, "accepted, waiting"); i >= 0 && strings.Contains(got.Message[:i], tg) &&
					!strings.Contains(got.Message[:i], tg+" has no") && !strings.Contains(got.Message[:i], tg+": accept") {
					continue // this destination is accepted already: no command needed
				}
				if !strings.Contains(got.Message, "--target "+tg) {
					t.Errorf("%s: command for %s cut off or missing: %q", name, tg, got.Message)
				}
			}
		})
	}
}
