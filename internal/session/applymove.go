package session

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/metrics"
	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/internal/trace"
)

// applyAndRecord validates and applies mv for player against game's current
// state, persists the result and publishes the "move" event. The caller
// holds the room lock and has already checked turn ownership.
func (m *Manager) applyAndRecord(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, player store.Player, mv state.Selection) (MoveOutcome, error) {
	return m.applyAndRecordAs(ctx, compiled, game, player, mv, madeByPlayer)
}

// moveHow says how a move came about when the seat's player did not make it
// themselves.
type moveHow int

const (
	madeByPlayer    moveHow = iota
	passedForPlayer         // a reaction declined for them (the server)
	playedForPlayer         // played by a tactical bot when their Auto-Play Timeout ran out
)

// moveInProgress is a selection on its way through applyAndRecordAs: each
// step reads what the steps before it filled in.
type moveInProgress struct {
	auto, autoPlay bool

	// applySelection
	family    string
	bs        *state.BoardState
	result    *state.MoveResult
	applyTook time.Duration

	// settleResult
	newStateJSON []byte
	locked       bool
	endsImpulse  bool
	plies        int
	shownLocked  bool

	// encodeMove
	publicJSON []byte
	legacyJSON []byte
	moveJSON   []byte

	// moveDetails
	factsJSON   []byte
	capturedStr *string
	capturesStr []string
	pieSwap     bool

	// chargeClock
	charged   *GameClock
	clockJSON *string

	// moveAsShown
	finalStatus      string
	path             []string
	eventImpulseSeat *int
	eventDeadline    string
	eventClock       *ClockSnapshot
	shownMove        state.Selection
	shownNotation    string
}

// applyAndRecordAs is applyAndRecord; how marks a move the server played on
// the player's behalf: a reaction passed for them, or a turn a bot took after
// their Auto-Play Timeout.
func (m *Manager) applyAndRecordAs(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, player store.Player, mv state.Selection, how moveHow) (MoveOutcome, error) {
	ctx, funnel := trace.Start(ctx, "session.ApplyMove")
	funnel.Set("game", gameFamily(compiled))
	defer funnel.End()

	mp := &moveInProgress{auto: how == passedForPlayer, autoPlay: how == playedForPlayer}
	if err := m.applySelection(ctx, compiled, game, player, mv, mp); err != nil {
		return MoveOutcome{}, err
	}
	if err := m.settleResult(ctx, compiled, game, player, mp); err != nil {
		return MoveOutcome{}, err
	}
	if err := encodeMove(compiled, mp); err != nil {
		return MoveOutcome{}, err
	}
	if err := m.moveDetails(compiled, mp); err != nil {
		return MoveOutcome{}, err
	}
	if err := m.chargeClock(game, player, how, mp); err != nil {
		return MoveOutcome{}, err
	}

	move, err := m.recordMove(ctx, game, player, mp)
	if err != nil {
		return MoveOutcome{}, err
	}
	if len(mp.factsJSON) > 0 {
		m.wakeBadges()
	}
	if mp.pieSwap {
		m.seatsSwapped(canonRoom(game.RoomCode), 1, 2)
	}

	m.moveAsShown(compiled, game, mp)
	m.publishMove(ctx, game, player, move, mp)
	if mp.pieSwap {
		// The seats changed hands: a state event makes every client re-read
		// who sits where (and which seat is theirs).
		m.publishState(ctx, game.RoomCode, "swap")
	}
	m.moveDone(ctx, compiled, game, player, move, mp)
	return mp.outcome(player, move), nil
}

