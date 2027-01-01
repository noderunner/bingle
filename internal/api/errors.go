package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/noderunner/bingle/internal/batch"
	"github.com/noderunner/bingle/internal/botreport/runner"
	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/session/presence"
	"github.com/noderunner/bingle/internal/store"
)

// statusForError: see docs/history/plan.md section 6.8. The default, 400, covers
// an illegal move on purpose, and so also any unexpected internal error (that
// section's known v1 simplification).
func statusForError(err error) int {
	var allowance *batch.AllowanceError
	var noRoom *runner.LimitError
	switch {
	case errors.As(err, &allowance), errors.As(err, &noRoom):
		// A queue with no room, or a player's allowance spent (ADR 0161, 0184).
		return http.StatusTooManyRequests
	case errors.Is(err, batch.ErrNotAdmin), errors.Is(err, runner.ErrNotYours):
		return http.StatusForbidden
	case errors.Is(err, runner.ErrNoGame), errors.Is(err, runner.ErrNoReport):
		return http.StatusNotFound
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrBatchNotFound), errors.Is(err, session.ErrGameDefNotFound), errors.Is(err, session.ErrAssetNotFound), errors.Is(err, session.ErrNotifyOff),
		errors.Is(err, presence.ErrNoSuchPerson), errors.Is(err, session.ErrTutorialNotFound),
		errors.Is(err, session.ErrNoAccount), errors.Is(err, session.ErrNoRequest), errors.Is(err, session.ErrNoInvite), errors.Is(err, session.ErrNotRatedGame), errors.Is(err, session.ErrNoPlayerStats):
		return http.StatusNotFound
	case errors.Is(err, store.ErrWrongTournamentState), errors.Is(err, store.ErrTournamentFull), errors.Is(err, session.ErrTooFewEntries), errors.Is(err, session.ErrNotEntered), errors.Is(err, session.ErrOutOfTournament):
		return http.StatusConflict
	case errors.Is(err, session.ErrNotOrganiser), errors.Is(err, session.ErrTournamentAccount), errors.Is(err, session.ErrBadgesAccount), errors.Is(err, session.ErrDealsAccount), errors.Is(err, session.ErrSetupAccount), errors.Is(err, session.ErrMayNotEnter),
		errors.Is(err, session.ErrNotModerator):
		return http.StatusForbidden
	case errors.Is(err, session.ErrSeatsFull), errors.Is(err, session.ErrGameNotActive), errors.Is(err, session.ErrNameIsAHandle), errors.Is(err, session.ErrNameIsABot),
		errors.Is(err, session.ErrAlreadyStarted), errors.Is(err, session.ErrSeatsOpen), errors.Is(err, session.ErrSeatTaken), errors.Is(err, session.ErrNoFactionChoice),
		errors.Is(err, session.ErrNothingToUndo), errors.Is(err, session.ErrCannotUndo), errors.Is(err, session.ErrTutorialRoom),
		errors.Is(err, session.ErrDrawNotAllowed), errors.Is(err, session.ErrHintNotAllowed), errors.Is(err, session.ErrTooManyBotMatches), errors.Is(err, session.ErrRatedGame),
		errors.Is(err, session.ErrNoAutoPlayOffer), errors.Is(err, session.ErrOwnTurnOffer), errors.Is(err, session.ErrNotConnected),
		errors.Is(err, session.ErrKickNotAllowed), errors.Is(err, session.ErrWasReplaced), errors.Is(err, session.ErrTooManySetups),
		errors.Is(err, session.ErrStalePly):
		return http.StatusConflict
	case errors.Is(err, session.ErrNotYourImpulse), errors.Is(err, session.ErrNotAPlayer), errors.Is(err, session.ErrNotHost), errors.Is(err, session.ErrNotSeated), errors.Is(err, presence.ErrVoiceNotJoined), errors.Is(err, session.ErrBadToken), errors.Is(err, session.ErrNotYourSeat), errors.Is(err, session.ErrNoPrincipal),
		errors.Is(err, presence.ErrNotHere), errors.Is(err, session.ErrNotFriend), errors.Is(err, session.ErrInviteNotSeated), errors.Is(err, session.ErrInvitesOff):
		return http.StatusForbidden
	case errors.Is(err, presence.ErrVoicePeerGone), errors.Is(err, session.ErrSuppressed), errors.Is(err, session.ErrNotVerified), errors.Is(err, presence.ErrNotInCall), errors.Is(err, presence.ErrTooManyHere):
		return http.StatusConflict
	case errors.Is(err, session.ErrNotScheduleCreator), errors.Is(err, session.ErrNotInvited):
		return http.StatusForbidden
	case errors.Is(err, session.ErrNotScheduled):
		return http.StatusConflict
	case errors.Is(err, session.ErrSeatReserved), errors.Is(err, session.ErrBadReservation), errors.Is(err, session.ErrSeatCode):
		return http.StatusForbidden
	case errors.Is(err, session.ErrSeatCodeTries):
		return http.StatusTooManyRequests
	case errors.Is(err, session.ErrFriendExists), errors.Is(err, session.ErrFriendLimit), errors.Is(err, session.ErrBlocking), errors.Is(err, session.ErrAlreadyRemoved):
		return http.StatusConflict
	case errors.Is(err, session.ErrFriendLater):
		return http.StatusTooManyRequests
	case errors.Is(err, session.ErrChatTooFast), errors.Is(err, presence.ErrSignalTooFast), errors.Is(err, session.ErrNotifyLimited):
		return http.StatusTooManyRequests
	case errors.Is(err, session.ErrGameRetired):
		return http.StatusGone
	case errors.Is(err, session.ErrRulesetPanic), errors.Is(err, session.ErrStartFailed), errors.Is(err, session.ErrClientFileChanged):
		// A ruleset that panicked or could not start a game is the server's fault: the
		// move may well have been legal. A panic leaves a repro bundle if
		// BINGLE_DEBUG_DIR is set.
		return http.StatusInternalServerError
	default:
		return http.StatusBadRequest
	}
}

// maxBodyBytes caps JSON request bodies; every real request is tiny.
const maxBodyBytes = 1 << 20

// checkName applies the session's rule, which MCP keeps to as well.
func checkName(name string) error {
	if err := session.CheckName(name); err != nil {
		return errors.New("api: " + err.Error())
	}
	return nil
}

// errorResponse is the JSON shape of every error response: {"error": "<message>"},
// and for a batch or a bot report that ran into a limit also which one (ADR
// 0161, ADR 0184).
type errorResponse struct {
	Error string `json:"error"`
	// Limit names the limit a batch ran into (a field of a batch's limits, or
	// name, queue, queued_per_player, stored_per_player or games_per_day), or a
	// bot report (queue, queued_per_player or reports_per_day), and Max is its
	// value.
	Limit string `json:"limit,omitempty"`
	Max   int    `json:"max,omitempty"`
}

func writeError(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusForError(err))
	body := errorResponse{Error: err.Error()}
	var over *batch.LimitError
	var allowance *batch.AllowanceError
	var noRoom *runner.LimitError
	switch {
	case errors.As(err, &noRoom):
		body.Limit, body.Max = noRoom.Limit, noRoom.Max
	case errors.As(err, &over):
		body.Limit, body.Max = over.Limit, over.Max
	case errors.As(err, &allowance):
		body.Limit, body.Max = allowance.Limit, allowance.Max
	}
	_ = json.NewEncoder(w).Encode(body)
}
