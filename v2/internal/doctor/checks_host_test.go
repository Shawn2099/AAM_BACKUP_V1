package doctor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"aam/internal/config"
	"aam/internal/winsys"
)

func TestTimeSourceVerdict(t *testing.T) {
	ok := winsys.TimeServiceStatus{Source: "time.windows.com,0x9", SourceKnown: true, Leap: 0, LeapKnown: true}
	cmos := winsys.TimeServiceStatus{Source: "Local CMOS Clock", SourceKnown: true, Leap: 0, LeapKnown: true}
	free := winsys.TimeServiceStatus{Source: "Free-running System Clock", SourceKnown: true, Leap: 0, LeapKnown: true}
	leap3 := winsys.TimeServiceStatus{Source: "dc.corp.local", SourceKnown: true, Leap: 3, LeapKnown: true}
	noLeap := winsys.TimeServiceStatus{Source: "x", SourceKnown: true}
	empty := winsys.TimeServiceStatus{}
	boom := errors.New("boom")

	cases := []struct {
		name  string
		isDC  bool
		dcErr error
		st    winsys.TimeServiceStatus
		stErr error
		want  State
		text  string
	}{
		{"dc ok", true, nil, ok, nil, Pass, "time.windows.com"},
		{"dc cmos", true, nil, cmos, nil, Warn, "no internet time source"},
		{"dc free running", true, nil, free, nil, Warn, "Ask an administrator to set one"},
		{"dc leap 3", true, nil, leap3, nil, Warn, "no internet time source"},
		{"non-dc ok", false, nil, ok, nil, Pass, ""},
		{"non-dc not syncing leap 3", false, nil, leap3, nil, Warn, "does not use a time source"},
		{"non-dc local clock", false, nil, cmos, nil, Warn, "does not use a time source"},
		{"role unknown cmos", false, boom, cmos, nil, Warn, "external time source"},
		{"unparseable status", false, nil, empty, nil, Warn, "could not read"},
		{"leap missing", true, nil, noLeap, nil, Warn, "could not read"},
		{"status error dc", true, nil, empty, boom, Warn, "could not read"},
		{"status error non-dc", false, nil, empty, boom, Warn, "could not read"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := timeSourceVerdict(c.isDC, c.dcErr, c.st, c.stErr)
			if got.State != c.want {
				t.Fatalf("state = %s (%s), want %s", got.State, got.Message, c.want)
			}
			if !strings.Contains(got.Message, c.text) {
				t.Errorf("message %q lacks %q", got.Message, c.text)
			}
			checkMsg(t, got)
		})
	}
}

func checkMsg(t *testing.T, c Check) {
	t.Helper()
	if s := sanitize(c.Message); s != c.Message {
		t.Errorf("message not sanitized/short: %q -> %q", c.Message, s)
	}
}

const gb = int64(1) << 30

func spaceOf(total, free int64) func(string) (int64, int64, error) {
	return func(string) (int64, int64, error) { return total, free, nil }
}

