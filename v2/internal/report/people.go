package report

// What a person did, in words (P281). The Audit Trail page and the reports show the same sentences. No detail
// of an audit row holds a password or a secret value, so no sentence can show one.

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"aam/internal/store"
)

type actionDetail struct {
	Kind    string   `json:"kind"`
	Target  string   `json:"target"`
	FY      string   `json:"fy"`
	Period  string   `json:"period"`
	Keys    []string `json:"keys"`
	OldName string   `json:"old_name"`
	Earlier int      `json:"earlier_failures"`
	Format  string   `json:"format"`
	Title   string   `json:"title"`
}

// PersonName is the name shown for the actor of an audit row.
func PersonName(e store.AuditEvent) string {
	switch {
	case e.ActorName != "" && e.ActorKind == store.ActorWeb:
		return e.ActorName
	case e.ActorKind == store.ActorCLI:
		return "Command line (support)"
	case e.ActorKind == store.ActorSetup:
		return "Setup"
	case e.ActorKind == store.ActorSystem:
		return "System"
	}
	return "Unknown"
}

// destinationWords names the destination of an action; "" is no destination.
func destinationWords(target string) string {
	switch target {
	case "nas":
		return "the NAS"
	case "cloud":
		return "the cloud"
	}
	return ""
}

// DescribeAction is the sentence of one audit row.
func DescribeAction(e store.AuditEvent) string {
	var d actionDetail
	_ = json.Unmarshal([]byte(e.Detail), &d) // a row without these fields gives the zero value
	to := func(prefix, target string) string {
		if w := destinationWords(target); w != "" {
			return prefix + w
		}
		return ""
	}
	switch e.Action {
	case "login":
		return "Logged in"
	case "login.fail":
		if d.Earlier > 0 {
			return fmt.Sprintf("Login failed (%d more failures before this one)", d.Earlier)
		}
		return "Login failed"
	case "logout":
		return "Logged out"
	case store.ActionUserCreate:
		return "Added the user " + e.Target
	case store.ActionUserPassword:
		if strings.EqualFold(e.Target, e.ActorName) {
			return "Changed own password"
		}
		return "Set a new password for " + e.Target
	case store.ActionUserRename:
		return "Renamed " + d.OldName + " to " + e.Target
	case store.ActionUserRemove:
		return "Removed the user " + e.Target
	case "run.backup":
		return "Pressed Run Backup Now" + to(" for ", e.Target)
	case "run.verify":
		return "Pressed Verify Now" + to(" for ", e.Target)
	case "decision":
		what := map[string]string{
			"adopt_target":     "Use This Destination",
			"retire_folder":    "Stop Backing Up This Folder (Keep The Backup)",
			"extend_final":     "Try For 7 More Days",
			"close_off_faults": "Close These Problems",
		}[d.Kind]
		if what == "" {
			what = d.Kind
		}
		s := "Chose: " + what + to(" on ", e.Target)
		if d.FY != "" {
			s += " (" + d.FY + ")"
		}
		return s
	case "notice.close":
		// The title often names the destination already ("The NAS did not start"): do not say it twice.
		if w := destinationWords(e.Target); w != "" && strings.Contains(strings.ToLower(d.Title), strings.ToLower(strings.TrimPrefix(w, "the "))) {
			return "Closed the item: " + d.Title
		}
		return "Closed the item: " + d.Title + to(" on ", e.Target)
	case "report.email":
		return "Asked for the " + e.Target + " report by email"
	case "report.download":
		return "Downloaded the " + e.Target + " report " + d.Period + " (" + strings.ToUpper(d.Format) + ")"
	case "settings.save":
		return "Changed the settings: " + strings.Join(d.Keys, ", ")
	case "secret.set":
		switch e.Target {
		case "smtp_password":
			return "Saved a new email password"
		case "nas_password":
			return "Saved a new NAS password"
		case "gcs_key_json":
			return "Saved a new Google Cloud key"
		}
		return "Saved a new password or key"
	case "check.now":
		return "Ran Check Now"
	case "test.mail":
		return "Sent a test email"
	case "restart":
		return "Restarted AAM Backup"
	}
	return e.Action
}

// peopleShown is the most rows of the "Who Did What" section of a report.
const peopleShown = 10

// PersonAction is one row of "Who Did What".
type PersonAction struct {
	At   time.Time
	Who  string
	What string
}

// peopleActions are the actions of people in the period, oldest first, without logins and logouts: at most
// peopleShown rows, and the number of the others.
func peopleActions(events []store.AuditEvent, p Period) (rows []PersonAction, more int) {
	for _, e := range events {
		switch e.Action {
		case "login", "login.fail", "logout":
			continue
		}
		if e.ActorKind == store.ActorSystem || e.At.Before(p.Start) || !e.At.Before(p.End) {
			continue
		}
		if len(rows) == peopleShown {
			more++
			continue
		}
		rows = append(rows, PersonAction{At: e.At, Who: PersonName(e), What: DescribeAction(e)})
	}
	return rows, more
}
