//go:build livebox

package livebox

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"aam/internal/core/faults"
	"aam/internal/notify"
	"aam/internal/store"
)

// SinkMail is one message the SMTP sink accepted: its Message-ID and the RCPT TO list. M5 joins it to
// notifications.message_id. A notification with no sink message is a violation (fail closed).
type SinkMail struct {
	MessageID string
	RcptTo    []string
}

// Window is a sim time span. M4 uses the outages of the lane.
type Window struct {
	Start, End time.Time
}

// MailRules are the lane facts the mail oracles need besides the database and the sink.
type MailRules struct {
	AlertRcpts    []string    // config alerts recipients (M5)
	ReportRcpts   []string    // config reports recipients (M5)
	InjectionDays []time.Time // scenario days with injected problems (M2)
	Outages       []Window    // outages whose catch-up window is checked by M4; none in S14 or A2R
	// IgnoreCodes are incident fault codes whose mails are left out of every rule: the dev PC has no shadow copy
	// service, so it raises AAM-SNP-01 on the third night, which is the environment and not the product (-lb.dev).
	IgnoreCodes []string
}

// m3ProblemLimit is the M3 limit: at most this many ACTION and WARNING mails per sim day.
const m3ProblemLimit = 4

// mailCache keeps incident rows for the keys seen while checking one day.
type mailCache struct {
	ctx context.Context
	db  *store.DB
	inc map[string]*store.Incident
}

func (c *mailCache) incident(key string) (*store.Incident, error) {
	if v, ok := c.inc[key]; ok {
		return v, nil
	}
	v, err := c.db.GetIncident(c.ctx, key)
	if err != nil {
		return nil, err
	}
	c.inc[key] = v
	return v, nil
}

// notificationCode is the fault code of a sent notification: the incident's code when keyed, "weekly" or
// "monthly" for a backup report, the matching planned code for a one-off mail (matched by its title), or "".
func notificationCode(n store.Notification, inc *store.Incident, plannedCodes []string) string {
	if n.IncidentKey != nil && inc != nil {
		return inc.FaultCode
	}
	if n.Kind == "REPORT" {
		switch {
		case strings.Contains(n.Subject, "Weekly backup report"):
			return "weekly"
		case strings.Contains(n.Subject, "Monthly backup report"):
			return "monthly"
		}
		return ""
	}
	for _, code := range plannedCodes {
		title := faults.Render(code, nil).Title
		if title != "" && strings.HasSuffix(n.Subject, " - "+title) {
			return code
		}
	}
	return ""
}

// minResendGap is GO-M1's floor between two sends of one key that has no reminder: the 12 h of the old
// notify.FailureRepeat, kept so a key closed and raised again the next night still passes.
const minResendGap = 12 * time.Hour

func isProblemKind(kind string) bool {
	return kind == "ACTION" || kind == "WARNING" || kind == "RESOLVED"
}

