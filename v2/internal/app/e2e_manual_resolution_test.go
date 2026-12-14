package app

import (
	"aam/internal/secrets"
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/store"
	"aam/internal/testsupport"
)

// The owner's question: do the issues that need a person work after the person has acted? Each test raises the
// fault the real way, takes the human action through the real web handler (a session login and the form of the
// dashboard), lets the scheduler and the runner make the next backup, and then reads the result from the run row,
// the incident, the mails, the dashboard and the audit trail.

func TestManualAdoptNewEmptyDestination(t *testing.T) {
	w := newMR(t, mrOpts{})
	w.emptyDestination()
	w.night()
	if r := w.last("FY26-27"); r.Status != "BLOCKED" || sp(r.FaultCode) != "AAM-DST-09" {
		t.Fatalf("night 1 should block on DST-09: %s", w.dump())
	}
	if got := len(w.open("AAM-DST-09")); got != 1 {
		t.Fatalf("open DST-09 incidents = %d", got)
	}
	if len(w.mails("ACTION", "New empty destination")) != 1 {
		t.Fatalf("want one action mail: %v", w.subjects())
	}
	if h := w.headline(); !strings.Contains(h, "does not copy your new files") {
		t.Fatalf("headline before: %q", h)
	}
	if !w.hasButton("Use This Destination") {
		t.Fatalf("no Use This Destination button: %v", w.buttons())
	}

	r := w.press("Use This Destination", "nas")
	if r.code != 303 || !strings.Contains(r.loc, "done=adopt_target") {
		t.Fatalf("press = %d %s", r.code, r.loc)
	}
	w.night()
	run := w.last("FY26-27")
	if run.Status != "SUCCESS" || sp(run.Mode) != "SYNC" {
		t.Fatalf("night 2: %s", w.dump())
	}
	if len(w.open("AAM-DST-09")) != 0 || len(w.incidents("AAM-DST-09")) != 1 {
		t.Fatalf("incident should be closed: %+v", w.incidents("AAM-DST-09"))
	}
	if n := len(w.mails("RESOLVED", "New empty destination")); n != 1 {
		t.Fatalf("Fixed mails = %d; mails: %v", n, w.subjects())
	}
	if d := w.decision("adopt_target"); len(d) != 1 || d[0].State != "USED" {
		t.Fatalf("decision: %+v", d)
	}
	if h := w.headline(); !strings.Contains(h, "safe in 1 place") {
		t.Fatalf("headline after: %q", h)
	}
	if a := w.audited("decision"); len(a) != 1 || !strings.Contains(a[0].ActorName, mrPerson) {
		t.Fatalf("audit: %+v", a)
	}
}

// adopted checks what must hold after the person has adopted the destination and the next night has run: every
// pass of the night ended SUCCESS, the fault's incident is closed with one Fixed mail, the decision is used, the
// headline is good, and the audit trail names the person.
func (w *mr) wantAdopted(code, kind string) {
	w.t.Helper()
	for _, r := range w.backups() {
		if r.ID > w.lastBlockedID() && r.Status != "SUCCESS" {
			w.t.Fatalf("a pass after the decision did not succeed: %s", w.dump())
		}
	}
	if len(w.open(code)) != 0 || len(w.incidents(code)) != 1 {
		w.t.Fatalf("%s: incident should be closed: %+v", code, w.incidents(code))
	}
	if n := len(w.fixed()); n != 1 {
		w.t.Fatalf("Fixed mails = %d; mails: %v", n, w.subjects())
	}
	if d := w.decision(kind); len(d) != 1 || d[0].State != "USED" {
		w.t.Fatalf("decision: %+v", d)
	}
	if h := w.headline(); !strings.Contains(h, "safe in 1 place") {
		w.t.Fatalf("headline after: %q", h)
	}
	if a := w.audited("decision"); len(a) != 1 || !strings.Contains(a[0].ActorName, mrPerson) {
		w.t.Fatalf("audit: %+v", a)
	}
}

// lastBlockedID is the id of the newest BLOCKED backup row, or 0.
func (w *mr) lastBlockedID() int64 {
	var id int64
	for _, r := range w.backups() {
		if r.Status == "BLOCKED" {
			id = r.ID
		}
	}
	return id
}

