package web

// The 2.1.1 Problems page: one card per open problem, with or without a decision button, and the empty state.

import (
	"net/http"
	"testing"

	"aam/internal/core/faults"
)

func TestProblemsPageEmpty(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	rec := hdDo(t, e, hdViewer, http.MethodGet, "/decisions", nil, "")
	hstWantCode(t, rec, "/decisions", http.StatusOK)
	hstWantContains(t, rec.Body.String(), "<h1>Problems</h1>", "No problem is listed here.")
	hstWantAbsent(t, rec.Body.String(), "<article", "style=", "<script")
}

// A problem that needs no decision still has its card, so the page never says "No problem is open" over it.
func TestProblemsPageCardWithoutDecision(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	hdIncident(t, e, "run_failed", "ACTION", faults.CodeDST11, "nas", hdPrev, "")
	rec := hdDo(t, e, hdAdmin, http.MethodGet, "/decisions", nil, "")
	hstWantCode(t, rec, "/decisions", http.StatusOK)
	f, _ := faults.Lookup(faults.CodeDST11)
	hstWantContains(t, rec.Body.String(), f.Title, "The NAS · "+hdPrev+" · Since ", "Needs your action",
		"What happened", "Is data at risk?", "What to do", "Fault code "+faults.CodeDST11)
	hstWantAbsent(t, rec.Body.String(), "No problem is listed here.", `action="/decisions"`)
}
