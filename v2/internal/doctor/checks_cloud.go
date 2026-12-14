package doctor

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/store"
)

// Spec: docs/v2-lean/plan/02_MODULE_SPECS/19_doctor.md s6.2 rows 20-23 (cloud, GCS).
// C24b-C: the bodies of rows 20-23 call CloudProbe (production: cli/doctor_live.go).

// Sentinel errors that a CloudProbe returns. The production probe maps rclone and GCS faults to these so that the
// rows never parse rclone output themselves.
var (
	ErrCloudAuth      = errors.New("cloud auth failed")      // invalid_grant, 401, 403
	ErrBucketNotFound = errors.New("bucket not found")       // bucket does not exist
	ErrSettingsDenied = errors.New("bucket settings denied") // storage.buckets.get denied for this key (SPK-14)
	ErrWriteDenied    = errors.New("probe write denied")     // zero-byte probe copy refused
)

// ListResult is the outcome of `rclone lsjson --max-depth 1` of gcs:<bucket>/<prefix> plus the marker read (row 21).
type ListResult struct {
	Empty         bool   // the prefix holds no objects (brand-new target; rclone exit 3 maps here)
	MarkerPresent bool   // .AAM_TARGET_MOUNTED exists under the prefix
	MarkerID      string // marker_id from the marker file when present
}

// BucketSettings is what storage.buckets.get reports (row 22). Production may not be able to read it (R3 G).
type BucketSettings struct {
	VersioningOn              bool // object versioning enabled
	SoftDeleteDays            int  // soft-delete retention in days (0 = none)
	NoncurrentDeleteAfterDays int  // lifecycle rule deleting noncurrent versions after N days (0 = no such rule)
}

// RoleResult is the outcome of the zero-byte probe object round trip (row 23).
type RoleResult struct {
	Object  string // name of the probe object that was written
	Deleted bool   // the delete after the write succeeded
}

// CloudProbe is the GCS seam of Deps.Cloud. Production wraps cloud.GCS and the rclone probes (rclone.Tool). It makes
// no bucket-settings API call on its own (R3 G): BucketSettings is expected to return ErrSettingsDenied there.
type CloudProbe interface {
	// Reach is a TCP dial plus TLS handshake to storage.googleapis.com:443 (row 20).
	Reach(ctx context.Context) error
	// List is lsjson of the prefix plus the marker read (row 21). Auth and bucket faults return the sentinels above.
	List(ctx context.Context) (ListResult, error)
	// BucketSettings reads versioning, soft delete and lifecycle (row 22).
	BucketSettings(ctx context.Context) (BucketSettings, error)
	// RoleProbe copies and deletes one zero-byte object under the prefix (row 23, the only write doctor makes).
	RoleProbe(ctx context.Context) (RoleResult, error)
}

// cloudRows are rows 20-23 of s6.2, target "cloud", full mode only.
func cloudRows() []checkRow {
	return []checkRow{
		{id: "network_proxy", fullOnly: true, needsCfg: true, fn: checkNetworkProxy},
		{id: "gcs_reachable", target: "cloud", fullOnly: true, needsCfg: true, fn: checkGCSReachable},
		{id: "gcs_access", target: "cloud", fullOnly: true, needsCfg: true, fn: checkGCSAccess},
		{id: "gcs_bucket_settings", target: "cloud", fullOnly: true, needsCfg: true, fn: checkGCSBucketSettings},
		{id: "gcs_role", target: "cloud", fullOnly: true, needsCfg: true, fn: checkGCSRole},
	}
}

// noncurrentMinDays is the lifecycle floor of s6.2 row 22 (s8 NoncurrentMinDays, PROPOSED-ADD).
const noncurrentMinDays = 30

// cloudReach runs CloudProbe.Reach once per run and returns the memoised result.
func (rs *runState) cloudReach(ctx context.Context) error {
	rs.mu.Lock()
	done, err := rs.reachDone, rs.reachErr
	rs.mu.Unlock()
	if done {
		return err
	}
	err = rs.d.Cloud.Reach(ctx)
	rs.mu.Lock()
	rs.reachDone, rs.reachErr = true, err
	rs.mu.Unlock()
	return err
}

