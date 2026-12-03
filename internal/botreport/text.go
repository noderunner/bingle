package botreport

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/noderunner/bingle/internal/bots"
)

// Text writes r for a person to read: the numbers, and under them what is out
// of line.
func (r *Report) Text(w io.Writer) error {
	if err := r.Numbers(w); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("\nOut of line\n")
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "  - %s\n", f.Text)
	}
	if len(r.Findings) == 0 {
		b.WriteString("  nothing\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// Numbers writes r's numbers for a person to read, without its findings.
func (r *Report) Numbers(w io.Writer) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	// A write that fails shows in the flush.
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(tw, format+"\n", args...) }
	row := func(cells ...any) {
		s := make([]string, len(cells))
		for i, c := range cells {
			s[i] = fmt.Sprint(c)
		}
		p("  %s", strings.Join(s, "\t"))
	}

	p("%s (%s %s), seed %d", r.Title, r.Game, r.Version, r.Seed)
	on := []string{"bingle " + r.Engine, r.Host.Go, r.Host.CPU, plural(r.Host.CPUs, "CPU"), plural(r.Host.Workers, "worker")}
	p("%s, %.0f seconds", strings.Join(slices.DeleteFunc(on, func(s string) bool { return s == "" }), ", "), r.Seconds)
	if h := r.Host; h.Searches > 0 {
		p("Something else was searching at %d of the bots' %d searches", h.Beside, h.Searches)
	}
	hooks := "none"
	if len(r.Hooks) > 0 {
		hooks = strings.Join(r.Hooks, ", ")
	}
	p("Hooks: %s", hooks)
	if r.Settings != nil {
		own, err := json.Marshal(r.Settings)
		if err != nil {
			return err
		}
		p("The game's own settings: %s", own)
	}
	for _, l := range r.LeftOut {
		p("Not measured, the rules searching for themselves: %s", l)
	}

	p("\nRandom games: %d, %d–%d plies (median %d); %d reached %d plies, %d ended with no winner", r.Random.Games,
		r.Random.Shortest, r.Random.Longest, r.Random.Median, r.Random.Capped, r.Random.Cap, r.Random.NoWinner)
	for _, reason := range sortedKeys(r.Random.Endings) {
		row(fmt.Sprintf("%d: %s", r.Random.Endings[reason], reason))
	}

	p("\nMoves by phase: least–most (median)")
	row("phase", "positions", "legal", "guided", "guide kept all", "guide kept none", "not worth searching")
	for _, f := range r.Phases {
		guided, all, none, not := "-", "-", "-", fmt.Sprint(f.NotWorth)
		if f.Guided != nil {
			guided, all, none = f.Guided.String(), fmt.Sprintf("%d of %d", f.GuideAll, f.Asked), fmt.Sprintf("%d of %d", f.GuideNone, f.Asked)
		}
		if r.has("Searcher") {
			not = "-"
		}
		row(f.Phase, f.Positions, f.Legal, guided, all, none, not)
	}

	p("\nOne call of the rules")
	row("call", "calls", "µs", "allocations")
	for _, c := range r.Calls {
		allocs := "-"
		if c.Allocs != nil {
			allocs = fmt.Sprintf("%.0f", *c.Allocs)
		}
		row(c.Name, c.Calls, fmt.Sprintf("%.1f", c.Micros), allocs)
	}

	p("\nPositions")
	row("position", "game", "phase", "ply", "seat", "legal", "guided")
	for i, x := range r.Positions {
		row(i+1, x.Game, x.Phase, x.Ply, x.Seat, x.Legal, x.Guided)
	}

	p("\nTactical")
	row("position", "ms", "decided", "winning", "safe", "unsafe", "unlooked at", "Apply calls")
	for _, d := range r.Tactical {
		f := d.Filter
		if f == nil {
			row(d.Position+1, ms(d.Millis), d.Decided, "-", "-", "-", "-", "-")
			continue
		}
		row(d.Position+1, ms(d.Millis), d.Decided, f.Wins, f.Safe, f.Unsafe, f.Unlooked, f.Applied)
	}

	p("\nMCTS")
	row("position", "ms", "filter ms", "decided", "candidates", "playouts", "a candidate", "visits", "once", "never", "win rate", "best line", "plies", "cut off")
	for _, d := range r.MCTS {
		if d.Playouts == 0 {
			row(d.Position+1, ms(d.Millis), ms(d.FilterMillis), d.Decided, "-", "-", "-", "-", "-", "-", "-", "-", "-", "-")
			continue
		}
		filter, once, never, line, plies, cut := "-", "-", "-", "-", "-", "-"
		if d.Decided != bots.SearchedInRules {
			filter = ms(d.FilterMillis)
			once, never, line = fmt.Sprint(d.Once), fmt.Sprint(d.Never), fmt.Sprint(d.BestLine)
			plies = fmt.Sprintf("%.0f", d.MeanPlies)
			cut = fmt.Sprintf("%.0f%% at %d", 100*share(d.CutOff, d.Playouts), d.Cap)
		}
		row(d.Position+1, ms(d.Millis), filter, d.Decided, d.Candidates, d.Playouts, fmt.Sprintf("%.1f", d.PerCandidate),
			strings.Trim(fmt.Sprint(d.Visits), "[]"), once, never, fmt.Sprintf("%.2f", d.Win), line, plies, cut)
	}

	p("\nMinimax")
	row("position", "ms", "decided", "depth", "positions", "in a pass cut short", "thrown away", "win rate", "tie for best", "scores", "scored by")
	for _, d := range r.Minimax {
		if d.Decided != bots.Searched {
			row(d.Position+1, ms(d.Millis), d.Decided, "-", d.Positions, "-", "-", fmt.Sprintf("%.2f", d.Win))
			continue
		}
		depth := fmt.Sprintf("%d of %d", d.Whole, d.MaxDepth)
		if d.Forced {
			depth += ", a forced win"
		}
		tied := fmt.Sprintf("%d of %d", d.Tied, d.Moves)
		if d.TiedAtMost > d.Tied {
			tied = fmt.Sprintf("%d to %d of %d", d.Tied, d.TiedAtMost, d.Moves)
		}
		if d.Scored {
			tied += fmt.Sprintf(" at depth %d", d.ScoredDepth)
		}
		row(d.Position+1, ms(d.Millis), d.Decided, depth, d.Positions, d.CutShort, d.ThrownAway, fmt.Sprintf("%.2f", d.Win), tied, d.Levels, d.Leaf)
	}

	p("\nSteadiness: how many seeds chose the same move")
	row("bot", "position", "times", "playouts or positions", "seeds", "same", "different moves")
	for _, s := range r.Steadiness {
		for _, x := range s.Runs {
			row(s.Bot, s.Position+1, fmt.Sprintf("%d×", x.Times), x.Budget, x.Seeds, x.Same, x.Choices)
		}
	}

	if h := r.Heuristic; h != nil {
		p("\nThe heuristic: %s from %.3f to %.3f, %d outside [-1, 1]", plural(h.Values, "value"), h.Min, h.Max, h.Outside)
		row(fmt.Sprintf("highest for the winner at %d of %d finished games", h.ForWinner, h.Finished))
		if h.Pairs > 0 {
			row(fmt.Sprintf("one seat's value the opposite of the other's at %d of %s", h.Opposite, plural(h.Pairs, "position")))
		}
		if h.Asked > 0 {
			row(fmt.Sprintf("from halfway on, higher for the winner than for another seat %d of %d times", h.Foretold, h.Asked))
		}
	}
	if h := r.Hidden; h != nil {
		p("\nHidden information: at %s Determinize changed the seat's view at %d and its legal moves at %d, and gave different worlds at %d",
			plural(h.Positions, "position"), h.ViewChanged, h.LegalChanged, h.Differ)
	}

	p("\nRepetition: a game of each bot against itself at a tenth of its budget, with no guard, as in a batch")
	row("bot", "budget", "plies", "pieces came back", "guard would have cut")
	for _, x := range r.Repetition {
		budget, guard := "-", "the game has none"
		if x.Budget > 0 {
			budget = fmt.Sprint(x.Budget)
		}
		if x.Guard {
			guard = fmt.Sprintf("%d of the moves made, %d of %d offered", x.CutChosen, x.CutListed, x.Listed)
		}
		row(x.Bot, budget, x.Plies, x.Back, guard)
	}

	p("\nReproducibility: the same seed and budget decided alike")
	for _, c := range r.Repeats {
		row(c.Bot, fmt.Sprintf("%d of %d", c.Same, c.Positions))
	}
	return tw.Flush()
}

func ms(v float64) string { return fmt.Sprintf("%.1f", v) }

func sortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
