package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/store"
)

// ErrGameNotActive is returned by MakeMove when roomCode's game isn't
// currently "active" (either still "waiting" for seats to fill, or already
// "finished").
var ErrGameNotActive = errors.New("session: game is not active")

// ErrRulesetPanic is returned when a ruleset panicked while applying a move.
// It is the server's fault and not the client's, so internal/api maps it to a
// 500 rather than to the 400 an illegal move gets.
var ErrRulesetPanic = errors.New("session: the game's rules panicked")

// ErrNotYourImpulse is returned by MakeMove when name doesn't hold the seat
// whose turn it currently is — whether because name holds no seat in this
// game at all, or because it's the other seat's turn.
var ErrNotYourImpulse = errors.New("session: not your turn")

// ErrNotAPlayer is returned by operations that need a seated player (undo,
// resign) when name holds no seat in the game.
var ErrNotAPlayer = errors.New("session: not a player in this game")

// MoveOutcome is MakeMove's return value: the persisted move itself, plus
// the game's resulting turn/status/board state — sparing callers (REST/WS) a
// second GetState round-trip.
type MoveOutcome struct {
	Seq int
	// Ply is the impulse the move (the last selection recorded) is part of,
	// and Plies the impulses the game has played after it.
	Ply      int
	Plies    int
	Seat     int
	Color    string
	From     string
	To       string
	Captured *string
	// Captures are every position the move captured; Captured is the first.
	Captures []string

	Action   string
	Piece    string
	Count    int
	Path     []string
	Drops    []int
	Aim      string
	Notation string

	NextImpulseSeat int
	GameEnded       bool
	WinnerSeat      *int
	DrawnSeats      []int // with no winner: the seats that shared a draw
	AllLost         bool  // with no winner: every seat lost
	EndReason       string
	EndDetail       string
	Status          string // "active" or "finished" after this move
	BoardState      string // the resulting v1 flat board state JSON
	State           string // the resulting full state document JSON
	// Auto says the server played this move for a person: a reaction they
	// chose to decline automatically. AutoPlay says a tactical bot played it
	// for a person whose Auto-Play Timeout ran out.
	Auto     bool
	AutoPlay bool
	// Locked says the move rolled dice: nothing can be taken back across it.
	Locked bool

	// BotMoves are the replies bots played immediately afterwards.
	BotMoves []MoveOutcome
}

// MakeMove applies a single legacy step move by name (who must hold the seat
// whose turn it currently is) from `from` to `to`; see Play.
func (m *Manager) MakeMove(ctx context.Context, roomCode, name string, from, to board.PositionID) (MoveOutcome, error) {
	return m.Play(ctx, roomCode, name, state.Selection{From: from, To: to})
}

// PlayNotation parses text in the game's move notation and plays it; see
// PlayNotationAt.
func (m *Manager) PlayNotation(ctx context.Context, roomCode, name, text string) (MoveOutcome, error) {
	return m.PlayNotationAt(ctx, roomCode, name, text, nil)
}

// PlayNotationAt plays text: one selection, or a whole impulse of several joined
// by "; " (ADR 0114), which is applied all or nothing and must end the impulse.
// With ply, it is refused with ErrStalePly unless the game is still at that ply.
// A single selection may still leave the impulse open, as the page sends them
// one at a time until ADR 0114's first phase is complete.
func (m *Manager) PlayNotationAt(ctx context.Context, roomCode, name, text string, ply *int) (MoveOutcome, error) {
	roomCode = canonRoom(roomCode)
	game, err := m.loadGame(ctx, roomCode, false)
	if err != nil {
		return MoveOutcome{}, err
	}
	compiled, err := m.compiledFor(game)
	if err != nil {
		return MoveOutcome{}, err
	}
	sels, err := state.ParseImpulse(compiled, text)
	if err != nil {
		return MoveOutcome{}, err
	}
	return m.playSelections(ctx, roomCode, name, sels, ply, len(sels) > 1)
}

// Play applies a move by name (who must hold the seat whose turn it
// currently is), persists it, publishes it to the room, lets any bot
// opponents reply, and returns the resulting MoveOutcome. See
// docs/history/plan.md section 6.4d for the original contract:
//
//   - The game must be "active" (ErrGameNotActive otherwise).
//   - name must match an existing player whose seat is the game's current
//     impulse_seat (ErrNotYourImpulse otherwise — covering both "name holds no
//     seat here" and "it's the other seat's turn").
//   - The move itself must be legal per state.Apply; an illegal move's
//     error is returned as-is, with nothing persisted.
func (m *Manager) Play(ctx context.Context, roomCode, name string, mv state.Selection) (MoveOutcome, error) {
	return m.PlayAt(ctx, roomCode, name, mv, nil)
}

