package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// Positions laid by hand (ADR 0187). Nothing here is a room or is stored: the client keeps the
// position between one request and the next.

// ErrCannotArrange is returned for a game whose positions are not laid by hand.
var ErrCannotArrange = errors.New("session: positions of this game are not laid by hand")

// mostArranged bounds the changes of one request, and mostPlayedOn the selections of a fight
// played out: far more than any has, so that no rules can hold the server.
const (
	mostArranged = 200
	mostPlayedOn = 500
)

// ArrangeRequest asks for a position with changes made to it.
type ArrangeRequest struct {
	// GameDefID and Options say the game, as for a new one; Options only with a game's own id.
	GameDefID string
	Options   map[string]any
	// Position is the one to change, as an Arranged had it; empty for the game's own start.
	Position string
	// Seat is the seat on impulse, for a game whose position does not say.
	Seat    int
	Changes []state.ArrangeChange
	// Play has the fight the last change began played out, each seat choosing at random among what
	// the rules let it do, and the position laid to rest after it.
	Play bool
}

// Arranged is a position laid by hand.
type Arranged struct {
	GameDefID string `json:"game_def_id"`
	// Position is the whole of it, to keep, to change further and to start a game from
	// (start_state, with Seat as start_seat). State is the same as a client draws it: as
	// everybody at a table would see it, with what the game works out for its clients.
	Position json.RawMessage  `json:"position"`
	State    json.RawMessage  `json:"state"`
	Seat     int              `json:"seat"`
	Kit      state.ArrangeKit `json:"kit"`
	// Moves are the selections played, the one that declared a fight and those of Play, as a
	// game's socket would have told of them.
	Moves []MoveEventData `json:"moves,omitempty"`
}

// Arrange returns the position req's changes make.
func (m *Manager) Arrange(req ArrangeRequest) (Arranged, error) {
	if len(req.Changes) > mostArranged {
		return Arranged{}, fmt.Errorf("session: at most %d changes at once", mostArranged)
	}
	opts := CreateOptions{GameDefID: req.GameDefID, Options: req.Options}
	compiled, err := m.chooseGame(&opts)
	if err != nil {
		return Arranged{}, err
	}
	if !state.Arranges(compiled) {
		return Arranged{}, fmt.Errorf("%w: %q", ErrCannotArrange, opts.GameDefID)
	}
	st, seat, err := arrangeFrom(compiled, req)
	if err != nil {
		return Arranged{}, err
	}
	var moves []MoveEventData
	for i, c := range req.Changes {
		switch c.Do {
		case state.ArrangeFight:
			if i != len(req.Changes)-1 {
				return Arranged{}, errors.New("session: a fight is the last change of a request")
			}
			if moves, st, err = fought(compiled, st, c.Fight, req.Play); err != nil {
				return Arranged{}, err
			}
			continue
		case state.ArrangeTurn:
			if _, ok := compiled.Seat(c.Seat); !ok {
				return Arranged{}, fmt.Errorf("%w: game %q has no seat %d", ErrInvalidSeat, opts.GameDefID, c.Seat)
			}
			seat = c.Seat
		}
		if st, err = state.Arrange(compiled, st, c); err != nil {
			return Arranged{}, err
		}
	}
	if state.IsRuleset(compiled) {
		seat = state.StartSeat(compiled, st)
	}
	if err := state.Validate(compiled, st); err != nil {
		return Arranged{}, fmt.Errorf("%w: %v", ErrInvalidStart, err)
	}
	position, err := st.MarshalJSON()
	if err != nil {
		return Arranged{}, err
	}
	shown, err := state.Public(compiled, st, 0).MarshalJSON()
	if err != nil {
		return Arranged{}, err
	}
	return Arranged{GameDefID: opts.GameDefID, Position: position, State: shown, Seat: seat,
		Kit: state.ArrangeKitOf(compiled, st), Moves: moves}, nil
}

