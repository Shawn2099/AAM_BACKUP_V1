package report

// Fixtures of the W11 report design: a NAS and a cloud with one backup row per night, built the way the store
// writes them, then turned into a Model by the real Build. The same fixtures feed the render tests and the sample
// writer (AAM_REPORT_SAMPLE_DIR).

import (
	"fmt"
	"time"

	"aam/internal/core/faults"
	"aam/internal/store"
)

type fixOpt struct {
	monthly    bool
	skipNAS    []int // days of the period (month or week day numbers) where the NAS night ended SKIPPED_FILES
	missCloud  []int // days where the cloud night was missed (a gap row)
	failNAS    []int // days where the NAS night FAILED
	twoFY      bool  // every night has a pass of FY25-26 and FY26-27
	cloudOff   bool  // the cloud is turned off: no cloud target, an OffTarget
	manualNAS  bool  // the NAS is manual only
	firstCloud bool  // the cloud is in its first backup
	incidents  []store.Incident
	people     int
	nocheck    bool
	noRows     bool
	longFirm   bool
}

func fixPeriod(o fixOpt) (Period, time.Time) {
	if o.monthly {
		return Monthly(ist(2026, 12, 1, 8, 0)), ist(2026, 12, 1, 8, 0)
	}
	return Weekly(ist(2026, 12, 14, 8, 0)), ist(2026, 12, 14, 8, 0)
}

