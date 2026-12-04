package verify

import "time"

// Audit verdict statuses (13 s3.1). Local constants on purpose: verify is L0 and may import only the
// standard library, and the layer checker (internal/paths/imports_test.go) forbids a same-layer import
// of core/status or core/faults.
const (
	auditVerified   = "VERIFIED"
	auditPending    = "PENDING_BACKUP"
	auditIncomplete = "AUDIT_INCOMPLETE"
	auditFailed     = "AUDIT_FAILED"
	// auditNothing is the row status of a check that compared no file: SUCCESS with Reason FullNothingToCompare,
	// the vocabulary of the nightly check (R4, ARCHITECTURE s12 [d6]). It is never VERIFIED.
	auditNothing = "SUCCESS"

	auditFaultFailed     = "AAM-AUD-01"
	auditFaultIncomplete = "AAM-AUD-02"
)

// ModifyWindow is the TREE --modify-window value (2 s). NAS '*' entries whose destination mtime is
// within this window of the source time are the same version on both sides (13 s6.5, P-4).
const ModifyWindow = 2 * time.Second

// AuditInput holds all inputs for DecideAudit (13 s3.1).
type AuditInput struct {
	Exit           int
	Killed         string // "" | "stall" | "wall" | "deadline" | "stop"
	SpawnErr       bool
	TransportFault string // rclone.TransportFault(...).Fault over final-attempt errors; "" = none
	DiffParsed     bool
	Entries        []Entry
	SourceTimes    map[string]TimeInfo // '+' and '*': file source time; '-': nearest existing source ancestor folder
	DestTimes      map[string]TimeInfo // NAS '*' only: destination file mtime; nil for cloud
	RefStart       *time.Time          // started_at of the newest good backup row of (target, fy); nil = none
	Now            time.Time
	OneWay         bool
	// SourceDuplicates is the number of "Duplicate object found in source" lines in the check's log (U1): rclone
	// dropped a source name that folds to another one, so that file was not compared. Not zero: never a pass.
	SourceDuplicates int
}

// AuditVerdict is the outcome of DecideAudit (13 s3.1).
type AuditVerdict struct {
	Status      string // VERIFIED | PENDING_BACKUP | AUDIT_INCOMPLETE | AUDIT_FAILED | SUCCESS (nothing to compare)
	Reason      string // "" | FullNothingToCompare (Status SUCCESS only)
	Fault       string // "" | AAM-AUD-01 | AAM-AUD-02
	Differences int
	Pending     int
	Note        string // "" | "transport" | "unparsable" | "contradictory" | "killed:<k>"
}

// DecideAudit is the weekly audit verdict per pass (13 s6.5). The rows are evaluated in spec order and
// the first matching row wins.
func DecideAudit(in AuditInput) AuditVerdict {
	// Row 1: spawn error or a kill. Any non-empty Killed counts as a kill, so an unknown value fails
	// closed. "stop" never reaches a verdict in the normal flow (s6.4 step 2e abandons the row), but if
	// it does it is reported as incomplete, never as differences.
	if in.SpawnErr {
		return AuditVerdict{Status: auditIncomplete, Fault: auditFaultIncomplete}
	}
	if in.Killed != "" {
		return AuditVerdict{Status: auditIncomplete, Fault: auditFaultIncomplete, Note: "killed:" + in.Killed}
	}
	if in.SourceDuplicates > 0 {
		return AuditVerdict{Status: auditIncomplete, Fault: auditFaultIncomplete, Note: "source_duplicates"}
	}

	hasNonEq := false
	same := 0 // '=' entries: files compared and equal
	for _, e := range in.Entries {
		if e.Sym != '=' {
			hasNonEq = true
		} else {
			same++
		}
	}

	// Rows 2 and 3: exit 0. VERIFIED needs at least one compared file (R4, P121): a check that compared
	// nothing (an empty year at both ends, or no list to read) is "nothing to compare", never VERIFIED.
	if in.Exit == 0 {
		if !in.DiffParsed || !hasNonEq {
			if same == 0 {
				return AuditVerdict{Status: auditNothing, Reason: FullNothingToCompare}
			}
			return AuditVerdict{Status: auditVerified}
		}
		return AuditVerdict{Status: auditIncomplete, Fault: auditFaultIncomplete, Note: "contradictory"}
	}

	// Row 4: a transport fault on the final attempt beats any difference.
	if in.TransportFault != "" {
		return AuditVerdict{Status: auditIncomplete, Fault: auditFaultIncomplete, Note: "transport"}
	}

	// Row 5: exit other than 1, or an unparsed diff.
	if in.Exit != 1 || !in.DiffParsed {
		return AuditVerdict{Status: auditIncomplete, Fault: auditFaultIncomplete, Note: "unparsable"}
	}

	// Row 6: exit 1 with no non-'=' entry.
	if !hasNonEq {
		return AuditVerdict{Status: auditIncomplete, Fault: auditFaultIncomplete, Note: "contradictory"}
	}

	// Rows 7 and 8: classify every non-'=' entry. All pending -> PENDING_BACKUP, otherwise AUDIT_FAILED.
	var v AuditVerdict
	for _, e := range in.Entries {
		if e.Sym == '=' {
			continue
		}
		v.Differences++
		if auditEntryPending(in, e) {
			v.Pending++
		}
	}
	if v.Pending == v.Differences {
		v.Status = auditPending
		return v
	}
	v.Status = auditFailed
	v.Fault = auditFaultFailed
	return v
}

// auditEntryPending is the per-entry pending rule of 13 s6.5. Unknown time is never pending.
func auditEntryPending(in AuditInput, e Entry) bool {
	if in.RefStart == nil {
		return false
	}
	k := NormPath(e.Path)
	switch e.Sym {
	case '+':
		return auditAfterRef(in, in.SourceTimes[k])
	case '*':
		src := in.SourceTimes[k]
		if !auditAfterRef(in, src) {
			return false
		}
		// P-4 (NAS only): same version on both sides with other bytes is corruption, not pending.
		if dst, ok := in.DestTimes[k]; ok && dst.Known {
			d := dst.T.Sub(src.T)
			if d < 0 {
				d = -d
			}
			if d <= ModifyWindow {
				return false
			}
		}
		return true
	case '-':
		// P-2: only with two-way sync; with --one-way a '-' entry is a real difference.
		if in.OneWay {
			return false
		}
		return auditAfterRef(in, in.SourceTimes[k])
	default:
		// '!' (read error) is never pending (fail closed, v1 BUG-04). Unknown symbols are not pending either.
		return false
	}
}

// auditAfterRef reports whether a known time t satisfies RefStart < t <= Now. The lower bound is
// strict; the upper bound is inclusive because a future time proves nothing (v1 _after).
func auditAfterRef(in AuditInput, ti TimeInfo) bool {
	return ti.Known && ti.T.After(*in.RefStart) && !ti.T.After(in.Now)
}
