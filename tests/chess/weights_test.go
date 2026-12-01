package chess_test

import (
	"testing"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/games/chess"
)

// weights are the weights Chess gives each move of seat, by its notation.
func weights(g *catalog.CompiledGame, st *state.BoardState, seat int) map[string]float64 {
	rs := chess.New()
	legal := rs.Legal(g, st, seat)
	ws := rs.Weigh(g, st, seat, legal)
	if ws == nil {
		return nil
	}
	out := map[string]float64{}
	for i, mv := range legal {
		out[rs.Format(g, mv)] = ws[i]
	}
	return out
}

// A capture weighs more the more the piece taken is worth and the less the
// piece that takes it, and a pawn's move to queen weighs more than a quiet
// move (#482).
func TestChess_WeighsCapturesAndPromotions(t *testing.T) {
	g := game(t)
	st, seat := fen(t, "4k3/2P5/8/3q4/4P3/8/Q7/4K3 w - -")
	w := weights(g, st, seat)
	for notation, want := range map[string]float64{
		"e4xd5":   19,  // a pawn takes the queen: 1 + 4 × 9 / 2
		"Qa2xd5":  4.6, // a queen takes a queen: 1 + 4 × 9 / 10
		"e4-e5":   1,
		"Ke1-f2":  1,
		"c7-c8=Q": 11,
		"c7-c8=N": 1,
	} {
		got, ok := w[notation]
		if !ok {
			t.Fatalf("%s is not a move: %v", notation, w)
		}
		if got < want-1e-9 || got > want+1e-9 {
			t.Errorf("%s weighs %v, want %v", notation, got, want)
		}
	}
}

// Antichess, where losing your pieces wins, and Atomic, where a capture
// blows up the taker's own pieces too, have no weights.
func TestChess_SomeVariantsHaveNoWeights(t *testing.T) {
	for _, id := range []string{"chess-antichess", "chess-atomic"} {
		g := variant(t, id)
		st, err := state.InitialStateSeeded(g, 1)
		if err != nil {
			t.Fatal(err)
		}
		if w := weights(g, st, state.StartSeat(g, st)); w != nil {
			t.Errorf("%s weighs its moves: %v", id, w)
		}
	}
}
