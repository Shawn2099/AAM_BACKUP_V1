//go:build sim

package win

import (
	"errors"
	"regexp"
	"strings"
)

var (
	timeTriggerRe = regexp.MustCompile(`(?s)<TimeTrigger>.*?</TimeTrigger>`)
	enabledRe     = regexp.MustCompile(`<Enabled>(true|false)</Enabled>`)
)

// SetTimeTriggerEnabled returns the task XML with its TimeTrigger's <Enabled> set (added when absent). The
// boot trigger, the repetition (the doctor checks it) and the task's own Settings/Enabled are left as they are.
func SetTimeTriggerEnabled(xml string, enabled bool) (string, error) {
	loc := timeTriggerRe.FindStringIndex(xml)
	if loc == nil {
		return "", errors.New("task XML has no TimeTrigger")
	}
	val := "false"
	if enabled {
		val = "true"
	}
	tt := xml[loc[0]:loc[1]]
	if enabledRe.MatchString(tt) {
		tt = enabledRe.ReplaceAllString(tt, "<Enabled>"+val+"</Enabled>")
	} else {
		tt = strings.Replace(tt, "<TimeTrigger>", "<TimeTrigger>\r\n      <Enabled>"+val+"</Enabled>", 1)
	}
	return xml[:loc[0]] + tt + xml[loc[1]:], nil
}