func contains(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// designInput builds the Input of a scenario.
func designInput(o fixOpt) Input {
	p, now := fixPeriod(o)
	firm := "Sharma & Co., Chartered Accountants"
	if o.longFirm {
		firm = "Sharma, Iyer, Menon & Associates, Chartered Accountants and Registered Auditors (Kochi)"
	}
	in := Input{
		Kind: p.Kind, Period: p, FirmName: firm, GeneratedAt: now, AppVersion: "2.1.1",
		DashboardURL: "https://mainserver:8443", WeeklyReportOn: true,
		InstalledAt:   ist(2026, 1, 5, 9, 0),
		OpenIncidents: o.incidents,
		Notifications: []store.Notification{modelMail(1, "SENT"), modelMail(2, "SENT")},
	}
	for i := range in.Notifications {
		in.Notifications[i].CreatedAt = p.Start.Add(time.Duration(30+i) * time.Hour)
	}
	if o.monthly {
		for i := 3; i < 9; i++ {
			in.Notifications = append(in.Notifications, store.Notification{ID: int64(10 + i), Kind: "incident", Audience: "alerts", Outcome: "SENT", CreatedAt: p.Start.Add(time.Duration(i*24) * time.Hour)})
		}
	}
	id := int64(1000)
	next := func() int64 { id++; return id }
	str := func(s string) *string { return &s }
	i64 := func(v int64) *int64 { return &v }
	days := int(p.End.Sub(p.Start).Hours()/24 + 0.5)
	build := func(target string, skip, miss, fail []int, first, manual bool) TargetInput {
		ti := TargetInput{Target: target, FirstUpload: first, ManualOnly: manual}
		fys := []string{"FY26-27"}
		if o.twoFY {
			fys = []string{"FY25-26", "FY26-27"}
		}
		files := int64(18120)
		var lastGood *store.Run
		newest := map[string]store.Run{}
		for d := 0; d < days; d++ {
			if manual || first {
				break
			}
			day := p.Start.AddDate(0, 0, d)
			dn := d + 1
			sched := time.Date(day.Year(), day.Month(), day.Day(), 1, 0, 0, 0, day.Location())
			if contains(miss, dn) {
				r := store.Run{ID: next(), Job: "backup", Target: target, FY: "FY26-27", Trigger: "scheduled", ScheduledFor: sched,
					Status: "MISSED", StatusReason: str("gap"), FaultCode: str(faults.CodeRUN06), DetailJSON: `{"missed_count":1}`, EndedAt: &sched}
				ti.BackupRows = append(ti.BackupRows, r)
				continue
			}
			files += 12
			for _, fy := range fys {
				ended := sched.Add(40 * time.Minute)
				st, detail := "SUCCESS", fmt.Sprintf(`{"dest_size":{"bytes":%d}}`, int64(39500000000))
				if contains(skip, dn) {
					st, detail = "SKIPPED_FILES", `{"locked_count":2,"dest_size":{"bytes":39500000000}}`
				}
				if contains(fail, dn) {
					st, detail = "FAILED", "{}"
				}
				r := store.Run{ID: next(), Job: "backup", Target: target, FY: fy, Trigger: "scheduled", ScheduledFor: sched,
					Status: st, DetailJSON: detail, EndedAt: &ended, DestFiles: i64(files), FilesTransferred: i64(12), FilesDeleted: i64(0)}
				if st == "FAILED" {
					r.FaultCode = str(faults.CodeNAS07)
				}
				if st == "SKIPPED_FILES" {
					r.FaultCode = str(faults.CodeLCK01)
				}
				ti.BackupRows = append(ti.BackupRows, r)
				if st == "SUCCESS" || st == "SKIPPED_FILES" {
					rr := r
					lastGood = &rr
					newest[fy] = rr
				}
			}
		}
		for _, fy := range fys {
			if r, ok := newest[fy]; ok {
				ti.NewestGoodPerFY = append(ti.NewestGoodPerFY, r)
			}
		}
		ti.LastGood = lastGood
		if !o.nocheck && !first && !manual {
			at := p.End.Add(-30 * time.Hour)
			if o.monthly {
				at = p.End.Add(-80 * time.Hour)
			}
			if target == "cloud" {
				at = at.Add(time.Hour)
			}
			a := store.Run{ID: next(), Job: "weekly_audit", Target: target, FY: "FY26-27", Trigger: "scheduled", Status: "VERIFIED",
				ScheduledFor: at, EndedAt: &at, DetailJSON: "{}"}
			ti.AuditRows = []store.Run{a}
			ti.CheckRows = []store.Run{a}
			if o.monthly {
				for w := 1; w <= 3; w++ {
					at2 := at.AddDate(0, 0, -7*w)
					b := a
					b.ID, b.ScheduledFor, b.EndedAt = next(), at2, &at2
					ti.AuditRows = append(ti.AuditRows, b)
				}
			}
		}
		return ti
	}
	if !o.noRows {
		in.Targets = append(in.Targets, build("nas", o.skipNAS, nil, o.failNAS, false, o.manualNAS))
		if !o.cloudOff {
			in.Targets = append(in.Targets, build("cloud", nil, o.missCloud, nil, o.firstCloud, false))
		}
	} else {
		in.Targets = []TargetInput{{Target: "nas"}, {Target: "cloud"}}
	}
	if o.cloudOff {
		since := ist(2026, 12, 1, 9, 0)
		in.OffTargets = []OffTargetInput{{Target: "cloud", Since: &since}}
	}
	by := store.Actor{Kind: store.ActorWeb, ID: 2, Name: "Anita", Role: store.RoleUser}
	for i := 0; i < o.people; i++ {
		e := by.Event("run.backup", "nas", nil)
		e.At = p.Start.Add(time.Duration(34+i*20) * time.Hour)
		in.Audit = append(in.Audit, e)
	}
	return in
}

// decisionLocked is an open locked decision of the NAS, as in the mockup.
func decisionLocked(since time.Time) store.Incident {
	inc := modelIncident("WARNING", "locked", faults.CodeLCK01, since)
	inc.Target = "nas"
	return inc
}

// actionIncident is an open ACTION problem of the cloud (an At Risk class).
func actionIncident(since time.Time) store.Incident {
	inc := modelIncident("ACTION", "run_failed", faults.CodeCLD01, since)
	inc.Target = "cloud"
	return inc
}

// scenarios are the sample and test inputs, by name.
func designScenarios() map[string]Input {
	mockup := func(monthly bool) Input {
		o := fixOpt{monthly: monthly, people: 2}
		if monthly {
			o.skipNAS, o.missCloud, o.people = []int{4}, []int{6}, 7
			o.incidents = []store.Incident{decisionLocked(ist(2026, 11, 4, 2, 0))}
		} else {
			o.skipNAS, o.missCloud = []int{4}, []int{6}
			o.incidents = []store.Incident{decisionLocked(ist(2026, 12, 10, 2, 0))}
		}
		return designInput(o)
	}
	red := func(monthly bool) Input {
		o := fixOpt{monthly: monthly, people: 1, failNAS: []int{3, 4}, missCloud: []int{5}}
		o.incidents = []store.Incident{actionIncident(ist(2026, 12, 9, 2, 0))}
		if monthly {
			o.incidents = []store.Incident{actionIncident(ist(2026, 11, 9, 2, 0))}
			o.failNAS = []int{3, 4}
		}
		return designInput(o)
	}
	out := map[string]Input{}
	for _, monthly := range []bool{false, true} {
		k := "weekly"
		if monthly {
			k = "monthly"
		}
		out[k+"_good"] = designInput(fixOpt{monthly: monthly, people: 1})
		out[k+"_mockup"] = mockup(monthly)
		out[k+"_red"] = red(monthly)
		out[k+"_twofy"] = designInput(fixOpt{monthly: monthly, twoFY: true, skipNAS: []int{2}, people: 3})
		out[k+"_cloudoff"] = designInput(fixOpt{monthly: monthly, cloudOff: true})
		out[k+"_manual"] = designInput(fixOpt{monthly: monthly, manualNAS: true, firstCloud: true})
		out[k+"_nobackups"] = designInput(fixOpt{monthly: monthly, noRows: true})
	}
	return out
}
