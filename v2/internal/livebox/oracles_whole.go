//go:build livebox

package livebox

import (
	"fmt"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/store"
)

// Oracles of the whole-drive lane (-lb.mode whole_drive, P259 A3). Pure: rows and mails in, a Check out.

// WholeLeftoverReason is the trace reason of a year row that ended without any rclone call because the source
// layout is now whole-folder (#44, runner/fystate.go shapeLeftoverFY). The row's status_reason is "fault"; the
// layout note is in its detail JSON, which is what the oracle reads.
const WholeLeftoverReason = "layout_leftover"

// CheckWholeNoYearRows (GO-WHL-01, #44): in whole-drive mode no backup row runs a year. A row that names a year
// (a leftover queued before a switch of the layout) ended FAILED AAM-SYS-13 with a layout_mismatch note and without a
// run folder and without a start; wantLeftover says the lane planted one, and then it must be there and must have
// ended that way. Every other backup row has no year.
func CheckWholeNoYearRows(day string, runs []store.Run, wantLeftover bool) Check {
	var v, seen []string
	leftovers := 0
	for _, r := range dayRunsOf(runs, "backup", day) {
		if r.FY == "" {
			continue
		}
		leftovers++
		seen = append(seen, fmt.Sprintf("%s/%s %s %s", r.Target, r.FY, r.Status, deref(r.StatusReason)))
		if r.Status != "FAILED" || r.FaultCode == nil || *r.FaultCode != faults.CodeSYS13 {
			v = append(v, fmt.Sprintf("%s: year row %d %s/%s is %s (reason %q, fault %q), want FAILED %s",
				day, r.ID, r.Target, r.FY, r.Status, deref(r.StatusReason), deref(r.FaultCode), "AAM-SYS-13"))
		}
		if r.StartedAt != nil || (r.RunDir != nil && *r.RunDir != "") {
			v = append(v, fmt.Sprintf("%s: year row %d %s/%s was started or has a run folder (%q): an rclone call may have been made", day, r.ID, r.Target, r.FY, deref(r.RunDir)))
		}
		if !strings.Contains(r.DetailJSON, "left over from the other source layout") {
			v = append(v, fmt.Sprintf("%s: year row %d has no layout_mismatch note in its detail", day, r.ID))
		}
	}
	switch {
	case wantLeftover && leftovers == 0:
		v = append(v, day+": the planted leftover year row is missing")
	case !wantLeftover && leftovers > 0:
		v = append(v, fmt.Sprintf("%s: %d year row(s) in whole-drive mode that no one planted", day, leftovers))
	}
	return newOracleResult("GO-WHL-01", day, "no year row runs in whole-drive mode; a leftover ends FAILED AAM-SYS-13 with no start", seen, v)
}

// CheckLayoutBlocked (GO-WHL-02, #19): after the layout was switched by hand, each target's backup row of the
// night is BLOCKED with AAM-DST-15 and moved no file. targets are the targets that must have a row.
func CheckLayoutBlocked(day string, runs []store.Run, targets []string) Check {
	var v, seen []string
	for _, t := range targets {
		var row *store.Run
		for _, r := range dayRunsOf(runs, "backup", day) {
			if r.Target == t && r.PassOrder == 0 {
				rr := r
				row = &rr
			}
		}
		if row == nil {
			v = append(v, fmt.Sprintf("%s: no backup row for %s", day, t))
			continue
		}
		seen = append(seen, fmt.Sprintf("%s %s %s", t, row.Status, deref(row.FaultCode)))
		if row.Status != "BLOCKED" || row.FaultCode == nil || *row.FaultCode != faults.CodeDST15 {
			v = append(v, fmt.Sprintf("%s: %s row %d is %s (fault %q), want BLOCKED %s", day, t, row.ID, row.Status, deref(row.FaultCode), faults.CodeDST15))
		}
		if n := deref64(row.FilesTransferred) + deref64(row.FilesDeleted); n != 0 {
			v = append(v, fmt.Sprintf("%s: %s row %d moved %d files while blocked", day, t, row.ID, n))
		}
	}
	return newOracleResult("GO-WHL-02", day, "BLOCKED AAM-DST-15 on every target, no file moved", seen, v)
}

// CheckLayoutMails (GO-WHL-03, #19 and the review fix): over the blocked nights the layout incident of each
// target is mailed once as an ACTION and never closed by the block itself, so no RESOLVED mail (of any code) goes
// out on a blocked night. mails are the SENT mails from the first blocked night on; blockedFrom and blockedTo
// bound the blocked nights (IST days, inclusive).
func CheckLayoutMails(blockedFrom, blockedTo time.Time, mails []SentMail, targets int) Check {
	from, to := istMidnight(blockedFrom), istMidnight(blockedTo).AddDate(0, 0, 1)
	action := CountMails(mails, "ACTION", faults.CodeDST15, from, to)
	resolved := CountMails(mails, "RESOLVED", "", from, to)
	var v []string
	if action != targets {
		v = append(v, fmt.Sprintf("%d AAM-DST-15 ACTION mails over the blocked nights, want %d (one per target)", action, targets))
	}
	if resolved != 0 {
		var subj []string
		for _, m := range mails {
			if m.Kind == "RESOLVED" && !m.At.Before(from) && m.At.Before(to) {
				subj = append(subj, m.Subject)
			}
		}
		v = append(v, fmt.Sprintf("%d RESOLVED mail(s) on a blocked night: %v", resolved, subj))
	}
	return newOracleResult("GO-WHL-03", dayKeyIST(blockedTo), "exactly one AAM-DST-15 ACTION per target and no RESOLVED over the blocked nights",
		fmt.Sprintf("action=%d resolved=%d", action, resolved), v)
}

// CheckWholeSkipMails (GO-WHL-04, #37): a locked file and a bad name in a whole-drive source are each named by
// one alert (AAM-LCK-01 and AAM-NAM-01) on the day, and the mail says "the source folder" where a year-mode mail
// names the year. bodies maps a mail subject to its text.
func CheckWholeSkipMails(day string, codes []string, mails []SentMail, bodies map[string]string) Check {
	from := istMidnight(mustDay(day))
	to := from.AddDate(0, 0, 1)
	var v, seen []string
	for _, code := range codes {
		n := CountMails(mails, "ACTION", code, from, to) + CountMails(mails, "WARNING", code, from, to)
		seen = append(seen, fmt.Sprintf("%s=%d", code, n))
		if n == 0 {
			v = append(v, fmt.Sprintf("%s: no %s mail", day, code))
			continue
		}
		for _, m := range mails {
			if m.Code != code || m.At.Before(from) || !m.At.Before(to) {
				continue
			}
			body := bodies[m.Subject]
			if body == "" {
				continue // the sink body is not held: the subject count above is the check
			}
			if !strings.Contains(strings.ToLower(body), "source folder") {
				v = append(v, fmt.Sprintf("%s: %s mail %q does not say \"the source folder\"", day, code, m.Subject))
			}
		}
	}
	return newOracleResult("GO-WHL-04", day, "AAM-LCK-01 and AAM-NAM-01 are mailed in whole-drive mode and name the source folder", seen, v)
}

func mustDay(day string) time.Time {
	t, err := time.ParseInLocation("2006-01-02", day, buildinfo.IST())
	if err != nil {
		return time.Time{}
	}
	return t
}
