package doctor

// NAS rows (nas_connect, nas_write, nas_wol, nas_shutdown) and the first_upload row. The NAS rows only read,
// apart from one small temp file that the write probe creates and deletes under nas.path. Wake-on-LAN and the
// shutdown setting are reported from the config only: doctor never sends a magic packet and never shuts anything
// down (P146, P127). Nothing printed here is a secret; the NAS password is not read by any of these rows.

import (
	"context"
	"errors"
	"strings"

	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/nas"
	"aam/internal/store"
)

// Sentinel errors that a NASProbe returns. The production probe maps the nas and setup faults to these so that
// the rows never parse fault text themselves.
var (
	ErrNASOff     = errors.New("nas off")     // port 445 closed: the NAS is switched off or unreachable (AAM-NAS-01)
	ErrNASRefused = errors.New("nas refused") // the NAS refused the identity or the write (AAM-NAS-03)
)

// NASWriteResult is the outcome of the share write probe.
type NASWriteResult struct {
	File     string // name of the probe file that was created
	Leftover string // the probe file when the delete after the write failed
}

// NASProbe is the NAS seam of Deps.NAS. Production wraps nas.SMB and setup.RunNASCanary (cli/doctor_live.go).
// Neither method wakes the NAS.
type NASProbe interface {
	// Connect checks port 445 and the connection with the configured identity, without a wake.
	// ErrNASOff and ErrNASRefused are the two known faults.
	Connect(ctx context.Context) error
	// WriteProbe creates, reads back and deletes one uniquely named file under nas.path. It never touches an
	// existing entry. A refused create returns ErrNASRefused.
	WriteProbe(ctx context.Context) (NASWriteResult, error)
}

func nasRows() []checkRow {
	return []checkRow{
		{id: "nas_connect", target: "nas", fullOnly: true, needsCfg: true, fn: checkNASConnect},
		{id: "nas_write", target: "nas", fullOnly: true, needsCfg: true, fn: checkNASWrite},
		{id: "nas_wol", target: "nas", fullOnly: true, needsCfg: true, fn: checkNASWoL},
		{id: "nas_shutdown", target: "nas", fullOnly: true, needsCfg: true, fn: checkNASShutdown},
	}
}

// firstUploadRows is the first_upload row. It only reads the database, so it is also a quick row.
func firstUploadRows() []checkRow {
	return []checkRow{{id: "first_upload", elevated: true, needsCfg: true, fn: checkFirstUpload}}
}

const nasNotConfigured = "NAS not configured"

func (rs *runState) nasConfigured() bool {
	cfg, ok := rs.configUsable()
	return ok && cfg.NAS != nil
}

// nasConnectMemo runs NASProbe.Connect once per run.
func (rs *runState) nasConnectMemo(ctx context.Context) error {
	rs.mu.Lock()
	done, err := rs.nasConnDone, rs.nasConnErr
	rs.mu.Unlock()
	if done {
		return err
	}
	err = rs.d.NAS.Connect(ctx)
	rs.mu.Lock()
	rs.nasConnDone, rs.nasConnErr = true, err
	rs.mu.Unlock()
	return err
}

// checkNASConnect: a NAS that is off is a WARN, because it is normally off between backups (P59) and the program
// wakes it when wake-on-LAN is on.
func checkNASConnect(ctx context.Context, rs *runState) Check {
	if !rs.nasConfigured() {
		return skipf(nasNotConfigured)
	}
	if rs.d.NAS == nil {
		return skipf("NAS probe not wired")
	}
	err := rs.nasConnectMemo(ctx)
	// F-7: the row names the login as WNet receives it (a bare nas.username is qualified with the NAS host).
	cfg, _ := rs.configUsable()
	login := nas.LoginUser(cfg.NAS.Path, cfg.NAS.Username)
	if login == "" {
		login = "of the service"
	}
	switch {
	case err == nil:
		return passf("NAS reachable on port 445 and the backup login %s is accepted", login)
	case errors.Is(err, ErrNASOff):
		return warnf("NAS did not answer on port 445: switch the NAS on and run aam doctor again")
	case errors.Is(err, ErrNASRefused):
		return failf("NAS refused the backup login %s: check nas.username and run aam set-secret nas_password", login)
	}
	return failf("cannot connect to the NAS: check nas.path, the network and the NAS user")
}

// checkNASWrite: a small temp file created and deleted under nas.path (never backup data).
func checkNASWrite(ctx context.Context, rs *runState) Check {
	if !rs.nasConfigured() {
		return skipf(nasNotConfigured)
	}
	if rs.d.NAS == nil {
		return skipf("NAS probe not wired")
	}
	if err := rs.nasConnectMemo(ctx); err != nil {
		return skipf("needs nas_connect")
	}
	res, err := rs.d.NAS.WriteProbe(ctx)
	switch {
	case errors.Is(err, ErrNASRefused):
		return failf("NAS refused a test file under nas.path: give the backup user write rights on the share")
	case err != nil:
		return failf("test file under nas.path could not be written: check that the folder exists and the share has room")
	case res.Leftover != "":
		return warnf("test file %s was written but not deleted: remove it from the NAS folder by hand", res.Leftover)
	}
	return passf("a test file can be written and deleted under nas.path")
}

