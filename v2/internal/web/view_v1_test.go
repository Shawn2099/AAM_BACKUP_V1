package web

// V1 (2.1 plan, status page accuracy): #36 empty current year, #38 whole-drive rows, #45 incidents with no
// destination, #47 manual destination, #52 hidden whole-drive row. The table tests drive buildHeroFY with
// hand-made rows; the two handler tests go through the real /status route over the real store.

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/status"
	"aam/internal/store"
)

func v1Run(id int64, target, year, st, reason string, started time.Time) store.Run {
	r := store.Run{
		ID: id, Job: "backup", Target: target, FY: year, Status: st,
		StartedAt: &started, ScheduledFor: started, EnqueuedAt: started,
	}
	if reason != "" {
		r.StatusReason = &reason
	}
	return r
}

func v1Hero(mode, schedule string, runs []store.Run, incs []store.Incident) heroFYResult {
	cfg := fy.Config{Mode: mode, OverlapActivateOn: fy.MonthDay{Month: 12, Day: 31}, OldYearDeadline: fy.MonthDay{Month: 4, Day: 30}}
	return buildHeroFY(heroFYInput{
		HeroInput: HeroInput{
			Now:       vwNow,
			Targets:   []HeroTarget{{Name: "cloud", SourcePath: `D:\Data`, Schedule: schedule, MaxHours: 6}},
			Settings:  map[string]string{store.KeyBaselineSince("cloud"): buildinfo.TS(vwNow.Add(-60 * 24 * time.Hour))},
			Runs:      runs,
			Incidents: incs,
		},
		FY:          cfg,
		InstalledAt: vwNow.Add(-90 * 24 * time.Hour),
	})
}

