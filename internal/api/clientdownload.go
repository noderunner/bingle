package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/clientbuilds"
)

// A build of the client downloaded from the page with the player's own setup
// file beside the program (issue #475): unpack, run, and the client starts
// on this server as that player.
//
//	POST /api/client/download {file}    where to download it, for whoever asks
//	GET  /api/client/download/{ticket}  the archive with the setup file in it
//
// The POST is the setup file's (auth.ClientSetup): from the page, the same
// gates, counted against the same setups an hour. Its answer is an address
// good once, for a minute, so the browser downloads the archive as it does
// any file, to disk, without holding it. The copy claims no hash and no
// signature: what GET /client lists, and what a client fetches to update
// itself, is still the published archive. Anybody the file would not name (a
// visitor with no guest key) is sent to the published archive.

// downloadFor is how long a download's address waits to be used.
const downloadFor = time.Minute

// clientDownloadRequest is POST /client/download's body.
type clientDownloadRequest struct {
	// File is the archive's name, as GET /client lists it.
	File string `json:"file"`
}

// clientDownloadResponse is POST /client/download's answer.
type clientDownloadResponse struct {
	// URL is where to download the archive: one with the asker's setup file beside the program, good once within a minute, or the published archive for somebody the file would not name.
	URL string `json:"url"`
	// Setup says the archive at URL holds the asker's setup file.
	Setup bool `json:"setup,omitempty"`
}

// downloadTicket is one download waiting to be made.
type downloadTicket struct {
	file    string
	setup   []byte
	expires time.Time
}

// downloadTickets are the downloads waiting, by their secret.
type downloadTickets struct {
	mu      sync.Mutex
	waiting map[string]downloadTicket
}

func (d *downloadTickets) add(file string, setup []byte, now time.Time) string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	secret := base64.RawURLEncoding.EncodeToString(b[:])
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.waiting == nil {
		d.waiting = map[string]downloadTicket{}
	}
	for k, t := range d.waiting {
		if now.After(t.expires) {
			delete(d.waiting, k)
		}
	}
	d.waiting[secret] = downloadTicket{file: file, setup: setup, expires: now.Add(downloadFor)}
	return secret
}

// take spends a ticket: it is good once.
func (d *downloadTickets) take(secret string, now time.Time) (downloadTicket, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, ok := d.waiting[secret]
	delete(d.waiting, secret)
	return t, ok && !now.After(t.expires)
}

// handleClientDownload implements POST /client/download.
func (h *handlers) handleClientDownload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req clientDownloadRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, errors.New("api: malformed JSON body"))
		return
	}
	offered := false
	for _, b := range h.clientBuilds.Builds() {
		offered = offered || b.File == req.File
	}
	if !offered {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "api: this server has no such build"})
		return
	}
	published := "/api/client/files/" + url.PathEscape(req.File)
	file, status, refusal := h.guests.ClientSetup(r)
	if status != 0 {
		writeJSON(w, status, errorResponse{Error: refusal})
		return
	}
	// Nobody the file would name, or a build no copy can be made of (a tar
	// whose prefix could not be made): the published archive.
	if !file.Personal() || !h.clientBuilds.Copyable(req.File) {
		writeJSON(w, http.StatusOK, clientDownloadResponse{URL: published})
		return
	}
	secret := h.clientDownloads.add(req.File, file.TOML(), time.Now())
	writeJSON(w, http.StatusOK, clientDownloadResponse{URL: "/api/client/download/" + secret, Setup: true})
}

// handleClientDownloadTicket implements GET /client/download/{ticket}: the
// archive with the setup file in it, made as it is sent. Never cached, no
// ranges, no ETag: it is a file that holds a credential, and another each
// time.
func (h *handlers) handleClientDownloadTicket(w http.ResponseWriter, r *http.Request) {
	ticket, ok := h.clientDownloads.take(chi.URLParam(r, "ticket"), time.Now())
	if !ok {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "api: that download has been used or is too old: ask for it again"})
		return
	}
	var build clientbuilds.Build
	for _, b := range h.clientBuilds.Builds() {
		if b.File == ticket.file {
			build = b
		}
	}
	out := &startedWriter{w: w, start: func() {
		hd := w.Header()
		hd.Set("Content-Type", build.ContentType())
		hd.Set("Cache-Control", "no-store")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": build.File}))
		w.WriteHeader(http.StatusOK)
	}}
	err := h.clientBuilds.WriteWith(out, ticket.file, auth.SetupFileName, ticket.setup, time.Now())
	switch {
	case err == nil:
	case !out.started && errors.Is(err, clientbuilds.ErrNotReady):
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "api: that build is still being prepared: try again in a minute"})
	case !out.started:
		h.logger().Error("api: a client's build with a setup file", "file", ticket.file, "error", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "api: that build cannot be sent just now"})
	default:
		h.logger().Warn("api: a client's build with a setup file was broken off", "file", ticket.file, "error", err)
	}
}

// startedWriter calls start before its first byte, so that an error before
// any is still an answer of its own.
type startedWriter struct {
	w       http.ResponseWriter
	start   func()
	started bool
}

func (s *startedWriter) Write(p []byte) (int, error) {
	if !s.started {
		s.started = true
		s.start()
	}
	return s.w.Write(p)
}
