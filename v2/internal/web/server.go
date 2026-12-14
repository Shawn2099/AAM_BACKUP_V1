package web

// The dashboard server: types, constructor, middleware chain, 404/405 dispatch and the
// server settings of 17 s6.3. The role gate is in gate.go, the route table in routes.go.
//
// Divergence from 17 s3.2: the dependency struct is ServerDeps, not Deps, because decision.go
// already declares Deps (PrepareDecision). Rename it once decision.go's Deps is renamed (owner).
// Divergence from 17 s3.2: ServerDeps has no Recorder field; config.Recorder (spec 01) does not
// exist yet. Serve (17 s3.2) is in this file, after httpServer.

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"aam/internal/applog"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/setup"
	"aam/internal/store"
)

// HTTPMaxBodyBytes is the request body limit of 17 s6.3 step 3 (PROPOSED-ADD: 1 MiB).
const HTTPMaxBodyBytes = 1 << 20

// bodyReadTimeout bounds the read of a request body in limitBody (A11). A var only for tests.
var bodyReadTimeout = 30 * time.Second

// bodyDrainBytes is how much of an oversize body limitBody still reads and drops so that the 413 page reaches
// the client (UI-L3). Beyond it the connection is closed as before.
const bodyDrainBytes = 16 << 20

// Server settings of 17 s6.3.
const (
	HTTPReadHeaderTimeout = 10 * time.Second
	HTTPWriteTimeout      = 60 * time.Second
	HTTPIdleTimeout       = 2 * HTTPWriteTimeout
)

// contentSecurityPolicy is the exact policy of 17 s6.3 step 2.
const contentSecurityPolicy = "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

// staticCSSPath is the one public static file (17 s6.14); it is cacheable, every other response is no-store.
const staticCSSPath = "/static/app.css"

// ServerDeps is 17 s3.2 Deps (see the file comment for the name and the Recorder divergence).
type ServerDeps struct {
	Paths     paths.Paths           // spec 28
	Store     *store.DB             // spec 02
	Config    func() *config.Config // current config (app holds an atomic pointer)
	SetConfig func(*config.Config)  // app: swap pointer + rewrite last_good_alerts.json (spec 26 s6.6)
	Secrets   *secrets.Store        // spec 01
	Runner    Enqueuer              // spec 07 runner.Runner satisfies it
	Jobs      func() []sched.JobRow // spec 08 job table
	Restart   func() error          // app.RequestRestart (spec 26 s6.8)
	// Uptime is the service's running time. POST /settings/restart restarts nothing while it is under 2 minutes (R1).
	// Nil turns that guard off.
	Uptime func() time.Duration
	// SecretSaved runs after a secret is stored from the dashboard; app rewrites last_good_alerts.json with it so
	// the watchdog's fallback mail holds the new SMTP password (R4-9). May be nil.
	SecretSaved func()
	// CheckNow runs the NAS and cloud checks and SendTestMail the mail check (2.1 U2). The app builds the input from the
	// live config and stored secrets and names the groups, so the wake-up and shutdown tests are out of reach of the
	// dashboard. Neither saves anything. Nil: the buttons answer the program-error page.
	CheckNow     func(ctx context.Context) []setup.CheckResult
	SendTestMail func(ctx context.Context) []setup.CheckResult
	Now          func() time.Time // composition clock (03 s1 "now")
	Log          *slog.Logger     // structured log (03 s11.3)
	Rand         io.Reader        // crypto/rand.Reader in production
}

// Enqueuer is 17 s3.2 (runner.ErrBusy maps to 409, checked by the handler).
type Enqueuer interface {
	Enqueue(ctx context.Context, m runner.ManualRequest) ([]runner.OccurrenceResult, error)
}

// Server is the dashboard server (17 s3.2). Handler() is the full middleware chain.
type Server struct {
	deps    ServerDeps
	log     *slog.Logger
	now     func() time.Time
	mux     *http.ServeMux
	handler http.Handler
	// thr keeps a gate fault that repeats on every request out of the log (F25): first, then once an hour.
	thr applog.Throttle
}

// New builds the production server from the production route table (17 s3.2).
func New(d ServerDeps) (*Server, error) {
	if pageTemplatesErr != nil {
		return nil, pageTemplatesErr
	}
	return newServer(d, routeTable(d))
}

