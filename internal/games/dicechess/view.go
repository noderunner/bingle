package dicechess

import (
	"math/rand"
	"strings"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

var (
	_ state.HiddenInfo    = (*Ruleset)(nil)
	_ state.Open          = (*Ruleset)(nil)
	_ state.SeededRuleset = (*Ruleset)(nil)
	_ state.UndoGuard     = (*Ruleset)(nil)
	_ state.Heuristic     = (*Ruleset)(nil)
	_ state.BotGuide      = (*Ruleset)(nil)
	_ state.Describer     = (*Ruleset)(nil)
)

// View is what clients draw beyond the pieces: the turn's dice. It travels in
// the "view" key of a position's ext payload.
type View struct {
	Phase       string `json:"phase"`
	ImpulseSeat int    `json:"impulse_seat,omitempty"`
	Prompt      string `json:"prompt"`
	// Impulse is what the seat on impulse is asked to choose, without its name.
	Impulse string `json:"impulse,omitempty"`
	// Dice are the turn's dice, each with the piece it moves.
	Dice []DieView `json:"dice,omitempty"`
}

// DieView is one die as clients show it: its number, the kind of piece it
// moves (a key of the definition's pieces), and whether it has been used.
type DieView struct {
	Value int    `json:"value"`
	Piece string `json:"piece"`
	Used  bool   `json:"used,omitempty"`
}

// Redact hides the dice generator from everyone, so nobody can work out the
// next throw, and attaches the view.
func (rs *Ruleset) Redact(game *catalog.CompiledGame, st *state.BoardState, viewer int) *state.BoardState {
	d, err := dataOf(st)
	if err != nil {
		return st
	}
	c := d.clone()
	c.RNG = 0
	out := st.Clone()
	out.SetExt(&publicExt{Data: c, View: buildView(st, d)})
	return out
}

// HidesNothing: the generator is the only secret, and only the selection that
// ends a turn uses it, which SelectionEffects never plays (CanTakeBack says
// it threw dice). What any other selection takes can be shown before it is
// made (state.Open).
func (rs *Ruleset) HidesNothing() bool { return true }

// CanTakeBack forbids rewinding across a throw: a player who has seen the
// next dice must not choose again knowing them.
func (rs *Ruleset) CanTakeBack(game *catalog.CompiledGame, before, after *state.BoardState) bool {
	b, err1 := dataOf(before)
	a, err2 := dataOf(after)
	if err1 != nil || err2 != nil {
		return true
	}
	return b.RNG == a.RNG
}

// RedactMove: a selection reveals nothing.
func (rs *Ruleset) RedactMove(game *catalog.CompiledGame, st *state.BoardState, mv state.Selection, notation string) (state.Selection, string) {
	return mv, notation
}

// Determinize gives the bots a generator of their own: the dice of the turn
// under way are known, the next throws are not.
func (rs *Ruleset) Determinize(game *catalog.CompiledGame, st *state.BoardState, viewer int, rng *rand.Rand) *state.BoardState {
	d, err := dataOf(st)
	if err != nil {
		return st
	}
	c := d.clone()
	c.RNG = rng.Uint64()
	out := st.Clone()
	out.SetExt(c)
	return out
}

func buildView(st *state.BoardState, d *Data) *View {
	v := &View{Phase: "play", ImpulseSeat: d.Turn}
	for _, x := range d.Dice {
		piece := ""
		if x.Value >= 1 && x.Value <= 6 {
			piece = kindName[x.Value]
		}
		v.Dice = append(v.Dice, DieView{Value: x.Value, Piece: piece, Used: x.Used})
	}
	switch {
	case d.Turn == 0 && d.Reason == "kings":
		v.Dice = nil
		v.Prompt = sideLabel[d.Winner] + " took every " + sideLabel[other(d.Winner)] + " king"
		return v
	case d.Turn == 0:
		v.Dice = nil
		v.Prompt = "A draw: no capture and no pawn move in the last moves"
		return v
	}
	side, ok := sideOfSeat(d.Turn)
	if !ok {
		return v
	}
	name := sideLabel[side]
	free := dieFree(d)
	moves := decode(st).moves(side, free)
	var kinds []string
	for k := kPawn; k <= kKing; k++ {
		if free[k] > 0 {
			kinds = append(kinds, kindName[k])
		}
	}
	switch {
	case len(moves) == 0:
		v.Prompt = name + ": nothing can move"
		v.Impulse = "No die has a move: end the turn."
	case mustMovePawn(free, moves):
		v.Prompt = name + " to move: " + strings.Join(kinds, ", ")
		v.Impulse = "Move a piece for each die. A pawn's die must be used while a pawn can move."
	default:
		v.Prompt = name + " to move: " + strings.Join(kinds, ", ")
		v.Impulse = "Move a piece for each die, or end the turn."
	}
	return v
}

// value is each kind's worth for the heuristic: the kings are what the game
// is about.
var value = [...]float64{kPawn: 1, kKnight: 3, kBishop: 3, kRook: 5, kQueen: 9, kKing: 12}

// Heuristic values a position for seat in [-1, 1] by the material on each
// side, the kings counting most.
func (rs *Ruleset) Heuristic(game *catalog.CompiledGame, st *state.BoardState, seat int) float64 {
	d, err := dataOf(st)
	if err != nil {
		return 0
	}
	if d.Turn == 0 {
		switch d.Winner {
		case 0:
			return 0
		case seat:
			return 1
		}
		return -1
	}
	var x float64
	for _, q := range decode(st).b {
		switch {
		case q.kind == kNone:
		case int(q.side) == seat:
			x += value[q.kind]
		default:
			x -= value[q.kind]
		}
	}
	return max(-1, min(1, x/100))
}

// GuideMoves keeps the bots from ending a turn early while they can capture:
// a random player would otherwise give its dice away.
func (rs *Ruleset) GuideMoves(game *catalog.CompiledGame, st *state.BoardState, seat int, legal []state.Selection) []state.Selection {
	capture := false
	for _, s := range legal {
		if s.Aim != "" {
			capture = true
			break
		}
	}
	if !capture {
		return legal
	}
	out := make([]state.Selection, 0, len(legal))
	for _, s := range legal {
		if s.Action != actDone {
			out = append(out, s)
		}
	}
	return out
}