// arrangeFrom is the position to change and its seat on impulse: the one given, or the game's
// start laid to rest.
func arrangeFrom(compiled *catalog.CompiledGame, req ArrangeRequest) (*state.BoardState, int, error) {
	if req.Position == "" {
		st, err := state.Start(compiled)
		if err != nil {
			return nil, 0, fmt.Errorf("%w: %s: %v", ErrStartFailed, compiled.Definition.ID, err)
		}
		st, err = state.Arrange(compiled, st, state.ArrangeChange{Do: state.ArrangeRest})
		if err != nil {
			return nil, 0, err
		}
		return st, state.StartSeat(compiled, st), nil
	}
	st := state.NewBoardState()
	if err := st.UnmarshalJSON([]byte(req.Position)); err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrInvalidStart, err)
	}
	if err := state.Validate(compiled, st); err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrInvalidStart, err)
	}
	seat := req.Seat
	if seat == 0 {
		seat = state.StartSeat(compiled, st)
	}
	if _, ok := compiled.Seat(seat); !ok {
		return nil, 0, fmt.Errorf("%w: game %q has no seat %d", ErrInvalidSeat, compiled.Definition.ID, seat)
	}
	return st, seat, nil
}

// fought begins a fight in st, and with play has it played until nothing is under way, each seat
// choosing at random among what the rules let it do and a bot would think of
// (state.GuidedMoves), and lays the position to rest.
func fought(compiled *catalog.CompiledGame, st *state.BoardState, id string, play bool) ([]MoveEventData, *state.BoardState, error) {
	st, seat, sel, err := state.Fight(compiled, st, id)
	if err != nil {
		return nil, nil, err
	}
	var moves []MoveEventData
	for ply := 1; ; {
		result, err := state.Apply(compiled, st, seat, sel)
		if err != nil {
			return nil, nil, err
		}
		move, err := playedMove(compiled, result, seat, len(moves)+1)
		if err != nil {
			return nil, nil, err
		}
		move.Ply, move.EndsImpulse = ply, state.ImpulseEnds(compiled, st, seat, result.Move, result)
		moves = append(moves, move)
		if move.EndsImpulse {
			ply++
		}
		st, seat = result.NewState, result.NextImpulseSeat
		if !play {
			return moves, st, nil
		}
		if result.GameEnded || state.AtRest(compiled, st) {
			break
		}
		legal := state.GuidedMoves(compiled, st, seat, state.LegalSelections(compiled, st, seat))
		if len(legal) == 0 || len(moves) == mostPlayedOn {
			return nil, nil, fmt.Errorf("session: %q cannot be played out from there", compiled.Definition.ID)
		}
		sel = legal[rand.Intn(len(legal))]
	}
	st, err = state.Arrange(compiled, st, state.ArrangeChange{Do: state.ArrangeRest})
	return moves, st, err
}

// playedMove tells of a selection played in no room, as a game's socket does of one in a room.
func playedMove(compiled *catalog.CompiledGame, result *state.MoveResult, seat, seq int) (MoveEventData, error) {
	pub := state.Public(compiled, result.NewState, 0)
	position, err := pub.MarshalJSON()
	if err != nil {
		return MoveEventData{}, err
	}
	legacy, err := pub.LegacyJSON()
	if err != nil {
		return MoveEventData{}, err
	}
	color := ""
	if s, ok := compiled.Seat(seat); ok {
		color = s.Color
	}
	mv, notation := state.PublicMove(compiled, result.NewState, result.Move, result.Notation)
	out := MoveEventData{
		Seq: seq, Seat: seat, Color: color, From: string(mv.From), To: string(mv.To),
		Captures: positionStrings(result.Captures), Action: mv.Action, Piece: mv.Piece, Count: mv.Count,
		Path: positionStrings(mv.Path), Drops: mv.Drops, Aim: string(mv.Aim), Notation: notation,
		GameEnded: result.GameEnded, WinnerSeat: result.WinnerSeat, DrawnSeats: result.DrawnSeats, AllLost: result.AllLost,
		EndReason: result.EndReason, EndDetail: result.EndDetail, Status: "active",
		BoardState: legacy, State: position,
	}
	if result.Captured != nil {
		captured := string(*result.Captured)
		out.Captured = &captured
	}
	if result.GameEnded {
		out.Status = "finished"
	} else {
		out.ImpulseSeat = &result.NextImpulseSeat
	}
	return out, nil
}
