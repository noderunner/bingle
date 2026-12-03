package botreport

import (
	"fmt"
	"slices"

	"github.com/noderunner/bingle/internal/bots"
)

// The lines a report draws (ADR 0183). They lie between the games whose bots
// behave and those whose bots do not, and where UCT needs them: under about
// ten visits a selection, its mean is noise.
const (
	// fewPlayouts is the fewest playouts a candidate that mean something.
	fewPlayouts = 10
	// steady is the agreement of seeds that needs no more playouts, and
	// settles how much more of it 4 times the playouts must bring where it is
	// short of that.
	steady, settles = 0.5, 0.2
	// manyCutOff is the share of playouts cut off, and manyCapped of random
	// games that do not end, past which they tell little.
	manyCutOff, manyCapped = 0.5, 0.1
	// shallow is the depth that is too few plies for minimax.
	shallow = 2
	// slowTactical is the time of a tactical decision, in milliseconds.
	slowTactical = 100
	// foretold is the least share of late positions at which a heuristic puts
	// the winner ahead, of at least fewForetold.
	foretold, fewForetold = 0.6, 20
	// manyBack is the share of plies after which pieces stand as they did.
	manyBack = 0.1
)

// timed are the findings that hang on a time, on what MCTS's second reached,
// or on a game that a time limit stops.
var timed = []string{"few-playouts", "unsteady", "slow-tactical", "pieces-back"}

// findings are what is out of line in r, each in a sentence.
func findings(r *Report) []Finding {
	out := []Finding{}
	say := func(code, format string, args ...any) {
		f := Finding{Code: code, Text: fmt.Sprintf(format, args...), Timed: slices.Contains(timed, code)}
		if f.Timed {
			f.Text += "; this depends on the machine"
		}
		out = append(out, f)
	}
	mctsFindings(r, say)
	minimaxFindings(r, say)
	tacticalFindings(r, say)
	if n := r.Random.Capped; share(n, r.Random.Games) > manyCapped {
		say("random-capped", "%s random games reach the cap of %d plies", inTen(n, r.Random.Games), r.Random.Cap)
	}
	if h := r.Heuristic; h != nil {
		if h.Outside > 0 {
			say("heuristic-range", "the heuristic leaves [-1, 1]: %d of %d values, from %.3g to %.3g", h.Outside, h.Values, h.Min, h.Max)
		}
		if h.Asked >= fewForetold && share(h.Foretold, h.Asked) < foretold {
			say("heuristic-blind", "the heuristic does not foretell the winner: from halfway on it puts the winner above another seat %d times in %d", h.Foretold, h.Asked)
		}
	}
	if h := r.Hidden; h != nil && h.ViewChanged+h.LegalChanged > 0 {
		say("determinize", "Determinize changes what the seat sees: its view at %d and its legal selections at %d of %s", h.ViewChanged, h.LegalChanged, plural(h.Positions, "position"))
	}
	for _, rep := range r.Repetition {
		if share(rep.Back, rep.Plies) > manyBack {
			text := fmt.Sprintf("%s's pieces come back: after %d of %d plies against itself they stood as they had within %d plies", rep.Bot, rep.Back, rep.Plies, repeatWindow)
			if rep.Guard {
				text += fmt.Sprintf(" (in a room, the game's guard would have cut %d of them)", rep.CutChosen)
			} else {
				text += " (the game has no RepetitionGuard)"
			}
			say("pieces-back", "%s", text)
		}
	}
	for _, c := range r.Repeats {
		if c.Same < c.Positions {
			say("not-reproducible", "a seed does not repeat: %s decided %d of %s otherwise the second time", c.Bot, c.Positions-c.Same, plural(c.Positions, "position"))
		}
	}
	return out
}

