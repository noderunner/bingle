package bots_test

import (
	"context"
	"math/rand"
	"testing"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// benchPosition is a position of game after plies random selections, the same
// every time.
func benchPosition(b testing.TB, game *catalog.CompiledGame, plies int) (*state.BoardState, int) {
	b.Helper()
	rng := rand.New(rand.NewSource(484))
	st, err := state.InitialStateSeeded(game, 484)
	if err != nil {
		b.Fatal(err)
	}
	seat := state.StartSeat(game, st)
	for range plies {
		legal := state.LegalSelections(game, st, seat)
		res, err := state.Apply(game, st, seat, legal[rng.Intn(len(legal))])
		if err != nil || res.GameEnded {
			b.Fatalf("the game did not last %d plies: %v", plies, err)
		}
		st, seat = res.NewState, res.NextImpulseSeat
	}
	return st, seat
}

// BenchmarkSearch times one decision of each search at a fixed count of
// playouts or positions, and again with a record of what it did:
//
//	go test ./tests/bots -run xxx -bench Search -benchmem -count 6
func BenchmarkSearch(b *testing.B) {
	for _, g := range []struct {
		id    string
		plies int
	}{{"othello", 20}, {"hex-11", 40}, {"meridians", 40}} {
		game, ok := weighCatalog(b).Get(g.id)
		if !ok {
			b.Fatalf("no game %q", g.id)
		}
		st, seat := benchPosition(b, game, g.plies)
		guided := state.GuidedMoves(game, st, seat, state.LegalSelections(game, st, seat))
		run := func(name string, mk func() bots.Bot) {
			b.Run(g.id+"/"+name, func(b *testing.B) {
				b.ReportAllocs()
				for range b.N {
					if _, err := mk().Choose(context.Background(), game, st, seat, guided); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run(g.id+"/"+name+"-recorded", func(b *testing.B) {
				b.ReportAllocs()
				for range b.N {
					var stats bots.SearchStats
					if _, err := mk().Choose(bots.WithStats(context.Background(), &stats), game, st, seat, guided); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
		run("mcts", func() bots.Bot { return bots.NewMCTS(bots.MCTSOptions{Seed: 1, MaxIterations: 200}) })
		run("minimax", func() bots.Bot { return bots.NewMinimax(bots.MinimaxOptions{Seed: 1, NodeBudget: 6000}) })
		run("tactical", func() bots.Bot { return bots.NewTactical(1) })
	}
}
