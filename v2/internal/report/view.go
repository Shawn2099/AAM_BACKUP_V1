package report

// Layout helpers of the HTML and PDF renderers (2.1.1 design, RP2 and RP3). They only order and word what the
// Model already holds; Build, the CSV and the file names do not use them.

import (
	"fmt"
	"slices"
	"time"

	"aam/internal/buildinfo"
)

// nasFirst returns a copy of m that lists the NAS before the cloud. The Model itself keeps its order.
func nasFirst(m Model) Model {
	rank := func(target string) int {
		if target == "nas" {
			return 0
		}
		return 1
	}
	m.Targets = slices.Clone(m.Targets)
	slices.SortStableFunc(m.Targets, func(a, b TargetSummary) int { return rank(a.Target) - rank(b.Target) })
	m.OffTargets = slices.Clone(m.OffTargets)
	slices.SortStableFunc(m.OffTargets, func(a, b OffTarget) int { return rank(a.Target) - rank(b.Target) })
	return m
}

// reportTitle is the visible heading: "Weekly report, 23 Nov to 29 Nov" or "Monthly report, November 2026".
func reportTitle(m Model) string {
	start := m.Period.Start.In(buildinfo.IST())
	if m.Kind == KindMonthly {
		return "Monthly report, " + start.Format("January 2006")
	}
	return "Weekly report, " + m.Period.Label()
}

// verdict is the one line at the top of the report. When it counts what needs attention, the number is the
// number of badge reasons, which are listed directly under it.
func verdict(m Model) string {
	if m.Badge == BadgeNotInstalled {
		return "AAM Backup was not installed in this period."
	}
	if m.Badge != BadgeProtected {
		switch n := len(m.BadgeReasons); n {
		case 0:
			return "This period needs your attention."
		case 1:
			return "1 problem needs your attention."
		default:
			return countText(n, "problem", "problems") + " need your attention."
		}
	}
	// An open incident that no badge rule counts still must not read as "all good".
	switch n := len(m.OpenFaults) + len(m.OpenDecisions); {
	case n == 1:
		return "1 problem is open."
	case n > 1:
		return countText(n, "problem", "problems") + " are open."
	}
	for _, t := range m.Targets {
		if t.NightsTotal > 0 {
			return "All backups were good."
		}
	}
	return "AAM Backup found no problem in this period."
}

// notGood is the number of nights of a destination that were not good.
func notGood(t TargetSummary) int { return t.NightsTotal - t.NightsGood }

// sizeText is the human size of a data-protected figure, or "" when the bytes are not known (16 s6.3).
func sizeText(p *int64) string {
	if p == nil {
		return ""
	}
	if *p < 1024 {
		return fmt.Sprintf("%d B", *p)
	}
	v, unit := float64(*p)/1024, 0
	units := []string{"KB", "MB", "GB", "TB"}
	for v >= 1024 && unit < len(units)-1 {
		v, unit = v/1024, unit+1
	}
	return fmt.Sprintf("%.1f %s", v, units[unit])
}

// headName is the heading of a destination: "NAS" or "Cloud".
func headName(target string) string {
	switch target {
	case "nas":
		return "NAS"
	case "cloud":
		return "Cloud"
	}
	return "Backup"
}

// dayText shows a timeline day "2026-12-07" as "7 Dec 2026". Another text stays as it is.
func dayText(key string) string {
	t, err := time.Parse(dateLayout, key)
	if err != nil {
		return key
	}
	return t.Format("2 Jan 2006")
}

// offLine says that a destination is turned off, and since when if known.
func offLine(label string, since *time.Time) string {
	line := "The " + label + " is turned off"
	if since != nil {
		line += " since " + htmlTime(*since)
	}
	return line + ". AAM Backup does not make backups or checks."
}

// noBackupText is the wording of the card for a period with no backup (RP2, AAM-RPT-01).
type noBackupText struct{ What, Risk []string }

// noBackup words the card from the destinations of m, in their order.
func noBackup(m Model) noBackupText {
	loc := buildinfo.IST()
	when := "in the week of " + m.Period.Start.In(loc).Format("2 Jan")
	if m.Kind == KindMonthly {
		when = "in " + m.Period.Start.In(loc).Format("January 2006")
	}
	var c noBackupText
	for _, t := range m.Targets {
		c.What = append(c.What, "AAM Backup did not record a "+t.Label+" "+when+".")
		if t.LastGoodAt == nil {
			c.Risk = append(c.Risk, "AAM Backup has no record of a good "+t.Label+".")
		} else {
			c.Risk = append(c.Risk, "The "+t.Label+" can miss the changes that you made after "+
				t.LastGoodAt.In(loc).Format("2 Jan, 15:04")+".")
		}
	}
	if len(m.Targets) == 0 {
		c.What = []string{"AAM Backup did not record a backup " + when + "."}
		c.Risk = []string{"The backup can miss your newest changes."}
	}
	return c
}
