package web

// Every fault code, as the Problems page, a decision prompt and the run page show it: What Happened, Is Data At
// Risk and Steps are filled, nothing is a template left-over, an ISO date or a page the reader does not have.

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/store"
)

// ftStored is the variables that a raise site stores itself, in the form it stores them (maint, runner, watchdog,
// clockwatch, web_wiring). Everything else must come from the run row, the settings or the run history.
var ftStored = map[string]map[string]string{
	faults.CodeFY01:  {"deadline": "2026-04-30", "last_good": "2026-04-01T20:00:00+05:30"},
	faults.CodeFY04:  {"deadline": "2026-04-30", "last_good": "2026-04-01T20:00:00+05:30"},
	faults.CodeDST14: {"when": "1 Nov 2026", "faults": "NAS did not start"},
}

// ftUnknown is the variables that nothing in this fixture can know, with the reason. A card then uses the
// catalogue's plain words.
var ftUnknown = map[string]string{
	"skew": "stored by the clock watcher", "port": "stored by the web start", "version": "stored by the tool check",
	"period": "stored by the report job", "folder": "stored by the year-folder check",
	"folders": "stored by the year-folder check", "gb": "stored by the first-upload check",
	"missed": "stored by the missed-night check", "days": "stored by the snapshot and skipped-file notices",
	"faults": "stored by the switch-off notice", "when": "stored by the switch-off and restore notices",
	"deadline": "stored by the year steps",
}

var ftBad = regexp.MustCompile(`\{|\}|<no value>|\d{4}-\d\d-\d\d|%!`)

func TestEveryFaultTextIsFilledAndFitsTheRole(t *testing.T) {
	now := time.Date(2026, 11, 18, 4, 0, 0, 0, time.UTC)
	cfg := &config.Config{
		Source: config.Source{Mode: "fy", Path: `D:\Accounts`},
		Cloud:  config.Cloud{Bucket: "firm-bucket", Schedule: "daily 21:00"},
		NAS:    &config.NAS{Path: `\\officenas\backups`, Schedule: "daily 20:00", VersionsRetentionDays: 90},
		Rclone: config.Rclone{NoOutputMinutes: 30},
	}
	goodAt := now.Add(-48 * time.Hour)
	for _, f := range faults.All() {
		code := f.Code
		t.Run(code, func(t *testing.T) {
			dest, errs := int64(12), int64(3)
			bad := store.Run{
				ID: 2, Job: "backup", Target: "nas", FY: "FY26-27", Status: "FAILED", FaultCode: &code,
				ScheduledFor: now.Add(-time.Hour), DestFiles: &dest, Errors: &errs,
				DetailJSON: `{"free_bytes":2147483648,"locked_count":2,"locked_paths":["D:\\Accounts\\books.dat"],` +
					`"deletions":{"files":900,"limit":500,"folders":[{"Folder":"Invoices","Files":900}]},` +
					`"audit":{"differences":4},"verify":{"Fault":"AAM-CHK-01","Failing":4}}`,
			}
			runs := []store.Run{bad, {ID: 1, Job: "backup", Target: "nas", FY: "FY26-27", Status: "SUCCESS",
				ScheduledFor: goodAt, StartedAt: &goodAt}}
			detail := "{"
			for k, v := range ftStored[code] {
				detail += `"` + k + `":"` + v + `",`
			}
			detail = strings.TrimSuffix(detail, ",") + "}"
			inc := store.Incident{Class: "run_failed", Kind: "ACTION", FaultCode: code, Target: "nas", FY: "FY26-27",
				LastRunID: &bad.ID, DetailJSON: detail, OpenedAt: now.Add(-time.Hour)}
			in := PromptInput{Now: now, Incidents: []store.Incident{inc}, Runs: runs, Config: cfg,
				SourcePaths: map[string]string{"nas": cfg.Source.Path}}

			for _, name := range faults.Render(code, incidentVars(in, inc)).Missing {
				if ftUnknown[name] == "" {
					t.Errorf("variable %q is not filled", name)
				}
			}
			for _, role := range []string{roleAdmin, roleViewer} {
				card := ftDashCard(t, in)
				page := runPageOf(bad, runFactsFor{role: role, cfg: cfg, runs: runs})
				if page.Fault == nil {
					t.Fatal("the run page has no fault text")
				}
				for view, texts := range map[string][]string{
					"card": append([]string{card.Title, textForRole(role, card.What), card.Risk},
						stepsForCard(role, card.Steps, card.Buttons)...),
					"run": append([]string{page.Fault.Title, page.Fault.What, page.Fault.Risk}, page.Fault.Steps...),
				} {
					if len(texts) < 4 {
						t.Errorf("%s %s: no steps", role, view)
					}
					for i, s := range texts {
						if strings.TrimSpace(s) == "" {
							t.Errorf("%s %s: text %d is empty", role, view, i)
						}
						if ftBad.MatchString(s) {
							t.Errorf("%s %s: left-over in %q", role, view, s)
						}
						if role == roleViewer && ftAdminOnly(s) {
							t.Errorf("%s %s: sends a User to an Admin page: %q", role, view, s)
						}
					}
				}
				for _, s := range stepsForCard(role, card.Steps, card.Buttons) {
					for _, name := range decisionButtonTexts {
						if strings.Contains(s, `"`+name+`"`) && !strings.Contains(s, "Do not") &&
							!strings.Contains(" "+ftButtons(card.Buttons), name) {
							t.Errorf("%s card names a button that it does not have: %q", role, s)
						}
					}
				}
			}
		})
	}
}

func ftButtons(b []buttonView) string {
	var s []string
	for _, x := range b {
		s = append(s, x.Text)
	}
	return strings.Join(s, "|")
}

// ftAdminOnly reports a sentence that sends its reader to Settings, Users, Audit Trail or Restore.
func ftAdminOnly(s string) bool {
	s = strings.ReplaceAll(s, "Windows Settings", "")
	return strings.Contains(s, "Settings") || strings.Contains(s, "in the settings") ||
		strings.Contains(s, "Restore page") || strings.Contains(s, "Audit Trail")
}

// ftDashCard is the card the dashboard shows for the one open problem of in: the decision prompt's when the
// incident has one, else the problem card.
func ftDashCard(t *testing.T, in PromptInput) (card struct {
	Title, What, Risk string
	Steps             []string
	Buttons           []buttonView
}) {
	t.Helper()
	prompts := BuildPrompts(in)
	if len(prompts) > 0 {
		v := promptViews(prompts[:1])[0]
		card.Title, card.What, card.Risk, card.Steps, card.Buttons = v.Heading, v.What, v.Risk, v.Steps, v.Buttons
		return card
	}
	p := buildProblems(in, nil)
	if len(p) == 0 {
		t.Fatal("the dashboard has no card for the open problem")
	}
	card.Title, card.What, card.Risk, card.Steps = p[0].Title, p[0].What, p[0].Risk, p[0].Steps
	return card
}
