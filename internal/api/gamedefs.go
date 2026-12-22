package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/noderunner/bingle/internal/wire"
)

// definitions keeps the answer of GET /game-defs/{id} for each game of the
// list, once asked for, with its digest: a definition is the same for as long
// as the server runs (its start is a fixed one, ADR 0164). A game made with
// options has a definition of its own, described anew each time, so what is
// kept stays as long as the list.
type definitions struct {
	mu   sync.Mutex
	kept map[string]definition
}

// definition is a game's description as it is sent, and its SHA-256.
type definition struct {
	body   []byte
	digest string
}

func (h *handlers) describe(id string) (definition, error) {
	info, err := h.mgr.GameInfo(id)
	if err != nil {
		return definition{}, err
	}
	body, err := json.Marshal(info)
	if err != nil {
		return definition{}, err
	}
	sum := sha256.Sum256(body)
	return definition{body: body, digest: hex.EncodeToString(sum[:])}, nil
}

// listed is the definition of a game of the list, kept.
func (h *handlers) listed(id string) (definition, error) {
	h.defs.mu.Lock()
	defer h.defs.mu.Unlock()
	if d, ok := h.defs.kept[id]; ok {
		return d, nil
	}
	d, err := h.describe(id)
	if err != nil {
		return definition{}, err
	}
	if h.defs.kept == nil {
		h.defs.kept = map[string]definition{}
	}
	h.defs.kept[id] = d
	return d, nil
}

func (h *handlers) handleListGameDefs(w http.ResponseWriter, r *http.Request) {
	defs := wire.GameDefs(h.mgr.ListGameDefs(r.Context()))
	for i := range defs {
		d, err := h.listed(defs[i].ID)
		if err != nil {
			writeError(w, err)
			return
		}
		defs[i].Digest = d.digest
	}
	writeJSON(w, http.StatusOK, defs)
}

func (h *handlers) handleGameDef(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	h.defs.mu.Lock()
	d, ok := h.defs.kept[id]
	h.defs.mu.Unlock()
	if !ok {
		var err error
		if d, err = h.describe(id); err != nil {
			writeError(w, err)
			return
		}
	}
	hd := w.Header()
	hd.Set("Content-Type", "application/json")
	hd.Set("Cache-Control", "no-cache")
	hd.Set("ETag", `"`+d.digest+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(d.body))
}
