//go:build livebox

package app

// Lane helpers for the 2.1 wave 1 behaviour (issue #102): what the status page must say next to the open
// incidents, the mails of a large-deletion notice and its RESOLVED, and the dev PC allowance for the missing
// shadow copy service. The oracles themselves are in package livebox (oracles_wave2.go).

import (
	"fmt"
	"strings"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/livebox"
	"aam/internal/store"
)

// lbDevIgnoreCodes are the incident codes left out of the mail rules and the status page oracle on a dev PC. A
// dev PC runs without administrator rights, so the shadow copy service is not there: every night is backed up
// "without a snapshot" and AAM-SNP-01 is raised on the third night (core/faults catalog). The trial box has the
// service and gets no allowance.
func (l *lbLane) ignoreCodes() []string {
	if l.conf.Dev {
		return []string{faults.CodeSNP01}
	}
	return nil
}

// statusVerdict judges the status page against the incidents that are open at the probe (#45, #52): with an
// open problem the hero is not green and a coloured row says so; with none the page is the healthy page. The
// open incidents are read from the database, so a day that an injected guard event or a fault changed is judged
// by what the product itself holds open.
func (l *lbLane) statusVerdict(code int, body string, rows, strips int) {
	open, err := l.env.DB.OpenIncidents(l.ctx, nil)
	if err != nil {
		l.harnessFail("open incidents: %v", err)
		return
	}
	ignored := l.ignoreCodes()
	colour, titles, dev := "", []string{}, 0
	for _, inc := range open {
		if inc.Kind != "ACTION" && inc.Kind != "WARNING" {
			continue
		}
		if containsLbCode(ignored, inc.FaultCode) {
			dev++
			continue
		}
		titles = append(titles, inc.FaultCode)
		if inc.Kind == "ACTION" {
			colour = "red"
		} else if colour == "" {
			colour = "amber"
		}
	}
	switch {
	case colour != "":
		l.add(livebox.CheckStatusProblemRow(body, colour, ""))
	case dev > 0:
		l.add(livebox.Check{ID: "GO-STAT-01", Verdict: livebox.Known, Expected: "healthy status page",
			Observed: fmt.Sprintf("dev PC: %d open AAM-SNP-01 incident(s) (no shadow copy service); page not judged", dev)})
	default:
		if l.conf.Mode == "whole_drive" {
			l.add(livebox.CheckStatusWholeDrive(code, body, strips))
		} else {
			l.add(livebox.CheckStatusPage(code, body, rows, strips))
		}
	}
}

func containsLbCode(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// injectMails plans the mails of a mass_delete guard event (-lb.inject day=mass_delete): the night after the
// files went, each destination mails one AAM-DEL-01 notice (ACTION). The notice is not a fault: the next good
// night closes it and sends one RESOLVED mail for it (P255(3), wave 1). Other guard kinds are not planned here.
func (l *lbLane) injectMails(pd *livebox.PlannedDay) {
	today := pd.Date.In(lbIST()).Format("2006-01-02")
	yesterday := pd.Date.In(lbIST()).AddDate(0, 0, -1).Format("2006-01-02")
	if l.conf.Inject[today] == "mass_delete" {
		pd.Mails = append(pd.Mails, livebox.PlannedMail{Kind: "ACTION", Code: faults.CodeDEL01, Audience: livebox.AudienceAlerts, Count: 2})
	}
	if l.conf.Inject[yesterday] == "mass_delete" {
		pd.Mails = append(pd.Mails, livebox.PlannedMail{Kind: "RESOLVED", Code: faults.CodeDEL01, Audience: livebox.AudienceAlerts, Count: 2})
	}
}

// deletionResolvedCheck is GO-MAIL-02: on the day after a mass_delete event, as many RESOLVED mails for AAM-DEL-01
// as there were notices the day before.
func (l *lbLane) deletionResolvedCheck() error {
	d := l.day.Date.Start()
	yesterday := d.AddDate(0, 0, -1)
	if l.conf.Inject[yesterday.In(lbIST()).Format("2006-01-02")] != "mass_delete" {
		return nil
	}
	notes, err := l.env.DB.NotificationsBetween(l.ctx, yesterday, d.Add(24*time.Hour))
	if err != nil {
		return err
	}
	var mails []livebox.SentMail
	for _, n := range notes {
		if n.Outcome != "SENT" || n.IncidentKey == nil {
			continue
		}
		inc, err := l.env.DB.GetIncident(l.ctx, *n.IncidentKey)
		if err != nil || inc == nil {
			continue
		}
		mails = append(mails, livebox.SentMail{Kind: n.Kind, Code: inc.FaultCode, Subject: n.Subject, At: n.CreatedAt, IncidentKey: *n.IncidentKey})
	}
	sentBefore := livebox.CountMails(mails, "ACTION", faults.CodeDEL01, yesterday, d)
	resolved := livebox.CountMails(mails, "RESOLVED", faults.CodeDEL01, d, d.Add(24*time.Hour))
	l.add(livebox.CheckDeletionNoticeResolved(l.dayKey, sentBefore, resolved))
	return nil
}

var _ = fy.PassOrderPrevious
var _ = strings.Contains
var _ = store.KeyInstalledAt
