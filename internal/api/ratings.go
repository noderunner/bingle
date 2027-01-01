package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/session"
)

func (h *handlers) handleRatedFamilies(w http.ResponseWriter, r *http.Request) {
	list, err := h.mgr.RatedFamilies(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"games": list})
}

func (h *handlers) handleLeaderboard(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	family := chi.URLParam(r, "family")
	list, err := h.mgr.Leaderboard(r.Context(), family, limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"family": family, "players": list})
}

// handleBotLadder: the bots' ratings are apart from people's (ADR 0160).
func (h *handlers) handleBotLadder(w http.ResponseWriter, r *http.Request) {
	list, err := h.mgr.BotLadder(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"games": list})
}

// handlePlayerRatings: others see the ratings good enough for a leaderboard; the
// account itself sees all of them.
func (h *handlers) handlePlayerRatings(w http.ResponseWriter, r *http.Request) {
	list, err := h.mgr.PlayerRatings(r.Context(), chi.URLParam(r, "handle"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ratings": list})
}

// handlePlayerStats is for anybody (ADR 0188): a guest reads what an account
// does, and only the player themselves are told their games' rooms.
func (h *handlers) handlePlayerStats(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	stats, err := h.mgr.PlayerStats(r.Context(), chi.URLParam(r, "handle"), session.PlayerStatsQuery{
		GameDefID: q.Get("game_def_id"), Faction: q.Get("faction"), Opponents: q.Get("opponents"),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// handlePlayerBadges is for accounts only (ADR 0130). The holder also sees the
// badges that wait for their game to end, and the room each was earned in.
func (h *handlers) handlePlayerBadges(w http.ResponseWriter, r *http.Request) {
	list, err := h.mgr.PlayerBadges(r.Context(), chi.URLParam(r, "handle"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"badges": list})
}

// handleBadges is open to anybody (ADR 0130).
func (h *handlers) handleBadges(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"badges": h.mgr.Badges()})
}

// handleRatedGames is for a moderator (ADR 0157).
func (h *handlers) handleRatedGames(w http.ResponseWriter, r *http.Request) {
	list, err := h.mgr.RatedGamesOf(r.Context(), r.URL.Query().Get("player"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"games": list})
}

// handleRemoveRatedGame is for a moderator, and removes the game from both
// players' ratings (ADR 0157).
func (h *handlers) handleRemoveRatedGame(w http.ResponseWriter, r *http.Request) {
	out, err := h.mgr.RemoveRatedGame(r.Context(), chi.URLParam(r, "code"), auth.HashIP(h.clientIP(r)))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