// newServer builds the middleware chain (17 s6.3, outermost first) over the given route table.
// The route table is a parameter so the matrix tests can register probe handlers.
func newServer(d ServerDeps, routes []route) (*Server, error) {
	s := &Server{deps: d, log: d.Log, now: clockOf(d)}
	if s.log == nil {
		s.log = slog.Default()
	}
	mux := http.NewServeMux()
	if err := s.registerRoutes(mux, routes); err != nil {
		return nil, err
	}
	s.mux = mux

	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeMessage(w, message{
			Code:  http.StatusForbidden,
			Title: "AAM Backup did not accept the request",
			Lines: []string{"This form came from another website. Reload the page. Then try again."},
		})
	}))

	var h http.Handler = http.HandlerFunc(s.dispatch)
	h = s.setupGate(h)     // step 5
	h = cop.Handler(h)     // step 4
	h = limitBody(h)       // step 3
	h = securityHeaders(h) // step 2
	h = s.recoverPanics(h) // step 1
	s.handler = h
	return s, nil
}

// registerRoutes puts every route behind its role wrapper (step 7). A bad pattern or a duplicate is
// an error, not a panic, so a broken table fails New.
func (s *Server) registerRoutes(mux *http.ServeMux, routes []route) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("web: route table: %v", r)
		}
	}()
	for _, rt := range routes {
		if rt.Handler == nil {
			return fmt.Errorf("web: route %q has no handler", rt.Pattern)
		}
		mux.Handle(rt.Pattern, s.wrapRole(rt.Access, rt.Handler))
	}
	return nil
}

// Handler returns the full middleware chain (17 s3.2).
func (s *Server) Handler() http.Handler {
	return s.handler
}

// ServeShutdownTimeout bounds the graceful stop of Serve: in-flight requests get this long to finish
// before the connections are closed (26 s6.7 step 4, web Shutdown 5 s).
const ServeShutdownTimeout = 5 * time.Second

// Serve listens on Config().Dashboard.Listen and serves the middleware chain over TLS with cert
// (17 s3.2). It returns when ctx is done, after in-flight requests finish or ServeShutdownTimeout
// has passed, and then the port is free again. A listen failure (port in use, bad address) is
// returned as the *net.OpError from net.Listen; the caller logs it and may retry. A clean stop
// returns nil.
func (s *Server) Serve(ctx context.Context, cert tls.Certificate) error {
	if s.deps.Config == nil {
		return errors.New("web: Serve needs a Config func")
	}
	ln, err := net.Listen("tcp", s.deps.Config().Dashboard.Listen)
	if err != nil {
		return err
	}

	srv := s.httpServer(cert)
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ServeTLS(ln, "", "") }()

	select {
	case err := <-errCh:
		// The server stopped without a Shutdown call; the listener is already closed.
		return err
	case <-ctx.Done():
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), ServeShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		_ = srv.Close()
		<-errCh
		return fmt.Errorf("web: shutdown: %w", err)
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// httpServer returns the TLS server of 17 s6.3 "Server settings". Serve listens on dashboard.listen
// and runs ServeTLS on this value.
func (s *Server) httpServer(cert tls.Certificate) *http.Server {
	return &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: HTTPReadHeaderTimeout,
		WriteTimeout:      HTTPWriteTimeout,
		IdleTimeout:       HTTPIdleTimeout,
		TLSConfig: &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{cert},
		},
		ErrorLog: log.New(newServerErrorLog(s.log, s.now), "", 0),
	}
}

// tlsHandshakePrefix starts the line net/http logs for a failed TLS handshake.
const tlsHandshakePrefix = "http: TLS handshake error from "

// handshakeLogEvery is how often a failed TLS handshake from one client address is logged at WARN (L9).
const handshakeLogEvery = time.Hour

// serverErrorLog is the http.Server ErrorLog (L9, CLI flow findings 2026-12-04). Every line goes to the app log at
// WARN, except TLS handshake errors: a browser that rejects the self-signed certificate fails every few minutes,
// so those are logged at WARN at most once per hour per client IP and at DEBUG otherwise.
type serverErrorLog struct {
	log  *slog.Logger
	now  func() time.Time
	mu   sync.Mutex
	last map[string]time.Time // client IP -> last WARN line
}

func newServerErrorLog(l *slog.Logger, now func() time.Time) *serverErrorLog {
	return &serverErrorLog{log: l, now: now, last: map[string]time.Time{}}
}

