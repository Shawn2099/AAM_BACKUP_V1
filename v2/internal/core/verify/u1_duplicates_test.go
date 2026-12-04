package verify

import "testing"

// U1: a check whose log has "Duplicate object found in source" lines did not compare one of two names that look
// the same. However clean its diff file, it is never a pass.
func TestU1ChecksWithSourceDuplicatesNeverPass(t *testing.T) {
	eq := []Entry{{Sym: '=', Path: "Clients/café.txt"}}

	if v := DecideDaily(DailyInput{Exit: 0, DiffParsed: true, Entries: eq, Listed: []string{"Clients/café.txt"}}); !v.Pass {
		t.Fatalf("control: daily should pass: %+v", v)
	}
	if v := DecideDaily(DailyInput{Exit: 0, DiffParsed: true, Entries: eq, Listed: []string{"Clients/café.txt"}, SourceDuplicates: 1}); v.Pass || v.Fault != "AAM-CHK-02" {
		t.Fatalf("daily with a duplicate: %+v", v)
	}

	if v := DecideAudit(AuditInput{Exit: 0, DiffParsed: true, Entries: eq}); v.Status != auditVerified {
		t.Fatalf("control: audit should be VERIFIED: %+v", v)
	}
	if v := DecideAudit(AuditInput{Exit: 0, DiffParsed: true, Entries: eq, SourceDuplicates: 1}); v.Status != auditIncomplete || v.Note != "source_duplicates" {
		t.Fatalf("audit with a duplicate: %+v", v)
	}

	ok := CheckRun{Ran: true, Exit: 0, DiffParsed: true, Entries: eq}
	if v := DecideFullCheck(FullCheckInput{Check: ok}); v.Result != FullVerified {
		t.Fatalf("control: full check should be verified: %+v", v)
	}
	dup := ok
	dup.SourceDuplicates = 1
	if v := DecideFullCheck(FullCheckInput{Check: dup}); v.Result != FullCouldNotCheck {
		t.Fatalf("full check with a duplicate: %+v", v)
	}
}
