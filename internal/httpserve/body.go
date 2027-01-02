package httpserve

import (
	"io"
	"net/http"
	"time"
)

const (
	// maxUnreadBody is the most of a request's body that is read only to be
	// thrown away: what net/http reads on a connection it keeps.
	maxUnreadBody = 256 << 10
	// unreadBodyWait is how long the rest of a body is waited for.
	unreadBodyWait = 5 * time.Second
)

// finishBody reads what next has left of a request's body before its answer
// goes out, on a connection that closes after it.
//
// A socket closed with a body unread, or still on its way, is reset by the
// system, and the client may then lose the answer it was sent. net/http reads
// a small body to its end where it keeps the connection, and not where it
// closes it (body.Close in its transfer.go), which is what a client asks for
// with "Connection: close": Python's urllib does so each time.
func finishBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := r.Body // next may put another in its place
		next.ServeHTTP(w, r)
		if !r.Close || r.ContentLength == 0 || r.Header.Get("Expect") != "" {
			return // a client that expects to be told sends no body until then
		}
		// The connection's last read, so the deadline is in nobody's way.
		if http.NewResponseController(w).SetReadDeadline(time.Now().Add(unreadBodyWait)) == nil {
			// Past the limit, this reader has net/http end its side of the
			// connection and wait a moment before it closes.
			_, _ = io.Copy(io.Discard, http.MaxBytesReader(w, body, maxUnreadBody))
		}
	})
}
