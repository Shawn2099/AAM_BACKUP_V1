package doctor

// Local checks (spec s6.2 rows 1-9, 16-19, 36): config, secrets, database, disk, ACLs, folders, certificate,
// last_good_alerts, clock and installed state. Reads only; nothing is created except a temp file that is removed
// at once in the log folders (row 8).

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/notify"
	"aam/internal/rclone"
	"aam/internal/secrets"
	"aam/internal/store"
)

// Clock limits mirror clockcheck's constants (27 s6.1). Keep them in step with that package. The skew limit is
// P166's 5 minutes (it replaced the 10-minute rule).
const (
	clockSkewLimit           = clockcheck.SkewLimit
	clockBehindSlack         = 5 * time.Minute
	clockForwardOfflineLimit = 8 * 24 * time.Hour
)

// driveRe strips the leading "C:\folder " token that icacls prints on the first line of a listing.
var driveRe = regexp.MustCompile(`^\s*[A-Za-z]:\\\S*\s+`)

// secretNames are the secret keys; a config.toml line with one of these names is a secret in plain text.
var secretNames = map[string]bool{
	secrets.NameSMTPPassword: true,
	secrets.NameGCSKeyJSON:   true,
	secrets.NameNASPassword:  true,
	"session_key":            true,
}

// ---- row 1: version ----

func checkVersion(ctx context.Context, rs *runState) Check {
	if _, err := os.Stat(rs.d.Paths.RcloneExe()); err != nil {
		return failf("rclone.exe is not in the program folder. Install AAM Backup again.")
	}
	if rs.d.RcloneVersion == nil {
		return failf("rclone version check not wired")
	}
	got, err := rs.d.RcloneVersion(ctx)
	if err != nil {
		return failf("AAM Backup could not check the rclone version (%v). Install AAM Backup again.", err)
	}
	got = normalizeRcloneVersion(got)
	if got != rclone.RcloneVersion {
		return warnf("rclone %s is not the expected version %s. Install AAM Backup again.", got, rclone.RcloneVersion)
	}
	return passf("aam %s, %s, rclone %s", buildinfo.Version, rs.d.Win.OSVersion(), got)
}

// normalizeRcloneVersion accepts both "v1.76.0" and the raw "rclone v1.76.0 ..." output.
func normalizeRcloneVersion(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	if f[0] == "rclone" && len(f) > 1 {
		return f[1]
	}
	return f[0]
}

// ---- row 2: elevated ----

func checkElevated(_ context.Context, rs *runState) Check {
	if rs.elevated {
		return passf("running as administrator")
	}
	return warnf("Not running as administrator, so AAM Backup skips some checks. Run aam doctor as administrator.")
}

// ---- row 3: config ----

func checkConfig(_ context.Context, rs *runState) Check {
	cfg, probs, err := rs.loadConfig()
	var errs, warns []config.Problem
	for _, p := range probs {
		switch p.Severity {
		case config.SevError:
			errs = append(errs, p)
		case config.SevWarning:
			warns = append(warns, p)
		}
	}
	if len(errs) > 0 {
		return failf("%s%s", describeProblem(errs[0], true), moreSuffix(len(errs)-1))
	}
	if err != nil {
		return failf("AAM Backup cannot load config.toml (%v). Fix config.toml, or copy config.toml.bak over it.", err)
	}
	if cfg == nil {
		return failf("config.toml is empty or not valid. Fix config.toml.")
	}
	if len(warns) > 0 {
		var parts []string
		for i, p := range warns {
			if i == 3 {
				break
			}
			parts = append(parts, describeProblem(p, false))
		}
		return warnf("%d settings warnings: %s%s", len(warns), strings.Join(parts, "; "), moreSuffix(len(warns)-3))
	}
	return passf("loads and is valid")
}

// describeProblem names the key and line; errors end with the action, warnings do not.
func describeProblem(p config.Problem, isError bool) string {
	if secretNames[p.Key] {
		return fmt.Sprintf("The secret %s is in config.toml. Remove it. Then run aam set-secret %s.", p.Key, p.Key)
	}
	loc := p.Key
	if p.Line > 0 {
		loc = fmt.Sprintf("config.toml line %d %s", p.Line, p.Key)
	}
	if isError {
		return fmt.Sprintf("%s: %s. Fix config.toml.", loc, p.Msg)
	}
	return fmt.Sprintf("%s: %s", loc, p.Msg)
}

