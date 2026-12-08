package web

// GET /login and POST /login (17 s6.5, P281): Name and Password. The verification, the failure sleep, the global
// mutex and the limit per client address are in login.go (loginGate); this file turns one attempt into a page or
// a cookie. A typed name that is not a user is never logged or stored, and no password or hash is written out.

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"aam/internal/password"
	"aam/internal/store"
)

// loginPageData is the data of login.html.
type loginPageData struct {
	layoutData
	Next    string // validated (s6.6) target that the form sends back as the hidden next field
	Reauth  bool   // true shows the confirm line (reauth=1)
	Notice  string // why the person sees this page: password changed, session ended, action not done
	Message string // the reason of a refused attempt; empty on a plain GET
	Hint    bool   // true while the upgraded accounts keep their names
}

// loginNotice is the line above the form. Only known values of the query give a text.
func loginNotice(done, why string) string {
	switch {
	case done == "password_changed":
		return "AAM Backup changed the password. Log in again."
	case why == "ended":
		return "Your session ended. Log in again."
	case why == "notdone":
		return "AAM Backup did not do the action. Log in. Then try again."
	}
	return ""
}

// upgradeHint reports whether an account that the upgrade made still has its first name.
func upgradeHint(ctx context.Context, db *store.DB) bool {
	if db == nil {
		return false
	}
	users, err := db.ListUsers(ctx, false)
	if err != nil {
		return false
	}
	for _, u := range users {
		if u.FromUpgrade && (u.Name == store.DefaultAdminName || u.Name == store.DefaultUserName) {
			return true
		}
	}
	return false
}

// loginPageHandler is GET /login (17 s6.5): the form, with next validated and reauth=1 honoured.
func loginPageHandler(d ServerDeps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		renderLoginPage(w, http.StatusOK, loginPageData{
			Next: safeNext(q.Get("next")), Reauth: q.Get("reauth") == "1",
			Notice: loginNotice(q.Get("done"), q.Get("why")), Hint: upgradeHint(r.Context(), d.Store),
		})
	})
}

// loginSubmitHandler is POST /login. The session key comes from the setup gate (gateFrom). The shared gate g
// does the verification under its mutex, and the clock comes from d. A 303 sets the cookie; a refused attempt
// re-renders the form.
func loginSubmitHandler(d ServerDeps, g *loginGate, rec *failedLogins) http.Handler {
	now := clockOf(d)
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gs, ok := gateFrom(r.Context())
		if !ok || d.Store == nil {
			// The gate runs before every non-exempt route, so this is a wiring fault. Fail closed.
			writeMessage(w, programErrorMessage())
			return
		}
		ctx := r.Context()
		hint := upgradeHint(ctx, d.Store)
		if err := r.ParseForm(); err != nil {
			renderLoginPage(w, http.StatusBadRequest, loginPageData{Next: "/status", Hint: hint,
				Message: "AAM Backup could not read the form. Reload the page. Then try again."})
			return
		}
		next := r.PostForm.Get("next")
		reauth := r.PostForm.Get("reauth") == "1"

		var user *store.User
		if name := r.PostForm.Get("name"); password.NameKey(name) != "" {
			u, err := d.Store.UserByNameKey(ctx, name)
			switch {
			case err == nil:
				user = &u
			case !errors.Is(err, store.ErrNotFound):
				log.Error("login", "err", err.Error())
				writeMessage(w, programErrorMessage())
				return
			}
		}
		at := now()
		res := g.attempt(remoteHost(r), user, r.PostForm.Get("password"), next, at)
		if res.Status != http.StatusSeeOther {
			if res.Outcome == outcomeFail || res.Outcome == outcomeHashError {
				rec.record(ctx, d.Store, user, remoteHost(r), at, log)
			}
			renderLoginPage(w, res.Status, loginPageData{Next: safeNext(next), Reauth: reauth, Message: res.Message, Hint: hint})
			return
		}
		value := encodeSession(gs.key, sessionClaims{UserID: user.ID, Epoch: int64(user.Epoch), Issued: at.Unix(), PwUnix: at.Unix()})
		// A login in the same second as a logout of the same user issues the logged-out value again (UI-L1).
		if gs.revoked.isRevoked(value, at) {
			if err := unrevokeSession(ctx, d.Store, value, at); err != nil {
				log.Error("login", "err", err.Error())
				writeMessage(w, programErrorMessage())
				return
			}
		}
		if err := d.Store.TouchLastLogin(ctx, user.ID, at); err != nil {
			log.Error("login", "err", err.Error())
		}
		by := store.Actor{Kind: store.ActorWeb, ID: user.ID, Name: user.Name, Role: user.Role, Remote: remoteHost(r)}
		audit(ctx, d.Store, log, by, auditLogin, "", nil)
		writeSessionCookie(w, value)
		redirect(w, res.Location, http.StatusSeeOther)
	})
}

func renderLoginPage(w http.ResponseWriter, status int, data loginPageData) {
	data.layoutData = layoutData{Title: "Log In"}
	body, err := renderPage("login", data)
	if err != nil {
		slog.Default().Error("render", "page", "login", "err", err.Error())
		writeMessage(w, programErrorMessage())
		return
	}
	writeHTMLPage(w, status, body)
}