// applySelection applies mv for player to game's position.
func (m *Manager) applySelection(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, player store.Player, mv state.Selection, mp *moveInProgress) error {
	bs := state.NewBoardState()
	if err := bs.UnmarshalJSON([]byte(game.BoardState)); err != nil {
		return fmt.Errorf("session: unmarshal board state for room %q: %w", game.RoomCode, err)
	}

	// Apply takes no context and does no I/O (ADR 0025): the span goes
	// around the call, never inside the ruleset.
	family := gameFamily(compiled)
	_, applySpan := trace.Start(ctx, "engine.Apply")
	applyStart := time.Now()
	result, err := m.applyWatched(compiled, bs, player.Seat, mv)
	applyTook := time.Since(applyStart)
	applySpan.End()
	if err != nil {
		// A refusal here is usually the ruleset's answer and not a fault: the
		// client offered a move the rules do not allow. A spike in these
		// means a rules change or a stale client, which is why they are
		// counted apart from everything else.
		m.mx.Move(family, metrics.MoveIllegal, applyTook)
		m.logMove(ctx, compiled, game, player, mv, moveLine{err: err, dur: applyTook})
		// Unless Legal listed it, in which case the engine has contradicted
		// itself and that is worth a bundle. Running Legal again costs
		// something, so it only happens on this path and only when bundles
		// are switched on at all.
		m.reproRefusal(ctx, compiled, game, bs, player.Seat, mv, err)
		return err
	}
	mp.family, mp.bs, mp.result, mp.applyTook = family, bs, result, applyTook
	return nil
}

// settleResult encodes the resulting position and settles whether the move can
// be taken back and whether it ends the impulse.
func (m *Manager) settleResult(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, player store.Player, mp *moveInProgress) error {
	auto, bs, result := mp.auto, mp.bs, mp.result
	newStateJSON, err := result.NewState.MarshalJSON()
	if err != nil {
		return fmt.Errorf("session: marshal resulting board state: %w", err)
	}
	// A move that rolled dice (or drew a hidden token) locks the game in: it
	// can be taken back no more, and the page knows to stop offering it.
	locked := state.Guarded(compiled) && !state.CanTakeBack(compiled, bs, result.NewState)
	// What the same seat decides straight after a roll — the unit Desecrate
	// places, the results it assigns — is part of it: nobody takes back a
	// choice made on seeing the die.
	if state.Guarded(compiled) && !locked && game.MoveSeq > 0 {
		if prev, err := m.store.ListMoves(ctx, game.ID, game.MoveSeq-1); err == nil && len(prev) == 1 && prev[0].Seat == player.Seat && prev[0].Locked {
			locked = true
		}
	}
	// Whether the selection ends its impulse, and so the ply (ADR 0114). In a
	// game for one seat each selection is sent as a move of its own, and a
	// reaction the session declined for the seat is that seat's whole impulse
	// (the dummy submits it), even where the seat's own turn comes next.
	endsImpulse := auto || state.AnySelectionMayEnd(compiled) || state.ImpulseEnds(compiled, bs, player.Seat, result.Move, result)
	plies := game.Ply
	if endsImpulse {
		plies++
	}
	// Only a game for one seat takes moves back, so only there is a lock news.
	shownLocked := locked && state.AnySelectionMayEnd(compiled)
	mp.newStateJSON, mp.locked, mp.endsImpulse, mp.plies, mp.shownLocked = newStateJSON, locked, endsImpulse, plies, shownLocked
	return nil
}

// encodeMove encodes the public view of the resulting position, as the room
// sees it, and the selection as it is stored.
func encodeMove(compiled *catalog.CompiledGame, mp *moveInProgress) error {
	result, newStateJSON := mp.result, mp.newStateJSON
	var err error
	// What leaves the server is the public view of the position.
	pub := state.Public(compiled, result.NewState, 0)
	publicJSON := newStateJSON
	if pub != result.NewState {
		publicJSON, err = pub.MarshalJSON()
		if err != nil {
			return fmt.Errorf("session: marshal resulting board state: %w", err)
		}
	}
	legacyJSON, err := pub.LegacyJSON()
	if err != nil {
		return fmt.Errorf("session: marshal resulting board state: %w", err)
	}
	moveJSON, err := json.Marshal(result.Move)
	if err != nil {
		return fmt.Errorf("session: marshal move: %w", err)
	}
	mp.publicJSON, mp.legacyJSON, mp.moveJSON = publicJSON, legacyJSON, moveJSON
	return nil
}

