package verify

import (
	"testing"
	"time"
)

// P-4: a '*' file changed since the last backup is pending only if the destination holds another
// version. Same mtime (within ModifyWindow, either direction) with other bytes is corruption.
func TestDecideAuditChangedFileMtimes(t *testing.T) {
	ref := auditStart
	src := ref.Add(time.Hour)
	for _, tc := range []struct {
		name string
		dest map[string]TimeInfo
		want string
	}{
		{"no destination time", nil, auditPending},
		{"destination time unknown", map[string]TimeInfo{NormPath("a.txt"): {T: src}}, auditPending},
		{"same mtime", map[string]TimeInfo{NormPath("a.txt"): {Known: true, T: src}}, auditFailed},
		{"older, at the window", map[string]TimeInfo{NormPath("a.txt"): {Known: true, T: src.Add(-ModifyWindow)}}, auditFailed},
		{"newer, at the window", map[string]TimeInfo{NormPath("a.txt"): {Known: true, T: src.Add(ModifyWindow)}}, auditFailed},
		{"older, past the window", map[string]TimeInfo{NormPath("a.txt"): {Known: true, T: src.Add(-ModifyWindow - time.Second)}}, auditPending},
	} {
		v := DecideAudit(AuditInput{
			Exit: 1, DiffParsed: true, RefStart: &ref, Now: ref.Add(48 * time.Hour),
			Entries:     []Entry{{Sym: '*', Path: "a.txt"}},
			SourceTimes: map[string]TimeInfo{NormPath("a.txt"): {Known: true, T: src}},
			DestTimes:   tc.dest,
		})
		if v.Status != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, v.Status, tc.want)
		}
	}
}
