package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/store"
)

// A game set up for later (ADR 0109): each route is for an account, about the room in its path,
// but the vote, which anybody holding a seat may give (ADR 0175).

// scheduleRequest is the body of the routes.
type scheduleRequest struct {
	Slot  int64       `json:"slot,omitempty"`
	On    bool        `json:"on,omitempty"`
	Slots []time.Time `json:"slots,omitempty"`
	// Zone and LocalSlots, in place of Slots: wall times read in that IANA zone (ADR 0171).
	Zone       string   `json:"zone,omitempty"`
	LocalSlots []string `json:"local_slots,omitempty"`
}

func scheduleRoute(w http.ResponseWriter, r *http.Request, act func(store.Account, string, scheduleRequest) error) {
	me, ok := memberAccount(w, r)
	if !ok {
		return
	}
	var req scheduleRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := act(me, chi.URLParam(r, "code"), req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleScheduleVote takes an account invited, or anybody holding a seat, a
// guest included (ADR 0175); the session decides who may.
func (h *handlers) handleScheduleVote(w http.ResponseWriter, r *http.Request) {
	var req scheduleRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := h.mgr.VoteSlot(r.Context(), chi.URLParam(r, "code"), req.Slot, req.On); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleScheduleDecide is the creator's: stop waiting.
func (h *handlers) handleScheduleDecide(w http.ResponseWriter, r *http.Request) {
	scheduleRoute(w, r, func(me store.Account, room string, _ scheduleRequest) error {
		return h.mgr.DecideSchedule(r.Context(), me, room)
	})
}

// handleScheduleSlots is the creator's.
func (h *handlers) handleScheduleSlots(w http.ResponseWriter, r *http.Request) {
	scheduleRoute(w, r, func(me store.Account, room string, req scheduleRequest) error {
		slots := req.Slots
		if req.Zone != "" || len(req.LocalSlots) > 0 {
			if len(slots) > 0 {
				return fmt.Errorf("%w: give times with a zone or without one, not both", session.ErrBadSchedule)
			}
			var err error
			if slots, err = session.WallTimes(req.Zone, req.LocalSlots); err != nil {
				return err
			}
		}
		return h.mgr.OfferNewTimes(r.Context(), me, room, slots)
	})
}

func (h *handlers) handleScheduleCancel(w http.ResponseWriter, r *http.Request) {
	scheduleRoute(w, r, func(me store.Account, room string, _ scheduleRequest) error {
		return h.mgr.CancelSchedule(r.Context(), me, room)
	})
}

func (h *handlers) handleScheduleICS(w http.ResponseWriter, r *http.Request) {
	if _, ok := memberAccount(w, r); !ok {
		return
	}
	code := chi.URLParam(r, "code")
	body, err := h.mgr.GameCalendar(r.Context(), code, strings.TrimSuffix(h.inviteURL(r, code), "/game/"+code), requestLanguage(r))
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="bingle-game.ics"`)
	_, _ = w.Write([]byte(body))
}
