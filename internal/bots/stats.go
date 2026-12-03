package bots

import (
	"context"
	"time"

	"github.com/noderunner/bingle/internal/engine/state"
)

// SearchStats is what one search did: how many playouts, how deep, what it
// threw away. A caller that wants one passes it in the context (WithStats)
// and reads it when the search returns; internal/botreport is the one that
// does. A search reads the context once, at its start, and fills the record
// when it ends: its loops keep only what they count anyway and, in MCTS, two
// integers a playout (ADR 0183).
type SearchStats struct {
	// Decided is how the selection was chosen.
	Decided Decision
	// Elapsed is the whole decision: the tactical filter and the search.
	Elapsed time.Duration
	// Filter is what the one-ply filter of tactical and MCTS found, when it
	// ran; FilterTime is the part of Elapsed it took.
	Filter     *FilterStats
	FilterTime time.Duration
	// MCTS and Minimax are the search's own, when it ran here.
	MCTS    *MCTSStats
	Minimax *MinimaxStats
}

// Decision is how a search chose its selection.
type Decision string

const (
	// Searched is a selection a search chose: the bot's own, or (SearchedInRules)
	// the one in the game's rules, of which nothing more is known here.
	Searched        Decision = "searched"
	SearchedInRules Decision = "searched in the rules"
	// OnlyMove is the only selection, or the only one the filter left; NotWorth
	// one the game said was not worth searching; WinFound one that wins at once.
	OnlyMove Decision = "only move"
	NotWorth Decision = "not worth searching"
	WinFound Decision = "a win at once"
)

// FilterStats is what the one-ply filter (classify) made of the selections it
// was given.
type FilterStats struct {
	Wins, Safe, Unsafe int
	// Unlooked is how many of Safe were kept without looking at the replies,
	// the budget for that (replyBudget) having run out.
	Unlooked int
	// Applied is how many selections and replies it applied.
	Applied int
}

// MCTSStats is what one MCTS search did.
type MCTSStats struct {
	// Candidates is how many selections the search chose between, Untried how
	// many of them it never visited, and Visits those of each it did, the most
	// visited (the one played) first.
	Candidates, Untried int
	Visits              []int
	// Playouts is how many playouts it ran, PlayoutPlies their plies together
	// and CutOff how many reached PlayoutCap plies undecided. ByHeuristic says
	// those were scored by the game's heuristic, rather than as draws.
	Playouts, PlayoutPlies, CutOff, PlayoutCap int
	ByHeuristic                                bool
	// BestLine is how deep the tree goes along its most visited selections.
	BestLine int
}

// MinimaxStats is what one minimax search did.
type MinimaxStats struct {
	// Whole is the depth of the last pass that was finished, and MaxDepth the
	// deepest it may go.
	Whole, MaxDepth int
	// Passes are its passes, in order.
	Passes []PassStats
	// Positions is how many positions it looked at in all.
	Positions int
	// Forced is set when it stopped early, having found a forced win.
	Forced bool
	// Leaf is what it scored positions by.
	Leaf LeafKind
	// Scores are the root's scores in the last whole pass.
	Scores []RootStat
}

// PassStats is one pass of minimax. Kept says it counted towards the choice: a
// pass that was cut short may not.
type PassStats struct {
	Depth, Positions int
	Whole, Kept      bool
}

// RootStat is a root selection's score. Exact is false for one searched only
// as far as showing it is no better than the best few: its score is then a
// bound above the true one. Won and Lost are a forced end.
type RootStat struct {
	Move      state.Selection
	Score     int
	Exact     bool
	Won, Lost bool
}

// LeafKind is what minimax scores a position by.
type LeafKind string

const (
	LeafHeuristic LeafKind = "the game's heuristic"
	LeafMaterial  LeafKind = "pieces on top"
	LeafConnect   LeafKind = "pieces on top and the largest group"
)

type statsKey struct{}

// WithStats returns ctx with s as the record the next search under it fills.
// One record is for one search at a time.
func WithStats(ctx context.Context, s *SearchStats) context.Context {
	return context.WithValue(ctx, statsKey{}, s)
}

// startStats is the record ctx carries, emptied, with the clock started: nil
// when there is none, for which every method below does nothing.
func startStats(ctx context.Context) *statsRun {
	s, _ := ctx.Value(statsKey{}).(*SearchStats)
	if s == nil {
		return nil
	}
	*s = SearchStats{}
	return &statsRun{s: s, start: time.Now()}
}

// statsRun is a record being filled.
type statsRun struct {
	s     *SearchStats
	start time.Time
}

// done ends the record, the selection having been decided as d.
func (r *statsRun) done(d Decision) {
	if r == nil {
		return
	}
	r.s.Decided = d
	r.s.Elapsed = time.Since(r.start)
}

// filter records what classify, which began at start, found.
func (r *statsRun) filter(c *classified, start time.Time) {
	if r == nil {
		return
	}
	r.s.FilterTime = time.Since(start)
	r.s.Filter = &FilterStats{
		Wins: len(c.wins), Safe: len(c.safe), Unsafe: len(c.unsafe), Unlooked: c.unlooked, Applied: c.applied,
	}
}

// mcts records a search that ended with the tree at root and its children
// the most visited first.
func (r *statsRun) mcts(root *mctsNode, children []*mctsNode, candidates, plies, cutOff int, byHeuristic bool, o *MCTSOptions) {
	if r == nil {
		return
	}
	m := &MCTSStats{
		Candidates: candidates, Untried: len(root.untried), Playouts: root.visits,
		PlayoutPlies: plies, CutOff: cutOff, PlayoutCap: o.MaxPlayoutPlies, ByHeuristic: byHeuristic,
	}
	for _, ch := range children {
		m.Visits = append(m.Visits, ch.visits)
	}
	for n := root; len(n.children) > 0; m.BestLine++ {
		best := n.children[0]
		for _, ch := range n.children[1:] {
			if ch.visits > best.visits {
				best = ch
			}
		}
		n = best
	}
	r.s.MCTS = m
}

// minimax starts the record of a minimax search.
func (r *statsRun) minimax(s *minimaxSearch, o *MinimaxOptions) {
	if r == nil {
		return
	}
	m := &MinimaxStats{MaxDepth: o.MaxDepth, Leaf: LeafMaterial}
	switch {
	case s.useHeur:
		m.Leaf = LeafHeuristic
	case len(s.connect) > 0 && s.opp != "":
		m.Leaf = LeafConnect
	}
	r.s.Minimax = m
}

// pass records a pass of minimax that ended with nodes positions looked at
// since the search began; cur are the root's scores in it.
func (r *statsRun) pass(depth, nodes int, whole, kept bool, cur []rootScore) {
	if r == nil {
		return
	}
	m := r.s.Minimax
	m.Passes = append(m.Passes, PassStats{Depth: depth, Positions: nodes - m.Positions, Whole: whole, Kept: kept})
	m.Positions = nodes
	if !whole {
		return
	}
	m.Whole = depth
	m.Scores = m.Scores[:0]
	for _, c := range cur {
		m.Scores = append(m.Scores, RootStat{Move: c.mv, Score: c.score, Exact: c.exact, Won: c.score >= minimaxHalf, Lost: c.score <= -minimaxHalf})
	}
}

// forced records that minimax stopped at a forced win.
func (r *statsRun) forced() {
	if r != nil {
		r.s.Minimax.Forced = true
	}
}
