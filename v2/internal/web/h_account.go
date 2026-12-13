package web

// GET /account and POST /account/password (P281): every person changes the own password. A new password ends all
// sessions of the user, so the person logs in again. No password or hash is logged or echoed.

import (
	"crypto/rand"
	"io"
	"net/http"

	"aam/internal/password"
)

// accountPage is the data of account.html.
type accountPage struct {
	layoutData
	MustChange  bool
	Notice      string
	ThemeNotice string // the notice of Save Appearance: it shows in the Appearance card
	Error       string
	Field       string // the input that Error is about
	Theme       string // the saved colour theme: "light", "dark" or "" (same as the computer)
}

func renderAccount(w http.ResponseWriter, r *http.Request, status int, notice, errText string) {
	renderAccountTheme(w, r, status, notice, "", errText)
}

func renderAccountTheme(w http.ResponseWriter, r *http.Request, status int, notice, themeNotice, errText string) {
	c, _ := claimsOf(r.Context())
	page := accountPage{layoutData: layoutFor(r.Context(), "Account"), MustChange: c.MustChange, Notice: notice, ThemeNotice: themeNotice, Error: errText, Field: fieldOf(errText, "new"), Theme: themeFromCookie(r)}
	if c.MustChange {
		page.Nav = nil
	}
	body, err := renderPage("account", page)
	if err != nil {
		writeMessage(w, programErrorMessage())
		return
	}
	writeHTMLPage(w, status, body)
}

func accountPageHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		notice := ""
		if r.URL.Query().Get("why") == "notdone" {
			notice = "AAM Backup did not do the action. Change your password first."
		}
		themeNotice := ""
		if r.URL.Query().Get("done") == "theme" {
			themeNotice = "Saved. AAM Backup shows the pages in the colours you chose."
		}
		renderAccountTheme(w, r, http.StatusOK, notice, themeNotice, "")
	})
}

// accountPasswordHandler is POST /account/password. The current password is checked through the login gate, so
// wrong ones are slow and count for the client address.
func accountPasswordHandler(d ServerDeps, g *loginGate) http.Handler {
	log := logOf(d)
	now := clockOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ok := claimsOf(r.Context())
		if !ok || d.Store == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		fail := func(err error) {
			log.Error("password_save_failed", "user", c.Name, "err", err.Error())
			writeMessage(w, programErrorMessage())
		}
		if err := r.ParseForm(); err != nil {
			renderAccount(w, r, http.StatusBadRequest, "", "AAM Backup could not read the form. Reload the page. Then try again.")
			return
		}
		u, err := d.Store.UserByID(r.Context(), c.UserID)
		if err != nil {
			fail(err)
			return
		}
		current := r.PostForm.Get("current")
		if current == "" || len(current) > password.PasswordMaxLength {
			renderAccount(w, r, http.StatusUnprocessableEntity, "", "Type your current password.")
			return
		}
		switch g.check(remoteHost(r), u.Hash, current, true, now()) {
		case outcomeOK:
		case outcomeBusy:
			renderAccount(w, r, http.StatusServiceUnavailable, "", msgLoginBusy)
			return
		case outcomeBlocked:
			renderAccount(w, r, http.StatusTooManyRequests, "", msgBlockedIP)
			return
		default:
			renderAccount(w, r, http.StatusUnprocessableEntity, "", "The current password is wrong.")
			return
		}
		newPW := r.PostForm.Get("new")
		reason := ""
		switch {
		case newPW != r.PostForm.Get("confirm"):
			reason = "The two new passwords are not the same."
		case newPW == current:
			reason = "The new password must be different from the current password."
		default:
			if err := password.CheckNew(newPW); err != nil {
				reason = passwordWords(err)
			} else if err := password.CheckNotName(newPW, u.Name); err != nil {
				reason = passwordWords(err)
			}
		}
		if reason != "" {
			renderAccount(w, r, http.StatusUnprocessableEntity, "", reason)
			return
		}
		var rnd io.Reader = rand.Reader
		if d.Rand != nil {
			rnd = d.Rand
		}
		h, err := password.Hash(newPW, rnd)
		if err != nil {
			fail(err)
			return
		}
		if err := d.Store.SetUserPassword(r.Context(), u.ID, h, false, actorOf(r)); err != nil {
			fail(err)
			return
		}
		log.Info("password_set", "user", u.Name)
		clearSessionCookie(w)
		redirect(w, "/login?done=password_changed", http.StatusSeeOther)
	})
}