// moveDetails gathers what the row records besides the position: the facts the
// rules report, the captures and whether the move is the pie-rule swap.
func (m *Manager) moveDetails(compiled *catalog.CompiledGame, mp *moveInProgress) error {
	family, result := mp.family, mp.result
	var err error
	// The facts the rules report go with the selection (ADR 0129). A fact the
	// game does not declare is a bug in its rules: it is dropped and said,
	// and the move goes on.
	facts, undeclared := state.DeclaredFacts(compiled, result.Facts)
	if len(undeclared) > 0 {
		m.mx.FactsUndeclared(family, len(undeclared))
		m.logger().Error("the rules reported facts the game does not declare", "game", compiled.Definition.ID, "facts", undeclared)
	}
	var factsJSON []byte
	if len(facts) > 0 {
		if factsJSON, err = json.Marshal(facts); err != nil {
			return fmt.Errorf("session: marshal facts: %w", err)
		}
	}

	var capturedStr *string
	if result.Captured != nil {
		v := string(*result.Captured)
		capturedStr = &v
	}
	capturesStr := positionStrings(result.Captures)

	// The pie rule (ADR 0056): a swap leaves the board untouched and changes
	// who sits in which seat — recorded with the move, so the two can never
	// disagree.
	pieSwap := isPieSwap(compiled, result.Move)
	mp.factsJSON, mp.capturedStr, mp.capturesStr, mp.pieSwap = factsJSON, capturedStr, capturesStr, pieSwap
	return nil
}

// chargeClock charges the mover's game clock for the move, when the game has one.
func (m *Manager) chargeClock(game store.Game, player store.Player, how moveHow, mp *moveInProgress) error {
	result, pieSwap := mp.result, mp.pieSwap
	// The clock of the seat to move has been running since the game row was
	// last touched (its updated_at, which every turn change bumps): charge it
	// in the transaction that records the move, so the two cannot disagree.
	var clockJSON *string
	charged := parseGameClock(game.Clock)
	if charged != nil {
		if started, ok := parseTimestamp(game.UpdatedAt); ok {
			charged.charge(player.Seat, m.now().Sub(charged.startedAt(m.turnStart(started))))
		}
		if earnsIncrement(how, result.GameEnded, pieSwap, player.Seat, result.NextImpulseSeat) {
			charged.gain(player.Seat)
		}
		if pieSwap {
			// Each player's time moves with them to the other seat.
			charged.swapSeats()
		}
		charged.start(m.now())
		stored, err := charged.marshal()
		if err != nil {
			return err
		}
		clockJSON = &stored
	}
	mp.charged, mp.clockJSON = charged, clockJSON
	return nil
}

// recordMove writes the move in the store's transaction: its row, the game's
// new position, turn, status and clock.
func (m *Manager) recordMove(ctx context.Context, game store.Game, player store.Player, mp *moveInProgress) (store.Move, error) {
	result, auto, autoPlay, locked, endsImpulse := mp.result, mp.auto, mp.autoPlay, mp.locked, mp.endsImpulse
	newStateJSON, moveJSON, factsJSON, capturedStr, capturesStr := mp.newStateJSON, mp.moveJSON, mp.factsJSON, mp.capturedStr, mp.capturesStr
	clockJSON, pieSwap, family, applyTook := mp.clockJSON, mp.pieSwap, mp.family, mp.applyTook
	recorded, err := m.store.RecordMove(ctx, game.ID, store.MoveInput{
		Seat:                player.Seat,
		Color:               player.Color,
		From:                string(result.Move.From),
		To:                  string(result.Move.To),
		Captured:            capturedStr,
		Captures:            capturesStr,
		ResultingBoardState: string(newStateJSON),
		NextImpulseSeat:     result.NextImpulseSeat,
		GameEnded:           result.GameEnded,
		WinnerSeat:          result.WinnerSeat,
		DrawnSeats:          result.DrawnSeats,
		AllLost:             result.AllLost,
		EndReason:           result.EndReason,
		EndDetail:           result.EndDetail,
		Notation:            result.Notation,
		MoveJSON:            string(moveJSON),
		Auto:                auto,
		AutoPlay:            autoPlay,
		Locked:              locked,
		Clock:               clockJSON,
		SwapSeats:           pieSwap,
		EndsImpulse:         endsImpulse,
		Facts:               string(factsJSON),
	})
	if err != nil {
		m.mx.Move(family, metrics.MoveFailed, applyTook)
		return store.Move{}, err
	}
	return recorded, nil
}

