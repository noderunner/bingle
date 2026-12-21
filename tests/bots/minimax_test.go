package bots_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// minimaxPositions are a few positions of each game, a seeded game of random
// selections played some way in.
func minimaxPositions(t *testing.T) map[string][]minimaxPosition {
	t.Helper()
	cat := weighCatalog(t)
	out := map[string][]minimaxPosition{}
	for _, id := range []string{"tak-5x5", "othello", "draughts", "chess", "hex-11"} {
		g, ok := cat.Get(id)
		if !ok {
			t.Fatalf("no game %q", id)
		}
		for _, plies := range []int{0, 6, 14} {
			st, err := state.InitialStateSeeded(g, 1)
			if err != nil {
				t.Fatal(err)
			}
			seat := state.StartSeat(g, st)
			rnd := bots.NewRandom(int64(plies + 1))
			for range plies {
				legal := state.LegalSelections(g, st, seat)
				mv, err := rnd.Choose(context.Background(), g, st, seat, legal)
				if err != nil {
					t.Fatal(err)
				}
				res, err := state.Apply(g, st, seat, mv)
				if err != nil {
					t.Fatal(err)
				}
				if res.GameEnded {
					break
				}
				st, seat = res.NewState, res.NextImpulseSeat
			}
			out[id] = append(out[id], minimaxPosition{g, st, seat})
		}
	}
	return out
}

type minimaxPosition struct {
	g    *catalog.CompiledGame
	st   *state.BoardState
	seat int
}

func (p minimaxPosition) evaluate(t *testing.T, opts bots.MinimaxOptions) bots.Evaluation {
	t.Helper()
	ev, err := bots.NewMinimax(opts).(bots.Evaluator).Evaluate(context.Background(), p.g, p.st, p.seat, state.LegalSelections(p.g, p.st, p.seat))
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// The same seed and budget give the same move, scores, positions and depth,
// in each game (#478).
func TestMinimaxGivesTheSameMoveForTheSameSeedAndBudget(t *testing.T) {
	t.Parallel()
	for id, list := range minimaxPositions(t) {
		for i, p := range list {
			opts := bots.MinimaxOptions{Seed: int64(i + 3), NodeBudget: 3000}
			a, b := p.evaluate(t, opts), p.evaluate(t, opts)
			if !reflect.DeepEqual(a, b) {
				t.Errorf("%s, position %d: %+v, then %+v", id, i, a, b)
			}
		}
	}
}

// Searching the root best first, with the principal variation and killers
// first below it, reaches deeper on the same budget than the search it
// replaced, and a search deep enough to finish both ways finds the same best
// score with its alternatives best first (#478).
func TestMinimaxReachesDeeperOnTheSameBudget(t *testing.T) {
	t.Parallel()
	var deeper, shallower int
	for id, list := range minimaxPositions(t) {
		for i, p := range list {
			opts := bots.MinimaxOptions{Seed: int64(i + 3), NodeBudget: 10000}
			now := p.evaluate(t, opts)
			opts.Unordered = true
			before := p.evaluate(t, opts)
			switch {
			case now.Depth > before.Depth:
				deeper++
			case now.Depth < before.Depth:
				shallower++
				t.Logf("%s, position %d: depth %d, before %d", id, i, now.Depth, before.Depth)
			}

			full := bots.MinimaxOptions{Seed: int64(i + 3), NodeBudget: 1 << 30, MaxDepth: 2}
			now = p.evaluate(t, full)
			full.Unordered = true
			before = p.evaluate(t, full)
			if now.WinRate != before.WinRate {
				t.Errorf("%s, position %d: best scored %v, before %v", id, i, now.WinRate, before.WinRate)
			}
			for k := 1; k < len(now.Alternatives); k++ {
				if now.Alternatives[k].WinRate > now.Alternatives[k-1].WinRate {
					t.Errorf("%s, position %d: alternatives out of order: %+v", id, i, now.Alternatives)
				}
			}
			if len(now.Alternatives) != min(4, len(before.Alternatives)) {
				t.Errorf("%s, position %d: %d alternatives, before %d", id, i, len(now.Alternatives), len(before.Alternatives))
			}
		}
	}
	if deeper <= shallower {
		t.Errorf("deeper in %d positions, shallower in %d", deeper, shallower)
	}
	t.Logf("deeper in %d positions, shallower in %d", deeper, shallower)
}
