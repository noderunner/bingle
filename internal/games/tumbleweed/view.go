package tumbleweed

import (
	"math/rand"
	"strconv"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

var (
	_ state.HiddenInfo = (*Ruleset)(nil)
	_ state.Open       = (*Ruleset)(nil)
	_ state.Heuristic  = (*Ruleset)(nil)
	_ state.Describer  = (*Ruleset)(nil)
)

// View is what clients draw beyond the stacks: where the last stack went,
// the empty hexes each side would score, and the score as it stands.
type View struct {
	Phase       string `json:"phase"`
	ImpulseSeat int    `json:"impulse_seat,omitempty"`
	Prompt      string `json:"prompt"`
	// Impulse is what the seat on impulse is asked to choose, without its name.
	Impulse string            `json:"impulse,omitempty"`
	Tints   map[string]string `json:"tints,omitempty"`
	// Seats is each player's scoreboard.
	Seats map[string]*SeatView `json:"seats"`
}

// SeatView is one player's numbers.
type SeatView struct {
	Counters []CounterView `json:"counters"`
}

// CounterView is a labelled number.
type CounterView struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Value int    `json:"value"`
}

// HidesNothing: Redact only attaches the view (state.Open).
func (rs *Ruleset) HidesNothing() bool { return true }

// Redact attaches the derived view; Tumbleweed has nothing to hide.
func (rs *Ruleset) Redact(game *catalog.CompiledGame, st *state.BoardState, viewer int) *state.BoardState {
	d, err := dataOf(st)
	if err != nil {
		return st
	}
	out := st.Clone()
	out.SetExt(&publicExt{Data: d.clone(), View: newEng(game, st, d).buildView()})
	return out
}

// RedactMove: a move reveals nothing.
func (rs *Ruleset) RedactMove(game *catalog.CompiledGame, st *state.BoardState, mv state.Selection, notation string) (state.Selection, string) {
	return mv, notation
}

// Determinize: there is nothing unknown to sample.
func (rs *Ruleset) Determinize(game *catalog.CompiledGame, st *state.BoardState, viewer int, rng *rand.Rand) *state.BoardState {
	return st
}

func (e *eng) buildView() *View {
	d := e.d
	v := &View{Phase: "play", ImpulseSeat: d.Turn, Tints: map[string]string{}, Seats: map[string]*SeatView{}}
	for i, o := range e.owner {
		if o != 0 {
			continue
		}
		r, w := e.sees(i, red), e.sees(i, white)
		switch {
		case r > w:
			v.Tints[string(e.g.ids[i])] = "red-sees"
		case w > r:
			v.Tints[string(e.g.ids[i])] = "white-sees"
		}
	}
	if d.Last != "" {
		v.Tints[d.Last] = "last"
	}
	score := e.score()
	for seat := red; seat <= white; seat++ {
		v.Seats[strconv.Itoa(seat)] = &SeatView{Counters: []CounterView{{ID: "score", Label: "Score", Value: score[seat-1]}}}
	}
	switch {
	case d.Turn == 0 && d.Winner != 0:
		v.Prompt = seatLabel(d.Winner) + " wins " + scoreDetail(d.Score)
	case d.Turn == 0:
		v.Prompt = "The game is a draw, " + scoreDetail(d.Score)
	case d.Opening == 0:
		v.Prompt = "Red: place the opening Red stack on any empty hex"
		v.Impulse = "Place the opening Red stack on any empty hex."
	case d.Opening == 1:
		v.Prompt = "Red: place the opening White stack on any empty hex"
		v.Impulse = "Place the opening White stack on any empty hex."
	case e.pieOffered(d.Turn):
		v.Prompt = "White: place a stack, or swap and take Red"
		v.Impulse = "Place a stack where your stacks see, or swap and take Red."
	default:
		v.Prompt = seatLabel(d.Turn) + ": place a stack where your stacks see, or pass"
		v.Impulse = "Place a stack where your stacks see, or pass."
	}
	return v
}

// Heuristic is the score as it stands, seat's less the other's, over the
// board's size.
func (rs *Ruleset) Heuristic(game *catalog.CompiledGame, st *state.BoardState, seat int) float64 {
	d, err := dataOf(st)
	if err != nil {
		return 0
	}
	e := newEng(game, st, d)
	s := e.score()
	return float64(s[seat-1]-s[other(seat)-1]) / float64(len(e.owner))
}