func mctsFindings(r *Report, say func(code, format string, args ...any)) {
	var per []float64
	cut, playouts, plies, wrong, byHeuristic := 0, 0, 0, 0, false
	for _, d := range r.MCTS {
		if !inRange(d.Win) {
			wrong++
		}
		if d.Playouts == 0 {
			continue
		}
		per = append(per, d.PerCandidate)
		cut, playouts = cut+d.CutOff, playouts+d.Playouts
		plies, byHeuristic = max(plies, d.Cap), d.ByHeuristic
	}
	if m := medianOf(per); len(per) > 0 && m < fewPlayouts {
		if r.has("Searcher") {
			say("few-playouts", "MCTS has %.1f playouts for each legal move (the rules filter them, so for a candidate it may have more)", m)
		} else {
			say("few-playouts", "MCTS has %.1f playouts for each candidate move", m)
		}
	}
	one, four := agreement(r, "mcts", 1), agreement(r, "mcts", 4)
	if a, b := medianOf(one), medianOf(four); len(one) > 0 && a < steady && b-a < settles-1e-9 {
		say("unsteady", "more playouts do not settle MCTS: %.3g of %d seeds choose the same move, and %.3g at 4 times the playouts", a*mctsSeeds, mctsSeeds, b*mctsSeeds)
	}
	if share(cut, playouts) > manyCutOff {
		how := "counted as draws"
		if byHeuristic {
			how = "valued by the heuristic"
		}
		say("cut-off", "%s playouts are cut off at %d plies and %s", inTen(cut, playouts), plies, how)
	}
	if wrong > 0 {
		say("win-rate", "MCTS's win rate leaves [0, 1] at %s", plural(wrong, "position"))
	}
}

func minimaxFindings(r *Report, say func(code, format string, args ...any)) {
	var depths []float64
	capped := 0
	wrong, alike, late := 0, 0, 0
	for _, d := range r.Minimax {
		if !inRange(d.Win) {
			wrong++
		}
		if d.Decided != bots.Searched {
			continue
		}
		if !d.Forced {
			depths = append(depths, float64(d.Whole))
			if d.Whole >= d.MaxDepth {
				capped++
			}
		}
		// An opening's ties may be its symmetry, and a forced end is no score.
		if r.Positions[d.Position].Phase == phaseNames[0] || d.Won || d.Lost || d.Moves < 2 {
			continue
		}
		late++
		if 2*d.Tied > d.Moves {
			alike++
		}
	}
	// A search that reached the depth it may go to is as deep as it was told.
	if m := medianOf(depths); len(depths) > 0 && m <= shallow && 2*capped < len(depths) {
		say("shallow", "minimax completes %s", plural(int(m), "ply"))
	}
	if alike > 0 {
		say("alike", "minimax scores moves alike: at %d of %s past the opening more than half of them tie for best", alike, plural(late, "position"))
	}
	if wrong > 0 {
		say("win-rate", "minimax's win rate leaves [0, 1] at %s", plural(wrong, "position"))
	}
}

func tacticalFindings(r *Report, say func(code, format string, args ...any)) {
	var ms, applied []float64
	ran, worst, of := 0, 0, 0
	for _, d := range r.Tactical {
		ms = append(ms, d.Millis)
		f := d.Filter
		if f == nil {
			continue
		}
		applied = append(applied, float64(f.Applied))
		if f.Unlooked > 0 {
			ran++
		}
		if f.Unlooked > worst {
			worst, of = f.Unlooked, f.Wins+f.Safe+f.Unsafe
		}
	}
	if m := medianOf(ms); m > slowTactical {
		with := ""
		if len(applied) > 0 {
			with = fmt.Sprintf(" (%.0f calls of Apply)", medianOf(applied))
		}
		say("slow-tactical", "tactical takes %.0f ms a move%s", m, with)
	}
	if ran > 0 {
		say("reply-budget", "tactical's reply budget ran out at %d of %s: %d of %d moves were kept unlooked at, at the worst", ran, plural(len(r.Tactical), "position"), worst, of)
	}
}

// agreement is the agreement of bot's seeds at each of the positions they
// searched at times the budget.
func agreement(r *Report, bot string, times int) []float64 {
	var out []float64
	for _, s := range r.Steadiness {
		if s.Bot != bot {
			continue
		}
		if i := slices.IndexFunc(s.Runs, func(x SteadyRun) bool { return x.Times == times }); i >= 0 {
			out = append(out, s.Runs[i].Agreement())
		}
	}
	return out
}

func inRange(v float64) bool { return v >= 0 && v <= 1 }

// inTen words a share of b.
func inTen(a, b int) string { return fmt.Sprintf("%.0f in 10", 10*share(a, b)) }