// checkNASWoL is report only: nothing is woken.
func checkNASWoL(_ context.Context, rs *runState) Check {
	if !rs.nasConfigured() {
		return skipf(nasNotConfigured)
	}
	cfg, _ := rs.configUsable()
	w := cfg.NAS.WOL
	switch {
	case !w.Enabled:
		return Check{State: Info, Message: "wake-on-LAN is off: the NAS must be switched on at backup time, or turn it on in Settings"}
	case strings.TrimSpace(w.MAC) == "":
		return warnf("wake-on-LAN is on but the NAS MAC address is empty: enter the MAC in Settings, or the NAS cannot be woken")
	case strings.TrimSpace(w.Broadcast) == "":
		return warnf("wake-on-LAN is on but no broadcast address is set: enter it in Settings, or the NAS cannot be woken")
	}
	return passf("wake-on-LAN is on for MAC %s, broadcast %s (not tested: doctor never wakes the NAS)", w.MAC, w.Broadcast)
}

// checkNASShutdown is report only: nothing is shut down.
func checkNASShutdown(_ context.Context, rs *runState) Check {
	if !rs.nasConfigured() {
		return skipf(nasNotConfigured)
	}
	cfg, _ := rs.configUsable()
	switch {
	case !cfg.NAS.ShutdownAfterBackup:
		return Check{State: Info, Message: "shutdown after backup is off: the NAS stays on, or use its own timer"}
	case !cfg.NAS.WOL.Enabled:
		return warnf("shutdown after backup is on but wake-on-LAN is off: a NAS that is shut down cannot be woken, turn wake-on-LAN on or shutdown off")
	}
	return passf("shutdown after backup is on; the program shuts the NAS down only when it woke it (not tested here)")
}

// ---- first_upload ----

// destinationState is where one destination stands on the way to its first accepted backup (P177, P194): the
// first upload is done by hand with rclone, the next backup then stops at the destination check (TARGET block,
// SAFE-2), and `aam decide adopt_target` accepts it. `decide` needs that blocked row, so "blocked" is the moment
// the person can accept.
type destinationState int

const (
	destDone     destinationState = iota // a good backup exists since the baseline
	destAccepted                         // accepted (marker adopted), no good run yet
	destBlocked                          // the newest run stopped at the destination check: ready to accept
	destPending                          // nothing yet: the manual first upload is still to do
)

func (rs *runState) destinationState(ctx context.Context, db *store.DB, name string) (destinationState, error) {
	first, err := runner.FirstUploadState(ctx, db, name)
	if err != nil {
		return destPending, err
	}
	if !first {
		return destDone, nil
	}
	id, _, err := db.GetSetting(ctx, store.KeyAdoptedMarkerID(name))
	if err != nil {
		return destPending, err
	}
	if id != "" {
		return destAccepted, nil
	}
	last, err := db.NewestTerminal(ctx, "backup", name, "")
	if err != nil {
		return destPending, err
	}
	if last != nil && last.Status == string(status.Blocked) && last.StatusReason != nil && *last.StatusReason == "target" {
		return destBlocked, nil
	}
	return destPending, nil
}

// checkFirstUpload reports, per destination, whether a good backup exists yet. Every message is one line that
// names the next step and the exact command, kept under the 160 character limit of sanitize.
func checkFirstUpload(ctx context.Context, rs *runState) Check {
	cfg, _ := rs.configUsable()
	var names []string
	if cfg.Cloud.Bucket != "" {
		names = append(names, "cloud")
	}
	if cfg.NAS != nil {
		names = append(names, "nas")
	}
	if len(names) == 0 {
		return skipf("no destination configured")
	}
	db, err := rs.openDB(ctx)
	if err != nil {
		return skipf("cannot read the database")
	}
	var blocked, pending, accepted []string
	for _, n := range names {
		st, err := rs.destinationState(ctx, db, n)
		if err != nil {
			return skipf("cannot read the backup history from the database")
		}
		switch st {
		case destBlocked:
			blocked = append(blocked, n)
		case destPending:
			pending = append(pending, n)
		case destAccepted:
			accepted = append(accepted, n)
		}
	}
	if len(blocked)+len(pending)+len(accepted) == 0 {
		return passf("a good backup exists on every destination (%s)", strings.Join(names, ", "))
	}
	var parts []string
	for _, n := range blocked {
		parts = append(parts, n+": accept it with "+adoptCmd(n))
	}
	if len(pending) > 0 {
		cmd := adoptCmd(pending[0])
		for _, n := range pending[1:] {
			cmd += ", then --target " + n
		}
		who := strings.Join(pending, " and ")
		if len(pending) == 1 {
			parts = append(parts, who+" has no good backup: upload by hand, run a backup, then "+cmd)
		} else {
			parts = append(parts, who+" have no good backup: upload by hand, run a backup, then "+cmd)
		}
	}
	if len(accepted) > 0 {
		parts = append(parts, strings.Join(accepted, " and ")+" accepted, waiting for the first good run")
	}
	return warnf("%s", strings.Join(parts, "; "))
}

func adoptCmd(target string) string { return "aam decide adopt_target --target " + target }
