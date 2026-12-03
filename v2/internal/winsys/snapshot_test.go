package winsys

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

const (
	tID  = "{6A1B2C3D-0000-4E5F-8A9B-0123456789AB}"
	tDev = `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy7`
	tVol = `\\?\Volume{11111111-2222-3333-4444-555555555555}\`
)

func TestSnapshotPath(t *testing.T) {
	snap := Snapshot{ID: tID, DevicePath: tDev}
	cases := []struct {
		name, mount, src, want string
		wantErr                bool
	}{
		{"drive root", `E:\`, `E:\`, tDev + `\`, false},
		{"drive root without slash", `E:\`, `E:`, "", true},
		{"nested folder", `E:\`, `E:\Accounts\FY26-27`, tDev + `\Accounts\FY26-27`, false},
		{"trailing slash on source", `E:\`, `E:\Accounts\`, tDev + `\Accounts`, false},
		{"doubled separators", `E:\`, `E:\\Accounts\\Tally`, tDev + `\Accounts\Tally`, false},
		{"forward slashes", `E:\`, `E:/Accounts/Tally`, tDev + `\Accounts\Tally`, false},
		{"mixed case keeps source case", `e:\`, `E:\Accounts\Tally`, tDev + `\Accounts\Tally`, false},
		{"lower drive letter", `E:\`, `e:\data`, tDev + `\data`, false},
		{"mount point volume", `C:\mnt\data\`, `C:\mnt\data\Tally\2026`, tDev + `\Tally\2026`, false},
		{"mount point without trailing slash", `C:\mnt\data`, `C:\mnt\data\Tally`, tDev + `\Tally`, false},
		{"mount point root", `C:\mnt\data\`, `C:\mnt\data`, tDev + `\`, false},
		{"mount point name prefix only", `C:\mnt\data\`, `C:\mnt\database\x`, "", true},
		{"other drive", `E:\`, `D:\Accounts`, "", true},
		{"relative part", `E:\`, `E:\Accounts\..\Other`, "", true},
		{"dot part", `E:\`, `E:\.\Accounts`, "", true},
		{"relative source", `E:\`, `Accounts`, "", true},
		{"unc source", `E:\`, `\\nas\share\x`, "", true},
		{"malayalam name", `E:\`, `E:\ഡാറ്റ\കണക്ക്`, tDev + `\ഡാറ്റ\കണക്ക്`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := SnapshotPath(snap, c.mount, c.src)
			if c.wantErr {
				if err == nil {
					t.Fatalf("SnapshotPath(%q, %q) = %q, want error", c.mount, c.src, got)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("SnapshotPath(%q, %q) = (%q, %v), want %q", c.mount, c.src, got, err, c.want)
			}
		})
	}
	if _, err := SnapshotPath(Snapshot{DevicePath: `C:\evil`}, `E:\`, `E:\x`); err == nil {
		t.Fatal("bad device path accepted")
	}
	if _, err := SnapshotPath(Snapshot{DevicePath: tDev + `\`}, `E:\`, `E:\x`); err == nil {
		t.Fatal("device path with trailing backslash accepted")
	}
}

func TestNormalizeShadowID(t *testing.T) {
	if got, err := NormalizeShadowID(strings.ToLower(tID)); err != nil || got != tID {
		t.Fatalf("lower-case ID = (%q, %v)", got, err)
	}
	for _, bad := range []string{"", "6A1B2C3D-0000-4E5F-8A9B-0123456789AB", tID + " ", tID + "'; Remove-Item C:\\ -Recurse #", "{6A1B2C3D-0000-4E5F-8A9B-0123456789AG}", "{x}"} {
		if _, err := NormalizeShadowID(bad); !errors.Is(err, ErrSnapBadID) {
			t.Errorf("NormalizeShadowID(%q) = %v, want ErrSnapBadID", bad, err)
		}
	}
}

func TestValidSnapVolume(t *testing.T) {
	for _, ok := range []string{`E:\`, tVol, `C:\mnt\data\`} {
		if !validSnapVolume(ok) {
			t.Errorf("%q rejected", ok)
		}
	}
	for _, bad := range []string{"", `E:`, `E:\data`, `\\nas\share\`, "E:\\a\"b\\", "E:\\a\nb\\", `relative\`} {
		if validSnapVolume(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestCannotSnapshotReasonAndNetworkPath(t *testing.T) {
	cases := []struct {
		dt, fs string
		want   CannotSnapshotReason
	}{
		{"fixed", "NTFS", ""},
		{"fixed", "ReFS", ""},
		{"fixed", "ntfs", ""},
		{"fixed", "FAT32", CannotSnapshotFileSystem},
		{"fixed", "exFAT", CannotSnapshotFileSystem},
		{"removable", "NTFS", CannotSnapshotDriveType},
		{"cdrom", "UDF", CannotSnapshotDriveType},
		{"ramdisk", "NTFS", CannotSnapshotDriveType},
		{"unknown", "NTFS", CannotSnapshotDriveType},
		{"remote", "NTFS", CannotSnapshotNetwork},
	}
	for _, c := range cases {
		if got := cannotSnapshotReason(c.dt, c.fs); got != c.want {
			t.Errorf("cannotSnapshotReason(%s, %s) = %q, want %q", c.dt, c.fs, got, c.want)
		}
	}
	for p, want := range map[string]bool{`\\nas\share\x`: true, `//nas/share`: true, `\\?\UNC\nas\share`: true, `\\?\C:\x`: false, `\\.\C:`: false, `E:\x`: false} {
		if got := isNetworkPath(p); got != want {
			t.Errorf("isNetworkPath(%q) = %v", p, got)
		}
	}
	if got := FormatSerial(0x1A2B3C4D); got != "1A2B-3C4D" {
		t.Errorf("FormatSerial = %q", got)
	}
	if got := FormatSerial(0xBEEF); got != "0000-BEEF" {
		t.Errorf("FormatSerial = %q", got)
	}
}

