package web

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// a11Send opens a raw connection to url, sends a POST whose body stops after part bytes of the announced
// length, and returns the first response line, or "" when nothing came back within wait.
func a11Send(t *testing.T, url, path string, announced int, part string, wait time.Duration) string {
	t.Helper()
	conn, err := net.Dial("tcp", strings.TrimPrefix(url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: %s\r\nContent-Type: application/x-www-form-urlencoded\r\nContent-Length: %d\r\n\r\n%s",
		path, srvHost, announced, part)
	_ = conn.SetReadDeadline(time.Now().Add(wait))
	line, _ := bufio.NewReader(conn).ReadString('\n')
	return strings.TrimSpace(line)
}

// A11: an unauthenticated client that announces a body and then stalls held the connection, its goroutine
// and up to HTTPMaxBodyBytes of buffer for ever: limitBody reads every non-GET body before the gate, and the
// server has no read deadline for the body (only ReadHeaderTimeout). Many such clients tie up memory. The body
// read now has its own deadline. The login half of A11 (attempts queued behind the failure sleep) is R4-13.
func TestA11_StalledBodyIsCutOff(t *testing.T) {
	prev := bodyReadTimeout
	bodyReadTimeout = 300 * time.Millisecond
	t.Cleanup(func() { bodyReadTimeout = prev })

	e := newProductionLoginEnv(t)
	ts := httptest.NewServer(e.srv.Handler()) // no server timeouts: the deadline must come from the handler chain
	defer ts.Close()

	start := time.Now()
	line := a11Send(t, ts.URL, "/login", HTTPMaxBodyBytes-1, "password=x", 5*time.Second)
	if line == "" {
		t.Fatalf("a stalled body still holds the connection after %v (no read deadline)", time.Since(start))
	}
	if !strings.Contains(line, "400") {
		t.Errorf("response = %q, want 400 (the request could not be read)", line)
	}
}

// The production server is ServeTLS, which offers HTTP/2. The body deadline must hold there too: a stalled
// HTTP/2 request body (a pipe that never closes) is answered within the deadline.
func TestA11_StalledBodyIsCutOffOverHTTP2(t *testing.T) {
	prev := bodyReadTimeout
	bodyReadTimeout = 300 * time.Millisecond
	t.Cleanup(func() { bodyReadTimeout = prev })

	e := newProductionLoginEnv(t)
	ts := httptest.NewUnstartedServer(e.srv.Handler())
	ts.EnableHTTP2 = true
	ts.StartTLS()
	defer ts.Close()

	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	go func() { _, _ = pw.Write([]byte("password=x")) }() // then nothing more, never closed
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/login", pr)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = srvHost
	req.ContentLength = HTTPMaxBodyBytes - 1
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c := ts.Client()
	c.Timeout = 5 * time.Second
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("a stalled HTTP/2 body was not cut off: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.ProtoMajor != 2 {
		t.Fatalf("proto = %s, want HTTP/2", resp.Proto)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

// The body deadline is cleared once the body is read: a handler that runs longer than it is not cut off and
// its request context is not cancelled.
func TestA11_LongHandlerAfterBodyIsNotCancelled(t *testing.T) {
	prev := bodyReadTimeout
	bodyReadTimeout = 200 * time.Millisecond
	t.Cleanup(func() { bodyReadTimeout = prev })

	ctxErr := make(chan error, 1)
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(4 * bodyReadTimeout)
		ctxErr <- r.Context().Err()
		w.WriteHeader(http.StatusNoContent)
	})
	e := newSrvEnv(t, []route{{Pattern: "POST /slow", Access: accessPublic, Handler: slow}})
	admin, _ := loginPHCs(t)
	seedUser(t, e.env.DB, "Admin", roleAdmin, admin)
	ts := httptest.NewServer(e.srv.Handler())
	defer ts.Close()

	body := "a=b"
	line := a11Send(t, ts.URL, "/slow", len(body), body, 5*time.Second)
	if !strings.Contains(line, "204") {
		t.Fatalf("response = %q, want 204 from the slow handler", line)
	}
	if err := <-ctxErr; err != nil {
		t.Errorf("request context cancelled during the handler: %v", err)
	}
}
