// Package botreport says what each built-in bot's search does in one game: the
// look before a batch, to say what is worth a batch (issue #484, ADR 0183). It
// plays a few seeded games through the game's guide, runs each bot on a few
// positions of them, and writes down what the searches did, with a sentence
// for each number that is out of line. It names no game, and plays no match.
package botreport

import (
	"fmt"
	"math"
	"strings"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/dsl"
)

// Report is what the bots' searches did in a game. Times depend on the
// machine (Host) and on what else it was doing; the counts beside them do not,
// but for what a search bounded by time reached.
type Report struct {
	Game    string `json:"game"`
	Title   string `json:"title"`
	Version string `json:"version"`
	Engine  string `json:"engine"`
	Seed    int64  `json:"seed"`
	Host    Host   `json:"host"`
	// Hooks are the optional parts of a search the game has (state.Heuristic
	// and the like), and Settings how it says the bots should search it.
	Hooks    []string     `json:"hooks"`
	Settings *dsl.BotsDef `json:"settings,omitempty"`
	// LeftOut is what could not be measured, the game being searched inside its
	// own rules (state.Searcher).
	LeftOut []string `json:"left_out,omitempty"`

	Random RandomGames `json:"random_games"`
	Phases []Phase     `json:"phases"`
	Calls  []Call      `json:"calls"`
	// Positions are those the bots were run on; a decision names one by its
	// index.
	Positions  []Position          `json:"positions"`
	Tactical   []TacticalDecision  `json:"tactical"`
	MCTS       []MCTSDecision      `json:"mcts"`
	Minimax    []MinimaxDecision   `json:"minimax"`
	Steadiness []Steadiness        `json:"steadiness"`
	Heuristic  *Heuristic          `json:"heuristic,omitempty"`
	Hidden     *Hidden             `json:"hidden,omitempty"`
	Repetition []Repetition        `json:"repetition"`
	Repeats    []ReproducibleCheck `json:"reproducible"`

	Findings []Finding `json:"findings"`
	// Seconds is how long the report took to make.
	Seconds float64 `json:"seconds"`
}

// Host is what a report ran on. A server does not say its processor and its
// Go (Options.Shared).
type Host struct {
	CPU string `json:"cpu,omitempty"`
	Go  string `json:"go,omitempty"`
	// CPUs is how many the program could use, and Workers how many searches ran
	// at once.
	CPUs    int `json:"cpus"`
	Workers int `json:"workers"`
	// Searches is how many of the bots' searches a server counted, and Beside
	// at how many of them something else was searching there.
	Searches int `json:"searches,omitempty"`
	Beside   int `json:"beside,omitempty"`
}

// RandomGames is how games of random guided selections ran.
type RandomGames struct {
	Games int `json:"games"`
	// Cap is the plies a game was stopped at, and Capped how many were.
	Cap      int `json:"cap"`
	Shortest int `json:"shortest"`
	Median   int `json:"median"`
	Longest  int `json:"longest"`
	Capped   int `json:"capped"`
	// NoWinner is how many ended with nobody winning, and Endings how they ended.
	NoWinner int            `json:"no_winner"`
	Endings  map[string]int `json:"endings"`
}

// Range is the least, the median and the most of some counts.
type Range struct {
	Min    int `json:"min"`
	Median int `json:"median"`
	Max    int `json:"max"`
}

func (r Range) String() string {
	if r.Min == r.Max {
		return fmt.Sprint(r.Min)
	}
	return fmt.Sprintf("%d–%d (%d)", r.Min, r.Max, r.Median)
}

// Phase is the random games' positions at one point of the game.
type Phase struct {
	Phase     string `json:"phase"`
	Positions int    `json:"positions"`
	Legal     Range  `json:"legal"`
	// Guided is what the game's guide leaves of them; of the Asked positions
	// with a choice, it kept them all at GuideAll and none at GuideNone, where
	// the search falls back on all. Nil for a game without one.
	Guided    *Range `json:"guided,omitempty"`
	Asked     int    `json:"guide_asked,omitempty"`
	GuideAll  int    `json:"guide_all,omitempty"`
	GuideNone int    `json:"guide_none,omitempty"`
	// NotWorth is at how many positions WorthSearching said no; left out, as
	// the guide is, where the rules search for themselves.
	NotWorth int `json:"not_worth"`
}

