package web

// POST /settings/check ("Check Now") and POST /settings/testmail ("Send Test Email") (2.1 U2, C4). Each runs the
// shared checks of the setup package through a func the app supplies and shows the result lines. They save
// nothing: no config, no secret, no database row. The only outside effects are the tests themselves (one test file
// on the NAS share and in the cloud prefix, one mail). The wake-up and shutdown tests are not reachable from here:
// the app func names its groups, and they are only nas and gcs, or mail.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"aam/internal/setup"
)

// checkLimit bounds one whole button press (each group inside has its own 20 s limit in the app func). A var only
// for tests.
var checkLimit = 45 * time.Second

// checkBusy lets one check run at a time, so a double click does not start two tests against the NAS and cloud.
var checkBusy sync.Mutex

// The least time between two presses of one test button: each press writes a test file or sends an email.
const (
	checkNowCooldown = 30 * time.Second
	testMailCooldown = time.Minute
)

type checkRow struct {
	ID, State, Message, Fix string
	Name, Word, Chip        string // what the page shows: a name, a word and a chip class for ID and State
}

// checkNames are the names the page shows for the ids of the check groups. An id that is not here is shown as it is.
var checkNames = map[string]string{"mail": "Email", "nas": "NAS", "gcs": "Cloud", "config": "Settings"}

// checkWord is the word and the chip class (ok, warn, bad or idle) of a check state.
func checkWord(state string) (word, chip string) {
	switch state {
	case string(setup.CheckPass):
		return "Passed", "ok"
	case string(setup.CheckWarn):
		return "Warning", "warn"
	case string(setup.CheckFail):
		return "Failed", "bad"
	case string(setup.CheckNotTested):
		return "Not Tested", "idle"
	}
	return state, "idle"
}

type checkPage struct {
	layoutData
	Heading string
	Summary string // for example "2 Passed, 1 Failed."
	Back    string // the link back to Settings: the Email section or the check section
	Rows    []checkRow
}

// checkSummary is the count of each result word, in the order Passed, Warning, Failed, Not Tested. A word with no
// row is left out.
func checkSummary(rows []checkRow) string {
	count := map[string]int{}
	for _, r := range rows {
		count[r.Word]++
	}
	var parts []string
	for _, w := range []string{"Passed", "Warning", "Failed", "Not Tested"} {
		if n := count[w]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, w))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ", ") + "."
}

func checkNowHandler(d ServerDeps) http.Handler {
	return checkHandler(d, "check_now", "Check Now", checkNowCooldown, d.CheckNow)
}

func testMailHandler(d ServerDeps) http.Handler {
	return checkHandler(d, "test_mail", "Send Test Email", testMailCooldown, d.SendTestMail)
}

func checkHandler(d ServerDeps, event, heading string, cooldown time.Duration,
	run func(context.Context) []setup.CheckResult) http.Handler {
	log := logOf(d)
	now := clockOf(d)
	var ended time.Time // end of the last check of this button; read and written only under checkBusy
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if run == nil || configOf(d) == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		if !checkBusy.TryLock() {
			writeMessage(w, message{Code: http.StatusConflict, Title: heading + " is already running",
				Lines: []string{"Another check is still running. Wait until it ends. Then try again."}, LinkHref: "/settings", LinkText: "Back To Settings"})
			return
		}
		defer checkBusy.Unlock()
		if wait := cooldown - now().Sub(ended); !ended.IsZero() && wait > 0 && wait <= cooldown {
			writeMessage(w, message{Code: http.StatusTooManyRequests, Title: "Wait before you press " + heading + " again",
				Lines:    []string{fmt.Sprintf("You pressed it a short time ago. Wait %d seconds. Then try again.", int((wait+time.Second-1)/time.Second))},
				LinkHref: "/settings", LinkText: "Back To Settings"})
			return
		}
		defer func() { ended = now() }()
		ctx, cancel := context.WithTimeout(r.Context(), checkLimit)
		defer cancel()
		results := run(ctx)
		log.Info(event, "actor", actorString(r), "lines", len(results))
		action := auditCheckNow
		if event == "test_mail" {
			action = auditTestMail
		}
		audit(r.Context(), d.Store, log, actorOf(r), action, "", nil)
		pageHeading := heading
		if event == "check_now" {
			pageHeading = "Connection Check"
		}
		page := checkPage{layoutData: layoutFor(r.Context(), pageHeading), Heading: pageHeading, Back: "/settings#check"}
		if event == "test_mail" {
			page.Back = "/settings#s-mail"
		}
		for _, c := range results {
			row := checkRow{ID: c.ID, State: string(c.State), Message: c.Message, Fix: c.Fix, Name: c.ID}
			if n, ok := checkNames[c.ID]; ok {
				row.Name = n
			}
			row.Word, row.Chip = checkWord(row.State)
			page.Rows = append(page.Rows, row)
		}
		page.Summary = checkSummary(page.Rows)
		body, err := renderPage("check", page)
		if err != nil {
			log.Error("render", "page", "check", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		writeHTMLPage(w, http.StatusOK, body)
	})
}
