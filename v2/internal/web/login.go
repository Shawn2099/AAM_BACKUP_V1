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
	"aam/internal/store"
)

// LoginFailDelay is the sleep after a failed login (17 s8, s6.5).
const LoginFailDelay = time.Second

// Login outcomes, as written to the `login` log record (17 s9).
const (
	outcomeOK        = "ok"
	outcomeFail      = "fail"
	outcomeHashError = "hash_error"
	outcomeBusy      = "busy"
	outcomeBlocked   = "blocked"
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
	limit  ipLimiter
}

// loginResult is what the login handler needs from one attempt.
type loginResult struct {
	Status   int    // 303 on success, 400 empty or oversize, 401 failure, 429 too many failures, 503 busy
	Message  string // body text; empty on 303
	Outcome  string // outcomeOK, outcomeFail, ...; "" when nothing was verified
	Location string // on success: safeNext(next); empty otherwise
}

// Rate limit of failed passwords per client address (P281). No account is ever locked.
const (
	loginIPFailures = 10
	loginIPWindow   = 15 * time.Minute
	loginIPBlock    = 15 * time.Minute
	loginIPMax      = 1024 // addresses remembered
)

const (
	msgWrongLogin = "Wrong name or password."
	msgBlockedIP  = "Too many wrong passwords from this computer. Wait 15 minutes. Then try again."
	msgLoginBusy  = "Too many users try to log in at the same time. Wait a few seconds. Then try again."
)

type ipFailures struct {
	times []time.Time
	until time.Time // refused until then
}

// ipLimiter counts the failed passwords per client address.
type ipLimiter struct {
	mu sync.Mutex
	m  map[string]*ipFailures
}

func (l *ipLimiter) blocked(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.m[ip]
	return f != nil && now.Before(f.until)
}

func (l *ipLimiter) fail(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]*ipFailures{}
	}
	f := l.m[ip]
	if f == nil {
		if len(l.m) >= loginIPMax {
			for k, v := range l.m {
				if !now.Before(v.until) && (len(v.times) == 0 || now.Sub(v.times[len(v.times)-1]) >= loginIPWindow) {
					delete(l.m, k)
				}
			}
			if len(l.m) >= loginIPMax {
				clear(l.m)
			}
		}
		f = &ipFailures{}
		l.m[ip] = f
	}
	keep := f.times[:0]
	for _, t := range f.times {
		if now.Sub(t) < loginIPWindow {
			keep = append(keep, t)
		}
	}
	f.times = append(keep, now)
	if len(f.times) >= loginIPFailures {
		f.until = now.Add(loginIPBlock)
		f.times = nil
	}
}

// newLoginGate builds the gate. verify is password.Verify in production, sleep is
// time.Sleep, and log receives one "login" record per attempt that reached verification.
func newLoginGate(verify func(phc, pw string) (bool, error), sleep func(time.Duration), log *slog.Logger) *loginGate {
	return &loginGate{verify: verify, sleep: sleep, log: log}
}

// attempt runs one POST /login (17 s6.5, P281). user is the active user of the typed name, or nil when there is
// none: the password is then verified against password.DummyHash, so both cases take the same time and give the
// same answer. A typed name that is not a user is never logged. remote is the client address (UI-L2).
func (g *loginGate) attempt(remote string, user *store.User, pw, next string, now time.Time) loginResult {
	log := g.log
	if remote != "" {
		log = log.With("remote", remote)
	}
	// Step 1: an empty or oversize password is refused before any verification or sleep.
	if pw == "" || len(pw) > password.PasswordMaxLength {
		return loginResult{Status: http.StatusBadRequest, Message: "Type the name and the password."}
	}
	if user != nil {
		log = log.With("user", user.Name)
	}
	hash := password.DummyHash
	if user != nil {
		hash = user.Hash
	}
	outcome := g.check(remote, hash, pw, user != nil, now)
	switch outcome {
	case outcomeOK:
		log.Info("login", "outcome", outcomeOK, "role", user.Role)
		return loginResult{Status: http.StatusSeeOther, Outcome: outcome, Location: safeNext(next)}
	case outcomeBusy:
		log.Warn("login", "outcome", outcomeBusy)
		return loginResult{Status: http.StatusServiceUnavailable, Outcome: outcome, Message: msgLoginBusy}
	case outcomeBlocked:
		log.Warn("login", "outcome", outcomeBlocked)
		return loginResult{Status: http.StatusTooManyRequests, Outcome: outcome, Message: msgBlockedIP}
	case outcomeHashError:
		log.Error("login", "outcome", outcomeHashError)
	default:
		log.Info("login", "outcome", outcomeFail)
	}
	return loginResult{Status: http.StatusUnauthorized, Outcome: outcome, Message: msgWrongLogin}
}

// check verifies pw against hash under the global mutex (17 s6.5 steps 2-5). Every failure, including a hash
// error, sleeps LoginFailDelay before the mutex is released and counts for the client address. known is false
// when hash belongs to no user.
func (g *loginGate) check(remote, hash, pw string, known bool, now time.Time) (outcome string) {
	if g.limit.blocked(remote, now) {
		return outcomeBlocked
	}
	if g.queued.Add(1) > loginMaxQueued {
		g.queued.Add(-1)
		return outcomeBusy
	}
	defer g.queued.Add(-1)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.limit.blocked(remote, now) {
		return outcomeBlocked
	}
	ok, err := g.verify(hash, pw)
	switch {
	case err != nil:
		outcome = outcomeHashError
	case ok && known:
		return outcomeOK
	default:
		outcome = outcomeFail
	}
	g.limit.fail(remote, now)
	g.sleep(LoginFailDelay)
	return outcome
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