func TestToolAllowListAndPaths(t *testing.T) {
	for _, n := range []string{"powershell", "vssadmin", "icacls", "netsh", "schtasks", "shutdown", "eventcreate", "w32tm", " PowerShell "} {
		if !AllowedTool(n) {
			t.Errorf("%q not allowed", n)
		}
	}
	for _, n := range []string{"cmd", "pwsh", "diskshadow", `C:\Windows\System32\vssadmin.exe`, "rclone"} {
		if AllowedTool(n) {
			t.Errorf("%q allowed", n)
		}
	}
	sys := `C:\Windows\system32`
	if p, ok := systemToolPath(sys, "powershell"); !ok || p != `C:\Windows\system32\WindowsPowerShell\v1.0\powershell.exe` {
		t.Errorf("powershell path = %q", p)
	}
	if p, ok := systemToolPath(sys+`\`, "vssadmin"); !ok || p != `C:\Windows\system32\vssadmin.exe` {
		t.Errorf("vssadmin path = %q", p)
	}
	if _, ok := systemToolPath("", "vssadmin"); ok {
		t.Error("empty system folder accepted")
	}
}

func TestPowerShellArgsEncoding(t *testing.T) {
	script := "Write-Output 'ഡ'\n$x = 1"
	args := PowerShellArgs(script)
	want := []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand"}
	for i, w := range want {
		if args[i] != w {
			t.Fatalf("args = %v", args)
		}
	}
	raw, err := base64.StdEncoding.DecodeString(args[5])
	if err != nil || len(raw)%2 != 0 {
		t.Fatalf("decode: %v", err)
	}
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(raw[2*i:])
	}
	if got := string(utf16.Decode(u)); got != script {
		t.Fatalf("round trip = %q", got)
	}
	// The scripts never interpolate: the only outside values are the environment variables.
	for name, s := range map[string]string{"create": psCreate, "list": psList, "delete": psDelete, "storage": psStorage} {
		if strings.Count(s, "AAMJSON:") != 1 {
			t.Errorf("%s: result marker count", name)
		}
		if strings.Contains(s, "Invoke-Expression") || strings.Contains(s, "iex ") {
			t.Errorf("%s: uses Invoke-Expression", name)
		}
	}
}

func ok(stdout string) ToolResult { return ToolResult{Stdout: stdout} }

func TestParseCreate(t *testing.T) {
	ctx := context.Background()
	good := `AAMJSON:{"rv":0,"id":"` + jsonEsc(tID) + `","device":"` + jsonEsc(tDev) + `","volume":"` + jsonEsc(tVol) + `","created":"2026-12-03T11:42:07.1234567Z","err":null}`
	snap, err := parseCreate(ctx, ok("WARNING: noise\r\n"+good+"\r\n"))
	if err != nil || snap.ID != tID || snap.DevicePath != tDev || snap.Volume != tVol || !snap.CreatedAt.Equal(time.Date(2026, 12, 3, 11, 42, 7, 123456700, time.UTC)) {
		t.Fatalf("rv 0 = (%+v, %v)", snap, err)
	}

	rv := func(n string) string {
		return `AAMJSON:{"rv":` + n + `,"id":"","device":"","volume":"","created":"","err":null}`
	}
	exc := func(text string, hr int64, status int64) string {
		return `AAMJSON:{"rv":-1,"id":"","device":"","volume":"","created":"","err":{"text":"` + text + `","type":"Microsoft.Management.Infrastructure.CimException","hresult":` + itoa(hr) + `,"status":` + itoa(status) + `}}`
	}
	cases := []struct {
		name string
		res  ToolResult
		kind error // sentinel; nil means *ErrSnapOther
		rv   int
	}{
		{"rv 6 no space", ok(rv("6")), ErrSnapNoSpace, 6},
		{"rv 9 busy", ok(rv("9")), ErrSnapBusy, 9},
		{"rv 1 access denied", ok(rv("1")), ErrSnapUnavailable, 1},
		{"rv 5 other", ok(rv("5")), nil, 5},
		{"rv 12 other", ok(rv("12")), nil, 12},
		{"initialization failure text", ok(exc("Initialization failure ", -2146233088, 1)), ErrSnapUnavailable, -1},
		{"initialization failure hresult", ok(exc("x", int64(int32(-2147217388)), 1)), ErrSnapUnavailable, -1},
		{"cim access denied status", ok(exc("y", -2146233088, 2)), ErrSnapUnavailable, -1},
		{"access is denied text", ok(exc("Access is denied. ", 0, -1)), ErrSnapUnavailable, -1},
		{"invalid class", ok(exc("Invalid class ", 0, 5)), ErrSnapUnavailable, -1},
		{"other exception", ok(exc("Generic failure ", -2146233088, 1)), nil, -1},
		{"timeout", ToolResult{Exit: 1, TimedOut: true}, ErrSnapTimeout, -1},
		{"no output", ToolResult{Exit: 1, Stderr: "parse error"}, ErrSnapOutput, -1},
		{"two result lines", ok(rv("0") + "\n" + rv("0")), ErrSnapOutput, -1},
		{"unknown field", ok(`AAMJSON:{"rv":0,"id":"","device":"","volume":"","created":"","err":null,"extra":1}`), ErrSnapOutput, -1},
		{"truncated json", ok(`AAMJSON:{"rv":0,`), ErrSnapOutput, -1},
		{"rv 0 without id", ok(rv("0")), ErrSnapOutput, 0},
		{"spawn failure", ToolResult{Exit: -1, SpawnErr: errors.New("not found")}, nil, -1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			snap, err := parseCreate(ctx, c.res)
			if err == nil || snap.ID != "" {
				t.Fatalf("got (%+v, %v), want error and no ID", snap, err)
			}
			if c.kind == nil {
				var o *ErrSnapOther
				if !errors.As(err, &o) || o.RV != c.rv {
					t.Fatalf("err = %v, want ErrSnapOther rv %d", err, c.rv)
				}
				return
			}
			var se *SnapError
			if !errors.Is(err, c.kind) || !errors.As(err, &se) || se.RV != c.rv {
				t.Fatalf("err = %v, want %v rv %d", err, c.kind, c.rv)
			}
		})
	}

	// Made, but the device path was not read: the ID must come back with the error.
	noDev := `AAMJSON:{"rv":0,"id":"` + jsonEsc(strings.ToLower(tID)) + `","device":"","volume":"","created":"","err":{"text":"lookup failed","type":"x","hresult":0,"status":-1}}`
	snap, err = parseCreate(ctx, ok(noDev))
	if !errors.Is(err, ErrSnapNoDevice) || snap.ID != tID {
		t.Fatalf("no device = (%+v, %v), want ID and ErrSnapNoDevice", snap, err)
	}
	badDev := strings.Replace(good, jsonEsc(tDev), jsonEsc(`C:\x`), 1)
	if snap, err = parseCreate(ctx, ok(badDev)); !errors.Is(err, ErrSnapNoDevice) || snap.ID != tID {
		t.Fatalf("bad device = (%+v, %v)", snap, err)
	}

	// A cancelled caller is reported as the context error, not as a timeout of the tool.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := parseCreate(cctx, ToolResult{Exit: 1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled = %v", err)
	}
}

func TestCreateSnapshotPassesVolumeOnlyByEnv(t *testing.T) {
	var gotScript string
	var gotEnv []string
	v := VSS{PowerShell: func(_ context.Context, script string, env []string, limit time.Duration) ToolResult {
		gotScript, gotEnv = script, env
		if limit != DefaultSnapCreateLimit {
			t.Errorf("limit = %v", limit)
		}
		return ok(`AAMJSON:{"rv":9,"id":"","device":"","volume":"","created":"","err":null}`)
	}}
	if _, err := v.CreateSnapshot(context.Background(), tVol); !errors.Is(err, ErrSnapBusy) {
		t.Fatalf("err = %v", err)
	}
	if gotScript != psCreate || len(gotEnv) != 1 || gotEnv[0] != "AAM_VSS_VOLUME="+tVol {
		t.Fatalf("script/env = %v", gotEnv)
	}
	called := false
	v.PowerShell = func(context.Context, string, []string, time.Duration) ToolResult { called = true; return ToolResult{} }
	if _, err := v.CreateSnapshot(context.Background(), "E:\\\"; Remove-Item x\\"); err == nil || called {
		t.Fatalf("hostile volume: err %v, called %v", err, called)
	}
}

func listOut(ids ...string) string {
	var items []string
	for i, id := range ids {
		items = append(items, `{"id":"`+jsonEsc(id)+`","volume":"`+jsonEsc(tVol)+`","device":"`+jsonEsc(tDev[:len(tDev)-1]+itoa(int64(i)))+`","created":"2026-12-03T11:00:00.0000000Z"}`)
	}
	return `AAMJSON:{"items":[` + strings.Join(items, ",") + `],"err":null}`
}

func TestListAndExists(t *testing.T) {
	ctx := context.Background()
	other := "{AAAAAAAA-0000-4E5F-8A9B-0123456789AB}"
	v := VSS{PowerShell: func(context.Context, string, []string, time.Duration) ToolResult { return ok(listOut(tID, other)) }}
	list, err := v.ListSnapshots(ctx)
	if err != nil || len(list) != 2 || list[1].ID != other || list[0].Volume != tVol {
		t.Fatalf("list = (%+v, %v)", list, err)
	}
	if ex, err := v.SnapshotExists(ctx, strings.ToLower(tID)); !ex || err != nil {
		t.Fatalf("exists = (%v, %v)", ex, err)
	}
	if ex, err := v.SnapshotExists(ctx, "{BBBBBBBB-0000-4E5F-8A9B-0123456789AB}"); ex || err != nil {
		t.Fatalf("absent = (%v, %v)", ex, err)
	}
	v.PowerShell = func(context.Context, string, []string, time.Duration) ToolResult {
		return ok(`AAMJSON:{"items":[],"err":null}`)
	}
	if list, err := v.ListSnapshots(ctx); err != nil || len(list) != 0 {
		t.Fatalf("empty = (%v, %v)", list, err)
	}
	// An error is never turned into "not there".
	v.PowerShell = func(context.Context, string, []string, time.Duration) ToolResult {
		return ok(`AAMJSON:{"items":[],"err":{"text":"Initialization failure","type":"x","hresult":0,"status":1}}`)
	}
	if ex, err := v.SnapshotExists(ctx, tID); err == nil || ex || !errors.Is(err, ErrSnapUnavailable) || !errors.Is(err, ErrSnapQuery) {
		t.Fatalf("list error = (%v, %v)", ex, err)
	}
	v.PowerShell = func(context.Context, string, []string, time.Duration) ToolResult {
		return ToolResult{TimedOut: true, Exit: 1}
	}
	if _, err := v.SnapshotExists(ctx, tID); !errors.Is(err, ErrSnapTimeout) {
		t.Fatalf("timeout = %v", err)
	}
	if _, err := v.SnapshotExists(ctx, "nope"); !errors.Is(err, ErrSnapBadID) {
		t.Fatalf("bad id = %v", err)
	}
}

// scriptedDelete answers delete and list scripts from closures and records vssadmin calls.
type scriptedDelete struct {
	deleteOut ToolResult
	lists     []string // successive list outputs
	vss       []string
	psCalls   int
}

func (s *scriptedDelete) vssFor(t *testing.T) VSS {
	return VSS{
		PowerShell: func(_ context.Context, script string, env []string, _ time.Duration) ToolResult {
			s.psCalls++
			switch script {
			case psDelete:
				if len(env) != 1 || env[0] != "AAM_VSS_ID="+tID {
					t.Errorf("delete env = %v", env)
				}
				return s.deleteOut
			case psList:
				out := s.lists[0]
				if len(s.lists) > 1 {
					s.lists = s.lists[1:]
				}
				return ok(out)
			}
			t.Fatalf("unexpected script")
			return ToolResult{}
		},
		Tool: func(_ context.Context, name string, args []string, _ time.Duration) ToolResult {
			s.vss = append(s.vss, name+" "+strings.Join(args, " "))
			return ToolResult{Exit: 2, Stdout: "Error: No shadow copies found"}
		},
	}
}

func TestDeleteSnapshot(t *testing.T) {
	ctx := context.Background()
	delOut := func(found, deleted bool, errJSON string) ToolResult {
		b := func(v bool) string {
			if v {
				return "true"
			}
			return "false"
		}
		return ok(`AAMJSON:{"found":` + b(found) + `,"deleted":` + b(deleted) + `,"err":` + errJSON + `}`)
	}
	t.Run("missing id is success, no vssadmin", func(t *testing.T) {
		s := &scriptedDelete{deleteOut: delOut(false, false, "null"), lists: []string{listOut()}}
		if err := s.vssFor(t).DeleteSnapshot(ctx, strings.ToLower(tID)); err != nil || len(s.vss) != 0 || s.psCalls != 1 {
			t.Fatalf("err %v vss %v calls %d", err, s.vss, s.psCalls)
		}
	})
	t.Run("deleted and confirmed by list", func(t *testing.T) {
		s := &scriptedDelete{deleteOut: delOut(true, true, "null"), lists: []string{listOut("{AAAAAAAA-0000-4E5F-8A9B-0123456789AB}")}}
		if err := s.vssFor(t).DeleteSnapshot(ctx, tID); err != nil || len(s.vss) != 0 {
			t.Fatalf("err %v vss %v", err, s.vss)
		}
	})
	t.Run("cim error falls back to vssadmin, list decides", func(t *testing.T) {
		s := &scriptedDelete{deleteOut: delOut(true, false, `{"text":"Generic failure","type":"x","hresult":0,"status":1}`), lists: []string{listOut()}}
		if err := s.vssFor(t).DeleteSnapshot(ctx, tID); err != nil {
			t.Fatalf("err %v", err)
		}
		if len(s.vss) != 1 || s.vss[0] != "vssadmin delete shadows /shadow="+tID+" /quiet" {
			t.Fatalf("vssadmin calls = %v", s.vss)
		}
	})
	t.Run("powershell timeout falls back", func(t *testing.T) {
		s := &scriptedDelete{deleteOut: ToolResult{TimedOut: true, Exit: 1}, lists: []string{listOut()}}
		if err := s.vssFor(t).DeleteSnapshot(ctx, tID); err != nil || len(s.vss) != 1 {
			t.Fatalf("err %v vss %v", err, s.vss)
		}
	})
	t.Run("still listed after both is an error", func(t *testing.T) {
		s := &scriptedDelete{deleteOut: delOut(true, true, "null"), lists: []string{listOut(tID)}}
		err := s.vssFor(t).DeleteSnapshot(ctx, tID)
		if err == nil || !errors.Is(err, ErrSnapQuery) || len(s.vss) != 1 {
			t.Fatalf("err %v vss %v", err, s.vss)
		}
	})
	t.Run("bad id starts nothing", func(t *testing.T) {
		s := &scriptedDelete{}
		if err := s.vssFor(t).DeleteSnapshot(ctx, tID+"&calc"); !errors.Is(err, ErrSnapBadID) || s.psCalls != 0 {
			t.Fatalf("err %v calls %d", err, s.psCalls)
		}
	})
}

func TestShadowStorage(t *testing.T) {
	out := `AAMJSON:{"items":[` +
		`{"volume":"` + jsonEsc(tVol) + `","volumeName":"E:\\","diffVolume":"\\\\?\\Volume{99999999-2222-3333-4444-555555555555}\\","diffVolumeName":"C:\\","used":"1662976","allocated":"1040187392","max":"18446744073709551615"},` +
		`{"volume":"\\\\?\\Volume{88888888-2222-3333-4444-555555555555}\\","volumeName":"F:\\","diffVolume":"x","diffVolumeName":"F:\\","used":"0","allocated":"0","max":"21474836480"}` +
		`],"err":null}`
	v := VSS{PowerShell: func(_ context.Context, script string, env []string, _ time.Duration) ToolResult {
		if script != psStorage || len(env) != 0 {
			t.Fatalf("script/env")
		}
		return ok(out)
	}}
	all, err := v.ShadowStorage(context.Background(), "")
	if err != nil || len(all) != 2 {
		t.Fatalf("all = (%+v, %v)", all, err)
	}
	e, err := v.ShadowStorage(context.Background(), `e:\`)
	if err != nil || len(e) != 1 || !e[0].MaxUnbounded || e[0].Used != 1662976 || e[0].DiffVolumeName != `C:\` {
		t.Fatalf("E: = (%+v, %v)", e, err)
	}
	byGUID, _ := v.ShadowStorage(context.Background(), strings.TrimSuffix(tVol, `\`))
	if len(byGUID) != 1 {
		t.Fatalf("by GUID = %+v", byGUID)
	}
	v.PowerShell = func(context.Context, string, []string, time.Duration) ToolResult {
		return ok(`AAMJSON:{"items":[{"volume":"a","volumeName":"","diffVolume":"","diffVolumeName":"","used":"x","allocated":"0","max":"0"}],"err":null}`)
	}
	if _, err := v.ShadowStorage(context.Background(), ""); !errors.Is(err, ErrSnapQuery) {
		t.Fatalf("bad number = %v", err)
	}
}

func TestFakeSnapshots(t *testing.T) {
	ctx := context.Background()
	f := &FakeSnapshots{CreateErrs: []error{&SnapError{Kind: ErrSnapBusy, RV: 9}, nil, ErrSnapNoDevice, ErrFakeOrphan}}
	if _, err := f.CreateSnapshot(ctx, `E:\`); !errors.Is(err, ErrSnapBusy) || len(f.Listed()) != 0 {
		t.Fatalf("busy: %v %v", err, f.Listed())
	}
	s, err := f.CreateSnapshot(ctx, `E:\`)
	if err != nil || s.DevicePath == "" {
		t.Fatalf("ok: %+v %v", s, err)
	}
	if s2, err := f.CreateSnapshot(ctx, `E:\`); !errors.Is(err, ErrSnapNoDevice) || s2.ID == "" || s2.DevicePath != "" {
		t.Fatalf("no device: %+v %v", s2, err)
	}
	if s3, err := f.CreateSnapshot(ctx, `E:\`); !errors.Is(err, ErrSnapTimeout) || s3.ID != "" {
		t.Fatalf("orphan: %+v %v", s3, err)
	}
	if n := len(f.Listed()); n != 3 {
		t.Fatalf("listed = %d, want 3", n)
	}
	if err := f.DeleteSnapshot(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.DeleteSnapshot(ctx, s.ID); err != nil {
		t.Fatalf("second delete: %v", err)
	}
	if ex, _ := f.SnapshotExists(ctx, s.ID); ex {
		t.Fatal("still exists")
	}
}

func jsonEsc(s string) string { return strings.ReplaceAll(s, `\`, `\\`) }

func itoa(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
		if n == 0 {
			break
		}
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}