// PlayAt is Play, refused with ErrStalePly unless the game is still at ply.
func (m *Manager) PlayAt(ctx context.Context, roomCode, name string, mv state.Selection, ply *int) (MoveOutcome, error) {
	return m.playSelections(ctx, roomCode, name, []state.Selection{mv}, ply, false)
}

// playSelections plays sels for name under the room lock. whole says sels are an
// impulse, checked as one with state.ApplyImpulse before anything is recorded;
// each selection is then recorded as a move of its own, as stored games still
// are until ADR 0114's first phase regroups them.
func (m *Manager) playSelections(ctx context.Context, roomCode, name string, sels []state.Selection, ply *int, whole bool) (MoveOutcome, error) {
	roomCode = canonRoom(roomCode)
	unlock := m.lockRoom(ctx, roomCode)
	defer unlock()

	game, err := m.loadGame(ctx, roomCode, true)
	if err != nil {
		return MoveOutcome{}, err
	}

	if game.Status != "active" {
		return MoveOutcome{}, ErrGameNotActive
	}

	players, err := m.store.ListPlayers(ctx, game.ID)
	if err != nil {
		return MoveOutcome{}, err
	}

	var player store.Player
	var found bool
	for _, p := range players {
		if strings.EqualFold(p.Name, name) {
			player = p
			found = true
			break
		}
	}
	if !found || player.Bot != "" || game.ImpulseSeat == nil || player.Seat != *game.ImpulseSeat {
		return MoveOutcome{}, ErrNotYourImpulse
	}
	if err := m.mayActFor(ctx, &player); err != nil {
		return MoveOutcome{}, err
	}

	compiled, err := m.compiledFor(game)
	if err != nil {
		return MoveOutcome{}, err
	}

	if ply != nil && *ply != game.Ply {
		return MoveOutcome{}, fmt.Errorf("%w: it is at ply %d, not %d", ErrStalePly, game.Ply, *ply)
	}
	if whole {
		bs := state.NewBoardState()
		if err := bs.UnmarshalJSON([]byte(game.BoardState)); err != nil {
			return MoveOutcome{}, fmt.Errorf("session: unmarshal board state for room %q: %w", game.RoomCode, err)
		}
		if _, err := state.ApplyImpulse(compiled, bs, player.Seat, sels); err != nil {
			return MoveOutcome{}, err
		}
	}

	var outcome MoveOutcome
	var notations []string
	for i, mv := range sels {
		if i > 0 {
			if game, err = m.loadGame(ctx, roomCode, true); err != nil {
				return MoveOutcome{}, err
			}
		}
		if outcome, err = m.applyAndRecord(ctx, compiled, game, player, mv); err != nil {
			return MoveOutcome{}, err
		}
		notations = append(notations, outcome.Notation)
	}
	// The move is the whole impulse: its notation is all of its selections'.
	outcome.Notation = strings.Join(notations, state.SelectionSeparator)

	outcome.BotMoves = m.runBots(ctx, roomCode)
	return outcome, nil
}

// isPieSwap reports whether mv is the pie-rule swap of a game played with the
// rule. Then the move is also a change of who sits in which seat: the board
// is untouched, the turn stays with the mover's seat (the engine gives it
// back), and the seats' occupants exchange.
func isPieSwap(compiled *catalog.CompiledGame, mv state.Selection) bool {
	return state.IsPieSwap(compiled, mv)
}

// swapSeqOf is the seq of the game's pie-rule swap, 0 when the game has none.
// The seats' occupants exchange at the swap, so a move at or before it was
// made by whoever now holds the other seat.
func swapSeqOf(compiled *catalog.CompiledGame, moves []store.Move) int {
	if !catalog.PieRuleOn(compiled.Definition) {
		return 0
	}
	for _, mv := range moves {
		if mv.Notation == string(catalog.ActionSwap) {
			return mv.Seq
		}
	}
	return 0
}

// moverSeatNow is the seat whose present occupant made mv: the seat that made
// it, or the other one when mv is the pie-rule swap or predates it.
func moverSeatNow(mv store.Move, swapSeq int) int {
	if swapSeq > 0 && mv.Seq <= swapSeq {
		return 3 - mv.Seat
	}
	return mv.Seat
}

// publishState broadcasts the room's current state to every subscriber as a
// "state" event; reason says what changed ("join", "undo", "resign").
func (m *Manager) publishState(ctx context.Context, roomCode, reason string) {
	snap, err := m.readState(ctx, roomCode, nil)
	if err != nil {
		return
	}
	m.hub.publish(roomCode, Event{Type: "state", Data: stateEventFrom(snap, reason, nil)})
}

func (m *Manager) publishUndo(ctx context.Context, roomCode string, removed []int) {
	snap, err := m.readState(ctx, roomCode, nil)
	if err != nil {
		return
	}
	m.hub.publish(roomCode, Event{Type: "state", Data: stateEventFrom(snap, "undo", removed)})
}
