package web

import "strings"

// Plain names of the destinations and jobs for the pages (ASD-STE100 wording, 2.1). The pages say "the NAS" and
// "the cloud" and never the key names "nas" and "cloud".

// destName is the destination in a sentence: "the cloud" or "the NAS". Any other key is returned as it is.
func destName(target string) string {
	switch target {
	case "cloud":
		return "the cloud"
	case "nas":
		return "the NAS"
	}
	return target
}

// jobFor is "backup for the NAS" or, for a job without a destination, only "weekly report".
func jobFor(job, target string) string {
	if target == "" {
		return jobWord(job)
	}
	return jobWord(job) + " for " + destName(target)
}

// destHeading is the destination as a name (heading, cell, chip): "Cloud" or "NAS". Sentences use destName.
func destHeading(target string) string { return destShort(target) }

// destShort is the destination in a table cell or a filter: "Cloud" or "NAS".
func destShort(target string) string {
	switch target {
	case "cloud":
		return "Cloud"
	case "nas":
		return "NAS"
	}
	return target
}

// actorName is who did something, as the pages show it: "Admin" or "User" for the dashboard, else as stored.
func actorName(actor string) string {
	switch actor {
	case "web:" + roleAdmin:
		return "Admin"
	case "web:viewer":
		return "User"
	}
	return strings.TrimPrefix(actor, "web:")
}

// stateName is a stored upper-case or underscore word as a Title Case name: "USED" is "Used".
func stateName(s string) string {
	words := strings.Fields(strings.ReplaceAll(strings.ToLower(s), "_", " "))
	for i, w := range words {
		words[i] = capFirst(w)
	}
	return strings.Join(words, " ")
}

// titleWords makes the first letter of each word of a short name a capital.
func titleWords(s string) string {
	words := strings.Split(s, " ")
	for i, w := range words {
		words[i] = capFirst(w)
	}
	return strings.Join(words, " ")
}

// jobWord is the job in a sentence: "backup" or "weekly check". Any other key is returned as it is.
func jobWord(job string) string {
	switch job {
	case "backup":
		return "backup"
	case "weekly_audit":
		return "weekly check"
	case "weekly_report":
		return "weekly report"
	case "monthly_report":
		return "monthly report"
	}
	return job
}
