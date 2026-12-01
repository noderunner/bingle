package wasmrules_test

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/noderunner/bingle/internal/engine/wasmrules"
	"github.com/noderunner/bingle/internal/engine/wasmrules/guest"
	"github.com/noderunner/bingle/tests/testdata/draughts"
)

// draughtsRules are the draughts test pack's rules and the game they were
// made for.
func draughtsRules(t *testing.T) (guest.Rules, *guest.Game) {
	t.Helper()
	var g *guest.Game
	captured := func(game *guest.Game) (guest.Rules, error) { g = game; return draughts.New(game) }
	if _, err := wasmrules.Native(captured).Start(nativeGames(t)[draughts.ID], 1); err != nil {
		t.Fatal(err)
	}
	rules, err := draughts.New(g)
	if err != nil {
		t.Fatal(err)
	}
	return rules, g
}

// searchedReplies searches positions of seeded draughts games with MCTS and
// writes down what each search answered.
func searchedReplies(t *testing.T, rules guest.Rules, g *guest.Game) string {
	t.Helper()
	colors := map[int]string{1: "black", 2: "white"}
	var out []string
	for seed := uint64(1); seed <= 3; seed++ {
		steps := playOut(t, nativeGames(t)[draughts.ID], seed, int64(seed), 24)
		for _, at := range []int{0, 8, 16} {
			if at >= len(steps) {
				continue
			}
			var pos *guest.Position
			if err := json.Unmarshal([]byte(steps[at].Position), &pos); err != nil {
				t.Fatal(err)
			}
			seat := rules.ImpulseSeat(pos)
			if seat == 0 {
				continue
			}
			reply, err := guest.Search(rules, colors, len(g.Board.Positions), pos, seat, guest.BotRequest{Level: guest.LevelMCTS, Iterations: 60, Seed: seed})
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%s-%s %.4f", reply.Selection.From, reply.Selection.To, reply.WinRate))
		}
	}
	return strings.Join(out, ", ")
}

// unweighedReplies are what the search inside a module answered on draughts
// before there were weights.
const unweighedReplies = "a3-b4 0.7396, d4-f6 0.5000, f2-h4 0.5000, g3-h4 0.7273, f4-d6 0.5000, b6-a5 0.7500, a3-b4 0.6250, c1-b2 0.6154, e3-c5 0.5000"

// The search inside a module plays a game without weights as it did before
// there were weights (#482), over Rules and over a State alike: these are
// what it answered then.
func TestTheSearchInsideTheModuleWithoutWeightsAnswersAsBefore(t *testing.T) {
	arrays, g := draughtsRules(t)
	for name, rules := range map[string]guest.Rules{"state": arrays, "rules": rulesOnly{arrays, arrays.(guest.Heuristic)}} {
		if got := searchedReplies(t, rules, g); got != unweighedReplies {
			t.Errorf("%s: %q, want %q", name, got, unweighedReplies)
		}
	}
}

// weighedState is a State with weights.
type weighedState struct {
	guest.State
	weigh func([]guest.Selection) []float64
}

func (s weighedState) Play(sel guest.Selection) (guest.State, error) {
	next, err := s.State.Play(sel)
	if err != nil {
		return nil, err
	}
	return weighedState{next, s.weigh}, nil
}

func (s weighedState) Weigh(sels []guest.Selection) []float64 { return s.weigh(sels) }

// weighedStates are rules whose States have weights.
type weighedStates struct {
	guest.Rules
	weigh func([]guest.Selection) []float64
}

func (r weighedStates) State(pos *guest.Position) (guest.State, error) {
	st, err := r.Rules.(guest.Searchable).State(pos)
	if err != nil {
		return nil, err
	}
	return weighedState{st, r.weigh}, nil
}

// weighedRules are rules, their heuristic and weights, with no State.
type weighedRules struct {
	rulesOnly
	weigh func([]guest.Selection) []float64
}

func (r weighedRules) Weigh(_ *guest.Position, _ int, sels []guest.Selection) []float64 {
	return r.weigh(sels)
}

// both are the rules of draughts weighed by weigh, through a State and
// through Rules.
func both(rules guest.Rules, weigh func([]guest.Selection) []float64) map[string]guest.Rules {
	return map[string]guest.Rules{
		"state": weighedStates{rules, weigh},
		"rules": weighedRules{rulesOnly{rules, rules.(guest.Heuristic)}, weigh},
	}
}

// Weights that are not one finite number above 0 for each selection are no
// preference to the search inside a module either.
func TestTheSearchInsideTheModuleTakesWeightsThatAreNotWeightsAsNone(t *testing.T) {
	arrays, g := draughtsRules(t)
	filled := func(n int, x float64) []float64 {
		out := make([]float64, n)
		for i := range out {
			out[i] = 1
		}
		out[n/2] = x
		return out
	}
	for name, weigh := range map[string]func([]guest.Selection) []float64{
		"none":         func([]guest.Selection) []float64 { return nil },
		"too few":      func(s []guest.Selection) []float64 { return filled(len(s), 1)[1:] },
		"zero":         func(s []guest.Selection) []float64 { return filled(len(s), 0) },
		"not a number": func(s []guest.Selection) []float64 { return filled(len(s), math.NaN()) },
		"infinite":     func(s []guest.Selection) []float64 { return filled(len(s), math.Inf(1)) },
	} {
		for path, rules := range both(arrays, weigh) {
			if got := searchedReplies(t, rules, g); got != unweighedReplies {
				t.Errorf("%s through %s: %q, want %q", name, path, got, unweighedReplies)
			}
		}
	}
}

// The tree inside a module tries the heaviest selection first, and weights
// change what the search answers.
func TestTheSearchInsideTheModuleTriesTheHeaviestFirst(t *testing.T) {
	arrays, g := draughtsRules(t)
	colors := map[int]string{1: "black", 2: "white"}
	first := playOut(t, nativeGames(t)[draughts.ID], 1, 1, 1)[0]
	var pos *guest.Position
	if err := json.Unmarshal([]byte(first.Position), &pos); err != nil {
		t.Fatal(err)
	}
	seat := arrays.ImpulseSeat(pos)
	var heaviest guest.Selection
	weigh := func(sels []guest.Selection) []float64 {
		// The last selection of the first list weighed (the root's) is the
		// heaviest.
		if heaviest.From == "" {
			heaviest = sels[len(sels)-1]
		}
		out := make([]float64, len(sels))
		for i := range out {
			out[i] = float64(i + 1)
		}
		return out
	}
	for path, rules := range both(arrays, weigh) {
		heaviest = guest.Selection{}
		reply, err := guest.Search(rules, colors, len(g.Board.Positions), pos, seat, guest.BotRequest{Level: guest.LevelMCTS, Iterations: 1, Seed: 1})
		if err != nil {
			t.Fatal(err)
		}
		if reply.Selection.From != heaviest.From || reply.Selection.To != heaviest.To {
			t.Errorf("through %s: %+v, want the heaviest, %+v", path, reply.Selection, heaviest)
		}
		if got := searchedReplies(t, rules, g); got == unweighedReplies {
			t.Errorf("through %s: the weights changed nothing", path)
		}
	}
}
