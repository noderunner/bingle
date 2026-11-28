package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/session/presence"
)

// The errors of who is here, calls and voice keep their statuses, bare or
// wrapped, wherever they are defined.
func TestStatusForError_PresenceErrors(t *testing.T) {
	for _, c := range []struct {
		err  error
		want int
	}{
		{presence.ErrNoSuchPerson, http.StatusNotFound},
		{presence.ErrNotHere, http.StatusForbidden},
		{presence.ErrVoiceNotJoined, http.StatusForbidden},
		{session.ErrNotSeated, http.StatusForbidden},
		{presence.ErrVoicePeerGone, http.StatusConflict},
		{presence.ErrNotInCall, http.StatusConflict},
		{presence.ErrTooManyHere, http.StatusConflict},
		{presence.ErrSignalTooFast, http.StatusTooManyRequests},
		{presence.ErrBadSignal, http.StatusBadRequest},
	} {
		if got := statusForError(c.err); got != c.want {
			t.Errorf("%v: %d, want %d", c.err, got, c.want)
		}
		if got := statusForError(fmt.Errorf("%w: wrapped", c.err)); got != c.want {
			t.Errorf("%v wrapped: %d, want %d", c.err, got, c.want)
		}
	}
}
