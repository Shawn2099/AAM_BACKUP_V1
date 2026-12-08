package web

// The route table (17 s5, s13.3). Every row is registered through wrapRole; the role is the only
// difference between rows. Every page of M5 is a real handler (the status, runs and run detail pages
// from C09 on, the rest from C10 to C13).

import (
	"log/slog"
	"net/http"
	"time"

	"aam/internal/password"
)

// routeTable returns the production routes. The handlers are built from d but touch nothing until a
// request arrives, so a zero ServerDeps is fine for the table itself. One login gate is shared by
// every login route of the table, so there is one verification mutex per server (17 s6.5 step 2).
func routeTable(d ServerDeps) []route {
	log := d.Log
	if log == nil {
		log = slog.Default()
	}
	login := newLoginGate(password.Verify, time.Sleep, log)

	failed := &failedLogins{}
	users := &usersHandlers{d: d}

	return []route{
		{Pattern: "GET /health", Access: accessPublic, Handler: healthHandler(d)},
		{Pattern: "GET /static/app.css", Access: accessPublic, Handler: staticCSSHandler()},
		{Pattern: "GET /static/favicon.svg", Access: accessPublic, Handler: faviconHandler()},

		// GET /{$}: the root only. A plain "GET /" would also catch unknown paths.
		{Pattern: "GET /{$}", Access: accessViewer, Handler: http.HandlerFunc(rootRedirect)},

		{Pattern: "GET /login", Access: accessPublic, Handler: loginPageHandler(d)},
		{Pattern: "POST /login", Access: accessPublic, Handler: loginSubmitHandler(d, login, failed)},
		{Pattern: "POST /logout", Access: accessAccount, Handler: logoutHandler(d)},
		{Pattern: "GET /users", Access: accessAdminFresh, Handler: users.page()},
		{Pattern: "POST /users/add", Access: accessAdminFresh, Handler: users.add()},
		{Pattern: "GET /users/{id}/{action}", Access: accessAdminFresh, Handler: users.actionPage()},
		{Pattern: "POST /users/{id}/{action}", Access: accessAdminFresh, Handler: users.actionPost()},
		{Pattern: "GET /audit", Access: accessAdmin, Handler: auditHandler(d)},

		{Pattern: "GET /report-email/{kind}", Access: accessViewer, Handler: reportEmailPageHandler(d)},
		{Pattern: "POST /report-email/{kind}", Access: accessViewer, Handler: reportEmailPostHandler(d)},

		{Pattern: "GET /account", Access: accessAccount, Handler: accountPageHandler()},
		{Pattern: "POST /account/password", Access: accessAccount, Handler: accountPasswordHandler(d, login)},

		{Pattern: "GET /status", Access: accessViewer, Handler: statusHandler(d)},            // M5-C09
		{Pattern: "GET /runs", Access: accessViewer, Handler: runsHandler(d)},                // M5-C09
		{Pattern: "GET /runs/{id}", Access: accessViewer, Handler: runDetailHandler(d)},      // M5-C09
		{Pattern: "GET /decisions", Access: accessViewer, Handler: decisionsPageHandler(d)},  // M5-C10
		{Pattern: "POST /decisions", Access: accessViewer, Handler: decisionsPostHandler(d)}, // M5-C10; fresh login checked inside
		{Pattern: "GET /decisions/confirm", Access: accessViewer, Handler: decisionConfirmHandler(d)},
		{Pattern: "POST /trigger/{job}", Access: accessViewer, Handler: triggerHandler(d)},               // M5-C11
		{Pattern: "GET /settings", Access: accessAdminFresh, Handler: settingsPageHandler(d)},            // M5-C12
		{Pattern: "POST /settings", Access: accessAdminFresh, Handler: settingsSaveHandler(d)},           // M5-C12
		{Pattern: "POST /settings/secret", Access: accessAdminFresh, Handler: settingsSecretHandler(d)},  // M5-C12
		{Pattern: "POST /settings/restart", Access: accessAdminFresh, Handler: restartHandler(d)},        // M5-C13
		{Pattern: "GET /settings/folder", Access: accessAdminFresh, Handler: folderPageHandler(d)},       // U2: folders only
		{Pattern: "POST /settings/check", Access: accessAdminFresh, Handler: checkNowHandler(d)},         // U2
		{Pattern: "POST /settings/testmail", Access: accessAdminFresh, Handler: testMailHandler(d)},      // U2
		{Pattern: "GET /settings/restarting", Access: accessAdmin, Handler: restartingHandler(d)},        // R1: text only
		{Pattern: "GET /restore", Access: accessAdmin, Handler: restoreHandler(d)},                       // M5-C13
		{Pattern: "GET /reports", Access: accessViewer, Handler: reportsHandler(d)},                      // M5-C13
		{Pattern: "GET /reports/{kind}/{file}", Access: accessViewer, Handler: reportDownloadHandler(d)}, // M6-C16
	}
}

// rootRedirect answers GET / for a valid session (17 s13.3 WEB-203): 303 to the status page.
func rootRedirect(w http.ResponseWriter, _ *http.Request) {
	redirect(w, "/status", http.StatusSeeOther)
}

// logoutHandler is POST /logout (17 s6.5). The cookie is also ended on the server (UI-L1): its id goes into the
// revoked set, so a copy of it is refused too. A failed write is logged; the browser cookie is cleared anyway.
func logoutHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	now := clockOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookieName)
		claims, ok := r.Context().Value(claimsCtxKey{}).(sessionClaims)
		if err == nil && ok && d.Store != nil {
			audit(r.Context(), d.Store, log, actorOf(r), auditLogout, "", nil)
			if err := revokeSession(r.Context(), d.Store, c.Value, claims.Issued, now()); err != nil {
				log.Error("logout", "err", err.Error())
			}
		}
		logoutResponse(w)
	})
}
