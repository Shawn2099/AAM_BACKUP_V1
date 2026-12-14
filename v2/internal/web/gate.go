package web

// The setup gate (17 s5.2, s6.3 step 5) and the role wrapper (17 s5.1, s6.3 step 7).
// Every request outside /health and the static files reads the settings and the session key
// first; a route then checks its role against the decoded cookie.

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"aam/internal/core/faults"
	"aam/internal/store"
)

// sessionKeyLen is the length of the session key after decoding (17 s5.2 "not 32 bytes").
const sessionKeyLen = 32

// gateState is what one request needs from the settings and the secrets file.
type gateState struct {
	key     []byte
	revoked revokedSessions // cookies ended by POST /logout (UI-L1)
}

// gateCtxKey is the context key of the gateState of a request.
type gateCtxKey struct{}

// gateFrom returns the gate state the setup gate stored for this request.
func gateFrom(ctx context.Context) (gateState, bool) {
	g, ok := ctx.Value(gateCtxKey{}).(gateState)
	return g, ok
}

// gateExempt reports whether a path skips the setup gate (17 s5.2). Only the path is checked, so a
// wrong method on /health still gets the mux's 405.
func gateExempt(path string) bool {
	return path == "/health" || path == staticCSSPath || path == "/static/favicon.svg"
}

// setupGate is step 5: not set up -> 503, broken settings or session key -> 500, else the state is
// stored for the role wrappers. Evaluated on every request, no cache (so `aam set-password` is seen at once).
func (s *Server) setupGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gateExempt(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		g, ok := s.loadGate(w, r)
		if !ok {
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), gateCtxKey{}, g)))
	})
}

// loadGate reads the settings and the session key. When the server is not usable it writes the
// answer itself and returns ok=false.
func (s *Server) loadGate(w http.ResponseWriter, r *http.Request) (gateState, bool) {
	if s.deps.Store == nil {
		s.gateBroken(w, "db_unreadable", errors.New("store not configured"))
		return gateState{}, false
	}
	ctx := r.Context()
	// Set up means: there is an Admin (P281).
	if _, err := s.deps.Store.ActiveAdmin(ctx); errors.Is(err, store.ErrNotFound) {
		writeNotSetUp(w)
		return gateState{}, false
	} else if err != nil {
		s.gateBroken(w, "db_unreadable", err)
		return gateState{}, false
	}
	key, err := s.sessionKey()
	if err != nil {
		s.gateBroken(w, "session_key_unreadable", err)
		return gateState{}, false
	}
	rawRevoked, _, err := s.deps.Store.GetSetting(ctx, store.KeyWebRevokedSessions)
	if err != nil {
		s.gateBroken(w, "db_unreadable", err)
		return gateState{}, false
	}
	revoked, ok := parseRevoked(rawRevoked)
	if !ok {
		// Only a hand edit of the settings table can do this; the next logout rewrites the value.
		if logNow, repeats := s.thr.Failed("gate:revoked_sessions_unreadable", "", s.now()); logNow {
			s.log.Error("gate", "state", "revoked_sessions_unreadable", "repeats", repeats)
		}
	} else {
		s.thr.OK("gate:revoked_sessions_unreadable")
	}
	return gateState{key: key, revoked: revoked}, true
}

// writeNotSetUp is the not-set-up answer of 17 s5.2: notsetup.html with status 503. If that page cannot be
// rendered, the shared message page carries the same title and sentence.
func writeNotSetUp(w http.ResponseWriter) {
	const title = "AAM Backup has no Admin password yet"
	body, err := renderPage("notsetup", layoutData{Title: title})
	if err != nil {
		writeMessage(w, message{
			Code:  http.StatusServiceUnavailable,
			Title: title,
			Lines: []string{"On the main server, type this command to create the Admin password: aam set-password admin"},
		})
		return
	}
	writeHTMLPage(w, http.StatusServiceUnavailable, body)
}

// sessionKey reads the 32-byte session key from the secrets file (17 s5.2).
func (s *Server) sessionKey() ([]byte, error) {
	if s.deps.Secrets == nil {
		return nil, errors.New("secrets store not configured")
	}
	key, err := s.deps.Secrets.SessionKey()
	if err != nil {
		return nil, err
	}
	if len(key) != sessionKeyLen {
		return nil, errors.New("session key has the wrong length")
	}
	return key, nil
}

// gateBroken logs the cause (no secret value, only the error text) and answers 500 with the page of
// 17 s5.2: AAM-SYS-14 for the secrets, "The backup database cannot be read" for the settings.
func (s *Server) gateBroken(w http.ResponseWriter, state string, err error) {
	if logNow, repeats := s.thr.Failed("gate:"+state, err.Error(), s.now()); logNow {
		s.log.Error("gate", "state", state, "err", err.Error(), "repeats", repeats)
	}
	if state == "session_key_unreadable" {
		writeMessage(w, message{
			Code:  http.StatusInternalServerError,
			Title: faultTitle(faults.CodeSYS14) + " (" + faults.CodeSYS14 + ")",
			Lines: []string{"On the main server, run the command aam doctor."},
		})
		return
	}
	writeMessage(w, message{
		Code:  http.StatusInternalServerError,
		Title: "AAM Backup cannot read the backup database",
		Lines: []string{"On the main server, run the command aam doctor."},
	})
}

// claimsCtxKey is the context key of the decoded session claims of a request that passed a role wrapper.
type claimsCtxKey struct{}

// claimsOf returns the session that passed the role wrapper.
func claimsOf(ctx context.Context) (sessionClaims, bool) {
	c, ok := ctx.Value(claimsCtxKey{}).(sessionClaims)
	return c, ok
}

