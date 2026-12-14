package nas

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"aam/internal/core/target"
)

// prepTestPassword is distinctive so a leak into logs or errors is easy to spot (NAS-043).
const prepTestPassword = "pw-secret-043"

// prepPlainErrWNet is a WNet whose failures carry no Win32 code (NAS-025).
type prepPlainErrWNet struct{}

func (prepPlainErrWNet) Add(remote, user, password string, explicit bool) error {
	return errors.New("share add failed, no Win32 code")
}

func (prepPlainErrWNet) Cancel(remote string, force bool) error { return nil }

// NAS-023: error 1219 on the first Add and again after the forced cancel is AAM-NAS-04, not
// retryable. Cancel runs once, Add runs twice. Covered by the existing connect half (s6.4).
func TestNAS023_Error1219Twice(t *testing.T) {
	r := newNASRig(t, func(o *Options) { o.Username = `NAS\aam` })
	r.secrets.value = "pw"
	r.fw.ScriptAdd(nasTestShareRoot, 1219, 1219)
	err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{})
	expectFault(t, err, "AAM-NAS-04", false)
	wantOps := []wnetOp{
		{op: "Add", remote: nasTestShareRoot, user: `NAS\aam`, password: "pw", explicit: true},
		{op: "Cancel", remote: nasTestShareRoot, force: true},
		{op: "Add", remote: nasTestShareRoot, user: `NAS\aam`, password: "pw", explicit: true},
	}
	if !reflect.DeepEqual(r.wnet.ops, wantOps) {
		t.Errorf("WNet calls = %+v, want %+v", r.wnet.ops, wantOps)
	}
}

// NAS-024: every Win32 code of spec 12 s6.5 maps to its fault and retryability; 999 (not
// listed) falls to AAM-NAS-07 retryable.
func TestNAS024_MapWNetErrorTable(t *testing.T) {
	type row struct {
		fault string
		retry bool
		codes []uint32
	}
	rows := []row{
		{fault: "AAM-NAS-03", retry: false, codes: []uint32{5, 86, 1326, 1327, 1328, 1329, 1330, 1331, 1385, 1907, 1909, 1244, 1311}},
		{fault: "AAM-NAS-04", retry: false, codes: []uint32{1219}},
		{fault: "AAM-NAS-01", retry: true, codes: []uint32{53, 1231, 1232, 1203, 1222}},
		{fault: "AAM-NAS-07", retry: true, codes: []uint32{67, 64, 59, 58, 121, 1208, 1200, 2202, 999}},
	}
	for _, rw := range rows {
		for _, code := range rw.codes {
			fault, retry := MapWNetError(code)
			if fault != rw.fault || retry != rw.retry {
				t.Errorf("MapWNetError(%d) = (%s, %v), want (%s, %v)", code, fault, retry, rw.fault, rw.retry)
			}
		}
	}
}

// NAS-025: a WNet failure without a Win32 code is AAM-NAS-07, retryable.
func TestNAS025_ErrorWithoutCode(t *testing.T) {
	r := newNASRig(t, nil)
	r.smb.deps.WNet = prepPlainErrWNet{}
	err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{})
	expectFault(t, err, "AAM-NAS-07", true)
}

// NAS-026: Prepare is idempotent. With the NAS up, a second call sends no magic packet, sleeps
// nothing, writes no flag and connects again (the audit and every pass call Prepare).
func TestNAS026_PrepareTwice(t *testing.T) {
	r := newNASRig(t, nil)
	for i := 1; i <= 2; i++ {
		if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
			t.Fatalf("Prepare call %d: %v", i, err)
		}
	}
	if len(r.udp) != 0 {
		t.Errorf("magic packets sent = %d, want 0 when the NAS is up", len(r.udp))
	}
	if n := len(r.sleepEvents()); n != 0 {
		t.Errorf("sleeps = %d, want 0 when the NAS is up", n)
	}
	if w := r.flagWrites(); len(w) != 0 {
		t.Errorf("nas_woken_by_us writes = %v, want none (NAS never seen down)", w)
	}
	if n := len(r.addOps()); n != 2 {
		t.Errorf("WNet Add calls = %d, want 2 (one per Prepare)", n)
	}
}

// NAS-027: FreeBytes asks DiskFree for ShareRoot + `\`. Zero free is a valid value; a
// measurement error is AAM-NAS-05, retryable, with zero bytes.
func TestNAS027_FreeBytes(t *testing.T) {
	const wantPath = `\\10.0.0.5\b\`
	cases := []struct {
		name    string
		free    func(path string) (int64, error)
		want    int64
		wantErr bool
	}{
		{
			name: "zero free is a value",
			free: func(string) (int64, error) { return 0, nil },
			want: 0,
		},
		{
			name: "5 GiB free",
			free: func(string) (int64, error) { return 5 << 30, nil },
			want: 5 << 30,
		},
		{
			name:    "measurement error",
			free:    func(string) (int64, error) { return 0, errors.New("GetDiskFreeSpaceExW failed") },
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newNASRig(t, nil)
			var gotPath string
			r.smb.deps.DiskFree = func(path string) (int64, error) {
				gotPath = path
				return tc.free(path)
			}
			n, err := r.smb.FreeBytes(context.Background())
			if gotPath != wantPath {
				t.Errorf("DiskFree path = %q, want %q", gotPath, wantPath)
			}
			if tc.wantErr {
				expectFault(t, err, "AAM-NAS-05", true)
				if n != 0 {
					t.Errorf("bytes = %d, want 0 on error", n)
				}
				return
			}
			if err != nil {
				t.Fatalf("FreeBytes error: %v", err)
			}
			if n != tc.want {
				t.Errorf("bytes = %d, want %d", n, tc.want)
			}
		})
	}
}

// NAS-028 (DestIsLocal) is already covered by TestNAS028_DestIsLocal in smb_test.go and is not
// repeated here, so the ID is not duplicated.

// NAS-043: the NAS password never reaches the logs or an error, on success or on failure.
// The log must still show the connect line, so the check is not vacuous.
func TestNAS043_NoSecretInLogs(t *testing.T) {
	cases := []struct {
		name    string
		code    uint32 // scripted Add result, 0 = success
		wantErr bool
	}{
		{name: "connect ok", code: 0, wantErr: false},
		{name: "connect refused (invalid password)", code: 1326, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newNASRig(t, func(o *Options) { o.Username = `NAS\aam` })
			r.secrets.value = prepTestPassword
			if tc.code != 0 {
				r.fw.ScriptAdd(nasTestShareRoot, tc.code)
			}
			err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{})
			if (err != nil) != tc.wantErr {
				t.Fatalf("Prepare error = %v, want error %v", err, tc.wantErr)
			}
			if !strings.Contains(r.logBuf.String(), "nas_connect") {
				t.Fatalf("log has no nas_connect line; the secret check would be vacuous. log: %q", r.logBuf.String())
			}
			if strings.Contains(r.logBuf.String(), prepTestPassword) {
				t.Errorf("password found in log output: %q", r.logBuf.String())
			}
			if err != nil && strings.Contains(err.Error(), prepTestPassword) {
				t.Errorf("password found in error text: %v", err)
			}
		})
	}
}