// moveAsShown is the move as the room is shown it: the game's status, the
// path, the timing and the move with any secret it commits left out.
func (m *Manager) moveAsShown(compiled *catalog.CompiledGame, game store.Game, mp *moveInProgress) {
	result, charged := mp.result, mp.charged
	finalStatus := "active"
	if result.GameEnded {
		finalStatus = "finished"
	}

	path := make([]string, len(result.Move.Path))
	for i, p := range result.Move.Path {
		path[i] = string(p)
	}

	eventImpulseSeat, eventDeadline, eventClock := m.moveEventTiming(game, result, charged)
	// A move that commits a secret (a strike's dice) is announced without it.
	shownMove, shownNotation := state.PublicMove(compiled, result.NewState, result.Move, result.Notation)
	mp.finalStatus, mp.path, mp.shownMove, mp.shownNotation = finalStatus, path, shownMove, shownNotation
	mp.eventImpulseSeat, mp.eventDeadline, mp.eventClock = eventImpulseSeat, eventDeadline, eventClock
}

// moveEventTiming is what the move event says of time: the seat to act next,
// its deadline and the game clock.
func (m *Manager) moveEventTiming(game store.Game, result *state.MoveResult, charged *GameClock) (*int, string, *ClockSnapshot) {
	var eventImpulseSeat *int
	var eventDeadline string
	var eventClock *ClockSnapshot
	if !result.GameEnded {
		eventImpulseSeat = &result.NextImpulseSeat
		deadline := time.Time{}
		if game.MoveTimeLimit > 0 {
			deadline = m.now().UTC().Add(time.Duration(game.MoveTimeLimit) * time.Second)
		}
		if charged != nil {
			// The next player's clock starts running now.
			d := m.now().UTC().Add(time.Duration(charged.LeftFor(result.NextImpulseSeat) * float64(time.Second)))
			if deadline.IsZero() || d.Before(deadline) {
				deadline = d
			}
		}
		if !deadline.IsZero() {
			eventDeadline = deadline.Format(time.RFC3339)
		}
	}
	if charged != nil {
		eventClock = charged.snapshot(result.NextImpulseSeat)
		if result.GameEnded {
			eventClock.Running = 0
		}
	}
	return eventImpulseSeat, eventDeadline, eventClock
}