func moreSuffix(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf(" (+%d more)", n)
}

// ---- row 4: secrets ----

func checkSecrets(_ context.Context, rs *runState) Check {
	cfg, _ := rs.configUsable()
	st, err := rs.secretsStore()
	if err != nil {
		return secretsUnreadable()
	}
	required := []string{secrets.NameSMTPPassword}
	if cfg.Cloud.Bucket != "" {
		required = append(required, secrets.NameGCSKeyJSON)
	}
	if cfg.NAS != nil && cfg.NAS.Username != "" {
		required = append(required, secrets.NameNASPassword)
	}
	for _, name := range required {
		ok, err := st.IsSet(name)
		if err != nil {
			return secretsUnreadable()
		}
		if !ok {
			return failf("The required secret %s is missing. Run aam set-secret %s.", name, name)
		}
	}
	if cfg.Cloud.Bucket != "" {
		raw, err := st.Get(secrets.NameGCSKeyJSON)
		if err != nil {
			return secretsUnreadable()
		}
		if _, err := secrets.ValidateGCSKey([]byte(raw)); err != nil {
			return failf("gcs_key_json is not a Google key file. Run aam set-secret gcs_key_json.")
		}
	}
	if _, err := st.SessionKey(); err != nil {
		return failf("session_key is missing or not valid (AAM-SYS-14). Run aam install again.")
	}
	return passf("the file opens, and it has all required secrets for the turned-on destinations")
}

func secretsUnreadable() Check {
	return failf("AAM Backup cannot read the secrets file (AAM-SYS-14). Restore secrets.dpapi, or enter the secrets again with aam set-secret.")
}

// ---- row 5: database ----

func checkDatabase(ctx context.Context, rs *runState) Check {
	db, err := rs.openDB(ctx)
	if err != nil {
		return failf("AAM Backup cannot open the database (%v). Restore aam.db from the newest file aam.db.bak-*.", err)
	}
	if err := db.Ping(ctx); err != nil {
		return failf("The database does not answer (%v). Check aam.db and AAM Backup.", err)
	}
	uv, err := db.UserVersion(ctx)
	if err != nil {
		return failf("AAM Backup cannot read the database version (%v)", err)
	}
	newest := db.NewestMigration()
	if uv < newest {
		return failf("The database is not updated (version %d of %d). Run aam install --upgrade.", uv, newest)
	}
	var warns []string
	if uv > newest {
		warns = append(warns, fmt.Sprintf("database version %d is newer than this version of AAM Backup (%d). AAM Backup was rolled back", uv, newest))
	}
	restored, err := db.GetTime(ctx, store.KeyDBRestoredFrom)
	switch {
	case err != nil:
		warns = append(warns, "AAM Backup cannot read the restore marker")
	case restored != nil && rs.now().Sub(*restored) < 7*24*time.Hour:
		warns = append(warns, fmt.Sprintf("AAM Backup restored the database from a copy %d days ago. Check the data",
			daysSince(rs.now(), *restored)))
	}
	backups, err := store.ListBackups(rs.d.Paths.Root)
	backupText := "a recent copy of the database exists"
	switch {
	case err != nil:
		warns = append(warns, "AAM Backup cannot list the database copies")
	case hasRecentBackup(backups, rs.now()):
	case installedWithin(ctx, db, rs.now(), dbBackupMaxAge):
		// L4 (CLI flow findings 2026-12-04): an install younger than 3 days may not have had its first daily
		// database backup yet, so no backup is not a fault. An unknown install time keeps the WARN.
		backupText = "no copy of the database yet (AAM Backup was installed less than 3 days ago)"
	default:
		warns = append(warns, "no copy of the database from the last 3 days. Check the daily backup")
	}
	if len(warns) > 0 {
		return warnf("%s", strings.Join(warns, "; "))
	}
	return passf("opens, schema %d current, %s", uv, backupText)
}

