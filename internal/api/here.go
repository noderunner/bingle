package api

import (
	"net/http"
	"strconv"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/session/presence"
)

// GET /games lists the games that are still going (the *All games* tab), and
// /here is who is about: the accounts that have said so lately. See
// internal/session/openlist.go and internal/session/presence.

// handleListOpenGames implements GET /games: every unfinished game of this
// server, newest change first, with who is seated and how many seats are open.
func (h *handlers) handleListOpenGames(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	var viewer int64
	if p, ok := auth.From(r.Context()); ok && p.Account != nil {
		viewer = p.Account.ID
	}
	games, err := h.mgr.ListOpenGames(r.Context(), limit, session.OpenGameFilter{
		Family:    r.URL.Query().Get("family"),
		OpenSeats: r.URL.Query().Get("open_seats") != "",
		Viewer:    viewer,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	if games == nil {
		games = []session.OpenGame{}
	}
	writeJSON(w, http.StatusOK, openGamesResponse{Games: games})
}

// openGamesResponse is GET /games' body.
type openGamesResponse struct {
	// Games are the unfinished games, newest change first.
	Games []session.OpenGame `json:"games"`
}

// hereRequest is POST /here's body: whether the account is here (true by
// default) or leaving.
type hereRequest struct {
	Here *bool `json:"here,omitempty"`
}

// hereResponse is the answer of /here: who is about, and, to POST, the
// account's own address.
type hereResponse struct {
	People  []presence.Person `json:"people"`
	Address string            `json:"address,omitempty"`
}

// handlePostHere implements POST /here: mark this account present (or away)
// and answer with everybody who is here. Accounts only (ADR 0073).
func (h *handlers) handlePostHere(w http.ResponseWriter, r *http.Request) {
	addr, name, ok := member(w, r)
	if !ok {
		return
	}
	var req hereRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Here != nil && !*req.Here {
		name = ""
	}
	p, _ := auth.From(r.Context())
	people, err := h.mgr.Presence().Here(addr, name, h.mgr.HidesPresence(r.Context(), p.Account.ID))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hereResponse{People: people, Address: addr})
}

// handleGetHere implements GET /here: who is about, without saying that the
// caller is. For accounts: it is who they could write to.
func (h *handlers) handleGetHere(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := member(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, hereResponse{People: h.mgr.Presence().WhoIsHere()})
}
