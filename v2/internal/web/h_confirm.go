package web

// GET /decisions/confirm (P281): every decision button opens this page first. It shows what the decision does and
// holds a token, so POST /decisions accepts only a decision that the person saw on this page.

import (
	"crypto/hmac"
	"net/http"
	"strconv"
	"strings"
)

// confirmPage is the data of confirm.html.
type confirmPage struct {
	layoutData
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

const warnDST10 = "Stop and check first. If this is the wrong destination, the backup can overwrite or delete files there. " +
	"Approve only if you know why the destination changed."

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
		for _, inc := range incs {
			if form.Kind == "adopt_target" && inc.FaultCode == "AAM-DST-10" {
				page.Warning = warnDST10
			}
		}
		body, err := renderPage("confirm", page)
		if err != nil {
			log.Error("render", "page", "confirm", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		writeHTMLPage(w, http.StatusOK, body)
	})
}