// dbBackupMaxAge is the age past which the newest database backup is too old (and the install-age grace of L4).
const dbBackupMaxAge = 3 * 24 * time.Hour

// installedWithin reports whether installed_at is known and less than d before now.
func installedWithin(ctx context.Context, db *store.DB, now time.Time, d time.Duration) bool {
	inst, err := db.GetTime(ctx, store.KeyInstalledAt)
	if err != nil || inst == nil {
		return false
	}
	age := now.Sub(*inst)
	return age >= 0 && age < d
}

func hasRecentBackup(backups []store.BackupFile, now time.Time) bool {
	for _, b := range backups {
		if now.Sub(b.Date) < dbBackupMaxAge {
			return true
		}
	}
	return false
}

func daysSince(now, t time.Time) int {
	return int(now.Sub(t).Hours() / 24)
}

// ---- row 6: runtime_disk ----

func checkRuntimeDisk(_ context.Context, rs *runState) Check {
	free, err := rs.d.Win.DiskFreeBytes(rs.d.Paths.Root)
	if err != nil {
		return warnf("AAM Backup could not read the free space on the drive of the data folder (%v)", err)
	}
	human := fmt.Sprintf("%.1f GiB", float64(free)/float64(1<<30))
	switch {
	case free >= 2*MinFreeRuntimeBytes:
		return passf("%s is free on the drive of the data folder", human)
	case free >= MinFreeRuntimeBytes:
		return warnf("%s is free on the drive of the data folder. This is low. Make more disk space free.", human)
	default:
		return failf("%s is free on the drive of the data folder. This is below the minimum. Make more disk space free.", human)
	}
}

// ---- row 7: root_acl ----

func checkRootACL(_ context.Context, rs *runState) Check {
	txt, err := rs.d.Win.ACLText(rs.d.Paths.Root)
	if err != nil {
		return warnf("AAM Backup could not read the access rights of the data folder (%v)", err)
	}
	c := evalRootACL(parseACL(rs.d.Paths.Root, txt))
	if c.State == Fail {
		return c
	}
	owner, oerr := rs.d.Win.OwnerSID(rs.d.Paths.Root)
	return evalRootOwner(c, owner, oerr)
}

// Owner SIDs that may own Root (#55): Local System and the Administrators group.
const (
	sidLocalSystem    = "S-1-5-18"
	sidAdministrators = "S-1-5-32-544"
)

// evalRootOwner adds the owner of Root to the ACL result c (#55). The owner can change the ACL, so an owner other
// than SYSTEM or Administrators is a WARN with the repair; an owner that cannot be read is a WARN too.
func evalRootOwner(c Check, owner string, err error) Check {
	if err != nil {
		return warnf("AAM Backup could not read the owner of the data folder (%v). Access rights: %s", err, c.Message)
	}
	if o := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(owner), "*")); o == sidLocalSystem || o == sidAdministrators {
		return c
	}
	return warnf("The owner of the data folder is %s, not SYSTEM or Administrators. Run icacls <Root> /setowner *S-1-5-32-544 /T /C, or upgrade AAM Backup.", owner)
}

// evalRootACL applies s6.2 row 7: no inherited ACEs, SYSTEM (the service) and Administrators full control, and no
// other write principal. Read-only extra principals are a WARN.
func evalRootACL(grants []aclGrant) Check {
	for _, g := range grants {
		if g.inherited {
			return failf("The data folder still has inherited access rights. Run aam install to repair the access rights.")
		}
	}
	var sysFull, adminFull bool
	for _, g := range grants {
		switch {
		case isSystemGrant(g):
			sysFull = sysFull || g.full
		case isAdminGrant(g):
			adminFull = adminFull || g.full
		}
	}
	if !sysFull || !adminFull {
		return failf("SYSTEM or Administrators does not have Full control of the data folder. Run aam install to repair the access rights.")
	}
	var reads []string
	for _, g := range grants {
		if isSystemGrant(g) || isAdminGrant(g) {
			continue
		}
		if g.write {
			return failf("%s has write rights on the data folder and must not. Remove the rights, or run aam install to repair the access rights.", g.display)
		}
		reads = append(reads, g.display)
	}
	if len(reads) > 0 {
		return warnf("%s has read rights on the data folder", reads[0])
	}
	return passf("the access rights of the data folder are correct: SYSTEM and Administrators have full control, and no other user can write")
}