func TestV1_HeroTable(t *testing.T) {
	ok := string(status.Success)
	good20 := vwNow.Add(-20 * time.Hour)
	srcIncident := store.Incident{Key: "k1", Class: "source", Kind: "ACTION", FaultCode: faults.CodeDST10, Job: "backup", OpenedAt: vwNow}
	stale := store.Incident{Key: "k2", Class: "stale", Kind: "ACTION", Target: "cloud", Job: "backup", OpenedAt: vwNow}
	yearless := store.Incident{Key: "k3", Class: "blocked", Kind: "ACTION", FaultCode: faults.CodeDST10, Target: "cloud", Job: "backup", OpenedAt: vwNow}

	tests := []struct {
		name        string
		mode        string
		schedule    string
		runs        []store.Run
		incs        []store.Incident
		wantOverall string
		wantRows    []string // "label|colour"
		wantText    string   // substring of the text of some row
	}{
		{
			name: "36 empty current year is amber", mode: fy.ModeFY, schedule: "daily 18:00",
			runs:        []store.Run{v1Run(1, "cloud", vwFY, ok, "nothing_to_do", good20)},
			wantOverall: overallAmber, wantRows: []string{vwFYLabel + "|amber"},
			wantText: "Nothing to back up yet. The folder FY26-27 is empty",
		},
		{
			name: "36 a normal good year stays green", mode: fy.ModeFY, schedule: "daily 18:00",
			runs:        []store.Run{v1Run(1, "cloud", vwFY, ok, "", good20)},
			wantOverall: overallAllGreen, wantRows: []string{vwFYLabel + "|green"},
		},
		{
			name: "38 whole drive has no this-year row", mode: fy.ModeWholeDrive, schedule: "daily 18:00",
			runs:        []store.Run{v1Run(1, "cloud", "", ok, "", good20)},
			wantOverall: overallAllGreen, wantRows: []string{`Whole drive (D:\Data)|green`},
		},
		{
			name: "98 whole drive, empty source and destination is amber", mode: fy.ModeWholeDrive, schedule: "daily 18:00",
			runs:        []store.Run{v1Run(1, "cloud", "", ok, "nothing_to_do", good20)},
			wantOverall: overallAmber, wantRows: []string{`Whole drive (D:\Data)|amber`},
			wantText: "Nothing to back up yet. The source folder is empty",
		},
		{
			name: "52 year-less incident is shown as a row, not hidden", mode: fy.ModeFY, schedule: "daily 18:00",
			runs:        []store.Run{v1Run(1, "cloud", vwFY, ok, "", good20)},
			incs:        []store.Incident{yearless},
			wantOverall: overallRed, wantRows: []string{vwFYLabel + "|green", "Open problem|red"},
		},
		{
			name: "52 hidden whole-drive row is left out of the answer", mode: fy.ModeFY, schedule: "daily 18:00",
			runs: []store.Run{
				v1Run(1, "cloud", vwFY, ok, "", good20),
				v1Run(2, "cloud", "FY25-26", string(status.Failed), "", vwNow.Add(-30*24*time.Hour)),
			},
			wantOverall: overallAllGreen, wantRows: []string{vwFYLabel + "|green"},
		},
		{
			name: "45 incident with no destination is a row", mode: fy.ModeFY, schedule: "daily 18:00",
			runs:        []store.Run{v1Run(1, "cloud", vwFY, ok, "", good20)},
			incs:        []store.Incident{srcIncident},
			wantOverall: overallRed, wantRows: []string{vwFYLabel + "|green", "Open problem|red"},
		},
		{
			name: "45 a stale incident is matched by the year row, no extra row", mode: fy.ModeFY, schedule: "daily 18:00",
			runs:        []store.Run{v1Run(1, "cloud", vwFY, ok, "", good20)},
			incs:        []store.Incident{stale},
			wantOverall: overallRed, wantRows: []string{vwFYLabel + "|red"},
		},
		{
			name: "47 manual, good run 20 h ago, not red", mode: fy.ModeFY, schedule: "manual",
			runs:        []store.Run{v1Run(1, "cloud", vwFY, ok, "", good20)},
			wantOverall: overallAllGreen, wantRows: []string{vwFYLabel + "|green"},
		},
		{
			name: "47 manual, run 10 days ago, amber reminder", mode: fy.ModeFY, schedule: "manual",
			runs:        []store.Run{v1Run(1, "cloud", vwFY, ok, "", vwNow.Add(-10*24*time.Hour))},
			wantOverall: overallAmber, wantRows: []string{vwFYLabel + "|amber"},
		},
		{
			name: "47 scheduled, run 20 h ago with a 6 h budget is still overdue-free", mode: fy.ModeFY, schedule: "daily 18:00",
			runs:        []store.Run{v1Run(1, "cloud", vwFY, ok, "", vwNow.Add(-40*time.Hour))},
			wantOverall: overallRed, wantRows: []string{vwFYLabel + "|red"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := v1Hero(tc.mode, tc.schedule, tc.runs, tc.incs)
			if h.Overall != tc.wantOverall {
				t.Errorf("overall = %q, want %q", h.Overall, tc.wantOverall)
			}
			var got []string
			for _, r := range h.Rows {
				got = append(got, r.Label+"|"+string(r.Colour))
			}
			if strings.Join(got, ";") != strings.Join(tc.wantRows, ";") {
				t.Errorf("rows = %v, want %v", got, tc.wantRows)
			}
			if tc.wantText != "" {
				found := false
				for _, r := range h.Rows {
					found = found || strings.Contains(r.Text, tc.wantText)
				}
				if !found {
					t.Errorf("no row text contains %q: %+v", tc.wantText, h.Rows)
				}
			}
		})
	}
}

func TestV1_EmptyCurrentYear(t *testing.T) {
	for _, tc := range []struct {
		s      status.Status
		reason string
		want   bool
	}{
		{status.Success, "nothing_to_do", true},
		{status.Success, "", false},
		{status.Success, "no_changes", false},
		{status.Failed, "nothing_to_do", false},
	} {
		if got := status.EmptyCurrentYear(tc.s, tc.reason); got != tc.want {
			t.Errorf("EmptyCurrentYear(%s,%q) = %v", tc.s, tc.reason, got)
		}
	}
}