func (e *serverErrorLog) Write(p []byte) (int, error) {
	msg := strings.TrimRight(string(p), "\r\n")
	ip, ok := handshakeClient(msg)
	if !ok {
		e.log.Warn(msg)
		return len(p), nil
	}
	if e.warnHandshake(ip, e.now()) {
		e.log.Warn(msg, "repeats", "logged at most once per hour per client")
	} else {
		e.log.Debug(msg)
	}
	return len(p), nil
}

// warnHandshake reports whether a handshake error from ip at now is logged at WARN, and records it.
func (e *serverErrorLog) warnHandshake(ip string, now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if t, seen := e.last[ip]; seen && !now.Before(t) && now.Sub(t) < handshakeLogEvery {
		return false
	}
	if len(e.last) >= 1024 {
		// Bounded: drop the entries older than the hour; if all are recent, start again.
		for k, t := range e.last {
			if now.Sub(t) >= handshakeLogEvery || now.Before(t) {
				delete(e.last, k)
			}
		}
		if len(e.last) >= 1024 {
			clear(e.last)
		}
	}
	e.last[ip] = now
	return true
}

// handshakeClient returns the client IP of a "http: TLS handshake error from <ip>:<port>: <reason>" line.
func handshakeClient(msg string) (string, bool) {
	rest, ok := strings.CutPrefix(msg, tlsHandshakePrefix)
	if !ok {
		return "", false
	}
	addr, _, ok := strings.Cut(rest, ": ")
	if !ok {
		return "", false
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr, true
	}
	return host, true
}

// dispatch is step 6: the mux. An unknown path is 404 and a wrong method on a known path is 405 with
// Allow. The stdlib mux answers both with plain text, so the pattern check comes first.
func (s *Server) dispatch(w http.ResponseWriter, r *http.Request) {
	if _, pattern := s.mux.Handler(r); pattern != "" {
		s.mux.ServeHTTP(w, r)
		return
	}
	if allow := s.allowedMethods(r); len(allow) > 0 {
		w.Header().Set("Allow", strings.Join(allow, ", "))
		writeMessage(w, message{
			Code:  http.StatusMethodNotAllowed,
			Title: "Method not allowed",
			Lines: []string{"This address does not accept that kind of request."},
		})
		return
	}
	// A logged-in visitor gets the normal header with the menu (W3 item 10). A visitor with no valid session gets
	// the plain page, and the cookie of a dead session stays as it is.
	if g, ok := gateFrom(r.Context()); ok && s.deps.Store != nil {
		probe := &discardCookieWriter{ResponseWriter: w}
		if claims, valid, _, err := s.sessionFrom(probe, r, g); err == nil && valid {
			w = &roleWriter{ResponseWriter: w, claims: claims}
		}
	}
	m := message{
		Code:     http.StatusNotFound,
		Title:    "Page Not Found",
		Lines:    []string{"There is no page at this address."},
		LinkHref: "/status",
		LinkText: "Back To Dashboard",
	}
	if _, ok := w.(*roleWriter); !ok {
		m.LinkText = "Go To Log In" // no session: the Dashboard would lead to Log In
	}
	writeMessage(w, m)
}

// allMethods are the methods probed to build an Allow header. GET patterns also match HEAD in the mux.
var allMethods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
	http.MethodPatch, http.MethodDelete, http.MethodOptions,
}

// allowedMethods lists the methods for which the mux has a route on this path.
func (s *Server) allowedMethods(r *http.Request) []string {
	var allow []string
	for _, m := range allMethods {
		probe := *r
		probe.Method = m
		if _, pattern := s.mux.Handler(&probe); pattern != "" {
			allow = append(allow, m)
		}
	}
	return allow
}

// recoverPanics is step 1. A panic is logged (method, path, stack) and answered with the AAM-SYS-13
// page when no header has gone out yet. http.ErrAbortHandler is re-panicked (the stdlib's own signal).
func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tw := &trackingWriter{ResponseWriter: w}
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			s.log.Error("panic", "method", r.Method, "path", r.URL.Path, "stack", string(debug.Stack()))
			if tw.wrote {
				return
			}
			setSecurityHeaders(tw.Header(), r.URL.Path)
			writeMessage(tw, programErrorMessage())
		}()
		next.ServeHTTP(tw, r)
		// F9: many handlers answer 5xx without a log line of their own; this one line covers them all.
		// Path only, never the query.
		if tw.status >= 500 {
			s.log.Warn("http 5xx", "event", "http_5xx", "method", r.Method, "path", r.URL.Path, "status", tw.status, "remote", remoteHost(r))
		}
	})
}