// ---- row 8: log_folders ----

func checkLogFolders(_ context.Context, rs *runState) Check {
	p := rs.d.Paths
	folders := []struct{ name, path string }{
		{"run", p.RunDir()},
		{"logs", p.LogsDir()},
		{"run_logs", p.RunLogsDir()},
		{"tls", p.TLSDir()},
	}
	for _, f := range folders {
		fi, err := os.Stat(f.path)
		if err != nil || !fi.IsDir() {
			return failf("The folder %s is missing, or it is not a folder. Run aam install.", f.name)
		}
	}
	for _, f := range folders[:2] {
		if err := probeWritable(f.path); err != nil {
			return failf("AAM Backup cannot write in the folder %s. Check its access rights.", f.name)
		}
	}
	return passf("the log, run and tls folders exist and AAM Backup can write in them")
}

// probeWritable creates and removes a temp file, which leaves nothing behind.
func probeWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".aam-doctor-*")
	if err != nil {
		return err
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Remove(name)
}

// ---- row 9: source_folder ----

func checkSourceFolder(_ context.Context, rs *runState) Check {
	cfg, _ := rs.configUsable()
	path := cfg.Source.Path
	fi, err := os.Stat(path)
	if err != nil {
		return failf("AAM Backup cannot find or read source.path. Correct source.path in config.toml.")
	}
	if !fi.IsDir() {
		return failf("source.path is not a folder. Correct source.path in config.toml.")
	}
	if _, err := os.ReadDir(path); err != nil {
		return failf("AAM Backup cannot read source.path. Check its access rights.")
	}
	if cfg.Source.Mode != "fy" {
		return passf("AAM Backup can read the source drive")
	}

	cur := fy.Of(rs.now())
	curName := cur.Name()
	prevName := cur.Prev().Name()
	for _, name := range []string{prevName, curName} {
		lfi, err := os.Lstat(filepath.Join(path, name))
		if err == nil && isReparsePoint(lfi) {
			return failf("The FY folder %s is a junction or symlink. AAM Backup stops the backup. Remove the junction or symlink.", name)
		}
	}
	curPath := filepath.Join(path, curName)
	cfi, err := os.Lstat(curPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return failf("AAM Backup cannot check the current FY folder %s", curName)
		}
		if rs.folderCreatable(path) {
			return warnf("The current FY folder %s is not there. AAM Backup makes it in the next backup.", curName)
		}
		return failf("The current FY folder %s is not there and AAM Backup cannot make it. Correct the access rights of source.path.", curName)
	}
	if !cfi.IsDir() {
		return failf("The current FY folder %s is not a folder", curName)
	}
	ents, err := os.ReadDir(curPath)
	if err != nil {
		return failf("AAM Backup cannot read the current FY folder %s. Check its access rights.", curName)
	}
	if len(ents) == 0 {
		return warnf("current FY folder %s is empty", curName)
	}
	return passf("AAM Backup can read the source. The current FY folder %s is there", curName)
}

// folderCreatable is true when the ACL of the parent grants write to SYSTEM (the service) or to a broad group.
func (rs *runState) folderCreatable(path string) bool {
	txt, err := rs.d.Win.ACLText(path)
	if err != nil {
		return false
	}
	for _, g := range parseACL(path, txt) {
		if g.write && (isSystemGrant(g) || isBroadGrant(g)) {
			return true
		}
	}
	return false
}

// ---- rows 16: tls_cert ----

