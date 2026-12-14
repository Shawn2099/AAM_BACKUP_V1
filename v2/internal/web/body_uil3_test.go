package web

// UI-L3 (UI flow findings 2026-12-04): a 5 MB POST got a closed connection while the client was still sending,
// not the 413 page: limitBody wrote the 413 after reading 1 MiB and the server closed the connection with the
// rest unread, so the peer saw a reset. The 413 must reach a client that sends its whole body and then reads,
// over a real TCP connection (a ResponseRecorder cannot show this).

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

func TestUIL3_OversizeFormGets413Page(t *testing.T) {
	reached := false
	srv := httptest.NewServer(limitBody(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
	})))
	defer srv.Close()

	const size = 5 << 20
	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	head := fmt.Sprintf("POST /trigger/bogus HTTP/1.1\r\nHost: x\r\nContent-Type: application/x-www-form-urlencoded\r\nContent-Length: %d\r\n\r\n", size)
	if _, err := io.WriteString(conn, head); err != nil {
		t.Fatal(err)
	}
	chunk := []byte("firm_name=" + strings.Repeat("a", 64<<10-10))
	for sent := 0; sent < size; {
		n := min(len(chunk), size-sent)
		if _, err := conn.Write(chunk[:n]); err != nil {
			t.Fatalf("write after %d bytes: %v (the server cut the upload)", sent, err)
		}
		sent += n
		chunk = []byte(strings.Repeat("a", 64<<10))
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read response: %v (no 413 page)", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge || !strings.Contains(string(body), "The form is too large") {
		t.Errorf("answer %d %.200q, want 413 with the message page", resp.StatusCode, body)
	}
	if reached {
		t.Errorf("the handler ran for an oversize form")
	}
}
