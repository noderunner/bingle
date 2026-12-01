package bots_test

import (
	"context"
	"testing"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/games/meridians"
)

// wildRules are Meridians with a heuristic far outside [-1, 1].
type wildRules struct{ *meridians.Ruleset }

func (wildRules) Heuristic(_ *catalog.CompiledGame, _ *state.BoardState, seat int) float64 {
	if seat == 1 {
		return 7
	}
	return -7
}

// A playout the search cuts off adds no more than a playout is worth, whatever
// the game's heuristic answers, so a win rate stays a share (#483).
func TestMCTSHoldsACutOffPlayoutToOnePlayoutsWorth(t *testing.T) {
	m := meridians.Module()
	m.Rules = wildRules{meridians.New()}
	cat := catalog.NewCatalog()
	if err := cat.RegisterModule(m); err != nil {
		t.Fatal(err)
	}
	g, ok := cat.Get("meridians")
	if !ok {
		t.Fatal("meridians is not registered")
	}
	st, seat := state.InitialState(g), state.FirstSeat(g)
	ev, err := bots.NewMCTS(bots.MCTSOptions{MaxIterations: 200, MaxPlayoutPlies: 3, Seed: 1}).(bots.Evaluator).
		Evaluate(context.Background(), g, st, seat, state.LegalSelections(g, st, seat))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range ev.Alternatives {
		if c.WinRate < 0 || c.WinRate > 1 {
			t.Errorf("win rate %v", c.WinRate)
		}
	}
}