// Call is what one call of the rules costs. Allocs is left out on a server,
// whose other work allocates too.
type Call struct {
	Name   string   `json:"name"`
	Calls  int      `json:"calls"`
	Micros float64  `json:"micros"`
	Allocs *float64 `json:"allocs,omitempty"`
}

// Position is a position the bots were run on.
type Position struct {
	Game   int    `json:"game"`
	Phase  string `json:"phase"`
	Ply    int    `json:"ply"`
	Seat   int    `json:"seat"`
	Legal  int    `json:"legal"`
	Guided int    `json:"guided"`
}

// TacticalDecision is the tactical bot's decision at a position.
type TacticalDecision struct {
	Position int           `json:"position"`
	Millis   float64       `json:"ms"`
	Decided  bots.Decision `json:"decided"`
	// Filter is what its look one ply ahead found. Nil where the rules search
	// for themselves.
	Filter *bots.FilterStats `json:"filter,omitempty"`
}

// MCTSDecision is the MCTS bot's decision at a position, at the strength a
// player meets.
type MCTSDecision struct {
	Position int           `json:"position"`
	Decided  bots.Decision `json:"decided"`
	Millis   float64       `json:"ms"`
	// FilterMillis is the part of Millis before the search, which is not in
	// the search's time.
	FilterMillis float64 `json:"filter_ms"`
	// Candidates is how many selections it chose between; where the rules
	// search for themselves, all the legal ones, the filter being theirs.
	Candidates   int     `json:"candidates"`
	Playouts     int     `json:"playouts"`
	PerCandidate float64 `json:"per_candidate"`
	// Visits are the visits of the selection it chose and of the next three;
	// Once and Never how many were visited once or never.
	Visits []int   `json:"visits"`
	Once   int     `json:"once"`
	Never  int     `json:"never"`
	Win    float64 `json:"win_rate"`
	// BestLine is how deep the tree went along its most visited line, MeanPlies
	// the length of a playout, and CutOff how many stopped at Cap plies,
	// scored by the heuristic (ByHeuristic) or as draws.
	BestLine    int     `json:"best_line"`
	MeanPlies   float64 `json:"mean_plies"`
	CutOff      int     `json:"cut_off"`
	Cap         int     `json:"cap"`
	ByHeuristic bool    `json:"by_heuristic"`
}

// MinimaxDecision is the minimax bot's decision at a position.
type MinimaxDecision struct {
	Position int           `json:"position"`
	Decided  bots.Decision `json:"decided"`
	Millis   float64       `json:"ms"`
	// Whole is the depth of the last pass it finished, of at most MaxDepth;
	// Forced says it stopped at a forced win.
	Whole    int  `json:"whole"`
	MaxDepth int  `json:"max_depth"`
	Forced   bool `json:"forced"`
	// Positions is how many it looked at, CutShort how many of them in a pass
	// that was cut short, and ThrownAway how many of those in one that did not
	// count towards its choice.
	Positions  int           `json:"positions"`
	CutShort   int           `json:"cut_short"`
	ThrownAway int           `json:"thrown_away"`
	Leaf       bots.LeafKind `json:"leaf,omitempty"`
	Win        float64       `json:"win_rate"`
	// Moves is how many root selections the last whole pass scored, and Levels
	// how many different scores it gave. Tied is how many are known to tie for
	// best, and TiedAtMost counts with them those it had only a bound for, a
	// bound that reaches the best. Won says the best is a forced win, and Lost
	// that all are forced losses.
	Moves      int  `json:"moves"`
	Tied       int  `json:"tied"`
	TiedAtMost int  `json:"tied_at_most"`
	Levels     int  `json:"levels"`
	Won        bool `json:"won"`
	Lost       bool `json:"lost"`
	// Scored is set when the scores are a second search's, which scores every
	// root selection exactly, to ScoredDepth: past the opening, when the first
	// one's bounds left open whether more than half of them tie.
	Scored      bool `json:"scored_again,omitempty"`
	ScoredDepth int  `json:"scored_depth,omitempty"`
}

// Steadiness is how often searches of one position with different seeds chose
// the same selection.
type Steadiness struct {
	Bot      string      `json:"bot"`
	Position int         `json:"position"`
	Runs     []SteadyRun `json:"runs"`
}

