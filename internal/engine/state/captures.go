package state

import (
	"math/rand"
	"slices"
	"strings"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
)

// Effects is what a selection would do to the pieces on the board.
type Effects struct {
	// Captures are the positions whose pieces it takes off the board: a
	// draughts chain's jumped men, the stones a placement leaves without
	// liberties, the end of the turn's captures.
	Captures []board.PositionID
	// Converts are the positions whose pieces keep their place and change
	// color: Othello's flips, Fist's ace converting what it jumps.
	Converts []Conversion
	// Puts are the pieces that stand on a position after it and did not
	// before, wherever they come from. Empty when nothing arrives, and nil
	// when that cannot be said.
	Puts []Arrival
}

// SelectionEffects says what mv would do to the pieces on the board if seat
// made it in st, so that a client can show it before the move is confirmed. It
// applies mv to a copy, so it says exactly what Apply would. Nothing is known
// (the zero Effects) when mv is not legal, in a game with secrets (what a
// selection does may depend on what the seat may not see), and when mv would
// show the seat something it cannot know yet (a roll, a draw), which a query
// must not. A ruleset that SaysArrivals is asked what arrives in any of these.
func SelectionEffects(game *catalog.CompiledGame, st *BoardState, seat int, mv Selection) Effects {
	var out Effects
	rs, ok := RulesetOf(game)
	if ok {
		if s, ok := rs.(SaysArrivals); ok {
			out.Puts = s.Arrivals(game, st, seat, mv)
		}
	}
	if keepsSecrets(game) {
		return out
	}
	if t, ok := rs.(TakesNothing); ok && t.TakesNothing() {
		return out
	}
	res, err := Apply(game, st, seat, mv)
	if err != nil || !CanTakeBack(game, st, res.NewState) {
		return out
	}
	if len(res.Captures) > 0 {
		out.Captures = res.Captures
	}
	converts, puts := changes(st, res.NewState, res.Captures)
	out.Converts = converts
	if out.Puts == nil {
		out.Puts = puts
	}
	return out
}

// SampledArrivals answers SaysArrivals for a game with secrets whose
// selections bring the same pieces whatever they are: it makes mv in a sample
// of what seat cannot know (Determinize), the same one every time, so that it
// can tell nothing of what is there instead. Nil when mv is not legal there,
// or rolls or draws.
func SampledArrivals(game *catalog.CompiledGame, st *BoardState, seat int, mv Selection) []Arrival {
	if rs, ok := RulesetOf(game); ok {
		if h, ok := rs.(HiddenInfo); ok {
			st = h.Determinize(game, st, seat, rand.New(rand.NewSource(1)))
		}
	}
	res, err := Apply(game, st, seat, mv)
	if err != nil || !CanTakeBack(game, st, res.NewState) {
		return nil
	}
	_, puts := changes(st, res.NewState, res.Captures)
	return puts
}

// SelectionCaptures is the captures of SelectionEffects.
func SelectionCaptures(game *catalog.CompiledGame, st *BoardState, seat int, mv Selection) []board.PositionID {
	return SelectionEffects(game, st, seat, mv).Captures
}

// A Conversion is a position whose piece a selection turns over, and the
// color the top piece there turns to.
type Conversion struct {
	At    board.PositionID
	Color string
}

// An Arrival is a piece that a selection brings to a position. A ruleset that
// says what arrives (SaysArrivals) may name a badge of its legend, for what its
// view marks a position with: it is nobody's, and its color is empty.
type Arrival struct {
	At board.PositionID
	Occupant
}

// changes compares the position before a selection with the one after, both
// sorted by position.
//
// The converts are the positions whose stack has the same height and the same
// kinds of piece and not the same colors: a piece turned over where it stands.
// A capture by a piece of the kind it takes (a pawn taking a pawn) looks the
// same, so the positions captured are left out; a promotion changes the kind
// and a placement fills an empty position, so neither is a conversion.
//
// The puts are the pieces of every other position that were not there before,
// from the bottom of a stack up: never nil, since it is known.
func changes(before, after *BoardState, captured []board.PositionID) (converts []Conversion, puts []Arrival) {
	puts = []Arrival{}
	for id, now := range after.cells {
		was := before.cells[id]
		if slices.Equal(was, now) {
			continue
		}
		if sameKinds(was, now) && !slices.Contains(captured, id) {
			converts = append(converts, Conversion{At: id, Color: now[len(now)-1].Color})
			continue
		}
		left := slices.Clone(was)
		for _, o := range now {
			if i := slices.Index(left, o); i >= 0 {
				left = slices.Delete(left, i, i+1)
			} else {
				puts = append(puts, Arrival{At: id, Occupant: o})
			}
		}
	}
	slices.SortFunc(converts, func(a, b Conversion) int { return strings.Compare(string(a.At), string(b.At)) })
	slices.SortStableFunc(puts, func(a, b Arrival) int { return strings.Compare(string(a.At), string(b.At)) })
	return converts, puts
}

// sameKinds says two stacks have the same kinds of piece at each level.
func sameKinds(a, b []Occupant) bool {
	return slices.EqualFunc(a, b, func(a, b Occupant) bool { return a.Piece == b.Piece })
}