// cloudList runs CloudProbe.List once per run and returns the memoised result.
func (rs *runState) cloudList(ctx context.Context) (ListResult, error) {
	rs.mu.Lock()
	done, res, err := rs.listDone, rs.listRes, rs.listErr
	rs.mu.Unlock()
	if done {
		return res, err
	}
	res, err = rs.d.Cloud.List(ctx)
	rs.mu.Lock()
	rs.listDone, rs.listRes, rs.listErr = true, res, err
	rs.mu.Unlock()
	return res, err
}

// adoptedMarkerID reads the adopted_marker_id:cloud setting ("" when none is stored).
func (rs *runState) adoptedMarkerID(ctx context.Context) (string, error) {
	db, err := rs.openDB(ctx)
	if err != nil {
		return "", err
	}
	id, _, err := db.GetSetting(ctx, store.KeyAdoptedMarkerID("cloud"))
	return id, err
}

// checkGCSReachable is row 20: a TCP dial and TLS handshake to storage.googleapis.com:443.
func checkGCSReachable(ctx context.Context, rs *runState) Check {
	if rs.d.Cloud == nil {
		return skipf("the cloud check is not connected")
	}
	if err := rs.cloudReach(ctx); err != nil {
		return failf("AAM Backup cannot connect to the cloud (storage.googleapis.com:443, TLS). Check the internet connection, the proxy and the firewall.")
	}
	return passf("AAM Backup can connect to the cloud (storage.googleapis.com:443, TLS)")
}

// checkGCSAccess is row 21: the prefix listing and the marker read.
func checkGCSAccess(ctx context.Context, rs *runState) Check {
	if rs.d.Cloud == nil {
		return skipf("the cloud check is not connected")
	}
	if err := rs.cloudReach(ctx); err != nil {
		return skipf("needs the check gcs_reachable first")
	}
	list, err := rs.cloudList(ctx)
	switch {
	case errors.Is(err, ErrCloudAuth):
		return failf("Google Cloud does not accept the key. Run aam set-secret gcs_key_json with a new key.")
	case errors.Is(err, ErrBucketNotFound):
		cfg, _ := rs.configUsable()
		bucket := ""
		if cfg != nil {
			bucket = cfg.Cloud.Bucket
		}
		return failf("The cloud storage %s does not exist. Check cloud.bucket in config.toml.", bucket)
	case err != nil:
		return failf("AAM Backup cannot list the folder in the cloud storage. Check the key, the cloud storage name and the network.")
	}
	// #51: doctor predicts the guard. The states the target guard blocks are warned about here, from the same
	// facts and the same function, so a clean doctor is not followed by a blocked backup.
	if warn, ok := rs.predictTargetBlock(ctx, list); ok {
		return warn
	}
	if list.Empty {
		return passf("the folder in the cloud storage is empty and has no marker (a new cloud destination)")
	}
	if !list.MarkerPresent {
		return passf("the folder in the cloud storage has data but no marker (AAM Backup did not adopt it yet)")
	}
	adopted, err := rs.adoptedMarkerID(ctx)
	if err != nil {
		return skipf("AAM Backup cannot read the adopted marker id from the database")
	}
	if adopted == "" {
		return passf("the marker is there, but AAM Backup has no adopted id yet")
	}
	if !strings.EqualFold(list.MarkerID, adopted) {
		return warnf("The marker id is not the same as the adopted id of the cloud. Check the cloud destination before the next backup.")
	}
	return passf("the marker is there and it is the same as the adopted id")
}

// predictTargetBlock runs core/guard.TargetGuard on what doctor measured (the prefix listing, the adopted marker id
// and the first-run flag of the settings) and returns a WARN row when the next backup would be blocked. ok is false
// when the guard would let the backup through, or when the settings cannot be read (the old verdicts stay then).
// An open adopt decision is not read: the message says it may lift the block.
func (rs *runState) predictTargetBlock(ctx context.Context, list ListResult) (Check, bool) {
	db, err := rs.openDB(ctx)
	if err != nil {
		return Check{}, false
	}
	adopted, _, aerr := db.GetSetting(ctx, store.KeyAdoptedMarkerID("cloud"))
	first, _, ferr := db.GetSetting(ctx, store.KeyFirstRun("cloud"))
	if aerr != nil || ferr != nil {
		return Check{}, false
	}
	v, _ := guard.TargetGuard(guard.TargetFacts{
		MarkerPresent: list.MarkerPresent,
		RootEmpty:     list.Empty,
		FirstRun:      first == "1",
		MarkerID:      list.MarkerID,
		AdoptedID:     adopted,
	})
	if v.Verdict != "BLOCK" {
		return Check{}, false
	}
	switch v.Code {
	case faults.CodeDST08:
		return warnf("The marker id is not the same as the adopted id (%s). Check the destination before the next backup.", v.Code), true
	case faults.CodeDST09:
		if adopted != "" {
			return warnf("The folder in the cloud storage is empty, but AAM Backup used it before (%s). The next backup does not run until a person adopts the destination again.", v.Code), true
		}
		return warnf("The folder in the cloud storage is empty and has no new-destination marker (%s). The next backup does not run until a person adopts the destination.", v.Code), true
	case faults.CodeDST10:
		return warnf("The folder in the cloud storage has data but no backup marker (%s). The next backup does not run until a person adopts the destination.", v.Code), true
	}
	return warnf("The safety guard stops the next backup (%s)", v.Code), true
}