// trackingWriter records whether a status line or body has gone out, so a panic can tell whether an
// error page is still possible, and the status code, so a 5xx can be logged.
type trackingWriter struct {
	http.ResponseWriter
	wrote  bool
	status int
}

func (t *trackingWriter) WriteHeader(code int) {
	t.wrote = true
	if t.status == 0 {
		t.status = code
	}
	t.ResponseWriter.WriteHeader(code)
}

func (t *trackingWriter) Write(b []byte) (int, error) {
	t.wrote = true
	if t.status == 0 {
		t.status = http.StatusOK
	}
	return t.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (t *trackingWriter) Unwrap() http.ResponseWriter {
	return t.ResponseWriter
}

// securityHeaders is step 2: the headers of every response, including errors.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w.Header(), r.URL.Path)
		next.ServeHTTP(withTheme(w, r), r)
	})
}

// setSecurityHeaders writes the 17 s6.3 step 2 headers. Never Strict-Transport-Security (H13).
func setSecurityHeaders(h http.Header, path string) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	if path == staticCSSPath {
		h.Set("Cache-Control", "max-age=3600")
	} else {
		h.Set("Cache-Control", "no-store")
	}
	h.Del("Strict-Transport-Security")
}

// limitBody is step 3. Every non-GET body is read here, through http.MaxBytesReader, so an oversize
// body is a 413 before any handler or gate runs. The bytes are handed on for the handler to read.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Body == nil {
			next.ServeHTTP(w, r)
			return
		}
		// A11: the body read has a deadline, so a client that stalls mid-body cannot hold the connection and
		// its buffer for ever. It is cleared after the read, so a long handler is not cut off.
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(time.Now().Add(bodyReadTimeout))
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, HTTPMaxBodyBytes))
		var tooBig *http.MaxBytesError
		if err != nil && errors.As(err, &tooBig) {
			// UI-L3: read (and drop) the rest of the body, up to bodyDrainBytes, before answering. Closing the
			// connection with the upload still arriving resets it, and the client never sees the 413 page.
			// A bigger body still gets the reset; the read deadline above bounds the time spent.
			_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, bodyDrainBytes))
		}
		_ = rc.SetReadDeadline(time.Time{})
		if err != nil {
			if tooBig != nil {
				writeMessage(w, message{
					Code:  http.StatusRequestEntityTooLarge,
					Title: "The form is too large",
					Lines: []string{"Go back and send less text."},
				})
				return
			}
			writeMessage(w, message{
				Code:  http.StatusBadRequest,
				Title: "AAM Backup could not read the request",
				Lines: []string{"Reload the page. Then try again."},
			})
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(data))
		next.ServeHTTP(w, r)
	})
}

// message is the shared notice and error page (message.html, 17 s6.3). Text is escaped on output.
type message struct {
	Code     int
	Title    string
	Lines    []string
	LinkHref string
	LinkText string
}

// programErrorMessage is the AAM-SYS-13 page of 17 s6.3 step 1.
func programErrorMessage() message {
	return message{
		Code:     http.StatusInternalServerError,
		Title:    faultTitle(faults.CodeSYS13) + " (" + faults.CodeSYS13 + ")",
		Lines:    []string{"AAM Backup keeps running.", "If this comes again, Contact Support. Tell them the code " + faults.CodeSYS13 + "."},
		LinkHref: "/status", LinkText: "Back To Dashboard",
	}
}

// faultTitle returns the catalogue title of a code (17 s3.3 core/faults).
func faultTitle(code string) string {
	f, _ := faults.Lookup(code)
	return f.Title
}

// clockOf returns the composition clock, or time.Now when none is given.
func clockOf(d ServerDeps) func() time.Time {
	if d.Now != nil {
		return d.Now
	}
	return time.Now
}

// discardCookieWriter lets sessionFrom run without sending its Set-Cookie header: the 404 page only reads the
// session, and must not end it.
type discardCookieWriter struct{ http.ResponseWriter }

func (w *discardCookieWriter) Header() http.Header { return http.Header{} }