func TestManualAdoptChangedMarker(t *testing.T) {
	w := newMR(t, mrOpts{})
	w.setMarker(mrNewMark) // the destination now carries another id: a different disk or bucket with a marker
	w.night()
	if r := w.last("FY26-27"); r.Status != "BLOCKED" || sp(r.FaultCode) != "AAM-DST-08" {
		t.Fatalf("night 1: %s", w.dump())
	}
	if len(w.mails("ACTION")) != 1 {
		t.Fatalf("action mails: %v", w.subjects())
	}
	if !w.hasButton("Use This Destination") {
		t.Fatalf("no button: %v", w.buttons())
	}
	w.press("Use This Destination", "nas")
	w.night()
	w.wantAdopted("AAM-DST-08", "adopt_target")
	if r := w.last("FY26-27"); sp(r.Mode) == "-" {
		t.Fatalf("no mode: %s", w.dump())
	}
}

// DST-10 (files without a marker) has no button: the person must call support (P283). The next backup stays
// blocked, and nothing is written to the destination.
func TestManualDestinationWithFilesNoButton(t *testing.T) {
	w := newMR(t, mrOpts{})
	w.emptyDestination()
	if err := os.WriteFile(w.filesFlag(), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.night()
	if r := w.last("FY26-27"); r.Status != "BLOCKED" || sp(r.FaultCode) != "AAM-DST-10" {
		t.Fatalf("night 1: %s", w.dump())
	}
	if w.hasButton("Use This Destination") {
		t.Fatalf("DST-10 must have no adopt button: %v", w.buttons())
	}
	w.night()
	if r := w.last("FY26-27"); r.Status != "BLOCKED" {
		t.Fatalf("night 2: %s", w.dump())
	}
	if _, err := os.Stat(w.markerPath()); err == nil {
		t.Fatal("a marker was written to a populated destination")
	}
}

// While the old year is still active (until the deadline on 30 April) one night is two passes. The first pass is blocked; the
// second pass of the same occurrence must not make the button stale.
func TestManualAdoptTwoPasses(t *testing.T) {
	start := time.Date(2026, 4, 10, 18, 0, 0, 0, buildinfo.IST())
	w := newMR(t, mrOpts{now: start, installed: start.AddDate(0, -1, 0)})
	w.emptyDestination()
	w.night()
	t.Logf("%s", w.dump())
	if !w.hasButton("Use This Destination") {
		t.Fatalf("no button after a two-pass night: %v\n%s", w.buttons(), w.dump())
	}
	w.press("Use This Destination", "nas")
	w.night()
	t.Logf("%s", w.dump())
	w.wantAdopted("AAM-DST-09", "adopt_target")
}

// failOldYear is the fault of the old year folder: the copy of FY25-26 fails every night, the new year is fine.
var failOldYear = testsupport.Rule{Cmd: "sync", ArgsContain: []string{"FY25-26"}, Exit: 1, Stderr: "Failed to sync: the old year cannot be copied"}

// heldRig starts on 28 April 2026 (the old year is active until 30 April), lets the old year fail every night, and
// runs night and maintenance until the final deadline (06:00 on 1 May) is gone and the maintenance has held the year.
func heldRig0(t *testing.T) *mr {
	t.Helper()
	start := time.Date(2026, 4, 28, 18, 0, 0, 0, buildinfo.IST())
	w := newMR(t, mrOpts{now: start, installed: start.AddDate(0, -2, 0)})
	w.rclone(failOldYear)
	for day := 0; day < 4; day++ {
		w.night()
		w.morning()
	}
	return w
}

func heldRig(t *testing.T) *mr {
	t.Helper()
	w := heldRig0(t)
	if got := w.setting("fy_state:nas:FY25-26"); got != "held" {
		t.Fatalf("fy_state = %q, want held: %s", got, w.dump())
	}
	if len(w.open("AAM-FY-01")) != 1 || len(w.mails("The final backup")) != 1 {
		t.Fatalf("the held year has no incident or mail: %s %v", w.dump(), w.subjects())
	}
	for _, label := range []string{"Try For 7 More Days", "Stop Backing Up This Folder (Keep The Backup)"} {
		if !w.hasButton(label) {
			t.Fatalf("no %q button: %v", label, w.buttons())
		}
	}
	return w
}

func TestManualExtendFinal(t *testing.T) {
	w := heldRig(t)
	before := len(w.backups())
	w.rclone() // the person has fixed the cause
	r := w.press("Try For 7 More Days", "nas")
	if r.code != 303 || !strings.Contains(r.loc, "done=extend_final") {
		t.Fatalf("press = %d %s", r.code, r.loc)
	}
	if got := w.setting("fy_state:nas:FY25-26"); got != "active" {
		t.Fatalf("fy_state after extend = %q", got)
	}
	if len(w.open("AAM-FY-01")) != 0 {
		t.Fatal("the final-backup incident is still open after the decision")
	}
	w.night()
	var pass store.Run
	for _, r := range w.backups()[before:] {
		if r.FY == "FY25-26" {
			pass = r
		}
	}
	if pass.Status != "SUCCESS" {
		t.Fatalf("the old year was not backed up after the extension: %s", w.dump())
	}
	if a := w.audited("decision"); len(a) != 1 || !strings.Contains(a[0].ActorName, mrPerson) {
		t.Fatalf("audit: %+v", a)
	}
	d := w.decision("extend_final")
	if len(d) != 1 || d[0].State != "USED" {
		t.Fatalf("decision: %+v", d)
	}
	// A decision closes the notice without a Fixed mail (only a good run does that), and the card is gone.
	if n := len(w.mails("Fixed", "final backup")); n != 0 {
		t.Fatalf("Fixed mails for the final backup = %d, want 0", n)
	}
	if w.hasButton("Try For 7 More Days") || w.hasButton("Stop Backing Up This Folder (Keep The Backup)") {
		t.Fatalf("the decision buttons are still there: %v", w.buttons())
	}
	if strings.Contains(w.page(), "The final backup of FY25-26 did not succeed") {
		t.Fatal("the final-backup card is still on the dashboard")
	}
}

// The person extends, but the cause is not fixed. The new deadline passes (7 days from the press), the year is held
// again, a new notice and mail come, and the buttons are back.
func TestManualExtendFinalExpiresAgain(t *testing.T) {
	w := heldRig(t)
	w.press("Try For 7 More Days", "nas")
	if got := w.setting("fy_state:nas:FY25-26"); got != "active" {
		t.Fatalf("fy_state after extend = %q", got)
	}
	for day := 0; day < 12 && w.setting("fy_state:nas:FY25-26") != "held"; day++ {
		w.night()
		w.morning()
	}
	if got := w.setting("fy_state:nas:FY25-26"); got != "held" {
		t.Fatalf("the year is not held again after the new deadline: %s", w.dump())
	}
	// One incident row per fault key: the closed notice is opened again, dated after the second deadline.
	if inc := w.open("AAM-FY-01"); len(inc) != 1 || !inc[0].OpenedAt.After(time.Date(2026, 5, 10, 6, 0, 0, 0, buildinfo.IST())) {
		t.Fatalf("FY-01 incidents = %+v", w.incidents("AAM-FY-01"))
	}
	if n := len(w.mails("The final backup")); n != 2 {
		t.Fatalf("final-backup mails = %d: %v", n, w.subjects())
	}
	if !w.hasButton("Try For 7 More Days") || !w.hasButton("Stop Backing Up This Folder (Keep The Backup)") {
		t.Fatalf("the buttons are not back: %v", w.buttons())
	}
}

// The person stops backing up the held year. The backup stays where it is: nothing is deleted or purged, no pass
// of that year runs again, no mail comes, and the new year goes on.
func TestManualRetireHeldFolder(t *testing.T) {
	w := heldRig(t)
	callsBefore := len(w.calls())
	mailsBefore := len(w.sink.Mails())
	r := w.press("Stop Backing Up This Folder (Keep The Backup)", "nas")
	if r.code != 303 || !strings.Contains(r.loc, "done=retire_folder") {
		t.Fatalf("press = %d %s", r.code, r.loc)
	}
	if got := w.setting("fy_state:nas:FY25-26"); got != "retired" {
		t.Fatalf("fy_state = %q, want retired", got)
	}
	if len(w.open("AAM-FY-01")) != 0 {
		t.Fatal("the final-backup notice is still open")
	}
	for i := 0; i < 3; i++ {
		w.night()
		w.morning()
	}
	for _, r := range w.backups() {
		if r.FY == "FY25-26" && r.ID > w.lastRetiredID() && r.Status != "RETIRED" {
			t.Fatalf("a pass of the retired year ran after the decision: %s", w.dump())
		}
	}
	if r := w.last("FY26-27"); r.Status != "SUCCESS" {
		t.Fatalf("the new year is not backed up: %s", w.dump())
	}
	if after := w.calls()[callsBefore:]; len(w.grep(after, "FY25-26")) != 0 {
		t.Fatalf("rclone touched the retired year: %v", w.grep(after, "FY25-26"))
	}
	for _, c := range w.calls()[callsBefore:] { // before the decision, a failed pass removes its own partial files
		for _, bad := range []string{"purge", "delete", "deletefile", "rmdir", "cleanup"} {
			if strings.HasPrefix(c, bad+" ") && strings.Contains(c, "FY25-26") {
				t.Fatalf("rclone was told to remove data of the retired year: %s", c)
			}
		}
	}
	if more := w.sink.Mails()[mailsBefore:]; len(more) > 0 {
		var alerts []string
		for _, m := range more {
			if !strings.Contains(m.Subject, "REPORT") { // the weekly report goes on as before
				alerts = append(alerts, m.Subject)
			}
		}
		if len(alerts) != 0 {
			t.Fatalf("alert mails after the retire decision: %v", alerts)
		}
	}
	if d := w.decision("retire_folder"); len(d) != 1 || d[0].State != "USED" {
		t.Fatalf("decision: %+v", d)
	}
	if a := w.audited("decision"); len(a) != 1 || !strings.Contains(a[0].ActorName, mrPerson) {
		t.Fatalf("audit: %+v", a)
	}
	if w.hasButton("Try For 7 More Days") {
		t.Fatal("the held-year card is still on the dashboard")
	}
}

// lastRetiredID is the id of the newest RETIRED row of the destination, or 0.
func (w *mr) lastRetiredID() int64 {
	var id int64
	for _, r := range w.backups() {
		if r.Status == "RETIRED" {
			id = r.ID
		}
	}
	return id
}

// grep keeps the lines that have the word.
func (w *mr) grep(lines []string, word string) []string {
	var out []string
	for _, l := range lines {
		if strings.Contains(l, word) {
			out = append(out, l)
		}
	}
	return out
}

// emptyOldYear makes the source folder of the old year empty while the destination holds its files: guard G1 blocks
// that pass (AAM-SRC-03).
func (w *mr) emptyOldYear(t *testing.T) {
	t.Helper()
	if err := os.Remove(filepath.Join(w.env.SourceDir, "FY25-26", "a.txt")); err != nil {
		t.Fatal(err)
	}
}

func g1Rig(t *testing.T) *mr {
	t.Helper()
	start := time.Date(2026, 4, 20, 18, 0, 0, 0, buildinfo.IST())
	w := newMR(t, mrOpts{now: start, installed: start.AddDate(0, -2, 0)})
	w.emptyOldYear(t)
	w.night()
	var blocked store.Run
	for _, r := range w.backups() {
		if r.FY == "FY25-26" && r.Status == "BLOCKED" {
			blocked = r
		}
	}
	if sp(blocked.FaultCode) != "AAM-SRC-03" {
		t.Fatalf("night 1: want the old year blocked on SRC-03: %s", w.dump())
	}
	if len(w.open("AAM-SRC-03")) != 1 || len(w.mails("ACTION")) != 1 {
		t.Fatalf("incident or mail missing: %v", w.subjects())
	}
	if !w.hasButton("Stop Backing Up This Folder (Keep The Backup)") {
		t.Fatalf("no retire button: %v", w.buttons())
	}
	return w
}

// G1 on the old year (P4): the person stops backing up the emptied folder. The old backup is kept.
func TestManualRetireFolderAfterG1(t *testing.T) {
	w := g1Rig(t)
	callsBefore := len(w.calls())
	r := w.press("Stop Backing Up This Folder (Keep The Backup)", "nas")
	if r.code != 303 || !strings.Contains(r.loc, "done=retire_folder") {
		t.Fatalf("press = %d %s", r.code, r.loc)
	}
	if got := w.setting("fy_state:nas:FY25-26"); got != "retired" {
		t.Fatalf("fy_state = %q", got)
	}
	if len(w.open("AAM-SRC-03")) != 0 {
		t.Fatal("SRC-03 is still open")
	}
	for i := 0; i < 2; i++ {
		w.night()
	}
	for _, r := range w.backups() {
		if r.FY == "FY25-26" && r.ID > w.lastRetiredID() {
			t.Fatalf("the retired year had a pass after the decision: %s", w.dump())
		}
	}
	if r := w.last("FY26-27"); r.Status != "SUCCESS" {
		t.Fatalf("the new year is not backed up: %s", w.dump())
	}
	after := w.calls()[callsBefore:]
	if got := w.grep(after, "FY25-26"); len(got) != 0 {
		t.Fatalf("rclone touched the retired year: %v", got)
	}
	if d := w.decision("retire_folder"); len(d) != 1 || d[0].State != "USED" {
		t.Fatalf("decision: %+v", d)
	}
	if a := w.audited("decision"); len(a) != 1 || !strings.Contains(a[0].ActorName, mrPerson) {
		t.Fatalf("audit: %+v", a)
	}
	if w.hasButton("Stop Backing Up This Folder (Keep The Backup)") {
		t.Fatal("the card is still on the dashboard")
	}
	t.Logf("subjects: %v", w.subjects())
}

// G1 on the old year: the person puts the files back instead. The next backup closes the notice and sends Fixed.
func TestManualSourceFilesBackAfterG1(t *testing.T) {
	w := g1Rig(t)
	if err := os.WriteFile(filepath.Join(w.env.SourceDir, "FY25-26", "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.night()
	if r := w.last("FY25-26"); r.Status != "SUCCESS" {
		t.Fatalf("the old year was not backed up: %s", w.dump())
	}
	if len(w.open("AAM-SRC-03")) != 0 || len(w.fixed()) != 1 {
		t.Fatalf("notice open or no Fixed mail: %v", w.subjects())
	}
}

// nasNightFails runs the night with the NAS off and waits for the retry after it, so the notice is raised and mailed.
func nasNightFails(t *testing.T, w *mr, code string) {
	t.Helper()
	w.night()
	for i := 0; i < 6 && (len(w.open(code)) == 0 || len(w.mails("ACTION")) == 0); i++ {
		w.advance(30 * time.Minute) // the retry of the night
		w.idle()
	}
	if len(w.open(code)) != 1 {
		t.Fatalf("no open %s notice: %s", code, w.dump())
	}
}

// The NAS is off. The person switches it on and presses Run Backup Now: the backup succeeds, the notice closes and
// Fixed is mailed (NAS-01: the wake-up packet is off; NAS-02: the packet is sent and the NAS does not answer).
func TestManualNASOffThenRunBackupNow(t *testing.T) {
	for _, c := range []struct {
		name string
		wol  bool
		code string
	}{
		{"NAS-01 no wake-up packet", false, "AAM-NAS-01"},
		{"NAS-02 did not start", true, "AAM-NAS-02"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newMR(t, mrOpts{wol: c.wol})
			w.nas.set(false, false)
			nasNightFails(t, w, c.code)
			if len(w.mails("ACTION")) != 1 {
				t.Fatalf("action mails: %v", w.subjects())
			}
			if h := w.headline(); !strings.Contains(h, "does not copy your new files") {
				t.Fatalf("headline before: %q", h)
			}
			w.nas.set(true, true) // the person turns the NAS on
			r := w.press("Run Backup Now", "nas")
			if r.code != 303 || !strings.Contains(r.loc, "done=run_now") {
				t.Fatalf("press = %d %s", r.code, r.loc)
			}
			w.idle()
			run := w.last("FY26-27")
			if run.Status != "SUCCESS" || run.Trigger != "manual" {
				t.Fatalf("the manual backup: %s", w.dump())
			}
			if len(w.open(c.code)) != 0 {
				t.Fatal("the notice is still open")
			}
			if n := len(w.fixed()); n != 1 {
				t.Fatalf("Fixed mails = %d: %v", n, w.subjects())
			}
			if h := w.headline(); !strings.Contains(h, "safe in 1 place") {
				t.Fatalf("headline after: %q", h)
			}
			if a := w.audited("run.backup"); len(a) != 1 || !strings.Contains(a[0].ActorName, mrPerson) {
				t.Fatalf("audit: %+v", a)
			}
		})
	}
}

// banner is the mail banner code on the dashboard setting, or "".
func (w *mr) banner() string {
	raw := w.setting("mail_banner")
	switch {
	case strings.Contains(raw, "AAM-MAIL-01"):
		return "AAM-MAIL-01"
	case strings.Contains(raw, "AAM-MAIL-02"):
		return "AAM-MAIL-02"
	}
	return ""
}

// The email does not work, so the alert about a real fault cannot be sent and the dashboard shows a banner. The
// person fixes the cause and presses Send Test Email: the test passes and the banner goes away.
func TestManualMailBannerThenTestEmail(t *testing.T) {
	for _, c := range []struct {
		name   string
		code   string
		text   string
		break_ func(w *mr)
		fix    func(w *mr)
	}{
		{
			name: "MAIL-01 wrong password, new password saved in Settings", code: "AAM-MAIL-01", text: "did not accept the user name or password",
			break_: func(w *mr) {
				if _, err := w.env.Secrets.Set(secrets.NameSMTPPassword, []byte("an old password")); err != nil {
					t.Fatal(err)
				}
			},
			fix: func(w *mr) {
				r := w.post("/settings/secret", url.Values{"name": {secrets.NameSMTPPassword}, "value": {c20cSMTPPass}})
				if r.code != 200 {
					t.Fatalf("save password = %d: %.300s", r.code, r.body)
				}
			},
		},
		{
			name: "MAIL-02 the email server cannot be reached, then it can", code: "AAM-MAIL-02", text: "could not send email",
			break_: func(w *mr) { w.sink.FailNext(1000, 0, "") }, // every mail attempt fails
			fix:    func(w *mr) { w.sink.ClearFails() },          // the server is back
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newMR(t, mrOpts{wol: true})
			c.break_(w)
			w.nas.set(false, false) // a real fault, so that an alert mail is tried
			w.night()
			for i := 0; i < 6 && w.banner() == ""; i++ {
				w.advance(30 * time.Minute)
				w.idle()
			}
			if w.banner() != c.code {
				t.Fatalf("banner = %q, want %s; mails %v", w.banner(), c.code, w.subjects())
			}
			if !strings.Contains(w.page(), c.text) {
				t.Fatalf("the dashboard does not show the banner (%q)", c.text)
			}
			c.fix(w)
			r := w.post("/settings/testmail", url.Values{})
			if r.code != 200 || !strings.Contains(r.body, "Passed") {
				t.Fatalf("Send Test Email = %d: %s", r.code, mrText(r.body))
			}
			if got := w.banner(); got != "" {
				t.Fatalf("the banner %s is still set after a passed test email", got)
			}
			if strings.Contains(w.page(), c.text) {
				t.Fatal("the banner is still on the dashboard")
			}
			if a := w.audited("test.mail"); len(a) != 1 || !strings.Contains(a[0].ActorName, mrPerson) {
				t.Fatalf("audit: %+v", a)
			}
		})
	}
}

// The NAS password was changed on the NAS. The backup cannot log in (NAS-03). The person types the new password in
// Settings (Save NAS Password); the next backup logs in, succeeds, closes the notice and sends Fixed.
func TestManualNASPasswordSaved(t *testing.T) {
	w := newMR(t, mrOpts{})
	w.changeNASPassword("The-New-NAS-Password-1")
	w.night()
	if r := w.last("FY26-27"); r.Status != "FAILED" || sp(r.FaultCode) != "AAM-NAS-03" {
		t.Fatalf("night 1: %s", w.dump())
	}
	if len(w.open("AAM-NAS-03")) != 1 || len(w.mails("ACTION")) != 1 {
		t.Fatalf("notice or mail missing: %v", w.subjects())
	}
	// A wrong try first: the person types the old password again. The save is accepted (AAM Backup cannot know), and
	// the next backup fails the same way, with no second mail.
	r := w.post("/settings/secret", url.Values{"name": {secrets.NameNASPassword}, "value": {"still-the-old-one"}})
	if r.code != 200 {
		t.Fatalf("save = %d", r.code)
	}
	w.night()
	if r := w.last("FY26-27"); r.Status != "FAILED" || sp(r.FaultCode) != "AAM-NAS-03" {
		t.Fatalf("night 2: %s", w.dump())
	}
	if len(w.mails("ACTION")) != 1 {
		t.Fatalf("a second alert mail for the same fault: %v", w.subjects())
	}
	// The right one.
	r = w.post("/settings/secret", url.Values{"name": {secrets.NameNASPassword}, "value": {"The-New-NAS-Password-1"}})
	if r.code != 200 {
		t.Fatalf("save = %d", r.code)
	}
	w.night()
	if r := w.last("FY26-27"); r.Status != "SUCCESS" {
		t.Fatalf("night 3: %s", w.dump())
	}
	if len(w.open("AAM-NAS-03")) != 0 || len(w.fixed()) != 1 {
		t.Fatalf("notice open or no Fixed mail: %v", w.subjects())
	}
	w.wantSafe()
	if a := w.audited("secret.set"); len(a) != 2 || !strings.Contains(a[0].ActorName, mrPerson) {
		t.Fatalf("audit: %+v", a)
	}
}

// wantSafe checks the dashboard after a fault is fixed: "Your files are safe in 1 place" and nothing open. The rig
// has no Windows snapshots, so from the third night on AAM-SNP-01 is open and the headline says there is a problem;
// that notice is not what the tests are about. With it open, nothing else may be open.
func (w *mr) wantSafe() {
	w.t.Helper()
	all, err := w.env.DB.OpenIncidents(context.Background(), nil)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, i := range all {
		if i.FaultCode != "AAM-SNP-01" {
			w.t.Fatalf("an incident is still open: %s", i.Key)
		}
	}
	h := w.headline()
	if len(all) == 0 && !strings.Contains(h, "safe in 1 place") {
		w.t.Fatalf("headline: %q", h)
	}
}

// The Close button only hides an item. The problem is not solved, so the item comes back after the next backup that
// finds it again, and after 24 hours at the latest when no backup runs. When the cause went away meanwhile, the next
// backup closes the notice and sends Fixed.
func TestManualCloseButton(t *testing.T) {
	const code = "AAM-NAS-02"
	shown := func(w *mr) bool { return strings.Contains(w.page(), "Fault Code "+code) }
	closeIt := func(t *testing.T, w *mr) {
		t.Helper()
		if r := w.press("Close", ""); r.code != 303 {
			t.Fatalf("Close = %d", r.code)
		}
		if shown(w) {
			t.Fatal("the item is still on the dashboard after Close")
		}
		if a := w.audited("notice.close"); len(a) == 0 || !strings.Contains(a[len(a)-1].ActorName, mrPerson) {
			t.Fatalf("audit of Close: %+v", a)
		}
		if len(w.open(code)) != 1 {
			t.Fatal("Close must not close the incident: nothing was solved")
		}
	}
	rig := func(t *testing.T) *mr {
		t.Helper()
		w := newMR(t, mrOpts{wol: true})
		w.nas.set(false, false)
		nasNightFails(t, w, code)
		if !shown(w) {
			t.Fatal("the item is not on the dashboard before Close")
		}
		return w
	}
	t.Run("the problem is still there after the next backup", func(t *testing.T) {
		w := rig(t)
		closeIt(t, w)
		w.night()
		for i := 0; i < 4; i++ {
			w.advance(30 * time.Minute)
			w.idle()
		}
		if !shown(w) {
			t.Fatalf("the item did not come back after a backup found the problem again: %s", w.dump())
		}
		if len(w.mails("ACTION")) != 1 {
			t.Fatalf("a second alert mail: %v", w.subjects())
		}
	})
	t.Run("no backup runs, 24 hours pass", func(t *testing.T) {
		w := rig(t)
		closeIt(t, w)
		w.advance(23 * time.Hour)
		if shown(w) {
			t.Fatal("the item came back after 23 hours with no backup")
		}
		w.advance(2 * time.Hour)
		if !shown(w) {
			t.Fatal("the item did not come back after 24 hours")
		}
	})
	t.Run("the NAS is on again at the next backup", func(t *testing.T) {
		w := rig(t)
		closeIt(t, w)
		w.nas.set(true, true)
		w.night()
		if r := w.last("FY26-27"); r.Status != "SUCCESS" {
			t.Fatalf("night: %s", w.dump())
		}
		if len(w.open(code)) != 0 || len(w.fixed()) != 1 || shown(w) {
			t.Fatalf("open=%d fixed=%d shown=%v: %v", len(w.open(code)), len(w.fixed()), shown(w), w.subjects())
		}
	})
}

// DEL-01: very many files left the backup in one night. There is no button and no decision: the files are gone from
// the copy and the notice is information. The person may Close it. The next night closes it and sends one Fixed.
func TestManualLargeDeletionNotice(t *testing.T) {
	var log []map[string]any
	for i := 0; i < 700; i++ {
		log = append(log, map[string]any{"time": "2026-11-28T18:00:01+05:30", "level": "info", "msg": "Moved into backup dir",
			"object": fmt.Sprintf("Accounts/old%03d.txt", i)})
	}
	log = append(log, map[string]any{"time": "2026-11-28T18:00:02+05:30", "level": "notice", "msg": "Transferred",
		"stats": map[string]any{"bytes": 0, "transfers": 0, "errors": 0, "deletes": 700}})
	w := newMR(t, mrOpts{})
	w.rclone(testsupport.Rule{Cmd: "sync", ArgsContain: []string{"FY26-27"}, Times: 1, Exit: 0, Log: log})
	w.night()
	w.idle()
	if r := w.last("FY26-27"); r.Status != "SUCCESS" {
		t.Fatalf("night 1: %s", w.dump())
	}
	if len(w.open("AAM-DEL-01")) != 1 || len(w.mails("CRITICAL")) != 1 {
		t.Fatalf("notice or mail missing: %v\n%s", w.subjects(), w.dump())
	}
	for _, b := range w.buttons() {
		if strings.Contains(b, "Use") || strings.Contains(b, "Allow") || strings.Contains(b, "Approve") || strings.Contains(b, "Retire") {
			t.Fatalf("a decision button on a deletion notice: %q (nothing to decide)", b)
		}
	}
	if !strings.Contains(w.page(), "Fault Code AAM-DEL-01") {
		t.Fatal("the notice is not on the dashboard")
	}
	if r := w.press("Close", ""); r.code != 303 || strings.Contains(w.page(), "Fault Code AAM-DEL-01") {
		t.Fatalf("Close = %d, the notice is still shown", r.code)
	}
	w.night()
	if r := w.last("FY26-27"); r.Status != "SUCCESS" {
		t.Fatalf("night 2: %s", w.dump())
	}
	if len(w.open("AAM-DEL-01")) != 0 || len(w.fixed()) != 1 {
		t.Fatalf("notice open or Fixed mail missing: %v", w.subjects())
	}
}

// DST-14: the NAS is off and its backups fail. The person turns the NAS off in Settings (schedule Off). The open
// problem of the NAS stays open until the person presses Close These Problems; then it is closed, no Fixed mail is
// sent (nothing was fixed), and the NAS shows as off.
func TestManualTurnDestinationOffThenCloseProblems(t *testing.T) {
	w := newMR(t, mrOpts{wol: true})
	w.nas.set(false, false)
	nasNightFails(t, w, "AAM-NAS-02")
	r := w.post("/settings", url.Values{"nas.schedule.kind": {"off"}})
	if r.code != 303 && r.code != 200 {
		t.Fatalf("save settings = %d: %s", r.code, mrText(r.body))
	}
	if got := w.a.Config().NAS.Schedule; got != "off" {
		t.Fatalf("schedule after the save = %q (answer %d %s)", got, r.code, r.loc)
	}
	w.advance(2 * time.Minute)
	w.a.Sched.Tick(context.Background())
	if !w.hasButton("Close These Problems") {
		t.Fatalf("no Close These Problems button; buttons %v\n%s", w.buttons(), mrText(w.page()))
	}
	if len(w.open("AAM-NAS-02")) != 1 {
		t.Fatal("the problem was closed before the person approved")
	}
	r = w.press("Close These Problems", "nas")
	if r.code != 303 {
		t.Fatalf("press = %d", r.code)
	}
	w.idle()
	if len(w.open("AAM-NAS-02")) != 0 || len(w.fixed()) != 0 {
		t.Fatalf("open=%d, Fixed mails=%v", len(w.open("AAM-NAS-02")), w.subjects())
	}
	if d := w.decision("close_off_faults"); len(d) != 1 || d[0].State != "USED" {
		t.Fatalf("decision: %+v", d)
	}
	if a := w.audited("decision"); len(a) != 1 || !strings.Contains(a[0].ActorName, mrPerson) {
		t.Fatalf("audit: %+v", a)
	}
	if w.hasButton("Close These Problems") || strings.Contains(w.page(), "AAM-NAS-02") {
		t.Fatal("the notice or button is still on the dashboard")
	}
}

// SRC-01: the source drive is not there (a mapped drive that dropped). The person connects it again. The next backup
// succeeds, the notice closes and Fixed is mailed. No button is needed.
func TestManualSourceReconnected(t *testing.T) {
	w := newMR(t, mrOpts{})
	src := w.env.SourceDir
	away := src + "_away"
	if err := os.Rename(src, away); err != nil {
		t.Fatal(err)
	}
	w.night()
	for i := 0; i < 6 && len(w.mails("ACTION", "CRITICAL")) == 0; i++ {
		w.advance(30 * time.Minute)
		w.idle()
	}
	if r := w.last("FY26-27"); r.Status != "FAILED" || sp(r.FaultCode) != "AAM-SRC-01" || len(w.open("AAM-SRC-01")) != 1 {
		t.Fatalf("night with no source: %s", w.dump())
	}
	if err := os.Rename(away, src); err != nil {
		t.Fatal(err)
	}
	w.night()
	if r := w.last("FY26-27"); r.Status != "SUCCESS" {
		t.Fatalf("night after the reconnect: %s", w.dump())
	}
	if len(w.open("AAM-SRC-01")) != 0 || len(w.fixed()) != 1 {
		t.Fatalf("notice open or no Fixed mail: %v", w.subjects())
	}
	w.wantSafe()
}
