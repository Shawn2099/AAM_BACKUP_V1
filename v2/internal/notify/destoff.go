package notify

import (
	"context"
	"strings"
	"time"

	"aam/internal/core/faults"
	"aam/internal/store"
)

// ReportDestOff mails the open faults of target, which was switched off at since, one last time (P183; P164:
// one mail, not one per fault). It returns how many open faults the mail listed: 0 means there was nothing to
// report and nothing was sent. A mail that did not go out returns an error wrapping ErrNotSent; the caller keeps
// the "not yet reported" state and tries again later. The faults stay open: only an approved close_off_faults
// decision closes them.
func (n *Notifier) ReportDestOff(ctx context.Context, target string, since time.Time) (int, error) {
	if n.d.DB == nil {
		return 0, nil
	}
	t := target
	open, err := n.d.DB.OpenIncidents(ctx, &t)
	if err != nil || len(open) == 0 {
		return 0, err
	}
	vars := map[string]string{
		"target": target,
		"when":   faults.FormatDateTime(since),
		"faults": DestOffFaultList(open),
	}
	return len(open), n.OneOff(ctx, "WARNING", faults.CodeDST14, vars, nil)
}

// DestOffFaultList is the one-line list of open faults in the switch-off mail: "<code> <title>, <fy> (since
// <date>)" joined by "; " (no ", <fy>" for a fault without one). faults.Render cuts a variable at 500 characters;
// the dashboard prompt lists every fault in full.
func DestOffFaultList(open []store.Incident) string {
	parts := make([]string, 0, len(open))
	for _, inc := range open {
		title := inc.FaultCode
		if f, ok := faults.Lookup(inc.FaultCode); ok {
			title = inc.FaultCode + " " + f.Title
		}
		if inc.FY != "" {
			title += ", " + inc.FY
		}
		parts = append(parts, title+" (since "+faults.FormatDate(inc.OpenedAt)+")")
	}
	return strings.Join(parts, "; ")
}

// destOff reports whether target is a configured destination whose schedule is "off" (P165). Its open faults
// were reported one last time when it was switched off (P183), so Flush sends no first mail and no reminder for
// them while it stays off.
func (n *Notifier) destOff(target string) bool {
	cfg := n.cfg()
	if cfg == nil || target == "" {
		return false
	}
	m, ok := cfg.DestMode(target)
	return ok && !m.Runs()
}
