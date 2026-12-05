package web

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

// destHeading is destName for the start of a line: "The cloud" or "The NAS".
func destHeading(target string) string { return capFirst(destName(target)) }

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
