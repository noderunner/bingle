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

// applyAndRecord requires the room lock, and that the caller has checked it is
// player's turn.
func (m *Manager) applyAndRecord(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, player store.Player, mv state.Selection) (MoveOutcome, error) {
	return m.applyAndRecordAs(ctx, compiled, game, player, mv, madeByPlayer)
}

type moveHow int

const (
	madeByPlayer    moveHow = iota
	passedForPlayer         // a reaction declined for them (the server)
	playedForPlayer         // played by a tactical bot when their Auto-Play Timeout ran out
)

// moveInProgress is a selection on its way through applyAndRecordAll: each
// step reads what the steps before it filled in.
type moveInProgress struct {
	game           store.Game      // as the selection finds it
	before         *moveInProgress // the impulse's selection before it, not recorded yet; nil for the first
	auto, autoPlay bool
	// reaction: the move answers a reaction of its seat (known from the position before it).
	reaction bool
	asks     bool // the game's rules ask reactions at all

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

func (m *Manager) applyAndRecordAs(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, player store.Player, mv state.Selection, how moveHow) (MoveOutcome, error) {
	outcomes, err := m.applyAndRecordAll(ctx, compiled, game, player, []state.Selection{mv}, how)
	if err != nil {
		return MoveOutcome{}, err
	}
	return outcomes[0], nil
}

// applyAndRecordAll is applyAndRecordAs for the selections of one impulse. All
// are worked out, then recorded in one transaction, and only then announced:
// nobody reads a part of the impulse, and a failure leaves none of it.
func (m *Manager) applyAndRecordAll(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, player store.Player, sels []state.Selection, how moveHow) ([]MoveOutcome, error) {
	ctx, funnel := trace.Start(ctx, "session.ApplyMove")
	funnel.Set("game", gameFamily(compiled))
	defer funnel.End()

	var mps []*moveInProgress
	var before *moveInProgress
	for _, mv := range sels {
		mp := &moveInProgress{game: game, before: before, auto: how == passedForPlayer, autoPlay: how == playedForPlayer}
		if err := m.workOut(ctx, compiled, player, mv, how, mp); err != nil {
			return nil, err
		}
		mps = append(mps, mp)
		before, game = mp, mp.gameAfter()
	}

	moves, err := m.recordMoves(ctx, player, mps)
	if err != nil {
		return nil, err
	}
	outcomes := make([]MoveOutcome, len(mps))
	for i, mp := range mps {
		m.announceMove(ctx, compiled, player, moves[i], mp)
		outcomes[i] = mp.outcome(player, moves[i])
	}
	return outcomes, nil
}

// workOut does everything for a selection that comes before it is recorded.
func (m *Manager) workOut(ctx context.Context, compiled *catalog.CompiledGame, player store.Player, mv state.Selection, how moveHow, mp *moveInProgress) error {
	if err := m.applySelection(ctx, compiled, mp.game, player, mv, mp); err != nil {
		return err
	}
	if err := m.settleResult(ctx, compiled, mp.game, player, mp); err != nil {
		return err
	}
	if err := encodeMove(compiled, mp); err != nil {
		return err
	}
	if err := m.moveDetails(compiled, mp); err != nil {
		return err
	}
	return m.chargeClock(mp.game, player, how, mp)
}

// gameAfter is the game as the selection leaves it, for the impulse's next one:
// what reading it back would give, but for updated_at, as a clock has a later
// mark of its own.
func (mp *moveInProgress) gameAfter() store.Game {
	game := mp.game
	game.BoardState = string(mp.newStateJSON)
	game.MoveSeq++
	game.Ply = mp.plies
	game.ImpulseSeat = &mp.result.NextImpulseSeat
	if mp.clockJSON != nil {
		game.Clock = *mp.clockJSON
	}
	return game
}

// announceMove tells everyone of a recorded selection.
func (m *Manager) announceMove(ctx context.Context, compiled *catalog.CompiledGame, player store.Player, move store.Move, mp *moveInProgress) {
	game := mp.game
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
}

func (m *Manager) applySelection(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, player store.Player, mv state.Selection, mp *moveInProgress) error {
	bs := state.NewBoardState()
	if err := bs.UnmarshalJSON([]byte(game.BoardState)); err != nil {
		return fmt.Errorf("session: unmarshal board state for room %q: %w", game.RoomCode, err)
	}

	// Apply takes no context and does no I/O (ADR 0025): the span goes
	// around the call, never inside the ruleset.
	family := gameFamily(compiled)
	mp.asks = state.HasReactions(compiled)
	mp.reaction = mp.asks && state.AnswersReaction(compiled, bs, player.Seat)
	_, applySpan := trace.Start(ctx, "engine.Apply")
	applyStart := time.Now()
	result, err := m.applyWatched(compiled, bs, player.Seat, mv)
	applyTook := time.Since(applyStart)
	applySpan.End()
	if err != nil {
		// A refusal is usually the ruleset's answer and not a fault. A spike
		// means a rules change or a stale client, so these are counted apart.
		m.mx.Move(family, metrics.MoveIllegal, applyTook)
		m.logMove(ctx, compiled, game, player, mv, moveLine{err: err, dur: applyTook})
		// reproRefusal writes a bundle if Legal had listed the move.
		m.reproRefusal(ctx, compiled, game, bs, player.Seat, mv, err)
		return err
	}
	mp.family, mp.bs, mp.result, mp.applyTook = family, bs, result, applyTook
	return nil
}

func (m *Manager) settleResult(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, player store.Player, mp *moveInProgress) error {
	auto, bs, result := mp.auto, mp.bs, mp.result
	newStateJSON, err := result.NewState.MarshalJSON()
	if err != nil {
		return fmt.Errorf("session: marshal resulting board state: %w", err)
	}
	// A move that rolled dice (or drew a hidden token) locks the game in: it
	// can be taken back no more, and the page knows to stop offering it.
	locked := state.Guarded(compiled) && !state.CanTakeBack(compiled, bs, result.NewState)
	// What the same seat decides straight after a roll is part of it: nobody
	// takes back a choice made on seeing the die.
	if state.Guarded(compiled) && !locked && mp.before != nil {
		locked = mp.before.locked
	} else if state.Guarded(compiled) && !locked && game.MoveSeq > 0 {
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

func (m *Manager) chargeClock(game store.Game, player store.Player, how moveHow, mp *moveInProgress) error {
	result, pieSwap := mp.result, mp.pieSwap
	// The turn began at the later of the clock's own mark and the game's last
	// change (see startedAt). The charged clock is written in the transaction
	// that records the move, so the two cannot disagree.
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

func (m *Manager) recordMoves(ctx context.Context, player store.Player, mps []*moveInProgress) ([]store.Move, error) {
	ins := make([]store.MoveInput, len(mps))
	for i, mp := range mps {
		ins[i] = mp.input(player)
	}
	recorded, err := m.store.RecordMoves(ctx, mps[0].game.ID, ins)
	if err != nil {
		for _, mp := range mps {
			m.mx.Move(mp.family, metrics.MoveFailed, mp.applyTook)
		}
		return nil, err
	}
	for i, mp := range mps {
		if mp.asks {
			m.reactions.set(recorded[i].ID, mp.reaction)
		}
	}
	return recorded, nil
}

func (mp *moveInProgress) input(player store.Player) store.MoveInput {
	result, auto, autoPlay, locked, endsImpulse := mp.result, mp.auto, mp.autoPlay, mp.locked, mp.endsImpulse
	newStateJSON, moveJSON, factsJSON, capturedStr, capturesStr := mp.newStateJSON, mp.moveJSON, mp.factsJSON, mp.capturedStr, mp.capturesStr
	clockJSON, pieSwap := mp.clockJSON, mp.pieSwap
	return store.MoveInput{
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
	}
}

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
		Reaction:        mp.reaction,
		Locked:          shownLocked,
		Ply:             move.Ply,
		EndsImpulse:     endsImpulse,
	}})
	publishSpan.End()
}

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
		Reaction:        mp.reaction,
		Locked:          shownLocked,
		Ply:             move.Ply,
		Plies:           plies,
	}
}