// SteadyRun is one of those: Times the budget, which is Budget playouts or
// positions. Same is how many of Seeds chose the selection most of them chose,
// and Choices how many different ones were chosen.
type SteadyRun struct {
	Times   int `json:"times"`
	Budget  int `json:"budget"`
	Seeds   int `json:"seeds"`
	Same    int `json:"same"`
	Choices int `json:"choices"`
}

// Agreement is the share of the seeds that chose the same selection.
func (r SteadyRun) Agreement() float64 { return share(r.Same, r.Seeds) }

// Heuristic is what the game's own valuation says, over the random games.
type Heuristic struct {
	// Values is how many were asked for, Min and Max their range, and Outside
	// how many were not in [-1, 1].
	Values  int     `json:"values"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Outside int     `json:"outside"`
	// Finished is how many finished games had a winner, and ForWinner how many
	// of them were valued above any other seat for the winner.
	Finished  int `json:"finished"`
	ForWinner int `json:"for_winner"`
	// Pairs is how many positions of a game of two seats were valued for both,
	// and Opposite at how many the two values add up to nothing.
	Pairs    int `json:"pairs,omitempty"`
	Opposite int `json:"opposite,omitempty"`
	// Foretold is at how many of Asked positions from halfway on (a position
	// and a losing seat) the seat that went on to win was valued above it.
	Asked    int `json:"foretell_asked"`
	Foretold int `json:"foretold"`
}

// Hidden is what Determinize did to the random games' positions.
type Hidden struct {
	Positions int `json:"positions"`
	// ViewChanged is at how many the seat's own view was no longer the same,
	// and LegalChanged at how many its legal selections were not.
	ViewChanged  int `json:"view_changed"`
	LegalChanged int `json:"legal_changed"`
	// Differ is at how many it gave different worlds for different seeds.
	Differ int `json:"differ"`
}

// Repetition is a short game of a bot against itself.
type Repetition struct {
	Bot    string `json:"bot"`
	Budget int    `json:"budget,omitempty"`
	Plies  int    `json:"plies"`
	// Back is after how many plies the pieces of the seat that moved stood again
	// as they had within the last dozen plies.
	Back int `json:"back"`
	// Guard says the game has a RepetitionGuard: then CutChosen is how many of the
	// selections made it would have taken away, and CutListed how many of all
	// those offered.
	Guard     bool `json:"guard"`
	CutChosen int  `json:"cut_chosen,omitempty"`
	CutListed int  `json:"cut_listed,omitempty"`
	Listed    int  `json:"listed,omitempty"`
}

// ReproducibleCheck is whether one seed and one count of playouts or
// positions gave the same decision twice.
type ReproducibleCheck struct {
	Bot       string `json:"bot"`
	Positions int    `json:"positions"`
	Same      int    `json:"same"`
}

// Finding is something out of line, in a sentence. Timed says it hangs on a
// time, or on what a search bounded by time reached, and so on the machine.
type Finding struct {
	Code  string `json:"code"`
	Text  string `json:"text"`
	Timed bool   `json:"timed,omitempty"`
}

// phaseNames are the points of a game at which its positions are taken.
var phaseNames = []string{"opening", "1/4", "1/2", "3/4"}

// finite writes a number that JSON has no form for as 0: the findings have
// said by then what is wrong with it.
func (r *Report) finite() {
	fix := func(v *float64) {
		if math.IsNaN(*v) || math.IsInf(*v, 0) {
			*v = 0
		}
	}
	for i := range r.MCTS {
		fix(&r.MCTS[i].Win)
	}
	for i := range r.Minimax {
		fix(&r.Minimax[i].Win)
	}
	if r.Heuristic != nil {
		fix(&r.Heuristic.Min)
		fix(&r.Heuristic.Max)
	}
}

func (r *Report) has(hook string) bool {
	for _, h := range r.Hooks {
		if h == hook {
			return true
		}
	}
	return false
}

// share is a of b, and 0 of nothing.
func share(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	if strings.HasSuffix(one, "y") && !strings.HasSuffix(one, "ay") {
		return fmt.Sprintf("%d %sies", n, strings.TrimSuffix(one, "y"))
	}
	return fmt.Sprintf("%d %ss", n, one)
}
