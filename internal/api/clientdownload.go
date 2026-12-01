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

// A build of the client downloaded with the player's setup file beside the
// program (ADR 0174): POST /api/client/download, then GET of the address it
// answers with. The POST has the setup file's gates (auth.ClientSetup) and counts
// against the same setups an hour. The copy claims no hash and no signature: what
// GET /client lists, and a client fetches to update itself, stays the published
// archive.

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

type downloadTicket struct {
	file    string
	setup   []byte
	expires time.Time
}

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

// handleClientDownloadTicket allows no caching, ranges or ETag: the file holds a
// credential, and differs each time.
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
