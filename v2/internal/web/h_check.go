package web

// POST /settings/check ("Check now") and POST /settings/testmail ("Send test email") (2.1 U2, C4). Each runs the
// shared checks of the setup package through a func the app supplies and shows the result lines. They save
// nothing: no config, no secret, no database row. The only outside effects are the tests themselves (one test file
// on the NAS share and in the cloud prefix, one mail). The wake-up and shutdown tests are not reachable from here:
// the app func names its groups, and they are only nas and gcs, or mail.

import (
	"context"
	"net/http"
	"sync"
	"time"

	"aam/internal/setup"
)

// checkLimit bounds one whole button press (each group inside has its own 20 s limit in the app func). A var only
// for tests.
var checkLimit = 45 * time.Second

// checkBusy lets one check run at a time, so a double click does not start two tests against the NAS and cloud.
var checkBusy sync.Mutex

type checkRow struct {
	ID, State, Message, Fix string
}

type checkPage struct {
	layoutData
	Heading string
	Rows    []checkRow
}

func checkNowHandler(d ServerDeps) http.Handler {
	return checkHandler(d, "check_now", "Check now", d.CheckNow)
}

func testMailHandler(d ServerDeps) http.Handler {
	return checkHandler(d, "test_mail", "Send test email", d.SendTestMail)
}

func checkHandler(d ServerDeps, event, heading string, run func(context.Context) []setup.CheckResult) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if run == nil || configOf(d) == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		if !checkBusy.TryLock() {
			writeMessage(w, message{Code: http.StatusConflict, Title: heading + " is already running",
				Lines: []string{"Another check is still running. Wait until it ends. Then try again."}, LinkHref: "/settings", LinkText: "Back to the settings"})
			return
		}
		defer checkBusy.Unlock()
		ctx, cancel := context.WithTimeout(r.Context(), checkLimit)
		defer cancel()
		results := run(ctx)
		log.Info(event, "actor", settingsActor, "lines", len(results))
		page := checkPage{layoutData: layoutData{Title: heading, Nav: navFor(roleAdmin)}, Heading: heading}
		for _, c := range results {
			page.Rows = append(page.Rows, checkRow{ID: c.ID, State: string(c.State), Message: c.Message, Fix: c.Fix})
		}
		body, err := renderPage("check", page)
		if err != nil {
			log.Error("render", "page", "check", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		writeHTMLPage(w, http.StatusOK, body)
	})
}
