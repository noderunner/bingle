package botreport

import (
	"slices"
	"strings"
	"testing"

	"github.com/noderunner/bingle/internal/bots"
)

// Each line a report draws is said past it and not at a sound number.
func TestWhatIsOutOfLineIsSaid(t *testing.T) {
	sound := func() *Report {
		r := &Report{
			Positions: []Position{{Phase: "opening"}, {Phase: "1/2"}},
			Random:    RandomGames{Games: 20, Cap: 1000, Capped: 2},
			Tactical:  []TacticalDecision{{Millis: 100, Filter: &bots.FilterStats{Safe: 5, Applied: 20}}},
			Heuristic: &Heuristic{Min: -1, Max: 1, Asked: 100, Foretold: 60},
			Hidden:    &Hidden{Positions: 80, Differ: 80},
			Steadiness: []Steadiness{{Bot: "mcts", Position: 1, Runs: []SteadyRun{
				{Times: 1, Seeds: 6, Same: 2}, {Times: 4, Seeds: 6, Same: 4},
			}}},
			Repetition: []Repetition{{Bot: "minimax", Plies: 100, Back: 10}},
			Repeats:    []ReproducibleCheck{{Bot: "mcts", Positions: 2, Same: 2}},
		}
		for p := range r.Positions {
			r.MCTS = append(r.MCTS, MCTSDecision{Position: p, Playouts: 100, PerCandidate: 10, CutOff: 50, Win: 1})
			r.Minimax = append(r.Minimax, MinimaxDecision{Position: p, Decided: bots.Searched, Whole: 3, MaxDepth: 6, Moves: 10, Tied: 5})
		}
		return r
	}
	said := func(r *Report) (out []string) {
		for _, f := range findings(r) {
			out = append(out, f.Code)
		}
		return out
	}
	if got := said(sound()); len(got) > 0 {
		t.Errorf("a sound report says %v", got)
	}
	for _, c := range []struct {
		code  string
		fault func(r *Report)
	}{
		{"few-playouts", func(r *Report) { r.MCTS[0].PerCandidate = 1 }},
		{"unsteady", func(r *Report) { r.Steadiness[0].Runs[1].Same = 3 }},
		{"cut-off", func(r *Report) { r.MCTS[1].CutOff = 90 }},
		{"win-rate", func(r *Report) { r.MCTS[1].Win = 1.5 }},
		{"win-rate", func(r *Report) { r.Minimax[1].Win = -1 }},
		{"shallow", func(r *Report) { r.Minimax[0].Whole, r.Minimax[1].Whole = 2, 2 }},
		{"alike", func(r *Report) { r.Minimax[1].Tied = 6 }},
		{"slow-tactical", func(r *Report) { r.Tactical[0].Millis = 101 }},
		{"reply-budget", func(r *Report) { r.Tactical[0].Filter.Unlooked = 1 }},
		{"random-capped", func(r *Report) { r.Random.Capped = 3 }},
		{"heuristic-range", func(r *Report) { r.Heuristic.Outside = 1 }},
		{"heuristic-blind", func(r *Report) { r.Heuristic.Foretold = 59 }},
		{"determinize", func(r *Report) { r.Hidden.LegalChanged = 1 }},
		{"pieces-back", func(r *Report) { r.Repetition[0].Back = 11 }},
		{"not-reproducible", func(r *Report) { r.Repeats[0].Same = 1 }},
	} {
		r := sound()
		c.fault(r)
		if got := said(r); !slices.Equal(got, []string{c.code}) {
			t.Errorf("%s: the report says %v", c.code, got)
			continue
		}
		f := findings(r)[0]
		if f.Timed != slices.Contains(timed, c.code) || f.Timed != strings.HasSuffix(f.Text, "depends on the machine") {
			t.Errorf("%s: %+v", c.code, f)
		}
	}
	// What is not a fault: an opening's ties, a forced end, a depth it was told.
	for name, fault := range map[string]func(r *Report){
		"the opening": func(r *Report) { r.Minimax[0].Tied = 10 },
		"a forced win": func(r *Report) {
			r.Minimax[1].Tied, r.Minimax[1].Won = 10, true
		},
		"its depth": func(r *Report) {
			for i := range r.Minimax {
				r.Minimax[i].Whole, r.Minimax[i].MaxDepth = 2, 2
			}
		},
	} {
		r := sound()
		fault(r)
		if got := said(r); len(got) > 0 {
			t.Errorf("%s: the report says %v", name, got)
		}
	}
}
