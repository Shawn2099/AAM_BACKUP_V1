package guard

// DeletionLimits are the large-deletion settings (config guards.max_delete_files, guards.max_delete_percent,
// guards.min_delete_floor_files; defaults 500, 10%, 20). The rule is a business decision, so it lives here
// in L0 and takes plain numbers.
type DeletionLimits struct {
	MaxFiles          int64 // hard top of the limit; 0 or less means no top
	PercentHundredths int64 // percent times 100 (1000 = 10%), as config.Hundredths
	FloorFiles        int64 // the limit is never below this
}

// DeletionLimit is the number of deletions that is still normal for a destination holding destFiles files:
// destFiles x percent, raised to at least FloorFiles, lowered to at most MaxFiles (the cap wins when the
// floor is above it). An unknown or negative destFiles counts as 0, so only the floor applies.
func DeletionLimit(destFiles int64, l DeletionLimits) int64 {
	if destFiles < 0 {
		destFiles = 0
	}
	var byPct int64
	if l.PercentHundredths > 0 && destFiles > 0 {
		if destFiles > (1<<62)/l.PercentHundredths {
			byPct = 1 << 62
		} else {
			byPct = destFiles * l.PercentHundredths / 10000
		}
	}
	limit := max(l.FloorFiles, byPct)
	if l.MaxFiles > 0 {
		limit = min(limit, l.MaxFiles)
	}
	return max(limit, 0)
}

// OverDeletionLimit reports whether deleted files exceed the limit (strictly more than the limit). It does
// not stop anything: the run applies the deletions and the over result only raises the critical mail.
func OverDeletionLimit(deleted, destFiles int64, l DeletionLimits) bool {
	return deleted > DeletionLimit(destFiles, l)
}
