//go:build sim

// Package rehearse is the dry play of a scenario's events: for each (actor, event) it lists the ledger
// intents the harness would write, from the plan alone, and the guard that would judge them. A lane that
// reaches day 13 and finds the ledger refusing the event's path has wasted days of run time (H6: internet_down
// in a remote-NAS lane). The dry play finds that before the lane starts. Nothing here touches the machine.
//
// The table below mirrors the actors in cmd/aamsim (internal/actors and run_windows.go). A drift test
// (TestEveryMakeKindIsRehearsed) fails when an actor starts recording a kind this table does not know.
package rehearse

import (
	"fmt"
	"path/filepath"

	"aam/internal/sim/labfile"
	"aam/internal/sim/ledger"
)

// Intent is one ledger record an event makes.
type Intent struct {
	Kind, Name string
}

// GuardFor is the ledger guard of a plan (the one `aamsim cleanup` and the actors use).
func GuardFor(p labfile.Plan) ledger.Guard {
	return ledger.Guard{
		Prefix:     p.Prefix,
		Roots:      p.PurgeRoots(),
		LabService: p.ServiceName,
		LabTask:    p.TaskName,
	}
}

// targetMarker is the cloud stand-in's root marker (actors.targetMarker).
const targetMarker = ".AAM_TARGET_MOUNTED"

// none are events whose actor writes nothing to the ledger (they change files, the clock file, a process
// state that is not a ledger kind, or undo what another event made).
var none = map[string]map[string]bool{
	"server":  {"power_cut": true, "on": true, "service_start": true, "crash": true, "limits_off": true, "internet_up": true, "rclone_restore": true},
	"cloud":   {"reachable": true, "key_restored": true, "object_changed": true, "object_deleted": true},
	"nas":     {"damage": true},
	"mail":    {"down": true, "up": true, "login_refused": true, "slow": true, "rcpt_refused": true, "bad_cert": true, "drop_mid": true},
	"nettime": {"ok": true, "down": true, "wrong": true, "slow": true, "no_date": true, "bad_cert": true},
	"clock":   {"ok": true, "fix": true, "jump": true, "back": true, "drift": true, "cmos": true},
}

// For lists the ledger intents of an event in the plan's lane. It returns an error for an event the lane
// cannot play (no actor code for it, or a NAS event that needs the stand-in in a remote-NAS lane).
func For(p labfile.Plan, actor, event string) ([]Intent, error) {
	if actor == "office" {
		return nil, nil // the office changes the source tree only
	}
	if none[actor][event] {
		return nil, nil
	}
	switch actor {
	case "server":
		switch event {
		case "off", "update_restart", "service_stop":
			return []Intent{{ledger.KindServiceStop, p.ServiceName}}, nil
		case "hang":
			return []Intent{{ledger.KindSuspend, "4242"}}, nil
		case "cpu_limit", "memory_limit":
			return []Intent{{ledger.KindLimit, p.ServiceName}}, nil
		case "antivirus":
			return []Intent{{ledger.KindMove, filepath.Join(p.Bin, "rclone.exe")}}, nil
		case "vss_disabled":
			// Server.vssDisabled: the VSS start type (machine-wide; given back during the L20 hold).
			return []Intent{{ledger.KindStartType, "VSS"}}, nil
		case "internet_down":
			// Server.internet: the lane's programs are blocked (a remote NAS keeps SMB open, so the rules
			// are made with a udp twin), then the cloud stand-in goes read-denied.
			var out []Intent
			for _, r := range []string{p.Prefix + "inet_aam", p.Prefix + "inet_rclone"} {
				out = append(out, Intent{ledger.KindFirewall, r})
				if p.NASRemote {
					out = append(out, Intent{ledger.KindFirewall, r + "_udp"})
				}
			}
			return append(out, Intent{ledger.KindACL, p.CloudRoot}), nil
		}
	case "cloud":
		switch event {
		case "unreachable", "read_only":
			return []Intent{{ledger.KindACL, p.CloudRoot}}, nil
		case "key_removed":
			return []Intent{{ledger.KindMove, p.CloudKey}}, nil
		case "marker_removed", "marker_replaced":
			return []Intent{{ledger.KindMove, filepath.Join(p.CloudRoot, targetMarker)}}, nil
		}
	case "nas":
		if p.NASRemote {
			if event == "unreachable" {
				return []Intent{{ledger.KindFirewall, p.Prefix + "nas_unreach_aam"}, {ledger.KindFirewall, p.Prefix + "nas_unreach_rclone"}}, nil
			}
			return nil, fmt.Errorf("this lane's NAS is a real machine; nas %s is not played", event)
		}
		switch event {
		case "off":
			return []Intent{{ledger.KindFirewall, p.Prefix + "nas_off"}}, nil
		case "on", "already_on":
			return []Intent{{ledger.KindShare, p.ShareName}, {ledger.KindIP, p.NASIP}}, nil
		}
	}
	return nil, fmt.Errorf("%s %s: no rehearsal entry (add what its actor records to rehearse.For)", actor, event)
}

// Refusals plays an event's intents through the plan's guard and returns what the ledger would refuse.
func Refusals(p labfile.Plan, actor, event string) ([]string, error) {
	in, err := For(p, actor, event)
	if err != nil {
		return nil, err
	}
	g := GuardFor(p)
	var out []string
	for _, i := range in {
		if err := g.Check(i.Kind, i.Name); err != nil {
			out = append(out, err.Error())
		}
	}
	return out, nil
}