func checkTLSCert(_ context.Context, rs *runState) Check {
	p := rs.d.Paths
	data, err := os.ReadFile(p.TLSCert())
	if err != nil {
		if os.IsNotExist(err) {
			if _, hbErr := os.Stat(p.Heartbeat()); os.IsNotExist(hbErr) {
				return skipf("AAM Backup did not start yet, so there is no certificate")
			}
			return failf("The certificate is missing, but AAM Backup ran before. Start AAM Backup one time to make it.")
		}
		return failf("AAM Backup cannot read the certificate (%v)", err)
	}
	if _, err := os.Stat(p.TLSKey()); err != nil {
		return failf("The private key is missing. Start AAM Backup one time to make the certificate again.")
	}
	keyTxt, aclErr := rs.d.Win.ACLText(p.TLSKey())
	if aclErr != nil {
		return warnf("AAM Backup could not read the access rights of the key (%v)", aclErr)
	}
	for _, g := range parseACL(p.TLSKey(), keyTxt) {
		if g.write && !isSystemGrant(g) && !isAdminGrant(g) {
			return failf("%s can write to the private key. Remove the write right.", g.display)
		}
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return failf("The certificate is not a PEM file. Start AAM Backup one time to make it again.")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return failf("AAM Backup cannot read the certificate content (%v)", err)
	}
	now := rs.now()
	if now.After(cert.NotAfter) {
		return failf("The certificate ended on %s. Replace tls\\server.crt.", cert.NotAfter.Format("2006-01-02"))
	}
	if days := int(cert.NotAfter.Sub(now).Hours() / 24); days < 60 {
		return warnf("The certificate ends in %d days. Replace tls\\server.crt.", days)
	}
	var warns []string
	if ips, err := rs.d.Win.LocalIPv4s(); err == nil && len(ips) > 0 && !anyIPIn(ips, cert.IPAddresses) {
		warns = append(warns, "The certificate does not have the current IPv4 address in its SAN. This is not a fault. AAM Backup does not change the certificate.")
	}
	if cn, fqdn, err := rs.d.Win.ComputerNames(); err == nil && !hasDNSName(cert.DNSNames, cn, fqdn) {
		warns = append(warns, "The certificate does not have the name of the main server in its SAN")
	}
	if len(warns) > 0 {
		return warnf("%s", strings.Join(warns, "; "))
	}
	return passf("certificate valid until %s", cert.NotAfter.Format("2006-01-02"))
}

// checkSuppliedCert is the supplied-certificate row (2.1 B13, plan 4.7): a pair the owner put in the tls folder
// that fails its checks is not used, the built-in pair is served instead, and this row says why.
func checkSuppliedCert(_ context.Context, rs *runState) Check {
	if rs.d.SuppliedCert == nil {
		return skipf("supplied-certificate check not wired")
	}
	present, reason := rs.d.SuppliedCert(rs.now())
	switch {
	case !present:
		return passf("no certificate supplied (the built-in one is used)")
	case reason != "":
		return warnf("The supplied certificate is not used: %s", reason)
	}
	return passf("the supplied certificate is valid and is used")
}

func anyIPIn(ips, san []net.IP) bool {
	for _, ip := range ips {
		for _, s := range san {
			if ip.Equal(s) {
				return true
			}
		}
	}
	return false
}

func hasDNSName(names []string, want ...string) bool {
	for _, w := range want {
		if w == "" {
			continue
		}
		for _, n := range names {
			if strings.EqualFold(n, w) {
				return true
			}
		}
	}
	return false
}

// ---- row 18: last_good_alerts ----

func checkLastGood(_ context.Context, rs *runState) Check {
	cfg, _ := rs.configUsable()
	raw, err := os.ReadFile(rs.d.Paths.LastGoodAlerts())
	if err != nil {
		return failf("AAM Backup cannot read last_good_alerts.json. The watchdog cannot send fallback email. Save the settings again.")
	}
	var lg notify.LastGood
	if err := json.Unmarshal(raw, &lg); err != nil {
		return failf("AAM Backup cannot read last_good_alerts.json. Save the settings again.")
	}
	written, err := buildinfo.ParseTS(lg.WrittenAt)
	if err != nil {
		return warnf("AAM Backup cannot read written_at in last_good_alerts.json")
	}
	if fi, err := os.Stat(rs.d.Paths.Config()); err == nil && written.Before(fi.ModTime().Add(-time.Minute)) {
		return warnf("last_good_alerts.json is older than config.toml. The watchdog fallback uses old values. Save the settings again.")
	}
	n := cfg.Notifications
	if lg.SMTPHost != n.SMTPHost || !sameList(lg.Alerts, n.Alerts) || !sameList(lg.Reports, n.Reports) {
		return warnf("The recipients or the email server in last_good_alerts.json are not the same as in config.toml. Save the settings again.")
	}
	return passf("last_good_alerts.json is up to date and the same as config.toml")
}

