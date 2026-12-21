package allgames_test

import (
	"math/rand"
	"testing"

	"github.com/noderunner/bingle/internal/engine/state"
)

// A game that values positions for the search bots does so in [-1, 1]
// (state.Heuristic): at every position of seeded random games, for every seat.
// The games run long, since a lead, and so a value past the bound, builds up.
func TestEveryHeuristicStaysWithinOne(t *testing.T) {
	games, plies := 6, 300
	if testing.Short() {
		games, plies = 2, 150
	}
	for _, g := range allGames(t) {
		if _, ok := state.HeuristicValue(g, state.InitialState(g), state.FirstSeat(g)); !ok {
			continue
		}
		t.Run(g.Definition.ID, func(t *testing.T) {
			t.Parallel()
			for game := range games {
				rng := rand.New(rand.NewSource(int64(game) + 1))
				st, seat := state.InitialState(g), state.FirstSeat(g)
				for ply := 0; ply <= plies; ply++ {
					for _, sd := range g.Definition.Seats {
						// Not NaN either, which no comparison holds.
						if v, _ := state.HeuristicValue(g, st, sd.Seat); !(v >= -1 && v <= 1) {
							t.Fatalf("game %d, ply %d: seat %d is worth %v", game, ply, sd.Seat, v)
						}
					}
					legal := state.LegalSelections(g, st, seat)
					if len(legal) == 0 {
						break
					}
					res, err := state.Apply(g, st, seat, legal[rng.Intn(len(legal))])
					if err != nil {
						t.Fatalf("game %d, ply %d: %v", game, ply, err)
					}
					st, seat = res.NewState, res.NextImpulseSeat
					if res.GameEnded {
						// The finished position is valued too.
						for _, sd := range g.Definition.Seats {
							if v, _ := state.HeuristicValue(g, st, sd.Seat); !(v >= -1 && v <= 1) {
								t.Fatalf("game %d, finished: seat %d is worth %v", game, sd.Seat, v)
							}
						}
						break
					}
				}
			}
		})
	}
}
