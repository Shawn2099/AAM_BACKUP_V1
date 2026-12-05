package web

// GET /login and POST /login (17 s6.5). The verification, the failure sleep and the global mutex are
// in login.go (loginGate); this file turns one attempt into a page or a cookie. Logout is in login.go
// too. Nothing here logs: the gate logs the outcome, and no password or hash is ever written out.

import (
	"log/slog"
	"net/http"
)

// loginPageData is the data of login.html.
type loginPageData struct {
	layoutData
	Next    string // validated (s6.6) target that the form sends back as the hidden next field
	Reauth  bool   // true shows the admin confirm line (reauth=1)
	Notice  string // success line, e.g. after a password change
	Message string // "Wrong password." or "Type the password."; empty on a plain GET
}

// loginPageHandler is GET /login (17 s6.5): the form, with next validated and reauth=1 honoured.
func loginPageHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		notice := ""
		if q.Get("done") == "password_changed" {
			notice = "AAM Backup changed the password. Log in again."
		}
		renderLoginPage(w, http.StatusOK, loginPageData{Next: safeNext(q.Get("next")), Reauth: q.Get("reauth") == "1", Notice: notice})
	})
}

// loginSubmitHandler is POST /login (17 s6.5 steps 1-6). The admin hash, the viewer hash and the
// session key come from the setup gate (gateFrom). The shared gate g does the verification under
// its mutex, and the clock comes from d. A 303 sets the cookie; 400 and 401 re-render the form.
func loginSubmitHandler(d ServerDeps, g *loginGate) http.Handler {
	now := clockOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gs, ok := gateFrom(r.Context())
		if !ok {
			// The gate runs before every non-exempt route, so this is a wiring fault. Fail closed.
			writeMessage(w, programErrorMessage())
			return
		}
		if err := r.ParseForm(); err != nil {
			renderLogin(w, http.StatusBadRequest, "/status", false, "AAM Backup could not read the form. Reload the page. Then try again.")
			return
		}
		next := r.PostForm.Get("next")
		reauth := r.PostForm.Get("reauth") == "1"

		res := g.attemptFrom(remoteHost(r), gs.adminHash, gs.viewerHash, r.PostForm.Get("password"), next, now())
		if res.Status == http.StatusSeeOther {
			value := encodeSession(gs.key, res.Claims)
			// A login in the same second as a logout of the same role issues the logged-out value again (UI-L1).
			if d.Store != nil && gs.revoked.isRevoked(value, now()) {
				if err := unrevokeSession(r.Context(), d.Store, value, now()); err != nil {
					logOf(d).Error("login", "err", err.Error())
					writeMessage(w, programErrorMessage())
					return
				}
			}
			writeSessionCookie(w, value)
			redirect(w, res.Location, http.StatusSeeOther)
			return
		}
		renderLogin(w, res.Status, safeNext(next), reauth, res.Message)
	})
}

// renderLogin writes the login page with the given status. A render failure is a programming error
// (the templates are checked at startup), so it becomes the AAM-SYS-13 page.
func renderLogin(w http.ResponseWriter, status int, next string, reauth bool, msg string) {
	renderLoginPage(w, status, loginPageData{Next: next, Reauth: reauth, Message: msg})
}

func renderLoginPage(w http.ResponseWriter, status int, data loginPageData) {
	data.layoutData = layoutData{Title: "Log in"}
	body, err := renderPage("login", data)
	if err != nil {
		slog.Default().Error("render", "page", "login", "err", err.Error())
		writeMessage(w, programErrorMessage())
		return
	}
	writeHTMLPage(w, status, body)
}