func sameList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, s := range a {
		seen[s]++
	}
	for _, s := range b {
		seen[s]--
		if seen[s] < 0 {
			return false
		}
	}
	return true
}

// ---- row 19: clock ----

// checkClock: full mode uses the online verdict from Deps.Clock; quick mode (and a missing Clock seam) is offline
// only, from the newest run start (owner decision 1: quick never calls Deps.Clock).
func checkClock(ctx context.Context, rs *runState) Check {
	if !rs.quick && rs.d.Clock != nil {
		return clockFromOnline(rs.d.Clock(ctx))
	}
	return clockOffline(ctx, rs)
}

func clockFromOnline(res clockcheck.Result) Check {
	switch res.Kind {
	case clockcheck.KindOK:
		skew := res.SkewS
		if skew < 0 {
			skew = -skew
		}
		if skew >= int64(clockSkewLimit/2/time.Second) {
			return warnf("The clock is %d s different from Google time. Check the Windows time setting.", skew)
		}
		return passf("the clock is the same as Google time (difference %d s)", res.SkewS)
	case clockcheck.KindSkewed:
		return failf("The clock is %d s different from Google time. AAM Backup does not do FY actions. Correct the Windows clock.", res.SkewS)
	default:
		reason := res.Reason
		if reason == "" {
			reason = "no internet time"
		}
		if res.ForwardSuspect {
			return warnf("AAM Backup could not connect to Google. Offline result: %s", reason)
		}
		return skipf("AAM Backup could not connect to Google. Offline result: %s", reason)
	}
}

func clockOffline(ctx context.Context, rs *runState) Check {
	db, err := rs.openDB(ctx)
	if err != nil {
		return warnf("Check without the internet: AAM Backup did not read the database, so it did not check the clock")
	}
	newest, have, err := newestRunStart(ctx, db)
	if err != nil {
		return warnf("Check without the internet: AAM Backup cannot read the run history, so it did not check the clock")
	}
	return offlineVerdict(rs.now(), newest, have)
}

// offlineVerdict is the quick-mode clock result (spec s6.2 row 19, s8 constants).
func offlineVerdict(now, newest time.Time, have bool) Check {
	if !have {
		return warnf("Check without the internet: there is no run history, so AAM Backup did not check the clock")
	}
	if now.Before(newest.Add(-clockBehindSlack)) {
		return failf("The clock is before the newest run start (%s). Correct the Windows clock.", newest.Format("2006-01-02 15:04"))
	}
	if now.After(newest.Add(clockForwardOfflineLimit)) {
		return warnf("The clock is more than 8 days after the newest run start. Check the Windows clock.")
	}
	return passf("Check without the internet is correct: the clock agrees with the run history")
}

func newestRunStart(ctx context.Context, db *store.DB) (time.Time, bool, error) {
	runs, err := db.ListRuns(ctx, store.RunFilter{Limit: 1000})
	if err != nil {
		return time.Time{}, false, err
	}
	var newest time.Time
	have := false
	for _, r := range runs {
		if r.StartedAt != nil && (!have || r.StartedAt.After(newest)) {
			newest = *r.StartedAt
			have = true
		}
	}
	return newest, have, nil
}

// ---- row 36: installed_state ----

