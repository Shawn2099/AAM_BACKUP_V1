package notify

import (
	"encoding/json"
	"strings"
	"testing"

	"aam/internal/core/faults"
	"aam/internal/core/guard"
)

// U1: a source name rclone left out as a duplicate of another (two names that look identical) gives one ACTION
// mail for the year folder that names the file, never silence; one RESOLVED mail once a good row of the year has
// none left.
func TestRunFacts_SourceDuplicatesOneMail(t *testing.T) {
	g := newRfRig(t)
	tl := title(faults.CodeNAM02)
	dup := func() map[string]any {
		d := rfDetail(false, guard.SerialSame, nil, nil)
		d["source_duplicates"] = []string{"Clients/café.txt"}
		return d
	}
	for night := 0; night < 3; night++ {
		g.rfEnd(t, "nas", night, "PARTIAL/errors", dup())
		g.rfEnd(t, "cloud", night, "PARTIAL/errors", dup())
	}
	if got := g.mails("[AAM ACTION]", tl); got != 1 {
		t.Fatalf("duplicate-name action mails after 3 nights on both destinations = %d, want exactly 1", got)
	}
	inc := g.open(t, "dupnames")
	if len(inc) != 1 || inc[0].FY != rfFY || inc[0].Critical {
		t.Fatalf("incidents = %+v", inc)
	}
	var vars map[string]string
	_ = json.Unmarshal([]byte(inc[0].DetailJSON), &vars)
	if vars["count"] != "1" || !strings.Contains(vars["paths"], "Clients/café.txt") {
		t.Fatalf("vars = %+v", vars)
	}
	g.rfEnd(t, "nas", 3, "SUCCESS", rfDetail(false, guard.SerialSame, nil, nil))
	if inc := g.open(t, "dupnames"); len(inc) != 0 {
		t.Fatalf("still open: %+v", inc)
	}
	if got := g.mails("[AAM RESOLVED]", tl); got != 1 {
		t.Fatalf("resolved mails = %d, want 1", got)
	}
}
