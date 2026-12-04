package notify

// A1: the faults raised from a run row whose text names {count} get the count the row recorded. Each row below has
// the shape its writer stores (runner quick and full check, core/audit, the PARTIAL errors row, the G1 block).

import (
	"strings"
	"testing"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/store"
)

func TestRunCountVarsFromRecordedRow(t *testing.T) {
	i64 := func(v int64) *int64 { return &v }
	cfg := &config.Config{}
	cfg.Source.Path = `D:\`
	for _, tc := range []struct {
		name, code string
		run        store.Run
		want       string // "" = unknown: count stays unset
	}{
		{"quick check", faults.CodeCHK01, store.Run{DetailJSON: `{"verify":{"Pass":false,"Reason":"differences","Fault":"AAM-CHK-01","DiffTotal":2,"Failing":2}}`}, "2"},
		{"full check wins", faults.CodeCHK01, store.Run{DetailJSON: `{"verify":{"Pass":true,"Fault":""},"full_check":{"result":"differences","remaining":7,"check_fails":true,"ran":true}}`}, "7"},
		{"check night not run", faults.CodeCHK01, store.Run{DetailJSON: `{"verify":{"Fault":"AAM-CHK-01","Failing":3},"full_check":{"ran":false,"why":"x"}}`}, "3"},
		{"check without count", faults.CodeCHK01, store.Run{DetailJSON: `{}`}, ""},
		{"audit", faults.CodeAUD01, store.Run{DetailJSON: `{"audit":{"verdict":"AUDIT_FAILED","differences":1234,"pending":0,"one_way":false}}`}, "1,234"},
		{"audit without count", faults.CodeAUD01, store.Run{DetailJSON: `{"audit":{"verdict":"first_upload"}}`}, ""},
		{"partial errors", faults.CodeRUN02, store.Run{Errors: i64(4)}, "4"},
		{"partial errors unknown", faults.CodeRUN02, store.Run{}, ""},
		{"g1 block", faults.CodeSRC03, store.Run{DetailJSON: `{"verdicts":[{"guard":"TARGET","verdict":"PASS"},{"guard":"G1","verdict":"BLOCK","code":"AAM-SRC-03","metrics":{"dest_files":140}}]}`}, "140"},
		{"g1 block from the row", faults.CodeSRC03, store.Run{DestFiles: i64(9)}, "9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vars := map[string]string{"target": faults.TargetPhrase("cloud"), "fy": "FY26-27"}
			runCountVars(vars, tc.run, tc.code, cfg)
			if got := vars["count"]; got != tc.want {
				t.Fatalf("count = %q, want %q", got, tc.want)
			}
			r := faults.Render(tc.code, vars)
			if tc.want != "" {
				if len(r.Missing) != 0 || strings.Contains(r.What, "unknown number") {
					t.Fatalf("missing %v, text %q", r.Missing, r.What)
				}
				if !strings.Contains(r.What, tc.want+" files") || (tc.code != faults.CodeRUN02 && !strings.Contains(r.What, `D:\`)) {
					t.Fatalf("text %q", r.What)
				}
			} else if !strings.Contains(r.What, "an unknown number of") {
				t.Fatalf("unknown count not said: %q", r.What)
			}
		})
	}
	// Other codes are untouched.
	vars := map[string]string{}
	runCountVars(vars, store.Run{Errors: i64(3)}, faults.CodeSRC01, cfg)
	if len(vars) != 0 {
		t.Fatalf("vars for another code: %v", vars)
	}
}
