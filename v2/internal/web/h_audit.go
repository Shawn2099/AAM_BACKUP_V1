package web

// GET /audit (P281, Stitch audit screen), Admin only: who did what and when, newest first, filtered by person
// and period, auditPageSize rows per page.

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"aam/internal/report"
	"aam/internal/store"
)

const auditPageSize = 25

type auditRow struct{ When, Person, Role, Action string }

type auditLink struct {
	Label, Href string
	Current     bool
}

type auditPage struct {
	layoutData
	People  []auditLink
	Periods []auditLink
	Rows    []auditRow
	Total   int
	Shown   int
	Prev    string
	Next    string
}

// auditPeriods are the period filters: query value, label, days (0 is all).
var auditPeriods = []struct {
	value, label string
	days         int
}{
	{"7", "Last 7 Days", 7},
	{"30", "Last 30 Days", 30},
	{"all", "All Time", 0},
}

func auditHref(person, period string, page int) string {
	q := url.Values{}
	if person != "" {
		q.Set("person", person)
	}
	if period != "7" {
		q.Set("period", period)
	}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	if len(q) == 0 {
		return "/audit"
	}
	return "/audit?" + q.Encode()
}

func auditHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	now := clockOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d.Store == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		fail := func(err error) {
			log.Error("audit_page", "err", err.Error())
			writeMessage(w, programErrorMessage())
		}
		users, err := d.Store.ListUsers(r.Context(), true)
		if err != nil {
			fail(err)
			return
		}
		var names []string
		for _, u := range users {
			if !slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, u.Name) }) {
				names = append(names, u.Name)
			}
		}

		q := r.URL.Query()
		person := q.Get("person")
		if !slices.Contains(names, person) {
			person = ""
		}
		period, days := "7", 7
		for _, p := range auditPeriods {
			if p.value == q.Get("period") {
				period, days = p.value, p.days
			}
		}
		filter := store.AuditFilter{Actor: person, Limit: auditPageSize}
		if days > 0 {
			filter.Since = now().Add(-time.Duration(days) * 24 * time.Hour)
		}
		total, err := d.Store.CountAudit(r.Context(), filter)
		if err != nil {
			fail(err)
			return
		}
		page, _ := strconv.Atoi(q.Get("page"))
		last := max(1, (total+auditPageSize-1)/auditPageSize)
		page = min(max(page, 1), last)
		filter.Offset = (page - 1) * auditPageSize
		events, err := d.Store.ListAudit(r.Context(), filter)
		if err != nil {
			fail(err)
			return
		}

		data := auditPage{layoutData: layoutFor(r.Context(), "Audit Trail"), Total: total, Shown: len(events)}
		data.People = append(data.People, auditLink{"All People", auditHref("", period, 1), person == ""})
		for _, n := range names {
			data.People = append(data.People, auditLink{n, auditHref(n, period, 1), person == n})
		}
		for _, p := range auditPeriods {
			data.Periods = append(data.Periods, auditLink{p.label, auditHref(person, p.value, 1), period == p.value})
		}
		for _, e := range events {
			role := ""
			switch e.ActorRole {
			case store.RoleAdmin:
				role = "Admin"
			case store.RoleUser:
				role = "User"
			}
			data.Rows = append(data.Rows, auditRow{formatIST(e.At), report.PersonName(e), role, auditActionText(e)})
		}
		if page > 1 {
			data.Prev = auditHref(person, period, page-1)
		}
		if page < last {
			data.Next = auditHref(person, period, page+1)
		}
		body, err := renderPage("audit", data)
		if err != nil {
			fail(err)
			return
		}
		writeHTMLPage(w, http.StatusOK, body)
	})
}

// auditActionText is the sentence of one audit row. A settings change names each field as the Settings page does
// ("NAS > Backup Schedule"), not by its key in the settings file.
func auditActionText(e store.AuditEvent) string {
	text := report.DescribeAction(e)
	if e.Action != "settings.save" {
		return text
	}
	var d struct {
		Keys []string `json:"keys"`
	}
	if json.Unmarshal([]byte(e.Detail), &d) != nil || len(d.Keys) == 0 {
		return text
	}
	names := make([]string, 0, len(d.Keys))
	for _, k := range d.Keys {
		name, _, _ := strings.Cut(settingsPageWords(k), " (") // a label ends in a hint in brackets: leave it out
		names = append(names, name)
	}
	return "Changed the settings: " + strings.Join(names, ", ")
}
