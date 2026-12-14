package web

// GET /decisions/confirm (P281): every decision button opens this page first. It shows what the decision does and
// holds a token, so POST /decisions accepts only a decision that the person saw on this page.

import (
	"crypto/hmac"
	"net/http"
	"strconv"
	"strings"

	"aam/internal/core/faults"
	"aam/internal/core/runner"
)

// confirmPage is the data of confirm.html.
type confirmPage struct {
	layoutData
	Heading string // names the decision, a question: "Stop Backing Up FY25-26 On The NAS?"
	Button  string // names the decision: "Stop Backing Up FY25-26"
	Summary string
	Warning string // the strong warning of AAM-DST-10
	Form    buttonView
	Token   string
}

// confirmToken binds a confirm page to the user and the fields of its form.
func confirmToken(key []byte, userID int64, f decisionForm) string {
	return sessionMAC(key, strings.Join([]string{"confirm", strconv.FormatInt(userID, 10), f.Kind, f.Target, f.FY,
		strconv.FormatInt(f.FromRunID, 10)}, "|"))
}

func validConfirmToken(key []byte, userID int64, f decisionForm, token string) bool {
	return hmac.Equal([]byte(confirmToken(key, userID, f)), []byte(token))
}

// titleDest is the destination in a heading: "The NAS" or "The Cloud".
func titleDest(target string) string {
	switch target {
	case "nas":
		return "The NAS"
	case "cloud":
		return "The Cloud"
	}
	return "The Destination"
}

// confirmWords is the heading and the button of the confirm page for a decision kind (W3 item 3). The heading
// asks the question and the button repeats the answer, so that the person knows what the button would do.
// empty says the destination is new and empty (AAM-DST-08).
func confirmWords(f decisionForm, empty bool) (heading, button string) {
	switch f.Kind {
	case runner.KindExtendFinal:
		return "Try The Final Backup Of " + f.FY + " For 7 More Days?", "Try For 7 More Days"
	case runner.KindRetireFolder:
		return "Stop Backing Up " + f.FY + " On " + titleDest(f.Target) + "?", "Stop Backing Up " + f.FY
	case runner.KindAdoptTarget:
		what := titleDest(f.Target)
		if empty {
			what = "The Empty " + strings.TrimPrefix(titleDest(f.Target), "The ")
		}
		return "Use " + what + " As The Backup Destination?", "Use This Destination"
	case runner.KindCloseOffFaults:
		return "Close These Problems Of " + titleDest(f.Target) + "?", "Close These Problems"
	}
	return "Confirm Decision", "Confirm"
}

const warnDST10 = "Stop and check first. If this is the wrong destination, the backup can overwrite or delete files there. " +
	"Press the button only if you know why the destination changed."

func decisionConfirmHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	now := clockOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := configOf(d)
		g, ok := gateFrom(r.Context())
		if d.Store == nil || cfg == nil || !ok {
			writeMessage(w, programErrorMessage())
			return
		}
		ctx := r.Context()
		form, err := parseDecisionForm(r.URL.Query(), cfg)
		if err != nil {
			writeDecisionError(w, log, err)
			return
		}
		req, err := decisionRequest(ctx, d.Store, cfg, form, now())
		if err != nil {
			writeDecisionError(w, log, err)
			return
		}
		prepared, err := PrepareDecision(ctx, Deps{Store: d.Store, Now: now, Config: d.Config}, req)
		if err != nil {
			writeDecisionError(w, log, err)
			return
		}
		c, _ := claimsOf(ctx)
		page := confirmPage{
			layoutData: layoutFor(ctx, "Confirm Decision"),
			Summary:    prepared.Summary,
			Form:       buttonView{Kind: form.Kind, Target: form.Target, FY: form.FY},
			Token:      confirmToken(g.key, c.UserID, form),
		}
		if form.FromRunID != 0 {
			page.Form.FromRunID = strconv.FormatInt(form.FromRunID, 10)
		}
		incs, err := d.Store.OpenIncidents(ctx, &form.Target)
		if err != nil {
			log.Error("decision", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		empty := false
		for _, inc := range incs {
			if form.Kind == "adopt_target" && inc.FaultCode == "AAM-DST-10" {
				page.Warning = warnDST10
			}
			if form.Kind == "adopt_target" && inc.FaultCode == faults.CodeDST09 {
				empty = true
			}
		}
		page.Heading, page.Button = confirmWords(form, empty)
		body, err := renderPage("confirm", page)
		if err != nil {
			log.Error("render", "page", "confirm", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		writeHTMLPage(w, http.StatusOK, body)
	})
}
