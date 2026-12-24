package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/session"
)

// arrangeRequest is POST /game-defs/{id}/arrange's body (ADR 0187).
type arrangeRequest struct {
	// Options are a new game's setup options; the answer names the game they make.
	Options map[string]any `json:"options,omitempty"`
	// Position is the one to change, as an earlier answer had it; without one, the game's start.
	Position json.RawMessage `json:"position,omitempty"`
	// Seat is the seat whose turn it is, for a game whose position does not say.
	Seat    int                   `json:"seat,omitempty"`
	Changes []state.ArrangeChange `json:"changes,omitempty"`
	// Play has the fight that the last change began played out, each choice made at random among
	// those the rules allow. The answer has the moves, the fight's declaration first.
	Play bool `json:"play,omitempty"`
}

func (h *handlers) handleArrange(w http.ResponseWriter, r *http.Request) {
	var req arrangeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, errors.New("api: malformed JSON body"))
		return
	}
	position := string(req.Position)
	if position == "null" {
		position = ""
	}
	out, err := h.mgr.Arrange(session.ArrangeRequest{GameDefID: strings.TrimSpace(chi.URLParam(r, "id")), Options: req.Options,
		Position: position, Seat: req.Seat, Changes: req.Changes, Play: req.Play})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
