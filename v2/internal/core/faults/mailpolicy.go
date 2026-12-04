package faults

// MailPolicy says whether a fault is mailed, and the document line that decides it.
//
// C1 (DECISIONS, PRD MAIL-2, ARCHITECTURE s14): warnings show on the dashboard only, with no mail. Mail goes
// only for trouble (P35, P93): the critical list approved in P49 (PRD s9: backups failing or stopped, wrong
// clock, unusually many deletions, old year not finished, destination full or unrecognised, files uncopied for
// several days), plus the mails other decisions name explicitly. A dashboard-only fault is still recorded as an
// open incident (listed in the weekly and monthly reports; on the status page it colours its destination's year
// row amber when it has a destination and year), but it gets no first mail, hold, reminder or resolve mail.
type MailPolicy struct {
	Mailed bool
	Reason string
}

// mailPolicy holds one entry for every catalogue code (TestMailPolicyCoversCatalogue). The decision is made per
// code, not per Kind, because some WARNING codes are mailed by an explicit decision (AAM-RUN-01, P190).
var mailPolicy = map[string]MailPolicy{
	// Source
	CodeSRC01: {true, "P49 backups failing"},
	CodeSRC02: {true, "P49 backups failing"},
	CodeSRC03: {true, "P49 backups stopped (SAFE-1 block)"},
	CodeSRC04: {true, "P49 backups failing"},
	CodeSRC05: {true, "P147 one critical mail"},

	// Destination
	CodeDST07: {true, "P49 destination unrecognised (SAFE-2 block)"},
	CodeDST08: {true, "P49 destination unrecognised (SAFE-2 block)"},
	CodeDST09: {true, "P49 destination unrecognised (SAFE-2 block)"},
	CodeDST10: {true, "P49 destination unrecognised (SAFE-2 block)"},
	CodeDST11: {true, "P49 destination full"},
	CodeDST12: {true, "P49 backups failing"},
	CodeDST13: {true, "P49 backups failing"},
	CodeDST14: {true, "P183, CFG-6: one switch-off mail listing the open problems"},
	CodeDST15: {true, "P49 backups stopped (P260 source layout block)"},

	// NAS
	CodeNAS01: {true, "P49 backups failing"},
	CodeNAS02: {true, "P49 backups failing"},
	CodeNAS03: {true, "P49 backups failing"},
	CodeNAS04: {true, "P49 backups failing"},
	CodeNAS05: {true, "P49 backups failing"},
	CodeNAS06: {false, "C1 warning: the backup itself succeeded"},
	CodeNAS07: {true, "P49 backups failing"},

	// Cloud
	CodeCLD01: {true, "P49 backups failing"},
	CodeCLD02: {true, "P49 backups failing"},
	CodeCLD03: {true, "P49 backups failing"},
	CodeCLD04: {true, "P49 backups failing"},
	CodeCLD05: {true, "P49 backups failing"},
	CodeCLD06: {true, "P49 backups failing"},
	CodeCLD07: {true, "P49 backups failing"},

	// Deletions, snapshot, check
	CodeDEL01: {true, "P49 unusually many deletions; P43, P164, SAFE-4"},
	CodeSNP01: {true, "ARCHITECTURE s14: critical mail for missing snapshots"},
	CodeCHK01: {true, "P49 backups failing (CHECK_FAILED is not backed up, s13)"},
	CodeCHK02: {true, "P49 backups failing (CHECK_FAILED is not backed up, s13)"},

	// Clock
	CodeCLK02: {false, "C1; P188: a clock mail only for a wrong clock"},
	CodeCLK03: {true, "P49 wrong clock; P188 one mail"},

	// Financial years
	CodeFY01: {true, "P49 old year not finished"},
	CodeFY03: {false, "C1 warning; P116: the next-year folder needs no mail"},
	CodeFY04: {true, "P185 held with a mail"},
	CodeFY05: {true, "P78, P196: critical mail, one per year"},
	CodeFY06: {true, "P192, P196: one critical mail naming the folders"},

	// Weekly check
	CodeAUD01: {true, "P49 backups failing (the copy differs after repair)"},
	CodeAUD02: {false, "C1 warning; the report warns at 14 days unchecked (P165)"},

	// Files and names
	CodeLCK01: {true, "P49 files uncopied for several days"},
	CodeNAM01: {true, "P159, P184: one mail per year folder"},

	// Runs
	CodeRUN01: {true, "P190, P201: mailed only after 3 nights in a row without a full night (time limit or no time left)"},
	CodeRUN02: {false, "C1 warning; a destination with no good run is mailed by the morning check, AAM-SYS-03 (P8)"},
	CodeRUN03: {true, "P201: mailed only after 3 nights in a row without a full night (one count with AAM-RUN-01); one night is on the dashboard"},
	CodeRUN04: {true, "P49 backups failing (held while the retry runs)"},
	CodeRUN05: {true, "P49 backups stopped"},
	CodeRUN06: {false, "C1 warning; a destination with no good run is mailed by the morning check, AAM-SYS-03 (P8)"},
	CodeRUN07: {false, "P201: not mailed; the first good backup shows on the dashboard"},

	// System and watchdog
	CodeSYS03: {true, "P8, P201: morning check mail, one per morning, naming the years that did not progress; P225: 2 or more nights not run, listed; P226 a: critical, repeated every 7 days while open"},
	CodeSYS05: {true, "P49 backups failing"},
	CodeSYS10: {false, "C1 warning; the dashboard shows the restored-database banner"},
	CodeSYS11: {true, "P49 backups stopped; P94 watchdog alert"},
	CodeSYS12: {true, "P49 backups stopped; P94 watchdog alert"},
	CodeSYS13: {true, "P49 backups failing"},
	CodeSYS14: {true, "P49 backups failing"},
	CodeSYS15: {true, "P94, ARCHITECTURE s14 [d7]: watchdog alert"},
	CodeSVC01: {true, "P49 backups stopped; P94 watchdog alert"},
	CodeSVC02: {true, "P155: the kill mail is kept and retried; P94, P98"},
	CodeSVC03: {true, "P49 backups stopped; P94, P152"},
	CodeSVC04: {true, "P155: the kill mail is kept and retried; P94, P98"},

	// Dashboard
	CodeWEB01: {true, "T1: the dashboard cannot start (port in use); one mail, the backups are not affected"},

	// Backup tool
	CodeTOOL01: {true, "P49 backups failing"},
	CodeTOOL02: {true, "P49 backups failing"},
	CodeTOOL03: {true, "P49 backups failing"},
	CodeTOOL04: {true, "P49 backups failing"},

	// Mail and reports: never an alert mail
	CodeMAIL01: {false, "mail fault: banner and Event Log only"},
	CodeMAIL02: {false, "mail fault: banner and Event Log only"},
	CodeRPT01:  {false, "a report line, not an alert"},
}

// MailPolicyOf returns the mail policy of code. An unknown code takes the policy of AAM-SYS-13, as Lookup does.
func MailPolicyOf(code string) MailPolicy {
	if p, ok := mailPolicy[code]; ok {
		return p
	}
	return mailPolicy[UnknownCode]
}

// Mailed reports whether code is mailed (C1). A dashboard-only code is recorded and shown, never mailed.
func Mailed(code string) bool {
	return MailPolicyOf(code).Mailed
}
