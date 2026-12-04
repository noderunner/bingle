package chess_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/noderunner/bingle/internal/batch"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/games/chess"
	"github.com/noderunner/bingle/internal/tune"

	// Registers Chess's study, as a binary does.
	_ "github.com/noderunner/bingle/internal/games/all"
)

func chessCatalog(t testing.TB) *catalog.Catalog {
	t.Helper()
	cat := catalog.NewCatalog()
	if err := cat.RegisterModule(chess.Module()); err != nil {
		t.Fatal(err)
	}
	return cat
}

// movesOf plays one short seeded game of base, minimax against MCTS, and
// returns its moves.
func movesOf(t *testing.T, cat *catalog.Catalog, base string, white, black batch.Tuning) []string {
	t.Helper()
	spec := batch.Spec{
		Base: base, Games: 1, Seed: 5, MaxPlies: 12, EventGames: 1, Workers: 1,
		Players: []batch.Player{
			{Bot: "minimax", MinimaxNodes: 300, Tuning: white},
			{Bot: "mcts", MCTSIterations: 30, MCTSPlayoutPlies: 20, Tuning: black},
		},
	}
	var mu sync.Mutex
	var moves []string
	if err := batch.Run(context.Background(), cat, spec, func(r batch.Record) {
		mu.Lock()
		defer mu.Unlock()
		for _, ev := range r.Events {
			moves = append(moves, ev.Move)
		}
	}, nil); err != nil {
		t.Fatal(err)
	}
	return moves
}

func digest(moves []string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(moves, " "))))[:16]
}

// The shipped game plays move for move as it did before a tuning could reach
// its rules: a seat without a tuning searches the catalog's game.
func TestChess_TheShippedGamePlaysAsBefore(t *testing.T) {
	cat := chessCatalog(t)
	for base, want := range map[string]string{
		"chess":            "70bac24c0a1beda3",
		"chess-960":        "cec354b3a310b0c7",
		"chess-crazyhouse": "3116b140cb9521d5",
	} {
		moves := movesOf(t, cat, base, nil, nil)
		if got := digest(moves); got != want {
			t.Errorf("%s played %s (%s), want %s", base, got, strings.Join(moves, " "), want)
		}
	}
}

// A tuning that a seat's bot could not miss: minimax's White values a knight
// above a queen, and MCTS's Black a rook at a pawn and its captures at nothing.
var (
	whiteNumbers = batch.Tuning{"knight": 9, "queen": 1, "pawn_advance": 0.5}
	blackNumbers = batch.Tuning{"rook": 1, "capture_weight": 0, "promote_weight": 0}
)

// Each seat's bot searches by its own numbers: White's tuning changes how
// White plays, Black's how Black plays, at one table, and a seed repeats
// (#481). Without a batch.Tuner, a tuning reaches only the guide at the root,
// and Chess has none.
func TestChess_EachSeatSearchesByItsOwnNumbers(t *testing.T) {
	cat := chessCatalog(t)
	shipped := movesOf(t, cat, "chess", nil, nil)
	white := movesOf(t, cat, "chess", whiteNumbers, nil)
	both := movesOf(t, cat, "chess", whiteNumbers, blackNumbers)
	if slices.Equal(white, shipped) {
		t.Errorf("White's tuning changed nothing: %v", white)
	}
	if slices.Equal(both, white) {
		t.Errorf("Black's tuning changed nothing: %v", both)
	}
	if again := movesOf(t, cat, "chess", whiteNumbers, blackNumbers); !slices.Equal(again, both) {
		t.Errorf("a seed did not repeat:\n%v\n%v", both, again)
	}
}

