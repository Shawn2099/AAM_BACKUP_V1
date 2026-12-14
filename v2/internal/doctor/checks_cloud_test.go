package doctor

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"aam/internal/store"
)

// Tests for spec 19 s6.2 rows 20-23 (cloud) and DOC-034..037. C24b-T: every case is RED until C24b-C replaces the
// stubs in checks_cloud.go. wantImplemented treats the stub's "not implemented" FAIL as a failure even when the
// expected state is FAIL, so a stub can never pass a test by accident.

// testProbeObject is the name the fake role probe reports for its zero-byte object.
const testProbeObject = "_aam_doctor_probe_test01"

// fakeCloud implements CloudProbe. Each method counts its calls and returns the configured value.
type fakeCloud struct {
	reachErr    error
	list        ListResult
	listErr     error
	settings    BucketSettings
	settingsErr error
	role        RoleResult
	roleErr     error

	calls atomic.Int32
}

// newGoodCloud is a healthy bucket: reachable, empty-or-normal prefix, versioning on, probe write and delete ok.
func newGoodCloud() *fakeCloud {
	return &fakeCloud{
		list:     ListResult{Empty: false},
		settings: BucketSettings{VersioningOn: true, SoftDeleteDays: 7},
		role:     RoleResult{Object: testProbeObject, Deleted: true},
	}
}

func (c *fakeCloud) Reach(ctx context.Context) error {
	c.calls.Add(1)
	return c.reachErr
}

func (c *fakeCloud) List(ctx context.Context) (ListResult, error) {
	c.calls.Add(1)
	return c.list, c.listErr
}

func (c *fakeCloud) BucketSettings(ctx context.Context) (BucketSettings, error) {
	c.calls.Add(1)
	return c.settings, c.settingsErr
}

func (c *fakeCloud) RoleProbe(ctx context.Context) (RoleResult, error) {
	c.calls.Add(1)
	return c.role, c.roleErr
}

// wantImplemented asserts the state of one row and that the row is not the C24b-T stub.
func wantImplemented(t *testing.T, cs []Check, id string, want State) Check {
	t.Helper()
	c := row(t, cs, id)
	if strings.Contains(c.Message, "not implemented") {
		t.Fatalf("%s: row is still the C24b-T stub (message %q)", id, c.Message)
	}
	if c.State != want {
		t.Fatalf("%s: state = %s, want %s (message %q)", id, c.State, want, c.Message)
	}
	return c
}

// seedAdoptedMarker stores the adopted_marker_id for the cloud target (settings key written by setup and the runner).
func seedAdoptedMarker(f *fixture, id string) {
	f.t.Helper()
	ctx := context.Background()
	err := f.env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetSetting(ctx, store.KeyAdoptedMarkerID("cloud"), id)
	})
	must(f.t, err)
}

// TestDOC034_GCSReachable: a failed TCP and TLS dial is FAIL, and gcs_access, gcs_bucket_settings and gcs_role are
// SKIPPED because they need the reachability row.
func TestDOC034_GCSReachable(t *testing.T) {
	t.Run("dial ok", func(t *testing.T) {
		f := newFixture(t)
		wantImplemented(t, f.run(false), "gcs_reachable", Pass)
	})
	t.Run("dial fails", func(t *testing.T) {
		f := newFixture(t)
		f.cloud.reachErr = errBoom
		cs := f.run(false)

		wantImplemented(t, cs, "gcs_reachable", Fail)
		for _, id := range []string{"gcs_access", "gcs_bucket_settings", "gcs_role"} {
			c := wantImplemented(t, cs, id, Skipped)
			wantContains(t, c, "gcs_reachable")
		}
	})
}

// TestDOC035_GCSAccess: auth error FAIL, bucket missing FAIL, empty prefix PASS, marker mismatch WARN.
func TestDOC035_GCSAccess(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(f *fixture)
		want   State
	}{
		{"auth error", func(f *fixture) {
			f.cloud.listErr = ErrCloudAuth
		}, Fail},
		{"bucket missing", func(f *fixture) {
			f.cloud.listErr = ErrBucketNotFound
		}, Fail},
		{"ok empty prefix", func(f *fixture) {
			f.cloud.list = ListResult{Empty: true}
			seedFirstRun(f) // install sets it; the guard adopts an empty prefix silently only then (T5)
		}, Pass},
		{"marker matches adopted id", func(f *fixture) {
			f.cloud.list = ListResult{MarkerPresent: true, MarkerID: "marker-a"}
			seedAdoptedMarker(f, "marker-a")
		}, Pass},
		{"marker mismatch", func(f *fixture) {
			f.cloud.list = ListResult{MarkerPresent: true, MarkerID: "marker-b"}
			seedAdoptedMarker(f, "marker-a")
		}, Warn},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tc.mutate(f)
			wantImplemented(t, f.run(false), "gcs_access", tc.want)
		})
	}

	t.Run("empty prefix reports absent marker as new target", func(t *testing.T) {
		f := newFixture(t)
		f.cloud.list = ListResult{Empty: true}
		seedFirstRun(f)
		c := wantImplemented(t, f.run(false), "gcs_access", Pass)
		wantContains(t, c, "no marker (a new cloud destination)")
	})
}

// TestDOC036_GCSBucketSettings: versioning on PASS, off WARN, denied SKIPPED (SPK-14), short lifecycle WARN.
func TestDOC036_GCSBucketSettings(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(f *fixture)
		want   State
	}{
		{"versioning on", func(f *fixture) {
			f.cloud.settings = BucketSettings{VersioningOn: true, SoftDeleteDays: 7}
		}, Pass},
		{"versioning off", func(f *fixture) {
			f.cloud.settings = BucketSettings{VersioningOn: false, SoftDeleteDays: 7}
		}, Warn},
		{"denied", func(f *fixture) {
			f.cloud.settingsErr = ErrSettingsDenied
		}, Skipped},
		{"short lifecycle", func(f *fixture) {
			f.cloud.settings = BucketSettings{VersioningOn: true, SoftDeleteDays: 7, NoncurrentDeleteAfterDays: 7}
		}, Warn},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tc.mutate(f)
			wantImplemented(t, f.run(false), "gcs_bucket_settings", tc.want)
		})
	}

	t.Run("denied says it cannot be verified with this key", func(t *testing.T) {
		f := newFixture(t)
		f.cloud.settingsErr = ErrSettingsDenied
		c := wantImplemented(t, f.run(false), "gcs_bucket_settings", Skipped)
		wantContains(t, c, "cannot check this with this key")
	})
}

// TestDOC037_GCSRole: write and delete ok PASS, write denied FAIL, delete failing WARN naming the object.
func TestDOC037_GCSRole(t *testing.T) {
	t.Run("write ok and deleted", func(t *testing.T) {
		f := newFixture(t)
		wantImplemented(t, f.run(false), "gcs_role", Pass)
	})
	t.Run("write denied", func(t *testing.T) {
		f := newFixture(t)
		f.cloud.roleErr = ErrWriteDenied
		wantImplemented(t, f.run(false), "gcs_role", Fail)
	})
	t.Run("delete fails", func(t *testing.T) {
		f := newFixture(t)
		f.cloud.role = RoleResult{Object: testProbeObject, Deleted: false}
		c := wantImplemented(t, f.run(false), "gcs_role", Warn)
		wantContains(t, c, testProbeObject)
	})
}
