package guard

// AuditBasis is the newest transferred backup row of (target, fy) as the audit reads it (13 s6.1 step d).
type AuditBasis struct {
	Good        bool   // status.IsGood
	Mode        string // "SYNC" | "COPY_ONLY"
	DeletesHeld *bool  // detail.deletes_held; nil = field missing or unparsable
}

// AuditOneWay reports whether the audit must pass --one-way (13 s6.1 step d). b == nil means no
// transferred backup row exists. Two-way only when b is good, Mode is SYNC and DeletesHeld is present
// and false; everything else fails closed to one-way (a one-way audit never reports a held delete as a gap).
func AuditOneWay(b *AuditBasis) bool {
	if b == nil || !b.Good || b.Mode != "SYNC" || b.DeletesHeld == nil {
		return true
	}
	return *b.DeletesHeld
}
