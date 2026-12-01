package session

import (
	"context"

	"github.com/noderunner/bingle/internal/repro"
	"github.com/noderunner/bingle/internal/store"
)

// addHistory adds how the bundle's position was reached, as a ruleset usually
// goes wrong because of that; repro.Replay reports a divergence between the
// replayed path and the recorded position as a finding of its own.
//
// beforeSeq is the sequence number of the move the bundle is about. The path
// stops before it, as the bundle's position is the one before that move. Zero or
// less means the move was never recorded (Apply refused it), so the whole
// history is the path.
//
// It reads the database, so call it only once something has gone wrong. A
// failed read is ignored: the bundle still reproduces without the path.
func (m *Manager) addHistory(ctx context.Context, b *repro.Bundle, game store.Game, beforeSeq int) {
	if game.InitialState != "" {
		b.StartState = []byte(game.InitialState)
	}
	moves, err := m.store.ListMoves(ctx, game.ID, 0)
	if err != nil {
		return
	}
	for _, mv := range moves {
		if beforeSeq > 0 && mv.Seq >= beforeSeq {
			break
		}
		if mv.Notation == "" {
			// A game recorded before notation was stored, or a move with
			// none: the path cannot be replayed, so do not half-record it.
			b.Moves = nil
			return
		}
		b.Moves = append(b.Moves, mv.Notation)
	}
}
