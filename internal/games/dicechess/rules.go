package dicechess

import (
	"fmt"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/cards"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// Ruleset is Grand Dice Chess's state.Ruleset.
type Ruleset struct{}

// New returns the ruleset.
func New() *Ruleset { return &Ruleset{} }

// Seeded: the start carries the dice generator's seed, which the session
// records so that a replay throws the same dice.
func (*Ruleset) Seeded() bool { return true }

// The actions: a piece moved (a pawn promoted is named by the kind it
// becomes, as in chess), and the turn ended with dice left unused.
const (
	actMove = "move"
	actDone = "done"
)

// DrawMoves is how many moves (turns, of either seat: a move is the
// selections of one impulse) with no capture and no pawn move draw the game.
// The maintainer's answer to the plan (issue #444) was "a draw after 20
// moves with no capture and no pawn move"; ADR 0170 says why it is read as 20
// turns in all, ten each.
const DrawMoves = 20

// Dice is how many dice a turn throws.
const Dice = 4

// promoKinds are what a pawn may become: anything but a king or a pawn.
var promoKinds = []uint8{kQueen, kRook, kBishop, kKnight}

var (
	knightSteps = [8][2]int{{1, 2}, {2, 1}, {2, -1}, {1, -2}, {-1, -2}, {-2, -1}, {-2, 1}, {-1, 2}}
	kingSteps   = [8][2]int{{1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}, {-1, -1}, {0, -1}, {1, -1}}
	// The lines a rook, a bishop and a queen slide along.
	slides = [kKing + 1][][2]int{
		kRook:   {{1, 0}, {0, 1}, {-1, 0}, {0, -1}},
		kBishop: {{1, 1}, {-1, 1}, {-1, -1}, {1, -1}},
		kQueen:  kingSteps[:],
	}
)

// names are the squares' ids, a1 = 0.
var names = func() [squares]board.PositionID {
	var out [squares]board.PositionID
	for g := range out {
		out[g] = board.PositionID(cellName(g))
	}
	return out
}()

// step is the square df files and dr ranks from g, if it is on the board.
func step(g, df, dr int) (int, bool) {
	f, r := g%size+df, g/size+dr
	if f < 0 || f >= size || r < 0 || r >= size {
		return 0, false
	}
	return r*size + f, true
}

// pc is what stands on a square: a kind and a side (seat), or nothing.
type pc struct{ kind, side uint8 }

// pos is a decoded board.
type pos struct{ b [squares]pc }

func decode(st *state.BoardState) *pos {
	p := &pos{}
	for g, id := range names {
		if occ, ok := st.Get(id); ok {
			p.b[g] = pc{kind: kindOf(occ.Piece), side: sideOf(occ.Color)}
		}
	}
	return p
}

// kings counts side's kings.
func (p *pos) kings(side uint8) int {
	n := 0
	for _, q := range p.b {
		if q.kind == kKing && q.side == side {
			n++
		}
	}
	return n
}

// move is one piece's move: where from and to, the kind that moves, what a
// pawn becomes, and whether it takes a piece.
type move struct {
	from, to int
	kind     uint8
	promo    uint8
	capture  bool
}

// forward is the way side's pawns go, in ranks.
func forward(side uint8) int {
	if side == white {
		return 1
	}
	return -1
}

// lastRank reports whether g is the far rank for side's pawns.
func lastRank(g int, side uint8) bool {
	if side == white {
		return g/size == size-1
	}
	return g/size == 0
}

// pieceMoves adds the moves of the piece on from to out: as in chess, but a
// pawn never steps two squares, and there is no castling and no check.
func (p *pos) pieceMoves(from int, out []move) []move {
	q := p.b[from]
	add := func(to int) {
		t := p.b[to]
		out = append(out, move{from: from, to: to, kind: q.kind, capture: t.kind != kNone})
	}
	switch q.kind {
	case kPawn:
		fw := forward(q.side)
		land := func(to int, capture bool) {
			if lastRank(to, q.side) {
				for _, k := range promoKinds {
					out = append(out, move{from: from, to: to, kind: kPawn, promo: k, capture: capture})
				}
				return
			}
			out = append(out, move{from: from, to: to, kind: kPawn, capture: capture})
		}
		if to, ok := step(from, 0, fw); ok && p.b[to].kind == kNone {
			land(to, false)
		}
		for _, df := range [2]int{-1, 1} {
			if to, ok := step(from, df, fw); ok && p.b[to].kind != kNone && p.b[to].side != q.side {
				land(to, true)
			}
		}
	case kKnight, kKing:
		steps := knightSteps
		if q.kind == kKing {
			steps = kingSteps
		}
		for _, d := range steps {
			if to, ok := step(from, d[0], d[1]); ok && (p.b[to].kind == kNone || p.b[to].side != q.side) {
				add(to)
			}
		}
	default:
		for _, d := range slides[q.kind] {
			for to, ok := step(from, d[0], d[1]); ok; to, ok = step(to, d[0], d[1]) {
				t := p.b[to]
				if t.kind == kNone {
					add(to)
					continue
				}
				if t.side != q.side {
					add(to)
				}
				break
			}
		}
	}
	return out
}

// dieFree is, by kind, how many of the turn's dice are still unused.
func dieFree(d *Data) [kKing + 1]int {
	var free [kKing + 1]int
	for _, x := range d.Dice {
		if !x.Used && x.Value >= 1 && x.Value <= 6 {
			free[x.Value]++
		}
	}
	return free
}

// moves lists side's moves for the dice still unused, square by square.
func (p *pos) moves(side uint8, free [kKing + 1]int) []move {
	var out []move
	for g, q := range p.b {
		if q.side == side && q.kind != kNone && free[q.kind] > 0 {
			out = p.pieceMoves(g, out)
		}
	}
	return out
}

// mustMovePawn reports whether a pawn's die is unused while one of the
// moves is a pawn's: the turn may not end then.
func mustMovePawn(free [kKing + 1]int, moves []move) bool {
	if free[kPawn] == 0 {
		return false
	}
	for _, m := range moves {
		if m.kind == kPawn {
			return true
		}
	}
	return false
}

// selection is m as clients see it.
func (m move) selection() state.Selection {
	sel := state.Selection{Action: actMove, Piece: kindName[m.kind], From: names[m.from], To: names[m.to]}
	if m.promo != kNone {
		sel.Action = kindName[m.promo]
	}
	if m.capture {
		sel.Aim = sel.To
	}
	return sel
}

var doneSelection = state.Selection{Action: actDone}

// legal lists seat's selections in d: every move for a die still unused,
// then the end of the turn unless a pawn's die must still be used.
func (p *pos) legal(d *Data, side uint8) []state.Selection {
	free := dieFree(d)
	moves := p.moves(side, free)
	out := make([]state.Selection, 0, len(moves)+1)
	for _, m := range moves {
		out = append(out, m.selection())
	}
	if !mustMovePawn(free, moves) {
		out = append(out, doneSelection)
	}
	return out
}

// matches reports whether a selection (from the list, or read from
// notation) names m: its squares, and the kind a pawn becomes.
func matches(s state.Selection, m move) bool {
	if string(s.From) != cellName(m.from) || string(s.To) != cellName(m.to) {
		return false
	}
	if s.Piece != "" && kindOf(s.Piece) != m.kind {
		return false
	}
	promo := kNone
	if s.Action != "" && s.Action != actMove {
		promo = kindOf(s.Action)
		if promo == kNone {
			return false
		}
	}
	return promo == m.promo
}

// roll throws the dice for seat's turn from the generator.
func (d *Data) roll() {
	r := cards.RNG{State: d.RNG}
	d.Dice = make([]Die, Dice)
	for i := range d.Dice {
		d.Dice[i] = Die{Value: r.Intn(6) + 1}
	}
	d.RNG = r.State
}

// ---- the Ruleset ------------------------------------------------------------

// The setup, White's half: the first rank and the fourth are the same, and so
// are the second and the third; the pawns fill the fifth and the sixth.
// Black mirrors it on ranks 12 to 7.
var (
	outerRank = [size]uint8{kRook, 0, 0, kRook, kQueen, 0, 0, kQueen, kRook, 0, 0, kRook}
	innerRank = [size]uint8{kKnight, kKnight, kBishop, kBishop, 0, kKing, kKing, 0, kBishop, kBishop, kKnight, kKnight}
)

// Start sets the armies out and throws White's first dice.
func (rs *Ruleset) Start(game *catalog.CompiledGame, seed uint64) (*state.BoardState, error) {
	st := state.NewBoardState()
	rows := [6][size]uint8{outerRank, innerRank, innerRank, outerRank}
	for f := range size {
		rows[4][f], rows[5][f] = kPawn, kPawn
	}
	for r, row := range rows {
		for f, k := range row {
			if k == kNone {
				continue
			}
			st.Set(names[r*size+f], state.Occupant{Piece: kindName[k], Color: sideColor[white]})
			st.Set(names[(size-1-r)*size+f], state.Occupant{Piece: kindName[k], Color: sideColor[black]})
		}
	}
	d := &Data{Turn: white, RNG: seed}
	d.roll()
	st.SetExt(d)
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
	out := state.Outcome{Ended: true, Reason: d.Reason}
	if d.Winner != 0 {
		w := d.Winner
		out.Winner = &w
	}
	return out
}

// Validate checks a position document: the six kinds in white and black on
// the board's squares, a turn in range and, while the game goes on, four
// dice for it.
func (rs *Ruleset) Validate(game *catalog.CompiledGame, st *state.BoardState) error {
	d, err := dataOf(st)
	if err != nil {
		return err
	}
	if d.Turn < 0 || d.Turn > 2 || d.Winner < 0 || d.Winner > 2 {
		return fmt.Errorf("dicechess: bad turn %d or winner %d", d.Turn, d.Winner)
	}
	if d.Turn != 0 {
		if len(d.Dice) != Dice {
			return fmt.Errorf("dicechess: a turn has %d dice, not %d", Dice, len(d.Dice))
		}
		for _, x := range d.Dice {
			if x.Value < 1 || x.Value > 6 {
				return fmt.Errorf("dicechess: a die shows %d", x.Value)
			}
		}
	}
	for _, id := range st.Occupied() {
		if _, ok := cellOf(string(id)); !ok {
			return fmt.Errorf("dicechess: %s is not a square of this board", id)
		}
		stack := st.Stack(id)
		if len(stack) != 1 || kindOf(stack[0].Piece) == kNone || sideOf(stack[0].Color) == 0 {
			return fmt.Errorf("dicechess: %s does not hold one white or black piece", id)
		}
	}
	return nil
}

// Legal lists seat's selections.
func (rs *Ruleset) Legal(game *catalog.CompiledGame, st *state.BoardState, seat int) []state.Selection {
	d, err := dataOf(st)
	side, ok := sideOfSeat(seat)
	if err != nil || !ok || seat != d.Turn {
		return nil
	}
	return decode(st).legal(d, side)
}

// Apply plays one selection: a piece's move for one of the dice, or the end
// of the turn. The turn ends by itself when every die is used or none has a
// move left, and the other seat's dice are thrown then.
func (rs *Ruleset) Apply(game *catalog.CompiledGame, st *state.BoardState, seat int, mv state.Selection) (*state.MoveResult, error) {
	d, err := dataOf(st)
	if err != nil {
		return nil, err
	}
	if d.Turn == 0 {
		return nil, fmt.Errorf("dicechess: the game is over")
	}
	side, ok := sideOfSeat(seat)
	if !ok {
		return nil, fmt.Errorf("dicechess: there is no seat %d", seat)
	}
	if seat != d.Turn {
		return nil, fmt.Errorf("dicechess: it is %s's turn", sideLabel[d.Turn])
	}
	p := decode(st)
	free := dieFree(d)
	moves := p.moves(side, free)
	nd := d.clone()
	ns := st.Clone()
	ns.SetPly(st.Ply() + 1)
	res := &state.MoveResult{NewState: ns}

	if mv.Action == actDone {
		if mustMovePawn(free, moves) {
			return nil, fmt.Errorf("dicechess: a pawn's die must be used while a pawn can move")
		}
		res.Move = doneSelection
		nd.endTurn(seat)
		return rs.finish(game, ns, nd, seat, res), nil
	}

	var found []move
	for _, m := range moves {
		if matches(mv, m) {
			found = append(found, m)
		}
	}
	switch {
	case len(found) == 0:
		return nil, fmt.Errorf("dicechess: %q is not a legal move now", rs.Format(game, mv))
	case len(found) > 1:
		return nil, fmt.Errorf("dicechess: %q could be %s or %s: say which", rs.Format(game, mv),
			rs.Format(game, found[0].selection()), rs.Format(game, found[1].selection()))
	}
	m := found[0]
	res.Move = m.selection()
	for i := range nd.Dice {
		if !nd.Dice[i].Used && nd.Dice[i].Value == int(m.kind) {
			nd.Dice[i].Used = true
			break
		}
	}
	becomes := m.kind
	if m.promo != kNone {
		becomes = m.promo
	}
	taken := p.b[m.to]
	p.b[m.to] = pc{kind: becomes, side: side}
	p.b[m.from] = pc{}
	ns.Remove(names[m.from])
	ns.Set(names[m.to], state.Occupant{Piece: kindName[becomes], Color: sideColor[seat]})
	if m.capture {
		res.Captures = []board.PositionID{names[m.to]}
		res.Captured = &res.Captures[0]
	}
	if m.capture || m.kind == kPawn {
		nd.Active = true
	}
	switch {
	case taken.kind == kKing && p.kings(taken.side) == 0:
		// The last king is taken: the game ends at once, whatever dice are left.
		nd.Turn, nd.Winner, nd.Reason = 0, seat, "kings"
	case len(p.moves(side, dieFree(nd))) == 0:
		nd.endTurn(seat)
	}
	return rs.finish(game, ns, nd, seat, res), nil
}

// endTurn ends seat's turn: it counts towards the draw, and unless that draws
// the game the other seat's dice are thrown.
func (d *Data) endTurn(seat int) {
	if d.Active {
		d.Quiet = 0
	} else {
		d.Quiet++
	}
	d.Active = false
	if d.Quiet >= DrawMoves {
		d.Turn, d.Reason = 0, "quiet"
		return
	}
	d.Turn = other(seat)
	d.roll()
}

// finish stores the data and fills in the result's turn and ending.
func (rs *Ruleset) finish(game *catalog.CompiledGame, ns *state.BoardState, nd *Data, seat int, res *state.MoveResult) *state.MoveResult {
	ns.SetExt(nd)
	res.Notation = rs.Format(game, res.Move)
	res.NextImpulseSeat = nd.Turn
	if nd.Turn == 0 {
		res.GameEnded = true
		res.NextImpulseSeat = seat
		res.EndReason = nd.Reason
		if nd.Winner != 0 {
			w := nd.Winner
			res.WinnerSeat = &w
		}
	}
	return res
}