func TestShadowVerdict(t *testing.T) {
	vol := winsys.VolumeInfo{Mount: `D:\`, GUIDPath: `\\?\Volume{d}\`}
	onD := []winsys.ShadowStorageInfo{{Volume: `\\?\Volume{d}\`, VolumeName: `D:\`, DiffVolume: `\\?\Volume{d}\`,
		DiffVolumeName: `D:\`, Max: uint64(40 * gb)}}
	onE := []winsys.ShadowStorageInfo{{Volume: `\\?\Volume{d}\`, VolumeName: `D:\`, DiffVolume: `\\?\Volume{e}\`,
		DiffVolumeName: `E:\`, Max: uint64(40 * gb)}}
	unb := []winsys.ShadowStorageInfo{{Volume: `\\?\Volume{d}\`, DiffVolume: `\\?\Volume{d}\`, DiffVolumeName: `D:\`,
		MaxUnbounded: true}}
	other := []winsys.ShadowStorageInfo{{Volume: `\\?\Volume{x}\`, DiffVolume: `\\?\Volume{x}\`, DiffVolumeName: `C:\`}}

	cases := []struct {
		name   string
		assoc  []winsys.ShadowStorageInfo
		total  int64
		free   int64
		serr   error
		want   State
		text   string
		absent string
	}{
		{"on source, plenty free", onD, 400 * gb, 200 * gb, nil, Pass, "limit 40 GB", ""},
		{"on source, under 20 percent", onD, 400 * gb, 52 * gb, nil, Warn, "move it and set a size limit", ""},
		{"on source, under 50 GB", onD, 100 * gb, 40 * gb, nil, Warn, "size limit", ""},
		{"on source, exactly 20 percent and 50 GB", onD, 250 * gb, 50 * gb, nil, Pass, "", ""},
		{"on source, unbounded ok", unb, 400 * gb, 300 * gb, nil, Pass, "no size limit", ""},
		{"on another drive, low free is fine", onE, 400 * gb, 10 * gb, nil, Pass, "is on E:", ""},
		{"no association, low free", nil, 400 * gb, 30 * gb, nil, Warn, "move it", ""},
		{"no association, ok", nil, 400 * gb, 300 * gb, nil, Pass, "no storage set yet", ""},
		{"association of another volume ignored", other, 400 * gb, 300 * gb, nil, Pass, "no storage set yet", ""},
		{"space unreadable", onD, 0, 0, errors.New("x"), Warn, "could not read", ""},
		{"zero total", onD, 0, 0, nil, Warn, "could not read", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sp := spaceOf(c.total, c.free)
			if c.serr != nil {
				sp = func(string) (int64, int64, error) { return 0, 0, c.serr }
			}
			got := shadowVerdict(vol, c.assoc, sp)
			if got.State != c.want {
				t.Fatalf("state = %s (%s), want %s", got.State, got.Message, c.want)
			}
			if !strings.Contains(got.Message, c.text) {
				t.Errorf("message %q lacks %q", got.Message, c.text)
			}
			checkMsg(t, got)
		})
	}
}

func TestADPathsVerdict(t *testing.T) {
	std := winsys.ADPaths{DatabaseFile: `C:\Windows\NTDS\ntds.dit`, LogFilesDir: `C:\Windows\NTDS`,
		SysVol: `C:\Windows\SYSVOL\sysvol`}
	cases := []struct {
		name   string
		source string
		p      winsys.ADPaths
		want   State
	}{
		{"outside", `D:\Clients`, std, Pass},
		{"database inside source", `C:\`, std, Fail},
		{"sysvol inside source", `C:\Windows\SYSVOL`, winsys.ADPaths{SysVol: `C:\Windows\SYSVOL\sysvol`}, Fail},
		{"case and slash differences", `c:/windows/ntds`, std, Fail},
		{"source equals log dir", `C:\Windows\NTDS`, std, Fail},
		{"source inside ad dir", `C:\Windows\NTDS\backup`, std, Fail},
		{"sibling with same prefix", `C:\Windows\NTDS2`, std, Pass},
		{"trailing backslash source", `D:\Data\`, winsys.ADPaths{DatabaseFile: `D:\Data\NTDS\ntds.dit`}, Fail},
		{"ad on other drive", `D:\Data`, winsys.ADPaths{DatabaseFile: `E:\NTDS\ntds.dit`, SysVol: `E:\SYSVOL`}, Pass},
		{"no paths found", `D:\Data`, winsys.ADPaths{}, Warn},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := adPathsVerdict(c.source, c.p)
			if got.State != c.want {
				t.Fatalf("state = %s (%s), want %s", got.State, got.Message, c.want)
			}
			checkMsg(t, got)
		})
	}
}

type fakeHost struct {
	isDC    bool
	dcErr   error
	st      winsys.TimeServiceStatus
	stErr   error
	vol     winsys.VolumeInfo
	volErr  error
	assoc   []winsys.ShadowStorageInfo
	ssErr   error
	total   int64
	free    int64
	ad      winsys.ADPaths
	adErr   error
	adCalls int
	lpOn    bool
	lpErr   error
}

func (f *fakeHost) LongPathsEnabled() (bool, error) { return f.lpOn, f.lpErr }

func (f *fakeHost) IsDomainController(context.Context) (bool, error) { return f.isDC, f.dcErr }
func (f *fakeHost) TimeServiceStatus(context.Context) (winsys.TimeServiceStatus, error) {
	return f.st, f.stErr
}
func (f *fakeHost) VolumeOf(string) (winsys.VolumeInfo, error) { return f.vol, f.volErr }
func (f *fakeHost) ShadowStorage(context.Context, string) ([]winsys.ShadowStorageInfo, error) {
	return f.assoc, f.ssErr
}
func (f *fakeHost) DiskSpace(string) (int64, int64, error) { return f.total, f.free, nil }
func (f *fakeHost) ADPaths() (winsys.ADPaths, error)       { f.adCalls++; return f.ad, f.adErr }

func hostState(h HostProbe, source string) *runState {
	cfg := &config.Config{}
	cfg.Source.Path = source
	return &runState{d: Deps{Host: h, LoadConfig: func(string) (*config.Config, []config.Problem, error) {
		return cfg, nil, nil
	}}}
}

func TestHostRows(t *testing.T) {
	ctx := context.Background()
	t.Run("nil probe skips", func(t *testing.T) {
		rs := hostState(nil, `D:\Data`)
		for _, r := range hostRows() {
			if got := r.fn(ctx, rs); got.State != Skipped {
				t.Errorf("%s = %s, want SKIPPED", r.id, got.State)
			}
		}
	})
	t.Run("ids and gates", func(t *testing.T) {
		var ids []string
		for _, r := range hostRows() {
			ids = append(ids, r.id)
			if !r.fullOnly {
				t.Errorf("%s should be full mode only", r.id)
			}
		}
		if strings.Join(ids, ",") != "time_source,shadow_storage,dc_paths,long_paths" {
			t.Errorf("ids = %v", ids)
		}
	})
	// P245: long paths on is PASS, off or unreadable is WARN.
	t.Run("long paths", func(t *testing.T) {
		for _, tc := range []struct {
			on   bool
			err  error
			want State
		}{{true, nil, Pass}, {false, nil, Warn}, {false, errors.New("denied"), Warn}} {
			got := checkLongPaths(ctx, hostState(&fakeHost{lpOn: tc.on, lpErr: tc.err}, `D:\Data`))
			if got.State != tc.want || len(got.Message) > maxMessageLen {
				t.Errorf("on=%v err=%v: got %s %q", tc.on, tc.err, got.State, got.Message)
			}
		}
	})
	t.Run("dc with ntds in source fails", func(t *testing.T) {
		h := &fakeHost{isDC: true, ad: winsys.ADPaths{DatabaseFile: `D:\Data\NTDS\ntds.dit`}}
		if got := checkDCPaths(ctx, hostState(h, `D:\Data`)); got.State != Fail {
			t.Errorf("got %s %s", got.State, got.Message)
		}
	})
	t.Run("non-dc passes without reading registry", func(t *testing.T) {
		h := &fakeHost{}
		if got := checkDCPaths(ctx, hostState(h, `D:\Data`)); got.State != Pass || h.adCalls != 0 {
			t.Errorf("got %s %s, adCalls %d", got.State, got.Message, h.adCalls)
		}
	})
	t.Run("role unreadable warns", func(t *testing.T) {
		h := &fakeHost{dcErr: errors.New("x")}
		if got := checkDCPaths(ctx, hostState(h, `D:\Data`)); got.State != Warn {
			t.Errorf("got %s", got.State)
		}
	})
	t.Run("registry error warns", func(t *testing.T) {
		h := &fakeHost{isDC: true, adErr: errors.New("x")}
		if got := checkDCPaths(ctx, hostState(h, `D:\Data`)); got.State != Warn {
			t.Errorf("got %s", got.State)
		}
	})
	t.Run("shadow row end to end", func(t *testing.T) {
		h := &fakeHost{
			vol:   winsys.VolumeInfo{Mount: `D:\`, GUIDPath: `\\?\Volume{d}\`},
			assoc: []winsys.ShadowStorageInfo{{Volume: `\\?\Volume{d}\`, DiffVolume: `\\?\Volume{d}\`, DiffVolumeName: `D:\`}},
			total: 418 * gb, free: 52 * gb,
		}
		got := checkShadowStorage(ctx, hostState(h, `D:\Data`))
		if got.State != Warn || !strings.Contains(got.Message, "size limit") {
			t.Errorf("got %s %s", got.State, got.Message)
		}
		h.vol.CannotSnapshot = winsys.CannotSnapshotNetwork
		if got := checkShadowStorage(ctx, hostState(h, `D:\Data`)); got.State != Info {
			t.Errorf("network source = %s", got.State)
		}
		h.vol.CannotSnapshot = ""
		h.ssErr = errors.New("denied")
		if got := checkShadowStorage(ctx, hostState(h, `D:\Data`)); got.State != Warn {
			t.Errorf("query error = %s", got.State)
		}
		h.ssErr, h.volErr = nil, errors.New("gone")
		if got := checkShadowStorage(ctx, hostState(h, `D:\Data`)); got.State != Warn {
			t.Errorf("volume error = %s", got.State)
		}
	})
	t.Run("time row end to end", func(t *testing.T) {
		h := &fakeHost{isDC: true, st: winsys.TimeServiceStatus{Source: "Local CMOS Clock", SourceKnown: true}}
		if got := checkTimeSource(ctx, hostState(h, `D:\Data`)); got.State != Warn {
			t.Errorf("got %s", got.State)
		}
	})
}
