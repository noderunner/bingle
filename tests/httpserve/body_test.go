package httpserve_test

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/httpserve"
)

// refuse answers without a look at the request's body, as a handler does that
// finds the key wrong.
var refuse = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "no such key", http.StatusUnauthorized)
})

// post connects to a server that refuses, and sends the headers of a POST with
// a body of length bytes, which is still to come.
func post(t *testing.T, length int, headers ...string) net.Conn {
	t.Helper()
	addr := freeAddr(t)
	runServe(t, httpserve.Config{Addr: addr, LoopbackOK: true}, refuse)
	conn := waitForDial(t, addr)
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		t.Fatal(err)
	}
	head := append([]string{"POST / HTTP/1.1", "Host: " + addr, fmt.Sprintf("Content-Length: %d", length)}, headers...)
	if _, err := io.WriteString(conn, strings.Join(head, "\r\n")+"\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	return conn
}

// answered reads all the server sends until it closes, which is to be the
// refusal and a clean end.
func answered(t *testing.T, conn net.Conn) {
	t.Helper()
	got, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("read %q, then %v", got, err)
	}
	if !strings.HasPrefix(string(got), "HTTP/1.1 401 ") || !strings.Contains(string(got), "no such key") {
		t.Errorf("read %q, want the refusal", got)
	}
}

// A connection closed while a body is on its way to it is reset by the system,
// and the answer is lost with it: so the answer waits for the body (#588).
func TestServe_AnAnswerWaitsForABodyNobodyReads(t *testing.T) {
	t.Parallel()
	conn := post(t, 2, "Connection: close")

	early := make([]byte, 1)
	_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if n, err := conn.Read(early); n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read %d bytes and %v before the body was sent, want nothing yet", n, err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))

	if _, err := io.WriteString(conn, "{}"); err != nil {
		t.Fatal(err)
	}
	answered(t, conn)
}

// A body that never comes holds the answer up for a moment and no longer.
func TestServe_ABodyThatNeverComesIsNotWaitedForLong(t *testing.T) {
	t.Parallel()
	conn := post(t, 2, "Connection: close")
	start := time.Now()
	answered(t, conn)
	if took := time.Since(start); took > 15*time.Second {
		t.Errorf("the answer took %s", took)
	}
}

// A body of more than is worth reading is not read to its end, and its client has
// the answer all the same.
func TestServe_AnAnswerComesThroughALargeBody(t *testing.T) {
	t.Parallel()
	const length = 4 << 20
	conn := post(t, length, "Connection: close")
	go func() { _, _ = conn.Write(make([]byte, length)) }() // cut short by the server
	answered(t, conn)
}

// A client that asks first whether to send its body has its answer at once.
func TestServe_ABodyToBeAskedForIsNotWaitedFor(t *testing.T) {
	t.Parallel()
	conn := post(t, 2, "Connection: close", "Expect: 100-continue")
	start := time.Now()
	answered(t, conn)
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the answer took %s", took)
	}
}
