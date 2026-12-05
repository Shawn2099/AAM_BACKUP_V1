package web

// Login core and logout response (17 s6.5, s13.2 WEB-113..WEB-123). The verifier, the
// failure sleeper and the logger are injected, and `now` is passed in, so the logic is
// testable without a clock or Argon2 on the hot path. The HTTP handler (M5-C08) turns
// loginResult into a response; nothing here touches a request except logoutResponse.

import (
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"aam/internal/password"
)

// LoginFailDelay is the sleep after a failed login (17 s8, s6.5).
const LoginFailDelay = time.Second

// Login outcomes, as written to the `login` log record (17 s9).
const (
	outcomeOK        = "ok"
	outcomeFail      = "fail"
	outcomeHashError = "hash_error"
	outcomeBusy      = "busy"
)

// loginMaxQueued is how many attempts may be in the gate (one verifying or sleeping, the rest waiting) before
// further ones are refused with 503 (R4-13). Each failure holds the gate for LoginFailDelay, so a flood cannot
// keep a real login waiting longer than about loginMaxQueued seconds.
const loginMaxQueued = 8

// loginGate serialises login verification behind one mutex (17 s6.5 step 2).
type loginGate struct {
	mu     sync.Mutex
	queued atomic.Int32
	verify func(phc, pw string) (bool, error)
	sleep  func(time.Duration)
	log    *slog.Logger
}

// loginResult is what the login handler needs from one attempt.
type loginResult struct {
	Status   int           // 303 on success, 400 for an empty or oversize password, 401 for a failure
	Message  string        // body text for 400 and 401; empty on 303
	Role     string        // roleAdmin or roleViewer on success; "" otherwise
	Claims   sessionClaims // on success: Issued = now; AdminUnix = now for admin, 0 for viewer
	Location string        // on success: safeNext(next); empty otherwise
}

// newLoginGate builds the gate. verify is password.Verify in production, sleep is
// time.Sleep, and log receives one "login" record per attempt that reached verification.
func newLoginGate(verify func(phc, pw string) (bool, error), sleep func(time.Duration), log *slog.Logger) *loginGate {
	return &loginGate{verify: verify, sleep: sleep, log: log}
}

// attempt runs the 17 s6.5 steps 1-6 for one POST /login. adminHash and viewerHash are the
// stored PHC strings ("" means not set). A failure sleeps LoginFailDelay while the mutex is held.
func (g *loginGate) attempt(adminHash, viewerHash, pw, next string, now time.Time) loginResult {
	return g.attemptFrom("", adminHash, viewerHash, pw, next, now)
}

// attemptFrom is attempt with the client address of the request (UI-L2): remote (host only, from RemoteAddr,
// never a forwarded header) is written to the login record, so failed logins can be traced to a machine.
// "" leaves the field out.
func (g *loginGate) attemptFrom(remote, adminHash, viewerHash, pw, next string, now time.Time) loginResult {
	log := g.log
	if remote != "" {
		log = log.With("remote", remote)
	}
	// Step 1: an empty or oversize password is refused before any verification or sleep.
	if pw == "" || len(pw) > password.PasswordMaxLength {
		return loginResult{Status: http.StatusBadRequest, Message: "Type the password."}
	}

	role, outcome := g.gated(adminHash, viewerHash, pw)
	switch outcome {
	case outcomeOK:
		log.Info("login", "outcome", outcomeOK, "role", role)
		claims := sessionClaims{
			Role:   role,
			Issued: now.Unix(),
			FP:     password.Fingerprint(adminHash, viewerHash),
		}
		if role == roleAdmin {
			claims.AdminUnix = now.Unix()
		}
		return loginResult{Status: http.StatusSeeOther, Role: role, Claims: claims, Location: safeNext(next)}
	case outcomeBusy:
		log.Warn("login", "outcome", outcomeBusy)
		return loginResult{Status: http.StatusServiceUnavailable, Message: "Too many users try to log in at the same time. Wait a few seconds. Then try again."}
	case outcomeHashError:
		log.Error("login", "outcome", outcomeHashError)
	default:
		log.Info("login", "outcome", outcomeFail)
	}
	return loginResult{Status: http.StatusUnauthorized, Message: "Wrong password."}
}

// gated runs the verification under the global mutex (17 s6.5 steps 2-5). Every failure,
// including a hash error, sleeps LoginFailDelay before the mutex is released.
func (g *loginGate) gated(adminHash, viewerHash, pw string) (role, outcome string) {
	if g.queued.Add(1) > loginMaxQueued {
		g.queued.Add(-1)
		return "", outcomeBusy
	}
	defer g.queued.Add(-1)
	g.mu.Lock()
	defer g.mu.Unlock()
	role, outcome = g.check(adminHash, viewerHash, pw)
	if outcome != outcomeOK {
		g.sleep(LoginFailDelay)
	}
	return role, outcome
}

// check verifies pw against the admin hash, then the viewer hash when one is set. A Verify
// error stops at once: the viewer hash is not tried after an error on either hash.
func (g *loginGate) check(adminHash, viewerHash, pw string) (role, outcome string) {
	ok, err := g.verify(adminHash, pw)
	if err != nil {
		return "", outcomeHashError
	}
	if ok {
		return roleAdmin, outcomeOK
	}
	if viewerHash == "" {
		return "", outcomeFail
	}
	ok, err = g.verify(viewerHash, pw)
	if err != nil {
		return "", outcomeHashError
	}
	if ok {
		return roleViewer, outcomeOK
	}
	return "", outcomeFail
}

// remoteHost is the host part of r.RemoteAddr (the TCP peer), or RemoteAddr itself when it has no port.
func remoteHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// logoutResponse writes the POST /logout response (17 s6.5): the session cookie is cleared
// with the same attributes as a login cookie, then 303 to /login.
func logoutResponse(w http.ResponseWriter) {
	clearSessionCookie(w)
	redirect(w, "/login", http.StatusSeeOther)
}

// clearSessionCookie expires aam_s with the attributes of a login cookie (17 s6.4, s6.5).
func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1, // written as Max-Age=0
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}
