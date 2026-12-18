package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The offline card docs/handover/SITE_PROBLEM_CARD.md (made by tools/support_kit/make_problem_card.ps1 from
// AAMCloudSetup.exe -problems) must have every known problem with its fix. A new or changed problem: run that script.
func TestSiteProblemCardHasEveryProblem(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "handover", "SITE_PROBLEM_CARD.md"))
	if err != nil {
		t.Fatal(err)
	}
	card := strings.ReplaceAll(string(b), "\r\n", "\n")
	for _, p := range KnownProblems {
		if !strings.Contains(card, "| "+p.Title+" | "+p.Fix+" |") {
			t.Errorf("SITE_PROBLEM_CARD.md has no row for %q: run tools\\support_kit\\make_problem_card.ps1", p.Key)
		}
	}
}