// MailChecks returns GO-MAIL-01 and GO-M1..M5 for one sim day. sink must hold the messages sent that day.
//   - GO-MAIL-01: the day's SENT mails per (kind, code) equal day.Mails. Entries with Code "" match any code
//     of their kind; their total must equal the planned total.
//   - GO-M1: a repeat for one incident key is not sent before notify.NextRepeatAt (or, when there is no
//     reminder, before minResendGap after the last send).
//   - GO-M2: no ACTION, WARNING, RESOLVED or critical mail on a healthy day (not an injection day, and the day
//     before was not one either).
//   - GO-M3: at most 4 ACTION and WARNING mails per day.
//   - GO-M4: after an outage, at most one ACTION or WARNING mail per (target, FY, class) in the 24 h window.
//   - GO-M5: reports go only to rules.ReportRcpts, alerts only to rules.AlertRcpts; every sent mail has a sink
//     message with the same Message-ID.
func MailChecks(ctx context.Context, db *store.DB, day PlannedDay, rules MailRules, sink []SinkMail) ([]Check, error) {
	dk := dayKeyIST(day.Date)
	dayStart := istMidnight(day.Date)
	dayEnd := dayStart.AddDate(0, 0, 1)
	cache := &mailCache{ctx: ctx, db: db, inc: map[string]*store.Incident{}}

	all, err := db.NotificationsBetween(ctx, time.Date(2000, 1, 1, 0, 0, 0, 0, dayStart.Location()), dayEnd)
	if err != nil {
		return nil, err
	}
	var sent []store.Notification
	for _, n := range all {
		if n.Outcome == "SENT" {
			if n.IncidentKey != nil && len(rules.IgnoreCodes) > 0 {
				if inc, ierr := cache.incident(*n.IncidentKey); ierr == nil && inc != nil && containsString(rules.IgnoreCodes, inc.FaultCode) {
					continue
				}
			}
			sent = append(sent, n)
		}
	}
	inDay := func(n store.Notification) bool {
		return !n.CreatedAt.Before(dayStart) && n.CreatedAt.Before(dayEnd)
	}
	var today []store.Notification
	for _, n := range sent {
		if inDay(n) {
			today = append(today, n)
		}
	}

	// Planned codes that are real fault codes (not report period names, not wildcards).
	var plannedCodes []string
	for _, p := range day.Mails {
		if p.Code != "" && p.Code != "weekly" && p.Code != "monthly" {
			plannedCodes = append(plannedCodes, p.Code)
		}
	}

	// Code and incident of every sent mail of the day.
	type sentMail struct {
		n    store.Notification
		code string
		inc  *store.Incident
	}
	var mails []sentMail
	for _, n := range today {
		var inc *store.Incident
		if n.IncidentKey != nil {
			if inc, err = cache.incident(*n.IncidentKey); err != nil {
				return nil, err
			}
		}
		mails = append(mails, sentMail{n: n, code: notificationCode(n, inc, plannedCodes), inc: inc})
	}

	// GO-MAIL-01.
	var m01 []string
	type kc struct{ kind, code string }
	explicit := map[kc]int{}
	wildcard := map[string]int{}
	for _, p := range day.Mails {
		if p.Code == "" {
			wildcard[p.Kind] += p.Count
		} else {
			explicit[kc{p.Kind, p.Code}] += p.Count
		}
	}
	actual := map[kc]int{}
	pool := map[string]int{}
	for _, m := range mails {
		actual[kc{m.n.Kind, m.code}]++
	}
	for k, want := range explicit {
		if got := actual[k]; got != want {
			m01 = append(m01, fmt.Sprintf("%s: %s %s sent %d, expected %d", dk, k.kind, k.code, got, want))
		}
	}
	for k, got := range actual {
		if _, ok := explicit[k]; !ok {
			pool[k.kind] += got
		}
	}
	kinds := map[string]bool{}
	for k := range wildcard {
		kinds[k] = true
	}
	for k := range pool {
		kinds[k] = true
	}
	var kindList []string
	for k := range kinds {
		kindList = append(kindList, k)
	}
	sort.Strings(kindList)
	for _, k := range kindList {
		if pool[k] != wildcard[k] {
			m01 = append(m01, fmt.Sprintf("%s: %s mails sent %d, expected %d", dk, k, pool[k], wildcard[k]))
		}
	}
	out := []Check{newOracleResult("GO-MAIL-01", dk, day.Mails, len(mails), m01)}

	// GO-M1: spacing per incident key against the notify ladder, for sends that happened today.
	perKey := map[string][]store.Notification{}
	for _, n := range sent {
		// RESOLVED closes the incident; it is not a repeat on the ladder.
		if n.IncidentKey != nil && n.Kind != "RESOLVED" {
			perKey[*n.IncidentKey] = append(perKey[*n.IncidentKey], n)
		}
	}
	var m1 []string
	for key, list := range perKey {
		for j, n := range list {
			if !inDay(n) || j == 0 {
				continue
			}
			inc, err := cache.incident(key)
			if err != nil {
				return nil, err
			}
			if inc == nil {
				m1 = append(m1, fmt.Sprintf("%s: key %s has sent mail but no incident row", dk, key))
				continue
			}
			first, last := list[0].CreatedAt, list[j-1].CreatedAt
			next, ok := notify.NextRepeatAt(inc.Class, inc.Kind, inc.Critical, first, last, j)
			if !ok {
				// No reminder for this class (P164). A second send can still be a new lifecycle of the same key
				// (closed, then raised again) or an escalation, so only a minimum spacing is checked.
				next = last.Add(minResendGap)
			}
			if n.CreatedAt.Before(next) {
				m1 = append(m1, fmt.Sprintf("%s: key %s sent %s, earliest allowed %s (send %d)",
					dk, key, n.CreatedAt.Format(time.RFC3339), next.Format(time.RFC3339), j+1))
			}
		}
	}
	out = append(out, newOracleResult("GO-M1", dk, "repeat spacing >= notify.NextRepeatAt", len(today), m1))

	// GO-M2: healthy-day quiet.
	injectionDay := func(d time.Time) bool {
		for _, x := range rules.InjectionDays {
			if dayKeyIST(x) == dayKeyIST(d) {
				return true
			}
		}
		return false
	}
	healthy := !injectionDay(dayStart) && !injectionDay(dayStart.AddDate(0, 0, -1))
	var m2 []string
	if healthy {
		for _, m := range mails {
			if isProblemKind(m.n.Kind) || (m.inc != nil && m.inc.Critical) {
				m2 = append(m2, fmt.Sprintf("%s: %s mail on a healthy day: %q", dk, m.n.Kind, m.n.Subject))
			}
		}
	}
	out = append(out, newOracleResult("GO-M2", dk, "no problem mail on a healthy day", len(mails), m2))

	// GO-M3: problem mail count for the day.
	problems := 0
	for _, m := range mails {
		if m.n.Kind == "ACTION" || m.n.Kind == "WARNING" {
			problems++
		}
	}
	var m3 []string
	if problems > m3ProblemLimit {
		m3 = append(m3, fmt.Sprintf("%s: %d ACTION/WARNING mails, limit %d", dk, problems, m3ProblemLimit))
	}
	out = append(out, newOracleResult("GO-M3", dk, fmt.Sprintf("<= %d ACTION/WARNING per day", m3ProblemLimit), problems, m3))

	// GO-M4: catch-up mails after an outage whose window ends today.
	var m4 []string
	for _, w := range rules.Outages {
		if dayKeyIST(w.End.Add(24*time.Hour)) != dk {
			continue
		}
		type gk struct{ target, fy, class string }
		counts := map[gk]int{}
		for _, n := range sent {
			if n.IncidentKey == nil || n.CreatedAt.Before(w.End) || !n.CreatedAt.Before(w.End.Add(24*time.Hour)) {
				continue
			}
			if n.Kind != "ACTION" && n.Kind != "WARNING" {
				continue
			}
			inc, err := cache.incident(*n.IncidentKey)
			if err != nil {
				return nil, err
			}
			if inc != nil {
				counts[gk{inc.Target, inc.FY, inc.Class}]++
			}
		}
		for k, n := range counts {
			if n > 1 {
				m4 = append(m4, fmt.Sprintf("%s: outage ending %s: %d catch-up mails for target=%s fy=%s class=%s",
					dk, w.End.Format(time.RFC3339), n, k.target, k.fy, k.class))
			}
		}
	}
	out = append(out, newOracleResult("GO-M4", dk, "<= 1 catch-up mail per target/FY/class after an outage", 0, m4))

	// GO-M5: audiences and RCPT TO.
	sinkByID := map[string][]string{}
	for _, s := range sink {
		sinkByID[s.MessageID] = s.RcptTo
	}
	var m5 []string
	for _, m := range mails {
		var allowed []string
		switch strings.ToLower(m.n.Audience) {
		case "reports":
			allowed = rules.ReportRcpts
		case "alerts":
			allowed = rules.AlertRcpts
		default:
			m5 = append(m5, fmt.Sprintf("%s: %q has audience %q", dk, m.n.Subject, m.n.Audience))
			continue
		}
		if m.n.MessageID == nil {
			m5 = append(m5, fmt.Sprintf("%s: %q has no message id, RCPT TO not verifiable", dk, m.n.Subject))
			continue
		}
		rcpts, ok := sinkByID[*m.n.MessageID]
		if !ok {
			m5 = append(m5, fmt.Sprintf("%s: %q message %s not in the sink", dk, m.n.Subject, *m.n.MessageID))
			continue
		}
		for _, r := range rcpts {
			if !containsFold(allowed, r) {
				m5 = append(m5, fmt.Sprintf("%s: %q (%s) sent to %s", dk, m.n.Subject, m.n.Audience, r))
			}
		}
	}
	out = append(out, newOracleResult("GO-M5", dk, "reports -> reports list, alerts -> alerts list", len(mails), m5))
	return out, nil
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}