// roleOf returns the role of the session that passed the role wrapper ("" when none did).
func roleOf(ctx context.Context) string {
	c, _ := claimsOf(ctx)
	return c.Role
}

// access is the role wrapper of one route (17 s6.3 step 7).
type access int

const (
	accessPublic     access = iota // no session needed
	accessViewer                   // any valid session (User or Admin)
	accessAdmin                    // Admin
	accessAdminFresh               // Admin with a password login inside AdminFreshness
	accessAccount                  // any valid session, also one that must change its password first
)

// route is one row of the route table: method-qualified pattern, role wrapper, handler.
type route struct {
	Pattern string
	Access  access
	Handler http.Handler
}

// roleWriter carries the session of a logged-in request to writeMessage.
type roleWriter struct {
	http.ResponseWriter
	claims sessionClaims
}

// Unwrap lets http.ResponseController reach the real writer.
func (w *roleWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// wrapRole applies the role of a route (17 s5.1). Public routes pass straight through.
func (s *Server) wrapRole(a access, next http.Handler) http.Handler {
	if a == accessPublic {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g, ok := gateFrom(r.Context())
		if !ok {
			// Only the exempt paths skip the gate and they have no role routes. Fail closed anyway.
			s.log.Error("gate", "state", "missing_gate_state", "path", r.URL.Path)
			writeMessage(w, programErrorMessage())
			return
		}
		claims, valid, ended, err := s.sessionFrom(w, r, g)
		if err != nil {
			s.gateBroken(w, "db_unreadable", err)
			return
		}
		if !valid {
			s.redirectToLogin(w, r, ended)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), claimsCtxKey{}, claims))
		// From here on the visitor is logged in, so that a message page can show the menu.
		w = &roleWriter{ResponseWriter: w, claims: claims}
		// A new or reset password must be changed first: only the Account page and Log Out stay open.
		if claims.MustChange && a != accessAccount {
			to := "/account"
			if !isGetLike(r) {
				to = "/account?why=notdone"
			}
			redirect(w, to, http.StatusSeeOther)
			return
		}
		if a == accessAdmin || a == accessAdminFresh {
			if claims.Role != roleAdmin {
				line := "An Admin is needed to open this page."
				if !isGetLike(r) {
					line = "An Admin is needed to do this. AAM Backup did not change anything."
				}
				writeMessage(w, message{
					Code:     http.StatusForbidden,
					Title:    "An Admin Is Needed",
					Lines:    []string{line},
					LinkHref: "/status",
					LinkText: "Back To Dashboard",
				})
				return
			}
			if a == accessAdminFresh && !claims.fresh(s.now()) {
				s.redirectReauth(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// sessionFrom decodes the aam_s cookie (17 s6.4) and loads its user. A cookie that is present but invalid is
// cleared, so the browser stops sending it, and ended is true. No cookie, or an invalid one, is "not logged in".
func (s *Server) sessionFrom(w http.ResponseWriter, r *http.Request, g gateState) (claims sessionClaims, valid, ended bool, err error) {
	c, cerr := r.Cookie(sessionCookieName)
	if cerr != nil {
		return sessionClaims{}, false, false, nil
	}
	claims, ok := decodeSession(c.Value, g.key, s.now())
	if ok && g.revoked.isRevoked(c.Value, s.now()) {
		ok = false // logged out (UI-L1)
	}
	if ok {
		u, uerr := s.deps.Store.UserByID(r.Context(), claims.UserID)
		switch {
		case errors.Is(uerr, store.ErrNotFound):
			ok = false
		case uerr != nil:
			return sessionClaims{}, false, false, uerr
		case u.RemovedAt != nil || int64(u.Epoch) != claims.Epoch:
			ok = false
		default:
			claims.Name, claims.Role, claims.MustChange = u.Name, u.Role, u.MustChange
		}
	}
	if !ok {
		clearSessionCookie(w)
		return sessionClaims{}, false, true, nil
	}
	return claims, true, false, nil
}

// redirectToLogin sends a request with no valid session to /login (17 s5.1 "none"). A GET keeps its own path as
// next; any other method goes back to /status. The login page says why: the session ended, or the action was
// not done.
func (s *Server) redirectToLogin(w http.ResponseWriter, r *http.Request, ended bool) {
	if !isGetLike(r) {
		redirect(w, "/login?next=/status&why=notdone", http.StatusSeeOther)
		return
	}
	to := "/login?next=" + url.QueryEscape(nextFor(r))
	if ended {
		to += "&why=ended"
	}
	redirect(w, to, http.StatusSeeOther)
}

// redirectReauth sends a session with an old password login to the log-in-again prompt (17 s5.1 "admin
// (stale)"). A GET keeps its own path as next; a POST returns to /status and the action is not performed.
func (s *Server) redirectReauth(w http.ResponseWriter, r *http.Request) {
	if isGetLike(r) {
		redirect(w, "/login?reauth=1&next="+url.QueryEscape(nextFor(r)), http.StatusSeeOther)
		return
	}
	redirect(w, "/login?reauth=1&next=/status", http.StatusSeeOther)
}

// nextFor is the requested path (with query) after the 17 s6.6 check.
func nextFor(r *http.Request) string {
	return safeNext(r.URL.RequestURI())
}

// isGetLike reports whether a request is a page view (GET or HEAD).
func isGetLike(r *http.Request) bool {
	return r.Method == http.MethodGet || r.Method == http.MethodHead
}

// redirect writes a redirect without a body.
func redirect(w http.ResponseWriter, location string, code int) {
	w.Header().Set("Location", location)
	w.WriteHeader(code)
}
