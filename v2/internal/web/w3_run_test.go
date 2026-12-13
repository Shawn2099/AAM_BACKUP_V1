package web

// W3: Backup details (For Support for the Admin only, Run Backup Now, help texts, files copied and deleted).

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/status"
)

func w3RunEnv(t *testing.T) *srvEnv {
	t.Helper()
	cfg, _ := hstConfig(t, "fy", true)
	return hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
}

func TestW3RunDetailForSupportAdminOnly(t *testing.T) {
	e := w3RunEnv(t)
	id := hstAddRun(t, e.env, hstRun{Status: string(status.Success), Started: srvNow.Add(-3 * time.Hour)})
	path := fmt.Sprintf("/runs/%d", id)
	user := hstGet(t, e, path).Body.String()
	admin := hstGetAdmin(t, e, path).Body.String()
	if strings.Contains(user, "For Support") || strings.Contains(user, "Boot ID") || strings.Contains(user, "Backup Record") {
		t.Error("a User must not see For Support")
	}
	for _, want := range []string{"For Support", "Boot ID", "Backup Record"} {
		if !strings.Contains(admin, want) {
			t.Errorf("the Admin lacks %q", want)
		}
	}
	if strings.Contains(admin, "All Details") {
		t.Error("the old title All Details is still shown")
	}
}

func TestW3RunDetailRunBackupNowOnFailed(t *testing.T) {
	e := w3RunEnv(t)
	failed := hstAddRun(t, e.env, hstRun{Target: "nas", Status: string(status.Failed), Reason: "fault", Fault: faults.CodeSRC02, Started: srvNow.Add(-5 * time.Hour)})
	good := hstAddRun(t, e.env, hstRun{Target: "nas", Status: string(status.Success), Started: srvNow.Add(-4 * time.Hour)})
	for _, who := range []srvSess{srvSessViewer, srvSessFresh} {
		get := func(path string) string {
			return e.do(t, srvReq{method: http.MethodGet, path: path, sess: who}).Body.String()
		}
		body := get(fmt.Sprintf("/runs/%d", failed))
		if !strings.Contains(body, `action="/trigger/backup"`) || !strings.Contains(body, `name="target" value="nas"`) || !strings.Contains(body, "Run Backup Now") {
			t.Error("a failed backup needs the Run Backup Now button for its destination")
		}
		if strings.Contains(get(fmt.Sprintf("/runs/%d", good)), `action="/trigger/backup"`) {
			t.Error("a good backup must not offer Run Backup Now")
		}
	}
}

func TestW3RunDetailHelpTexts(t *testing.T) {
	e := w3RunEnv(t)
	skipped := hstAddRun(t, e.env, hstRun{Status: string(status.SkippedFiles), Started: srvNow.Add(-6 * time.Hour),
		Detail: `{"locked_count":2,"locked_paths":["Ledger.xlsx","Cash.xls"]}`})
	diff := hstAddRun(t, e.env, hstRun{Status: string(status.CheckFailed), Reason: "differences", Started: srvNow.Add(-7 * time.Hour),
		Detail: `{"verify":{"Pass":false,"Reason":"differences","DiffTotal":3}}`})
	b := hstGet(t, e, fmt.Sprintf("/runs/%d", skipped)).Body.String()
	hstWantContains(t, b, "Some Files Were Skipped", "AAM Backup could not read these files", "Close the program that has these files open before you leave the office.", "AAM Backup copies them in the next backup. After 3 nights it sends an email.", "Ledger.xlsx", "Cash.xls")
	b = hstGet(t, e, fmt.Sprintf("/runs/%d", diff)).Body.String()
	hstWantContains(t, b, "What The Daily Check Found", "3 files are different.", "The next weekly check compares every file and copies the different files again.", "These files can be wrong in the backup.")
}

func TestW3RunDetailFilesCopiedAndDeleted(t *testing.T) {
	e := w3RunEnv(t)
	id := hstAddRun(t, e.env, hstRun{Status: string(status.Success), Started: srvNow.Add(-3 * time.Hour), Ended: srvNow.Add(-2 * time.Hour)})
	hstSQL(t, e.env, "UPDATE runs SET files_transferred = 12, bytes_transferred = 2048, files_deleted = 0 WHERE id = ?", id)
	b := hstGet(t, e, fmt.Sprintf("/runs/%d", id)).Body.String()
	hstWantContains(t, b, "Files Copied", "<dd>12 · ", "Files Deleted", "<dd>0</dd>", "· Took 1 h</dd>")
}