// FY mode through the real handler: the answer and the rows agree for an empty current year (#36) and for
// an open problem with no destination (#45, #52).
func TestV1_StatusHandlerFYMode(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	hstAddRun(t, e.env, hstRun{Status: string(status.Success), Reason: "nothing_to_do", Started: srvNow.Add(-20 * time.Hour)})
	// On 15 January the next-year pass is active too; give it a normal good run so only the current year is empty.
	hstAddRun(t, e.env, hstRun{FY: "FY27-28", Status: string(status.Success), Started: srvNow.Add(-20 * time.Hour)})

	body := hstGet(t, e, "/status").Body.String()
	hstWantContains(t, body, "Yes, but something needs your attention. Read the rows below.", "Nothing to back up yet. The folder FY26-27 is empty")
	hstWantAbsent(t, body, "No. You must do something. Read the rows below.", "Yes. All backups are up to date.")

	attIncident(t, e.env, attInc("source", "ACTION", faults.CodeDST10, "", "", ""))
	body = hstGet(t, e, "/status").Body.String()
	hstWantContains(t, body, "No. You must do something. Read the rows below.", "Open problem")
}

// Whole-drive mode through the real handler: a good night reads green, with one row and no year row (#38).
func TestV1_StatusHandlerWholeDriveMode(t *testing.T) {
	cfg, _ := hstConfig(t, "whole_drive", false)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	id := hstAddRun(t, e.env, hstRun{Status: string(status.Success), Started: srvNow.Add(-20 * time.Hour)})
	hstSQL(t, e.env, `UPDATE runs SET fy = '' WHERE id = ?`, id)

	rec := hstGet(t, e, "/status")
	hstWantCode(t, rec, "/status", http.StatusOK)
	body := rec.Body.String()
	hstWantContains(t, body, "Yes. All backups are up to date.", "Whole drive (")
	hstWantAbsent(t, body, "No. You must do something. Read the rows below.", "(this year)", "Not backed up yet")
}

// #98, whole-drive mode through the real handler: an empty source with an empty destination (SUCCESS nothing_to_do,
// no year) is not protection. The whole-drive row is amber with a text that names no year.
func TestV1_StatusHandlerWholeDriveEmptySource(t *testing.T) {
	cfg, _ := hstConfig(t, "whole_drive", false)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	id := hstAddRun(t, e.env, hstRun{Status: string(status.Success), Reason: "nothing_to_do", Started: srvNow.Add(-20 * time.Hour)})
	hstSQL(t, e.env, `UPDATE runs SET fy = '' WHERE id = ?`, id)

	body := hstGet(t, e, "/status").Body.String()
	hstWantContains(t, body, "Yes, but something needs your attention. Read the rows below.", "Nothing to back up yet. The source folder is empty")
	hstWantAbsent(t, body, "Yes. All backups are up to date.", "the folder  is empty")
}

// #99, through the real handler: an open report-mail incident (#56: class mail, kind NONE, no destination, as the
// notifier stores it) is an amber "Open problem" row, not hidden.
func TestV1_StatusHandlerReportMailIncident(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	hstAddRun(t, e.env, hstRun{Status: string(status.Success), Started: srvNow.Add(-20 * time.Hour)})
	hstAddRun(t, e.env, hstRun{FY: "FY27-28", Status: string(status.Success), Started: srvNow.Add(-20 * time.Hour)})
	body := hstGet(t, e, "/status").Body.String()
	hstWantContains(t, body, "Yes. All backups are up to date.")

	inc := attInc("mail", string(faults.KindNone), faults.CodeMAIL02, "", "", "")
	inc.Job = "weekly_report"
	attIncident(t, e.env, inc)
	body = hstGet(t, e, "/status").Body.String()
	f, _ := faults.Lookup(faults.CodeMAIL02)
	hstWantContains(t, body, "Yes, but something needs your attention. Read the rows below.", "Open problem", f.Title)
	hstWantAbsent(t, body, "Yes. All backups are up to date.", "No. You must do something. Read the rows below.")
}
