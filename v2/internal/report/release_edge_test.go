package report

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/phpdave11/gofpdf"

	"aam/internal/core/faults"
	"aam/internal/store"
)

// Release review 2026-12-14: the PDF and the email render without a panic for odd inputs: an empty period, no
// destination at all, a firm name and paths with characters outside Latin-1 (₹, dashes, curly quotes, Devanagari),
// a 300-character path with no space, and many problems (page breaks). AAM_REPORT_EDGE_OUT=<dir> keeps the PDFs.
func TestReleaseEdgeCasesRender(t *testing.T) {
	longPath := `D:\Accounts\` + strings.Repeat("VeryLongFolderNameWithoutAnySpace", 9) + `\ledger.tsf`
	deva := `D:\लेखा\FY26-27\बहीखाता.xlsx`
	firm := "शर्मा & Co. ₹ – ’ “Kochi” " + strings.Repeat("Partners ", 12)
	lck := func(target, paths string) store.Incident {
		return store.Incident{Key: "locked|" + target + "|FY26-27|" + faults.CodeLCK01 + "|", Class: "locked", Kind: "ACTION",
			Critical: true, FaultCode: faults.CodeLCK01, Target: target, FY: "FY26-27",
			OpenedAt:   time.Date(2026, 12, 9, 1, 0, 0, 0, time.UTC),
			DetailJSON: `{"count":"2","days":"3","paths":` + jsonStr(paths) + `}`}
	}
	many := []store.Incident{lck("nas", longPath+", "+deva), lck("cloud", deva)}
	for i := 0; i < 25; i++ {
		inc := lck("nas", longPath)
		inc.Key += strings.Repeat("x", i+1)
		inc.FaultCode = faults.CodeNAS07
		inc.Class = "run_failed"
		many = append(many, inc)
	}

	cases := map[string]Input{}
	empty := designInput(fixOpt{noRows: true})
	empty.FirmName = firm
	cases["empty_period"] = empty

	none := designInput(fixOpt{})
	none.Targets, none.OffTargets, none.Notifications, none.Audit = nil, nil, nil, nil
	none.FirmName = firm
	cases["no_destinations"] = none

	noneMonthly := designInput(fixOpt{monthly: true})
	noneMonthly.Targets, noneMonthly.OffTargets = nil, nil
	cases["no_destinations_monthly"] = noneMonthly

	odd := designInput(fixOpt{skipNAS: []int{2, 3, 4}, failNAS: []int{5}, missCloud: []int{6}, people: 12, incidents: many, longFirm: true})
	odd.FirmName = firm
	for i := range odd.Targets {
		for j := range odd.Targets[i].BackupRows {
			if odd.Targets[i].BackupRows[j].Status == "SKIPPED_FILES" {
				odd.Targets[i].BackupRows[j].DetailJSON = `{"locked_count":2,"locked_paths":[` + jsonStr(longPath) + `,` + jsonStr(deva) + `]}`
			}
		}
	}
	cases["odd_text_many_problems"] = odd

	oddMonthly := designInput(fixOpt{monthly: true, skipNAS: []int{1, 2, 3, 9}, failNAS: []int{10}, twoFY: true, incidents: many})
	oddMonthly.FirmName = firm
	cases["odd_monthly"] = oddMonthly

	cases["long_firm"] = designInput(fixOpt{longFirm: true, skipNAS: []int{2}})

	out := os.Getenv("AAM_REPORT_EDGE_OUT")
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			m, p, html := renderBoth(t, in)
			if p.Pages < 1 || len(p.Bytes) == 0 {
				t.Fatalf("pages = %d, bytes = %d", p.Pages, len(p.Bytes))
			}
			for _, s := range p.Texts {
				for _, r := range pdfSafe(s) {
					if r > 0xff {
						t.Errorf("text %q holds a rune outside Latin-1: %U", s, r)
					}
				}
				if strings.Contains(s, "{") && strings.Contains(s, "}") {
					t.Errorf("text with an unfilled variable: %q", s)
				}
			}
			if strings.Contains(html, "{minutes}") || strings.Contains(html, "{paths}") {
				t.Error("email holds an unfilled variable")
			}
			if Subject(m) == "" {
				t.Error("empty subject")
			}
			if out != "" {
				if err := os.WriteFile(out+"/"+name+".pdf", p.Bytes, 0o644); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func jsonStr(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// The footer line never runs into the page number: a long firm name is cut short with "...".
func TestFooterFitsBesidePageNumber(t *testing.T) {
	for _, firm := range []string{"Sharma & Co.", "Sharma, Iyer, Menon & Associates, Chartered Accountants and Registered Auditors (Kochi)",
		strings.Repeat("Partners ", 30)} {
		in := designInput(fixOpt{})
		in.FirmName = firm
		m := Build(in)
		p, err := renderPDF(m)
		if err != nil {
			t.Fatal(err)
		}
		r := &pdfR{f: gofpdf.New("P", "mm", "A4", ""), m: nasFirst(m)}
		r.tr = r.f.UnicodeTranslatorFromDescriptor("")
		r.f.SetFont("Helvetica", "", 7.5)
		pageW := r.f.GetStringWidth("Page 0 of 00")
		var footer string
		for _, s := range p.Texts {
			if strings.Contains(s, "|  AAM Backup ") {
				footer = s
			}
		}
		if footer == "" {
			t.Fatalf("%q: no footer text", firm)
		}
		r.f.SetFont("Helvetica", "", 7.5)
		if w := r.f.GetStringWidth(r.t(footer)); w > pgCW-pageW-3 {
			t.Errorf("%q: footer is %.1f mm wide, the room beside the page number is %.1f mm", firm, w, pgCW-pageW-3)
		}
	}
}