// publishMove publishes the "move" event to the room.
func (m *Manager) publishMove(ctx context.Context, game store.Game, player store.Player, move store.Move, mp *moveInProgress) {
	result, auto, autoPlay, shownLocked, endsImpulse := mp.result, mp.auto, mp.autoPlay, mp.shownLocked, mp.endsImpulse
	capturedStr, capturesStr, legacyJSON, publicJSON := mp.capturedStr, mp.capturesStr, mp.legacyJSON, mp.publicJSON
	finalStatus, path, shownMove, shownNotation := mp.finalStatus, mp.path, mp.shownMove, mp.shownNotation
	eventImpulseSeat, eventDeadline, eventClock := mp.eventImpulseSeat, mp.eventDeadline, mp.eventClock
	_, publishSpan := trace.Start(ctx, "ws.publish")
	m.hub.publish(game.RoomCode, Event{Type: "move", Data: MoveEventData{
		Seq:         move.Seq,
		Seat:        player.Seat,
		Color:       player.Color,
		From:        string(shownMove.From),
		To:          string(shownMove.To),
		Captured:    capturedStr,
		Captures:    capturesStr,
		Action:      shownMove.Action,
		Piece:       shownMove.Piece,
		Count:       shownMove.Count,
		Path:        path,
		Drops:       shownMove.Drops,
		Aim:         string(shownMove.Aim),
		Notation:    shownNotation,
		ImpulseSeat: eventImpulseSeat,
		GameEnded:   result.GameEnded,
		WinnerSeat:  result.WinnerSeat,
		DrawnSeats:  result.DrawnSeats,
		AllLost:     result.AllLost,
		EndReason:   result.EndReason,
		EndDetail:   result.EndDetail,
		Status:      finalStatus,
		BoardState:  json.RawMessage(legacyJSON),
		State:       json.RawMessage(publicJSON),

		ImpulseDeadline: eventDeadline,
		Clock:           eventClock,
		ServerTime:      m.now().UTC().Format(time.RFC3339),
		Auto:            auto,
		AutoPlay:        autoPlay,
		Locked:          shownLocked,
		Ply:             move.Ply,
		EndsImpulse:     endsImpulse,
	}})
	publishSpan.End()
}

// moveDone counts and logs the move, hands a game it ended on to its results,
// and in paranoid mode checks it.
func (m *Manager) moveDone(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, player store.Player, move store.Move, mp *moveInProgress) {
	family, applyTook, bs, result, locked := mp.family, mp.applyTook, mp.bs, mp.result, mp.locked
	m.mx.Move(family, metrics.MoveApplied, applyTook)
	if result.GameEnded {
		m.finished(game, family, result.EndReason)
	}
	m.logMove(ctx, compiled, game, player, result.Move, moveLine{
		seq: move.Seq, notation: result.Notation, dur: applyTook, locked: locked,
		ended: result.GameEnded, endReason: result.EndReason, state: result.NewState,
	})
	if m.debug.Paranoid {
		m.checkParanoid(ctx, compiled, game, bs, player.Seat, result, move.Seq)
	}
}

// outcome is the move as applyAndRecordAs returns it.
func (mp *moveInProgress) outcome(player store.Player, move store.Move) MoveOutcome {
	result, auto, autoPlay, shownLocked, plies := mp.result, mp.auto, mp.autoPlay, mp.shownLocked, mp.plies
	capturedStr, capturesStr, legacyJSON, publicJSON := mp.capturedStr, mp.capturesStr, mp.legacyJSON, mp.publicJSON
	finalStatus, path, shownMove, shownNotation := mp.finalStatus, mp.path, mp.shownMove, mp.shownNotation
	return MoveOutcome{
		Seq:             move.Seq,
		Seat:            player.Seat,
		Color:           player.Color,
		From:            string(result.Move.From),
		To:              string(result.Move.To),
		Captured:        capturedStr,
		Captures:        capturesStr,
		Action:          shownMove.Action,
		Piece:           shownMove.Piece,
		Count:           shownMove.Count,
		Path:            path,
		Drops:           shownMove.Drops,
		Aim:             string(shownMove.Aim),
		Notation:        shownNotation,
		NextImpulseSeat: result.NextImpulseSeat,
		GameEnded:       result.GameEnded,
		WinnerSeat:      result.WinnerSeat,
		DrawnSeats:      result.DrawnSeats,
		AllLost:         result.AllLost,
		EndReason:       result.EndReason,
		EndDetail:       result.EndDetail,
		Status:          finalStatus,
		BoardState:      string(legacyJSON),
		State:           string(publicJSON),
		Auto:            auto,
		AutoPlay:        autoPlay,
		Locked:          shownLocked,
		Ply:             move.Ply,
		Plies:           plies,
	}
}
