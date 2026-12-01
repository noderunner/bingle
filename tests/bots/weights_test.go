package bots_test

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/games/chess"
	"github.com/noderunner/bingle/internal/games/classics"
	"github.com/noderunner/bingle/internal/games/fist"
	"github.com/noderunner/bingle/internal/games/meridians"
	"github.com/noderunner/bingle/internal/games/tak"
	"github.com/noderunner/bingle/internal/games/tumbleweed"
)

// weighCatalog holds the games the weights' tests play.
func weighCatalog(t testing.TB) *catalog.Catalog {
	t.Helper()
	cat := catalog.NewCatalog()
	mods := append([]catalog.Module{chess.Module(), fist.Module(), meridians.Module(), tak.Module(), tumbleweed.Module()}, classics.Modules()...)
	for _, m := range mods {
		if err := cat.RegisterModule(m); err != nil {
			t.Fatal(err)
		}
	}
	return cat
}

// mctsGame plays plies selections of g from its start, every seat by a seeded
// MCTS bot with opts, and returns them as written.
func mctsGame(t testing.TB, g *catalog.CompiledGame, opts bots.MCTSOptions, plies int) string {
	t.Helper()
	st, err := state.InitialStateSeeded(g, 1)
	if err != nil {
		t.Fatal(err)
	}
	seat := state.StartSeat(g, st)
	b := bots.NewMCTS(opts)
	var out []string
	for range plies {
		legal := state.LegalSelections(g, st, seat)
		if len(legal) == 0 {
			break
		}
		mv, err := b.Choose(context.Background(), g, st, seat, legal)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, state.FormatMove(g, mv))
		res, err := state.Apply(g, st, seat, mv)
		if err != nil {
			t.Fatal(err)
		}
		if res.GameEnded {
			break
		}
		st, seat = res.NewState, res.NextImpulseSeat
	}
	return strings.Join(out, " ")
}

// meridiansBefore is how a seeded search played Meridians before weights.
const meridiansBefore = "e9 j6 e6 j3 c8 f3 d8 c6 a13 b11 b12 b6"

// A game without weights, or a search told to leave them out, plays move for
// move as MCTS did before there were weights (#482): these are the games a
// seeded search played then.
func TestMCTSWithoutWeightsPlaysAsBefore(t *testing.T) {
	cat := weighCatalog(t)
	want := map[string]string{
		"chess":        "e2-e3 h7-h5 f2-f4 g7-g5 Ng1-e2 a7-a6 c2-c4 Ng8-h6 Ne2-g3 g5-g4 Qd1-c2 b7-b6",
		"fist":         "a4-a5xa6 b7-a6 b1^d3^f5x g8^g6x^e4x b2^b4 f1-f2 b4^b2^d2x g1^g3x a1-c3 f2-f3 d2-c2 h2^h4^f2",
		"hex-7":        "a4 c1 f6 e7 f3 c6 d6 b5 d5 g4 b1 g1",
		"meridians":    meridiansBefore,
		"tak-5x5":      "c4 b2 c2 Se3 Ce2 d3 c2- d3- Sb5 c2 a5 c4>",
		"tumbleweed-6": "d9=1 i4=1 e8=1 a9=1 c8=1 f4=1 e8=2 c10=1 e9=1 a10=2 c11=1 d4=2",
	}
	for id, w := range want {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			g, ok := cat.Get(id)
			if !ok {
				t.Fatalf("%s is not registered", id)
			}
			opts := bots.MCTSOptions{MaxIterations: 40, MaxPlayoutPlies: 30, Seed: 7}
			if id == "chess" {
				// Chess weighs its moves: without them it plays as it did.
				opts.Unweighed = bots.WeighPlayouts | bots.WeighTree
			}
			if got := mctsGame(t, g, opts, 12); got != w {
				t.Errorf("%q, want %q", got, w)
			}
		})
	}
}

// badWeights are Meridians with weights that are no weights at all.
type badWeights struct {
	*meridians.Ruleset
	weigh func(n int) []float64
}

func (b badWeights) Weigh(_ *catalog.CompiledGame, _ *state.BoardState, _ int, sels []state.Selection) []float64 {
	return b.weigh(len(sels))
}

// filled is n weights of 1 with x in the middle.
func filled(n int, x float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = 1
	}
	out[n/2] = x
	return out
}

// Weights that are not one finite number above 0 for each selection are no
// preference: the game is searched as though it had none.
func TestMCTSTakesWeightsThatAreNotWeightsAsNone(t *testing.T) {
	for name, weigh := range map[string]func(int) []float64{
		"none":         func(int) []float64 { return nil },
		"too few":      func(n int) []float64 { return filled(n, 1)[1:] },
		"too many":     func(n int) []float64 { return append(filled(n, 1), 1) },
		"zero":         func(n int) []float64 { return filled(n, 0) },
		"negative":     func(n int) []float64 { return filled(n, -2) },
		"not a number": func(n int) []float64 { return filled(n, math.NaN()) },
		"infinite":     func(n int) []float64 { return filled(n, math.Inf(1)) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := meridians.Module()
			m.Rules = badWeights{meridians.New(), weigh}
			cat := catalog.NewCatalog()
			if err := cat.RegisterModule(m); err != nil {
				t.Fatal(err)
			}
			g, _ := cat.Get("meridians")
			if got := mctsGame(t, g, bots.MCTSOptions{MaxIterations: 40, MaxPlayoutPlies: 30, Seed: 7}, 12); got != meridiansBefore {
				t.Errorf("%q, want %q", got, meridiansBefore)
			}
		})
	}
}

// The tree tries the heaviest move first: after one playout, the move it
// chooses is the pawn's capture of the queen, which Chess weighs most.
func TestMCTSTriesTheHeaviestMoveFirst(t *testing.T) {
	g, _ := weighCatalog(t).Get("chess")
	st, seat := state.NewBoardState(), 1
	for at, o := range map[board.PositionID]state.Occupant{
		"e1": {Piece: "king", Color: "white"}, "e4": {Piece: "pawn", Color: "white"},
		"e8": {Piece: "king", Color: "black"}, "d5": {Piece: "queen", Color: "black"},
	} {
		st.Set(at, o)
	}
	st.SetExt(&chess.Data{Turn: 1, Fullmove: 1})
	for seed := int64(1); seed <= 5; seed++ {
		b := bots.NewMCTS(bots.MCTSOptions{MaxIterations: 1, Seed: seed})
		mv, err := b.Choose(context.Background(), g, st, seat, state.LegalSelections(g, st, seat))
		if err != nil {
			t.Fatal(err)
		}
		if got := state.FormatMove(g, mv); got != "e4xd5" {
			t.Errorf("seed %d: %s, want e4xd5", seed, got)
		}
	}
}
