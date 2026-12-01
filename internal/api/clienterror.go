package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/noderunner/bingle/internal/journal"
)

// POST /api/client-error — what went wrong in a browser.
//
// This is the one observability endpoint on the **public** listener, because a
// browser has to be able to reach it. Everything about it is shaped by that:
//
//   - it is **write-only**: the table is read on the private listener's Health
//     page.
//   - **every field is validated against a closed set or a cap**, because
//     `page` becomes a metric label and a stranger is posting it (ADR 0064).
//   - it is **rate limited per address** and capped per body, so it cannot be
//     used to fill the disk.
//   - **token-shaped strings are scrubbed** before the row is written, because
//     a stack trace from a page that holds a seat token may quote it.
//   - `BINGLE_CLIENT_ERRORS=off` removes the route altogether.

// A real stack from bingle's own modules is a few hundred bytes; these caps are
// generous enough for a minified frame.
const (
	maxClientErrorBody    = 8 << 10
	maxClientErrorMessage = 500
	maxClientErrorStack   = 4000
	maxClientErrorBrowser = 200
	maxClientErrorVersion = 40
)

// A browser limits itself to a few reports a session; the server does not take
// that on trust.
const (
	clientErrorWindow = time.Hour
	clientErrorBurst  = 20
)

// The browser names its page by pattern, not by URL, which would carry the room
// code. Anything not listed becomes "other", so the label cannot grow.
var clientErrorPages = map[string]bool{
	"/":               true,
	"/game/{code}":    true,
	"/profile":        true,
	"/batches":        true,
	"/batches/{id}":   true,
	"/notify/confirm": true,
	"/notify/stop":    true,
	"other":           true,
}

// versionish keeps the version label a closed set in practice.
var versionish = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)

// tokenish matches the shapes bingle's secrets take, which must not reach the
// row.
var tokenish = regexp.MustCompile(`[A-Za-z0-9_-]{24,}`)

// roomPath matches a path that names a room or a batch: a bare six-character
// room code cannot be told from a word, but in a path, which is how one gets
// into a message or a stack, it is unmistakable. errors.js strips its own; the
// endpoint is public, so the server does not take that on trust.
var roomPath = regexp.MustCompile(`(/(?:game|batches)/)[A-Za-z0-9_-]+`)

type clientErrorLimiter struct {
	mu   sync.Mutex
	seen map[string][]time.Time
}

func (l *clientErrorLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil {
		l.seen = map[string][]time.Time{}
	}
	recent := l.seen[key][:0]
	for _, t := range l.seen[key] {
		if now.Sub(t) < clientErrorWindow {
			recent = append(recent, t)
		}
	}
	// Only the address now reporting is pruned: one that never reports again stays
	// in the map.
	if len(recent) == 0 {
		delete(l.seen, key)
	} else {
		l.seen[key] = recent
	}
	if len(recent) >= clientErrorBurst {
		return false
	}
	l.seen[key] = append(recent, now)
	return true
}

type clientErrorReport struct {
	Message string `json:"message"`
	Stack   string `json:"stack"`
	Page    string `json:"page"`
	Version string `json:"version"`
	Browser string `json:"browser"`
}

// handlePostClientError answers 204 whatever happens to the report: a browser
// can do nothing useful with a refusal, and a stranger need not learn which
// reports were kept.
func (h *handlers) handlePostClientError(w http.ResponseWriter, r *http.Request) {
	defer w.WriteHeader(http.StatusNoContent)

	lg := h.logger()
	if !h.clientErrors.allow(h.clientIP(r), time.Now()) {
		lg.Debug("a client error was refused: too many from one address")
		h.metrics.ClientError("refused")
		return
	}

	var rep clientErrorReport
	if err := json.NewDecoder(io.LimitReader(r.Body, maxClientErrorBody)).Decode(&rep); err != nil {
		lg.Debug("a client error would not decode", "err", err)
		h.metrics.ClientError("refused")
		return
	}

	message := scrubClientText(rep.Message, maxClientErrorMessage)
	if message == "" {
		h.metrics.ClientError("refused")
		return
	}
	e := journal.ClientError{
		Message:  message,
		Stack:    scrubClientText(rep.Stack, maxClientErrorStack),
		Page:     clientErrorPage(rep.Page),
		Version:  clientErrorVersion(rep.Version),
		Browser:  scrubClientText(rep.Browser, maxClientErrorBrowser),
		LastSeen: time.Now(),
	}
	e.Hash = journal.ClientErrorHash(e.Message, e.Stack, e.Version)

	h.metrics.ClientError(e.Page)
	if h.journal == nil {
		// Counted but not kept: a server with no metrics database.
		return
	}
	count, err := h.journal.RecordClientError(r.Context(), e)
	if err != nil {
		lg.Error("a client error could not be recorded", "err", err)
		return
	}
	// Only the first sighting of a fault is worth a warning: a bad release makes
	// hundreds.
	if count == 1 {
		lg.Warn("something went wrong in a browser",
			"page", e.Page, "version", e.Version, "message", e.Message, "hash", e.Hash)
	} else {
		lg.Debug("a browser hit a fault already known",
			"page", e.Page, "hash", e.Hash, "count", count)
	}
}

func clientErrorPage(page string) string {
	if clientErrorPages[page] {
		return page
	}
	return "other"
}

func clientErrorVersion(version string) string {
	version = strings.TrimSpace(version)
	if len(version) > maxClientErrorVersion || !versionish.MatchString(version) {
		return "unknown"
	}
	return version
}

// scrubClientText is deliberately blunt: redacting sometimes eats a minified
// identifier or a hash in a filename, a smaller harm than publishing a seat
// token (ADR 0063). It cannot catch a bare room code with nothing around it;
// that residual risk is why errors.js strips its own.
func scrubClientText(s string, max int) string {
	s = strings.TrimSpace(s)
	// Control characters would let a log line or the page lie about its shape.
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20 || r == 0x7f:
			return -1
		}
		return r
	}, s)
	s = tokenish.ReplaceAllString(s, "[redacted]")
	s = roomPath.ReplaceAllString(s, "${1}{code}")
	if len(s) > max {
		s = s[:max] + "…"
	}
	return s
}

func (h *handlers) logger() *slog.Logger {
	if h.log == nil {
		return slog.Default()
	}
	return h.log
}
