package session

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/store"
)

// A seat code (ADR 0173): an invite-only game gets six digits when it is made, which its creator
// sends with the link. Taking an open seat there needs them, except for the creator and the
// accounts invited to the game. Watching does not.

var (
	// ErrSeatCode is returned for an open seat of an invite-only game asked for without its seat
	// code, or with a wrong one.
	ErrSeatCode = errors.New("session: this game is invite only: its seat code is needed to take a seat")
	// ErrSeatCodeTries is returned while a game has had too many wrong seat codes.
	ErrSeatCodeTries = errors.New("session: too many wrong seat codes for this game: try again in a few minutes")
)

const (
	// seatCodeDigits is how long a seat code is: easy to read out, and with seatCodeWrongMax
	// tries a window, far too many to guess.
	seatCodeDigits = 6
	// seatCodeWrongMax wrong codes for a game within seatCodeWindow stop it taking any more.
	seatCodeWrongMax = 5
	seatCodeWindow   = 15 * time.Minute
)

// newSeatCode returns seatCodeDigits random digits.
func newSeatCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", seatCodeDigits, n.Int64()), nil
}

// seatCodeTries counts the wrong seat codes each game has been given lately. It lives in memory,
// as the chat's limits do: a restart forgets it.
type seatCodeTries struct {
	mu    sync.Mutex
	wrong map[string][]time.Time // by room code, oldest first
}

// recent drops the tries of room older than the window and returns those left. s.mu is held.
func (s *seatCodeTries) recent(room string, now time.Time) []time.Time {
	tries := s.wrong[room]
	for len(tries) > 0 && now.Sub(tries[0]) >= seatCodeWindow {
		tries = tries[1:]
	}
	if len(tries) == 0 {
		delete(s.wrong, room)
		return nil
	}
	s.wrong[room] = tries
	return tries
}

// locked reports whether room has had seatCodeWrongMax wrong codes within the window.
func (s *seatCodeTries) locked(room string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.recent(room, now)) >= seatCodeWrongMax
}

// fail counts a wrong code for room, and forgets the rooms whose tries have all expired.
func (s *seatCodeTries) fail(room string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wrong == nil {
		s.wrong = map[string][]time.Time{}
	}
	for r := range s.wrong {
		s.recent(r, now)
	}
	s.wrong[room] = append(s.wrong[room], now)
}

// isCreator reports whether the one asking made the game: its principal, or its account.
func (m *Manager) isCreator(ctx context.Context, gameID int64, access store.GameAccess) bool {
	if me := viewerAccount(ctx); me != 0 && me == access.CreatorAccount {
		return true
	}
	id := auth.IDFrom(ctx)
	if id == "" {
		return false
	}
	owner, err := m.store.GameOwner(ctx, gameID)
	return err == nil && owner == id
}

// needsSeatCode reports whether the one asking must give the game's seat code to take an open
// seat: anybody but its creator and the accounts invited to it (a seat kept for them, or an
// invitation of any kind), at an invite-only game that has a code.
func (m *Manager) needsSeatCode(ctx context.Context, gameID int64, access store.GameAccess, reserved map[int]int64) (bool, error) {
	if access.SeatCode == "" || m.isCreator(ctx, gameID, access) {
		return false, nil
	}
	me := viewerAccount(ctx)
	if me == 0 {
		return true, nil
	}
	for _, holder := range reserved {
		if holder == me {
			return false, nil
		}
	}
	invited, err := m.store.InvitedTo(ctx, gameID, me)
	return !invited, err
}

// checkSeatCode refuses an open seat to somebody who needs the game's seat code and has not given
// it. A wrong code counts against the game, and a game with too many takes none for a while,
// not even the right one, so that guessing gains nothing.
func (m *Manager) checkSeatCode(ctx context.Context, game store.Game, reserved map[int]int64, given string) error {
	access, err := m.store.GameAccessOf(ctx, game.ID)
	if err != nil {
		return err
	}
	need, err := m.needsSeatCode(ctx, game.ID, access, reserved)
	if err != nil || !need {
		return err
	}
	now := m.now()
	if m.seatCodes.locked(game.RoomCode, now) {
		return ErrSeatCodeTries
	}
	given = strings.Join(strings.Fields(given), "")
	if given == "" {
		return ErrSeatCode
	}
	if subtle.ConstantTimeCompare([]byte(given), []byte(access.SeatCode)) != 1 {
		m.seatCodes.fail(game.RoomCode, now)
		return fmt.Errorf("%w: that code is not this game's", ErrSeatCode)
	}
	return nil
}
