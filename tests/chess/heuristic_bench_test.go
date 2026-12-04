package chess_test

import (
	"testing"

	"github.com/noderunner/bingle/internal/engine/state"
)

// BenchmarkHeuristic values a middlegame position for White, as minimax does
// at every leaf: what a search's inner loop pays for the heuristic (#481).
func BenchmarkHeuristic(b *testing.B) {
	g := game(b)
	st, seat := fen(b, "r1bq1rk1/pp2bppp/2n1pn2/3p4/2PP4/2N1PN2/PP3PPP/R2QKB1R w KQ - 0 8")
	for b.Loop() {
		state.HeuristicValue(g, st, seat)
	}
}
