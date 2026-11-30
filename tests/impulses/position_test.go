package impulses_test

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// A whole move's position is sent only where applying it shows the seat
// nothing it may not know (ADR 0142, amended): the game hides nothing and the
// last selection rolls, draws and turns up nothing. It is the position the
// impulse reaches, and the games that keep a generator or a stock get none.
func TestCompleteImpulseCarriesThePositionWhereItIsSafe(t *testing.T) {
	// Games whose moves can roll or draw, or that keep a secret: never a position
	// for a move that did not end the game.
	none := []string{"solitaire", "bowling-solitaire", "courtfall", "grand-dice-chess"}
	// Games that hide nothing and roll nothing: always a position.
	always := []string{"draughts", "go-9x9", "othello", "chess", "fist", "tumbleweed", "fendo", "meridians", "mycelium"}
	got := map[string]int{}
	for _, g := range allGames(t) {
		g := g
		id := g.Definition.ID
		isNone := matches(id, none)
		t.Run(id, func(t *testing.T) {
			rng := rand.New(rand.NewSource(int64(len(id)) * 31))
			st, err := state.InitialStateSeeded(g, 5)
			if err != nil {
				t.Fatal(err)
			}
			seat := state.FirstSeat(g)
			budget := 25
			if g.Board.Len() > 150 {
				budget = 6
			}
			for n := 0; n < budget; n++ {
				var made []state.Selection
				var sels state.Selections
				for {
					if sels, err = state.NextSelections(g, st, seat, made); err != nil {
						t.Fatal(err)
					}
					if sels.Complete || len(sels.Options) == 0 || len(made) > 200 {
						break
					}
					made = append(made, sels.Options[rng.Intn(len(sels.Options))])
				}
				if !sels.Complete {
					return
				}
				res, err := state.ApplyImpulse(g, st, seat, made)
				if err != nil {
					t.Fatal(err)
				}
				last := res.Last()
				if sels.Position != nil {
					got[id]++
					if isNone && !last.GameEnded {
						t.Fatalf("impulse %d %q: a move of a game that rolls or draws carries a position", n, state.FormatImpulse(g, made))
					}
					if doc(t, sels.Position) != doc(t, last.NewState) {
						t.Fatalf("impulse %d %q: the position is not the one the impulse reaches", n, state.FormatImpulse(g, made))
					}
				} else if matches(id, always) {
					t.Fatalf("impulse %d %q: a game that hides nothing and rolls nothing sent no position", n, state.FormatImpulse(g, made))
				}
				if last.GameEnded {
					return
				}
				st, seat = last.NewState, last.NextImpulseSeat
			}
		})
	}
	for _, id := range always {
		found := false
		for k, n := range got {
			if strings.HasPrefix(k, id) && n > 0 {
				found = true
			}
		}
		if !found {
			t.Errorf("no game %q sent a position for a whole move", id)
		}
	}
}

func matches(id string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}

// counting plays a ruleset through and counts the selections applied.
type counting struct {
	state.Ruleset
	applied *int
}

func (c counting) Apply(g *catalog.CompiledGame, st *state.BoardState, seat int, mv state.Selection) (*state.MoveResult, error) {
	*c.applied++
	return c.Ruleset.Apply(g, st, seat, mv)
}

// countingOpen also says it hides nothing, and whether a move may be taken
// back (it rolls where it may not).
type countingOpen struct {
	counting
	takeBack bool
}

func (c countingOpen) HidesNothing() bool { return true }
func (c countingOpen) CanTakeBack(*catalog.CompiledGame, *state.BoardState, *state.BoardState) bool {
	return c.takeBack
}

// NextSelections applies each selection once, an open move still carries its
// position, and a game that is open but whose last selection rolls (it cannot
// be taken back) sends none.
func TestNextSelectionsAppliesEachSelectionOnce(t *testing.T) {
	var base *catalog.CompiledGame
	for _, g := range allGames(t) {
		if g.Definition.ID == "chess" {
			base = g
		}
	}
	if base == nil {
		t.Fatal("no chess")
	}
	rs, ok := state.RulesetOf(base)
	if !ok {
		t.Fatal("chess has no ruleset")
	}
	st, err := state.InitialStateSeeded(base, 1)
	if err != nil {
		t.Fatal(err)
	}
	seat := state.FirstSeat(base)
	first := state.LegalSelections(base, st, seat)[0]
	for _, tc := range []struct {
		name     string
		rules    func(n *int) state.Ruleset
		wantPos  bool
		wantCall int
	}{
		{"a game that hides nothing", func(n *int) state.Ruleset { return counting{rs, n} }, true, 1},
		{"open, and the move can be taken back", func(n *int) state.Ruleset { return countingOpen{counting{rs, n}, true} }, true, 1},
		{"open, and the move rolls", func(n *int) state.Ruleset { return countingOpen{counting{rs, n}, false} }, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var n int
			g := *base
			g.Rules = tc.rules(&n)
			next, err := state.NextSelections(&g, st, seat, state.Move{first})
			if err != nil {
				t.Fatal(err)
			}
			if !next.Complete {
				t.Fatalf("a chess move is not complete: %+v", next)
			}
			if (next.Position != nil) != tc.wantPos {
				t.Errorf("position sent = %v, want %v", next.Position != nil, tc.wantPos)
			}
			if n != tc.wantCall {
				t.Errorf("Apply was called %d times for a whole move of 1 selection, want %d", n, tc.wantCall)
			}
		})
	}
}

// In every Go ruleset's game, a query for the selections made applies each
// of them once, the last one included, whatever it sends.
func TestNextSelectionsAppliesEachSelectionOncePerRuleset(t *testing.T) {
	for _, g := range allGames(t) {
		rs, ok := state.RulesetOf(g)
		if !ok {
			continue
		}
		g := g
		t.Run(g.Definition.ID, func(t *testing.T) {
			var n int
			cg := *g
			cg.Rules = counting{rs, &n}
			rng := rand.New(rand.NewSource(3))
			st, err := state.InitialStateSeeded(g, 7)
			if err != nil {
				t.Fatal(err)
			}
			seat := state.FirstSeat(g)
			var made []state.Selection
			opts := state.LegalSelections(&cg, st, seat)
			for len(made) < 40 {
				if len(opts) == 0 {
					return
				}
				made = append(made, opts[rng.Intn(len(opts))])
				n = 0
				next, err := state.NextSelections(&cg, st, seat, made)
				if err != nil {
					t.Fatal(err)
				}
				if n != len(made) {
					t.Fatalf("%d selections applied %d times", len(made), n)
				}
				if next.Complete {
					return
				}
				// Build on the position the query sent.
				if next.Position == nil {
					t.Fatal("an open move has no position")
				}
				opts = next.Options
			}
		})
	}
}
