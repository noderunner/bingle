package tumbleweed

import (
	"fmt"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// Ruleset is Tumbleweed's state.Ruleset.
type Ruleset struct{}

// New returns the ruleset.
func New() *Ruleset { return &Ruleset{} }

// The actions: a stack placed (the opening's two included), a pass, and the
// pie rule's swap.
const (
	actPlace = "place"
	actPass  = "pass"
	actSwap  = catalog.ActionSwap
)

// token is the one kind of piece: a stack is as many tokens as it is high.
const token = "token"

// eng is a decoded position: owner[i] owns the stack on hex i (0 for an empty
// hex), height[i] is how high it is.
type eng struct {
	g      *geo
	d      *Data
	owner  []int
	height []int
	game   *catalog.CompiledGame
	ev     []string
}

func newEng(game *catalog.CompiledGame, st *state.BoardState, d *Data) *eng {
	g := geoOf(game)
	e := &eng{g: g, d: d, owner: make([]int, len(g.ids)), height: make([]int, len(g.ids)), game: game}
	// Hex by hex, not st.Occupied(), which sorts: the search decodes a
	// position for every one it looks at.
	for i, id := range g.ids {
		if stack := st.Stack(id); len(stack) > 0 {
			e.owner[i] = ownerOf(stack[len(stack)-1].Color)
			e.height[i] = len(stack)
		}
	}
	return e
}

// saveHex writes the stack on hex i onto st, as its height in tokens. A
// selection changes one hex at most, and nothing else need be written.
func (e *eng) saveHex(st *state.BoardState, i int) {
	stack := make([]state.Occupant, e.height[i])
	for k := range stack {
		stack[k] = state.Occupant{Piece: token, Color: colorOf[e.owner[i]]}
	}
	st.SetStack(e.g.ids[i], stack)
}

// sees counts the stacks of seat that see hex i: along each of the six lines,
// the first stack met, if it is seat's.
func (e *eng) sees(i, seat int) int {
	n := 0
	for d := range dirVec {
		for _, j := range e.g.ray[i][d] {
			if e.owner[j] != 0 {
				if e.owner[j] == seat {
					n++
				}
				break
			}
		}
	}
	return n
}

// placements lists the stacks seat may place, by hex and height: a hex seat
// sees, empty or holding a lower stack.
func (e *eng) placements(seat int) []state.Selection {
	var out []state.Selection
	for i := range e.owner {
		h := e.sees(i, seat)
		if h == 0 || (e.owner[i] != 0 && e.height[i] >= h) {
			continue
		}
		out = append(out, state.Selection{Action: actPlace, Piece: token, To: e.g.ids[i], Count: h})
	}
	return out
}

// opening lists the opening stacks: any empty hex, one high.
func (e *eng) opening() []state.Selection {
	var out []state.Selection
	for i, o := range e.owner {
		if o == 0 {
			out = append(out, state.Selection{Action: actPlace, Piece: token, To: e.g.ids[i], Count: 1})
		}
	}
	return out
}

// pieOffered reports whether seat may swap now: White's first turn, in a game
// played with the pie rule.
func (e *eng) pieOffered(seat int) bool {
	return seat == white && e.d.Opening == 2 && e.d.Turns[white-1] == 0 && catalog.PieRuleOn(e.game.Definition)
}

func (e *eng) legal(seat int) []state.Selection {
	if e.d.Opening < 2 {
		return e.opening()
	}
	out := e.placements(seat)
	if e.pieOffered(seat) {
		out = append(out, state.Selection{Action: actSwap})
	}
	return append(out, state.Selection{Action: actPass})
}

// check finds mv among seat's legal moves without listing them all: a
// stack's height is worked out for its hex alone, which is what the search
// spends its time on.
func (e *eng) check(mv state.Selection, seat int) (state.Selection, bool) {
	if mv.Action == "" && mv.To != "" {
		mv.Action = actPlace
	}
	switch mv.Action {
	case actPass:
		if e.d.Opening == 2 {
			return state.Selection{Action: actPass}, true
		}
	case actSwap:
		if e.pieOffered(seat) {
			return state.Selection{Action: actSwap}, true
		}
	case actPlace:
		i, ok := e.g.index[mv.To]
		if !ok {
			break
		}
		h := 1
		if e.d.Opening == 2 {
			h = e.sees(i, seat)
		}
		ok = e.owner[i] == 0 || (e.d.Opening == 2 && e.height[i] < h)
		cand := state.Selection{Action: actPlace, Piece: token, To: mv.To, Count: h}
		if ok && h > 0 && sameMove(mv, cand) {
			return cand, true
		}
	}
	return state.Selection{}, false
}

// score is each seat's score (index seat-1): the hexes it occupies, and the
// empty hexes more of its stacks see than the other's.
func (e *eng) score() [2]int {
	var s [2]int
	for i, o := range e.owner {
		switch o {
		case red, white:
			s[o-1]++
		case 0:
			r, w := e.sees(i, red), e.sees(i, white)
			if r > w {
				s[red-1]++
			} else if w > r {
				s[white-1]++
			}
		}
	}
	return s
}

// ---- the Ruleset ------------------------------------------------------------

// Start is the board with the neutral stack, two high, on the middle hex, and
// Red to open.
func (rs *Ruleset) Start(game *catalog.CompiledGame, seed uint64) (*state.BoardState, error) {
	st := state.NewBoardState()
	g := geoOf(game)
	st.SetStack(g.ids[g.center], []state.Occupant{{Piece: token, Color: colorOf[neutral]}, {Piece: token, Color: colorOf[neutral]}})
	st.SetExt(&Data{Turn: red})
	return st, nil
}

// ImpulseSeat is the seat to move, or 0 once the game is over.
func (rs *Ruleset) ImpulseSeat(game *catalog.CompiledGame, st *state.BoardState) int {
	d, err := dataOf(st)
	if err != nil {
		return 0
	}
	return d.Turn
}

// Outcome reports a finished game.
func (rs *Ruleset) Outcome(game *catalog.CompiledGame, st *state.BoardState) state.Outcome {
	d, err := dataOf(st)
	if err != nil || d.Turn != 0 {
		return state.Outcome{}
	}
	out := state.Outcome{Ended: true, Reason: d.Reason, Detail: scoreDetail(d.Score)}
	if d.Winner != 0 {
		w := d.Winner
		out.Winner = &w
	}
	return out
}

func scoreDetail(s [2]int) string { return fmt.Sprintf("%d–%d", s[0], s[1]) }

// Validate checks a position document: stacks of one colour each, on the
// board, the game's data in range.
func (rs *Ruleset) Validate(game *catalog.CompiledGame, st *state.BoardState) error {
	d, err := dataOf(st)
	if err != nil {
		return err
	}
	if d.Turn < 0 || d.Turn > 2 || d.Opening < 0 || d.Opening > 2 {
		return fmt.Errorf("tumbleweed: bad turn %d or opening %d", d.Turn, d.Opening)
	}
	g := geoOf(game)
	for _, id := range st.Occupied() {
		if _, ok := g.index[id]; !ok {
			return fmt.Errorf("tumbleweed: %s is not a hex of this board", id)
		}
		stack := st.Stack(id)
		for _, o := range stack {
			if o.Piece != token || ownerOf(o.Color) == 0 || o.Color != stack[0].Color {
				return fmt.Errorf("tumbleweed: the stack on %s is not tokens of one colour", id)
			}
		}
	}
	return nil
}

// Legal lists the moves of seat.
func (rs *Ruleset) Legal(game *catalog.CompiledGame, st *state.BoardState, seat int) []state.Selection {
	d, err := dataOf(st)
	if err != nil || d.Turn == 0 || seat != d.Turn {
		return nil
	}
	return newEng(game, st, d).legal(seat)
}

// Apply plays one selection.
func (rs *Ruleset) Apply(game *catalog.CompiledGame, st *state.BoardState, seat int, mv state.Selection) (*state.MoveResult, error) {
	d, err := dataOf(st)
	if err != nil {
		return nil, err
	}
	if d.Turn == 0 {
		return nil, fmt.Errorf("tumbleweed: the game is over")
	}
	if seat != d.Turn {
		return nil, fmt.Errorf("tumbleweed: it is %s's turn", seatLabel(d.Turn))
	}
	e := newEng(game, st, d)
	legal, found := e.check(mv, seat)
	if !found {
		return nil, fmt.Errorf("tumbleweed: %q is not a legal move now", rs.Format(game, mv))
	}
	nd := d.clone()
	e.d = nd
	ns := st.Clone()
	e.play(legal, seat)
	if legal.Action == actPlace {
		e.saveHex(ns, e.g.index[legal.To])
	}
	ns.SetPly(st.Ply() + 1)
	if nd.Turn != 0 && ns.Ply() >= game.ParamInt("max_plies", 1000) {
		e.finish("ply-limit")
	}
	nd.Events = e.ev
	ns.SetExt(nd)
	res := &state.MoveResult{NewState: ns, Move: legal, Notation: rs.Format(game, legal), NextImpulseSeat: nd.Turn}
	if nd.Turn == 0 {
		res.GameEnded = true
		res.NextImpulseSeat = seat
		res.EndReason = nd.Reason
		res.EndDetail = scoreDetail(nd.Score)
		if nd.Winner != 0 {
			w := nd.Winner
			res.WinnerSeat = &w
		}
	}
	return res, nil
}

func (e *eng) say(format string, args ...any) { e.ev = append(e.ev, fmt.Sprintf(format, args...)) }

// play carries out one selection.
func (e *eng) play(mv state.Selection, seat int) {
	d := e.d
	switch {
	case d.Opening < 2:
		// The opening: Red's stack, then White's, both placed by Red.
		owner := red + d.Opening
		i := e.g.index[mv.To]
		e.owner[i], e.height[i] = owner, 1
		d.Opening++
		d.Last = string(mv.To)
		e.say("%s places the opening %s stack on %s.", seatLabel(seat), seatLabel(owner), mv.To)
		if d.Opening == 2 {
			d.Turns[seat-1]++
			d.Turn = other(seat)
		}
		return
	case mv.Action == actSwap:
		// The players exchange seats; the position and the turn stay.
		d.Turns[seat-1]++
		e.say("White swaps: the players exchange colours, and the opener plays on as White.")
		return
	case mv.Action == actPass:
		d.Passes++
		d.Last = ""
		e.say("%s passes.", seatLabel(seat))
	default:
		i := e.g.index[mv.To]
		switch o := e.owner[i]; o {
		case 0:
			e.say("%s places a stack of %d on %s.", seatLabel(seat), mv.Count, mv.To)
		case seat:
			e.say("%s raises its stack on %s from %d to %d.", seatLabel(seat), mv.To, e.height[i], mv.Count)
		case neutral:
			e.say("%s takes the neutral stack on %s with a stack of %d.", seatLabel(seat), mv.To, mv.Count)
		default:
			e.say("%s captures %s's stack of %d on %s with a stack of %d.", seatLabel(seat), seatLabel(o), e.height[i], mv.To, mv.Count)
		}
		e.owner[i], e.height[i] = seat, mv.Count
		d.Passes = 0
		d.Last = string(mv.To)
	}
	d.Turns[seat-1]++
	if d.Passes >= 2 {
		e.finish("score")
		return
	}
	d.Turn = other(seat)
}

// finish scores the board and ends the game.
func (e *eng) finish(reason string) {
	d := e.d
	d.Score = e.score()
	d.Turn, d.Reason = 0, reason
	switch {
	case d.Score[0] > d.Score[1]:
		d.Winner = red
	case d.Score[1] > d.Score[0]:
		d.Winner = white
	}
	if d.Winner != 0 {
		e.say("The board is scored %s: %s wins.", scoreDetail(d.Score), seatLabel(d.Winner))
	} else {
		e.say("The board is scored %s: the game is a draw.", scoreDetail(d.Score))
	}
}