// A tuned game values a position by its numbers and leaves the catalog's game
// as it was: the tuning is the seat's, never the game's.
func TestChess_ATunedGameIsACopy(t *testing.T) {
	g := game(t)
	st, seat := fen(t, "4k3/8/8/8/8/8/8/Q3K3 w - -") // White a queen up
	before, _ := state.HeuristicValue(g, st, seat)
	tuned, err := chess.Study{}.Tuned(g, batch.Tuning{"queen": 1})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := state.HeuristicValue(tuned, st, seat)
	if math.Abs(got-before/9) > 1e-9 {
		t.Errorf("a queen worth a pawn values White at %v, want %v", got, before/9)
	}
	if after, _ := state.HeuristicValue(g, st, seat); after != before {
		t.Errorf("the catalog's game now values White at %v, was %v", after, before)
	}
	if tuned.Definition != g.Definition {
		t.Error("the tuned game is another game")
	}
}

// What a tuning cannot be, a batch refuses before it plays: a knob Chess does
// not have, a number below 0, and a variant that keeps its own numbers.
func TestChess_ATuningItCannotTake(t *testing.T) {
	cat := chessCatalog(t)
	for name, c := range map[string]struct {
		base string
		t    batch.Tuning
	}{
		"an unknown knob":   {"chess", batch.Tuning{"king": 100}},
		"a negative queen":  {"chess", batch.Tuning{"queen": -9}},
		"crazyhouse":        {"chess-crazyhouse", batch.Tuning{"queen": 8}},
		"the final harvest": {"chess-harvest", batch.Tuning{"queen": 8}},
	} {
		s := batch.Spec{Base: c.base, Games: 1, Players: []batch.Player{{Bot: "random", Tuning: c.t}, {Bot: "random"}}}
		if err := s.Validate(cat); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	s := batch.Spec{Base: "chess-960", Games: 1, Players: []batch.Player{{Bot: "random", Tuning: batch.Tuning{"queen": 8}}, {Bot: "random"}}}
	if err := s.Validate(cat); err != nil {
		t.Errorf("Chess960 refused a tuning: %v", err)
	}
}

// The shipped tuning is every knob at the numbers standard chess plays by.
func TestChess_TheShippedTuningIsEveryKnob(t *testing.T) {
	st := chess.Study{}
	shipped := st.Shipped("")
	for _, k := range st.Knobs() {
		v, ok := shipped[k.Name]
		if !ok || v < k.Min || v > k.Max || k.Step <= 0 {
			t.Errorf("knob %+v ships %v (%v)", k, v, ok)
		}
	}
}

// A short tuning search runs on Chess with minimax, head to head against the
// shipped numbers, in seconds (#481). Its games are cut off before anybody
// can win, so every one is a draw, and a draw scores half.
func TestChess_AShortTuningSearch(t *testing.T) {
	cat := chessCatalog(t)
	res, err := tune.Run(context.Background(), cat, tune.Config{
		Base: "chess", Player: batch.Player{Bot: "minimax", MinimaxNodes: 60},
		Knobs:       []string{"knight", "bishop", "rook", "queen", "pawn_advance"},
		Generations: 2, Population: 2, GamesPerEval: 2, ConfirmGames: 2, ValidateGames: 4,
		MaxPlies: 6, Seed: 3, Workers: 2,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Steps) != 2 || res.Validation == nil || res.Validation.Shipped != nil {
		t.Fatalf("result = %+v", res)
	}
	if v := res.Validation.Tuned; v.Games != 4 || v.Draws != 4 || v.Rate != 0.5 {
		t.Errorf("validation = %+v, want 4 games drawn for a score of half", v)
	}
	steps := map[string]float64{}
	for _, k := range (chess.Study{}).Knobs() {
		steps[k.Name] = k.Step
	}
	for _, s := range res.Steps {
		if s.BestEval.Games != 2 {
			t.Errorf("generation %d: the best mutation played %d games", s.Generation, s.BestEval.Games)
		}
		for k, v := range s.Best {
			step, ok := steps[k]
			if !ok {
				t.Errorf("a knob the study does not have: %s", k)
				continue
			}
			if r := v / step; math.Abs(r-math.Round(r)) > 1e-6 {
				t.Errorf("%s = %v is not on its step of %v", k, v, step)
			}
		}
	}
}