// checkNetworkProxy is the proxy row of the 2.1 plan (4.7): when config network.proxy is set, its host and port
// must answer. Nothing is sent through it; a TCP connect shows that the proxy is there.
func checkNetworkProxy(ctx context.Context, rs *runState) Check {
	cfg, ok := rs.configUsable()
	if !ok {
		return skipf("needs config")
	}
	raw := cfg.Network.Proxy
	if raw == "" {
		return passf("no proxy is set (direct connection)")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return failf("network.proxy is not an address like http://host:port. Correct it in Settings.")
	}
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), "80")
	}
	dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(dctx, "tcp", host)
	if err != nil {
		return failf("The proxy %s does not answer. Check the proxy address in Settings. Make sure that the proxy is turned on.", host)
	}
	_ = conn.Close()
	return passf("the proxy %s answers", host)
}

// checkGCSBucketSettings is row 22. The production probe cannot read the bucket settings with the objectAdmin key
// (SPK-14), so it reports ErrSettingsDenied and the row is SKIPPED.
func checkGCSBucketSettings(ctx context.Context, rs *runState) Check {
	if rs.d.Cloud == nil {
		return skipf("the cloud check is not connected")
	}
	if err := rs.cloudReach(ctx); err != nil {
		return skipf("needs the check gcs_reachable first")
	}
	s, err := rs.d.Cloud.BucketSettings(ctx)
	switch {
	case errors.Is(err, ErrSettingsDenied):
		return skipf("AAM Backup cannot check this with this key. Check versioning and lifecycle in the Cloud Console.")
	case err != nil:
		return warnf("AAM Backup could not read the cloud storage settings. Check versioning and lifecycle in the Cloud Console.")
	case !s.VersioningOn:
		return warnf("Object versioning is off. Files can be lost. Turn it on in the Cloud Console.")
	case s.SoftDeleteDays == 0:
		return warnf("Soft delete is 0 days. Set a retention time in the Cloud Console.")
	case s.NoncurrentDeleteAfterDays > 0 && s.NoncurrentDeleteAfterDays < noncurrentMinDays:
		return warnf("The lifecycle deletes old versions after %d days. The minimum is %d days. Increase the value in the Cloud Console.",
			s.NoncurrentDeleteAfterDays, noncurrentMinDays)
	}
	return passf("versioning is on, soft delete is %d days", s.SoftDeleteDays)
}

// checkGCSRole is row 23: the only write doctor makes, a zero-byte probe object created and deleted again.
func checkGCSRole(ctx context.Context, rs *runState) Check {
	if rs.d.Cloud == nil {
		return skipf("the cloud check is not connected")
	}
	if err := rs.cloudReach(ctx); err != nil {
		return skipf("needs the check gcs_reachable first")
	}
	if _, err := rs.cloudList(ctx); err != nil {
		return skipf("needs gcs_access")
	}
	res, err := rs.d.Cloud.RoleProbe(ctx)
	switch {
	case errors.Is(err, ErrWriteDenied):
		return failf("The key cannot write in the folder in the cloud storage. Check the role of the key on the cloud storage in the Cloud Console.")
	case err != nil:
		return failf("The test write did not work. Check the key and the network.")
	case !res.Deleted:
		return warnf("AAM Backup wrote the test file %s but could not delete it. Delete it in the Cloud Console.", res.Object)
	}
	return passf("the key can write and delete in the folder in the cloud storage")
}
