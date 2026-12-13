package web

// What a fault text says to the person who reads it: the names of the incident or run filled in, and, for a User,
// no page or button that only the Admin has.

import (
	"regexp"
	"slices"
	"strings"
)

// userSteps replaces the steps that send the reader to Settings, which a User does not have. The key is a part of
// the catalogue step.
var userSteps = []struct{ has, say string }{
	{`open Settings on the dashboard. Type the new password`,
		"If someone changed the NAS password, ask the Admin to type the new password in AAM Backup."},
	{`turn on the schedule again in Settings`, "If not, ask the Admin to turn on the schedule again. Or contact support."},
	{`presses "Upload Key" in Settings`, "Ask the Admin to send this email to support. Support installs the key again."},
	{`press "Save Password"`,
		"Ask the Admin to type the correct email password in AAM Backup. For Gmail, make a new app password."},
}

var settingsClause = regexp.MustCompile(`that you set in Settings, Email, "[^"]+"`)

// textForRole is one sentence of a fault text as role reads it.
func textForRole(role, s string) string {
	if role == roleAdmin {
		return s
	}
	for _, u := range userSteps {
		if strings.Contains(s, u.has) {
			return u.say
		}
	}
	return settingsClause.ReplaceAllLiteralString(s, "that the Admin set")
}

func stepsForRole(role string, steps []string) []string {
	if steps == nil {
		return nil
	}
	out := make([]string, len(steps))
	for i, s := range steps {
		out[i] = textForRole(role, s)
	}
	return out
}

// decisionButtonTexts are the buttons that a fault step can name and that show only with an open decision.
var decisionButtonTexts = []string{
	"Use This Destination", "Stop Backing Up This Folder (Keep The Backup)", "Try For 7 More Days",
	"Accept And Stop Backing Up This Folder", "Close These Problems",
}

// stepsForCard is stepsForRole for a card with these buttons: a step never asks to press a button that the card
// does not have.
func stepsForCard(role string, steps []string, buttons []buttonView) []string {
	out := stepsForRole(role, steps)
	for i, s := range out {
		for _, name := range decisionButtonTexts {
			if strings.Contains(s, `"`+name+`"`) && !strings.Contains(s, "Do not") &&
				!slices.ContainsFunc(buttons, func(b buttonView) bool { return b.Text == name }) {
				out[i] = "Contact support. This button is not on the dashboard now."
			}
		}
	}
	return out
}
