package session

import (
	"context"
	"fmt"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/repro"
	"github.com/noderunner/bingle/internal/store"
)

// The two faults the move funnel notices on its own, without paranoid mode.

// applyWatched is state.Apply with a panic turned into an error and a bundle.
//
// A panic in a ruleset would otherwise be a 500 and a stack, which says where it
// broke but not on what. The position is still in hand here.
func (m *Manager) applyWatched(compiled *catalog.CompiledGame, bs *state.BoardState, seat int, mv state.Selection) (result *state.MoveResult, err error) {
	defer func() {
		v := recover()
		if v == nil {
			return
		}
		err = fmt.Errorf("%w: %v", ErrRulesetPanic, v)
		result = nil
		if m.repro.On() {
			b := repro.Of(repro.RulesetPanicked, compiled, compiled.Definition.ID, bs, seat, &mv, err)
			b.Note = fmt.Sprintf("the ruleset panicked in Apply: %v", v)
			m.repro.Write(b)
		}
	}()
	return state.Apply(compiled, bs, seat, mv)
}

// reproRefusal writes a bundle when Apply has refused a move that Legal lists,
// which reaches a player as a game that cannot be continued. Paranoid mode
// catches the disagreement from the other side; this catches it in production,
// on a path that is already an error, and only when bundles are written.
func (m *Manager) reproRefusal(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, bs *state.BoardState, seat int, mv state.Selection, cause error) {
	if !m.repro.On() {
		return
	}
	want := mv.Key()
	listed := false
	for _, candidate := range state.LegalSelections(compiled, bs, seat) {
		if candidate.Key() == want {
			listed = true
			break
		}
	}
	if !listed {
		// The ordinary case: the client offered something the rules do not
		// allow, and the rules said so. Nothing impossible about it.
		return
	}
	b := repro.Of(repro.ApplyRejectedALegalMove, compiled, game.GameDefID, bs, seat, &mv, cause)
	b.Note = "Legal listed this move and Apply refused it"
	// The move was refused, so it was never recorded: the whole history is
	// the path to this position.
	m.addHistory(ctx, &b, game, 0)
	m.repro.Write(b)
}
