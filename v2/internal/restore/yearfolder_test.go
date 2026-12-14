package restore

import (
	"strings"
	"testing"
)

// The year folders at the destination carry the source's names (FY-3, P117): a client-style `FY 26-27` is offered
// and copied from as it is named; other folders are not offered.
func TestRestoreOffersClientStyleYearFolder(t *testing.T) {
	list := `[{"Name":"FY 26-27","Path":"FY 26-27","IsDir":true},{"Name":"Archive","Path":"Archive","IsDir":true},{"Name":"FY 25-26","Path":"FY 25-26","IsDir":true}]`
	f := newFixture(t, restoreConfig("fy", true), lsjsonRule("aam_gcs:", list))
	f.answer(ansCloudFYHappy)
	if code := f.run(); code != 0 {
		t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
	}
	out := f.out.String()
	menu := out[strings.Index(out, "Which financial year?"):]
	menu = menu[:strings.Index(menu, "Type 1-")]
	if strings.Contains(menu, "Archive") || !strings.Contains(menu, "1) FY 26-27") || !strings.Contains(menu, "2) FY 25-26") {
		t.Errorf("year menu:\n%s", menu)
	}
	copies := f.calls("copy")
	if len(copies) != 1 || len(copies[0].Argv) < 3 || copies[0].Argv[1] != restoreCloudRoot+"/FY 26-27" {
		t.Fatalf("copy calls = %+v, want one from %s/FY 26-27", copies, restoreCloudRoot)
	}
}