func checkInstalledState(ctx context.Context, rs *runState) Check {
	cfg, _ := rs.configUsable()
	db, err := rs.openDB(ctx)
	if err != nil {
		return skipf("needs database")
	}
	inst, err := db.GetTime(ctx, store.KeyInstalledAt)
	if err != nil {
		return warnf("AAM Backup cannot read the install state (%v)", err)
	}
	if inst == nil {
		return failf("installed_at is missing. Setup did not finish. Run aam install.")
	}
	var targets []string
	if cfg.Cloud.Bucket != "" {
		targets = append(targets, "cloud")
	}
	if cfg.NAS != nil {
		targets = append(targets, "nas")
	}
	var missing []string
	for _, t := range targets {
		b, err := db.GetTime(ctx, store.KeyBaselineSince(t))
		if err != nil {
			return warnf("AAM Backup cannot read the baseline state (%v)", err)
		}
		if b == nil {
			missing = append(missing, t)
		}
	}
	if len(missing) > 0 {
		return warnf("baseline_since is missing for %s. Run aam install.", strings.Join(missing, ", "))
	}
	return passf("installed %s. Baselines exist for %d destinations", inst.In(buildinfo.IST()).Format("2006-01-02"), len(targets))
}

// ---- ACL helpers (icacls text, s7) ----

type aclGrant struct {
	display   string // principal as printed, path prefix removed
	lower     string
	write     bool // any right that writes, deletes or changes the ACL or owner (aclWriteRights)
	modify    bool // M, F or GA
	full      bool // F or GA
	inherited bool // (I) present: the ACE is inherited
	deny      bool // (DENY): a deny entry grants nothing
}

// aclWriteRights are the icacls rights that let a principal change the folder or file (#50): write data, append,
// write attributes, delete, change the ACL or the owner, and the generic and combined forms. icacls prints a
// granular mask as a comma list such as (WD,AD,WEA,WA).
var aclWriteRights = map[string]bool{
	"F": true, "M": true, "W": true, "D": true,
	"WD": true, "AD": true, "WA": true, "WEA": true, "DE": true, "DC": true,
	"WDAC": true, "WO": true, "MA": true, "GA": true, "GW": true,
}

// parseACL reads the icacls output for path. Lines without a ":(" grant are summary or blank lines and are
// skipped. The first line starts with the path as it was passed to icacls; it is removed by its text, because a
// path with a space ("C:\Program Files") defeats driveRe. Each parenthesised group is split on commas, so a
// granular mask such as (RX,WD,AD) is read right by right.
func parseACL(path, txt string) []aclGrant {
	var out []aclGrant
	for _, line := range strings.Split(txt, "\n") {
		line = strings.TrimRight(line, "\r")
		i := strings.Index(line, ":(")
		if i < 0 {
			continue
		}
		head := line[:i]
		if path != "" && len(head) >= len(path) && strings.EqualFold(head[:len(path)], path) {
			head = head[len(path):]
		} else {
			head = driveRe.ReplaceAllString(head, "")
		}
		name := strings.TrimSpace(head)
		if name == "" {
			continue
		}
		g := aclGrant{display: name, lower: strings.ToLower(name)}
		for _, group := range strings.Split(line[i+1:], "(") {
			group = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(group), ")"))
			for _, r := range strings.Split(group, ",") {
				switch r = strings.ToUpper(strings.TrimSpace(r)); {
				case r == "I":
					g.inherited = true
				case r == "DENY":
					g.deny = true
				case r == "F" || r == "GA":
					g.full, g.modify, g.write = true, true, true
				case r == "M":
					g.modify, g.write = true, true
				case aclWriteRights[r]:
					g.write = true
				}
			}
		}
		if g.deny {
			g.full, g.modify, g.write = false, false, false
		}
		out = append(out, g)
	}
	return out
}

// isSystemGrant matches the Local System account by its exact name or SID (#50); a name that only contains
// "system", such as CORP\SystemOps, is another principal.
func isSystemGrant(g aclGrant) bool {
	return g.lower == `nt authority\system` || g.lower == "s-1-5-18" || g.lower == "*s-1-5-18"
}

// isAdminGrant matches the local Administrators group by its exact name or SID.
func isAdminGrant(g aclGrant) bool {
	return g.lower == `builtin\administrators` || g.lower == "s-1-5-32-544" || g.lower == "*s-1-5-32-544"
}

func isBroadGrant(g aclGrant) bool {
	return strings.Contains(g.lower, "users") || strings.Contains(g.lower, "everyone")
}

// isReparsePoint is true for a junction or symlink, which the source guard refuses (row 9).
func isReparsePoint(fi os.FileInfo) bool {
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
}
