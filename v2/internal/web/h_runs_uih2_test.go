package web

// UI-H2 (UI flow findings 2026-12-04): every weekly_audit run page showed "AAM could not read the details of this run.", because core/audit
// wrote "killed":"" (a string, as 03 s3.6 says) and the page decoded killed as a bool. The page now reads the
// string (and the old bool), and shows the safety audit block: verdict, counts and the first files of diff.txt
// (AAM-AUD-01 tells the owner "the list of files is on the dashboard").

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/status"
)

// uih2TrialRow5 is detail_json of run 5 (weekly_audit nas, AUDIT_FAILED) as the trial install wrote it on
// 2026-12-04 (copy of aam.db in the UI flow evidence), byte for byte.
const uih2TrialRow5 = `{"actor":"web:admin","clock":{"result":"OK","skew_s":1,"source":"google"},"audit":{"differences":8,"one_way":false,"pending":7,"verdict":"AUDIT_FAILED"},"exit_code":1,"killed":"","snapshot":{"from_drive":false,"id":"{9C345620-E0A3-4D01-A88C-4A4CCE4855E3}","read_path":"\\\\?\\AAMSNAP_9C345620-E0A3-4D01-A88C-4A4CCE4855E3\\v2trial_source"},"without_snapshot":false,"shutdown":{"attempted":false,"verified":false,"skipped":"shutdown_off","error":""}}`

func TestUIH2_AuditRunDetailReadable(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	env := e.env
	now := srvNow

	reason := ""
	addAudit := func(st status.Status, fault, detail, runDir string) int64 {
		id := hstAddRun(t, env, hstRun{Job: "weekly_audit", Target: "nas", Status: string(st), Reason: reason, Fault: fault,
			Sched: now.Add(-3 * time.Hour), Started: now.Add(-3 * time.Hour), Detail: detail})
		if runDir != "" {
			hstSQL(t, env, "UPDATE runs SET run_dir = ? WHERE id = ?", runDir, id)
		}
		return id
	}

	// The trial row with its run folder: diff.txt lists every file, '=' for the equal ones.
	dir := t.TempDir()
	var diff strings.Builder
	diff.WriteString("= same 1.xlsx\n")
	for i := 1; i <= 25; i++ {
		fmt.Fprintf(&diff, "+ Folder\\new %02d.xlsx\n= same %02d.doc\n", i, i)
	}
	diff.WriteString("- old only in backup.txt\n")
	if err := os.WriteFile(filepath.Join(dir, "diff.txt"), []byte(diff.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	trial := addAudit(status.AuditFailed, faults.CodeAUD01, uih2TrialRow5, dir)
	gone := addAudit(status.AuditFailed, faults.CodeAUD01, uih2TrialRow5, filepath.Join(t.TempDir(), "purged"))
	newForm := addAudit(status.Verified, "", strings.Replace(
		strings.Replace(uih2TrialRow5, `"killed":"",`, "", 1), `"differences":8,"one_way":false,"pending":7,"verdict":"AUDIT_FAILED"`,
		`"differences":0,"one_way":false,"pending":0,"verdict":"VERIFIED"`, 1), "")
	killedStr := addAudit(status.AuditIncomplete, faults.CodeAUD02, `{"exit_code":-1,"killed":"stall","audit":{"verdict":"AUDIT_INCOMPLETE","differences":0,"pending":0,"one_way":false,"note":"unparsable"}}`, "")
	killedBool := addAudit(status.AuditIncomplete, faults.CodeAUD02, `{"killed":true}`, "")
	reason = "fault"
	clockRefused := addAudit(status.Failed, faults.CodeCLK03, `{"audit":{"not_run":"clock_not_confirmed","reason":"clock_wrong","note":"Verify Now did not run: the server clock is not confirmed."}}`, "")

	get := func(id int64) string {
		t.Helper()
		path := fmt.Sprintf("/runs/%d", id)
		rec := hstGetAdmin(t, e, path)
		hstWantCode(t, rec, path, http.StatusOK)
		body := rec.Body.String()
		hstWantAbsent(t, body, "AAM Backup could not read the details of this backup.")
		return body
	}

	// A run that a User started names the User, never the Admin.
	reason = ""
	byUser := addAudit(status.Verified, "", `{"actor":"web:viewer","exit_code":0}`, "")
	t.Run("started_by_user", func(t *testing.T) {
		body := get(byUser)
		hstWantContains(t, body, "Started By", ">User<")
		hstWantAbsent(t, body, ">Admin</dd>", "web:viewer")
	})
	t.Run("trial_row_with_files", func(t *testing.T) {
		body := get(trial)
		hstWantContains(t, body, "Weekly Check", "AUDIT_FAILED", "Files That Are Different", ">8<", ">7<",
			"Folder\\new 01.xlsx (missing in the backup)", "Folder\\new 20.xlsx (missing in the backup)",
			"and 6 more", "Full list: "+filepath.Join(dir, "diff.txt"), "Stopped By Force", ">Admin<")
		hstWantAbsent(t, body, "new 21.xlsx", "same 01.doc", "old only in backup.txt")
	})
	t.Run("run_folder_purged", func(t *testing.T) {
		body := get(gone)
		hstWantContains(t, body, "Weekly Check", ">8<", "not on the main server now")
	})
	t.Run("new_form_no_killed", func(t *testing.T) {
		body := get(newForm)
		hstWantContains(t, body, "Weekly Check", "VERIFIED")
		hstWantAbsent(t, body, "Stopped By Force", "Full list")
	})
	t.Run("killed_reason", func(t *testing.T) {
		hstWantContains(t, get(killedStr), "Yes (stall)", "unparsable")
	})
	t.Run("killed_legacy_bool", func(t *testing.T) {
		body := get(killedBool)
		hstWantContains(t, body, "Stopped By Force")
		hstWantAbsent(t, body, "Weekly check results")
	})
	t.Run("clock_refusal", func(t *testing.T) {
		hstWantContains(t, get(clockRefused), "Weekly Check", "Not Run", "Verify Now did not run")
	})
}
