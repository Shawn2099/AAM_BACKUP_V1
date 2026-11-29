package web

// The route table (17 s5, s13.3). Every row is registered through wrapRole; the role is the only
// difference between rows. Handlers that are not built yet answer 501 and are replaced by the page
// chunks (M5-C10..C13). The status, runs and run detail pages are real from C09 on.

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

	return []route{
		{Pattern: "GET /health", Access: accessPublic, Handler: healthHandler(d)},
		{Pattern: "GET /static/app.css", Access: accessPublic, Handler: staticCSSHandler()},

		// GET /{$}: the root only. A plain "GET /" would also catch unknown paths.
		{Pattern: "GET /{$}", Access: accessViewer, Handler: http.HandlerFunc(rootRedirect)},

		{Pattern: "GET /login", Access: accessPublic, Handler: loginPageHandler()},
		{Pattern: "POST /login", Access: accessPublic, Handler: loginSubmitHandler(d, login)},
		{Pattern: "POST /logout", Access: accessViewer, Handler: http.HandlerFunc(logoutHandler)},

		{Pattern: "GET /status", Access: accessViewer, Handler: statusHandler(d)},                           // M5-C09
		{Pattern: "GET /runs", Access: accessViewer, Handler: runsHandler(d)},                               // M5-C09
		{Pattern: "GET /runs/{id}", Access: accessViewer, Handler: runDetailHandler(d)},                     // M5-C09
		{Pattern: "GET /decisions", Access: accessViewer, Handler: decisionsPageHandler(d)},                 // M5-C10
		{Pattern: "POST /decisions", Access: accessAdminFresh, Handler: decisionsPostHandler(d)},            // M5-C10
		{Pattern: "POST /trigger/{job}", Access: accessAdminFresh, Handler: triggerHandler(d)},              // M5-C11
		{Pattern: "GET /settings", Access: accessAdminFresh, Handler: settingsPageHandler(d)},               // M5-C12
		{Pattern: "POST /settings", Access: accessAdminFresh, Handler: settingsSaveHandler(d)},              // M5-C12
		{Pattern: "POST /settings/secret", Access: accessAdminFresh, Handler: settingsSecretHandler(d)},     // M5-C12
		{Pattern: "POST /settings/password", Access: accessAdminFresh, Handler: settingsPasswordHandler(d)}, // M5-C12
		{Pattern: "POST /settings/restart", Access: accessAdminFresh, Handler: notBuilt()},                  // M5-C13
		{Pattern: "GET /restore", Access: accessViewer, Handler: notBuilt()},                                // M5-C13
		{Pattern: "GET /reports", Access: accessViewer, Handler: notBuilt()},                                // M5-C13
	}
}

// rootRedirect answers GET / for a valid session (17 s13.3 WEB-203): 303 to the status page.
func rootRedirect(w http.ResponseWriter, _ *http.Request) {
	redirect(w, "/status", http.StatusSeeOther)
}

// logoutHandler is POST /logout (17 s6.5).
func logoutHandler(w http.ResponseWriter, _ *http.Request) {
	logoutResponse(w)
}

// notBuilt is the placeholder of a route whose page chunk has not landed yet.
func notBuilt() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeMessage(w, message{
			Code:  http.StatusNotImplemented,
			Title: "Not built yet",
			Lines: []string{"This page is not part of this build yet."},
		})
	})
}
