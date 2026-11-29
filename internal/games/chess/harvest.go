package chess

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/cards"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// The Final Harvest, by Vadrya Pokshtya (2026), is listed among chess's
// variants (chess-harvest) but shares none of its rules: each player has one
// Reaper, which moves as a queen and a knight together and only by capturing,
// on a board where 32 gravestones, drawn at random, block its lines. Black
// places its Reaper, then Blue, then Black captures first. Taking the other
// Reaper wins, and so does leaving the other player no capture to make. The
// chess Ruleset hands every call for the variant to the functions here.

// The seats: Black places first and captures first.
const (
	hBlack = 1
	hBlue  = 2
)

// The pieces and the color of the gravestones, which are nobody's.
const (
	pieceReaper = "reaper"
	pieceGrave  = "gravestone"
	colorGrave  = "grey"
	// harvestGraves is how many gravestones the board starts with.
	harvestGraves = 32
)

var (
	harvestColor = [3]string{"", "black", "blue"}
	harvestLabel = [3]string{"", "Black", "Blue"}
)

// harvestData is the game's own part of a position; the gravestones and the
// Reapers are on the board.
type harvestData struct {
	// Turn is the seat to move, 0 once the game is over.
	Turn int `json:"turn"`
	// Swapped says Blue took the pie rule's swap.
	Swapped bool `json:"swapped,omitempty"`
	// Winner and Reason are the result of a finished game: "reaper" when a
	// Reaper was taken, "no-moves" when the side to move had no capture.
	Winner int    `json:"winner,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func (d *harvestData) CloneExt() any { c := *d; return &c }

// harvestPublic is a position as clients get it, with the derived view.
type harvestPublic struct {
	*harvestData
	View *View `json:"view"`
}

func (p *harvestPublic) CloneExt() any {
	c := *p.harvestData
	return &harvestPublic{harvestData: &c, View: p.View}
}

func harvestDataOf(st *state.BoardState) (*harvestData, error) {
	switch v := st.Ext().(type) {
	case *harvestData:
		return v, nil
	case *harvestPublic:
		return v.harvestData, nil
	case json.RawMessage:
		d := &harvestData{}
		if err := json.Unmarshal(v, d); err != nil {
			return nil, fmt.Errorf("chess: bad position payload: %w", err)
		}
		return d, nil
	case nil:
		return nil, fmt.Errorf("chess: position has no game payload")
	default:
		return nil, fmt.Errorf("chess: position payload has type %T", v)
	}
}

// What stands on a square.
const (
	hEmpty uint8 = iota
	hGrave
	hReaperBlack
	hReaperBlue
)

// hpos is a decoded position: what is on each square (a1 = 0, h8 = 63) and
// where each seat's Reaper stands (-1 off the board).
type hpos struct {
	cell   [64]uint8
	reaper [3]int
}

func decodeHarvest(st *state.BoardState) *hpos {
	p := &hpos{reaper: [3]int{-1, -1, -1}}
	for g := range 64 {
		occ, ok := st.Get(board.PositionID(cellName(g)))
		if !ok {
			continue
		}
		switch {
		case occ.Piece == pieceGrave:
			p.cell[g] = hGrave
		case occ.Piece == pieceReaper && occ.Color == harvestColor[hBlack]:
			p.cell[g], p.reaper[hBlack] = hReaperBlack, g
		case occ.Piece == pieceReaper && occ.Color == harvestColor[hBlue]:
			p.cell[g], p.reaper[hBlue] = hReaperBlue, g
		}
	}
	return p
}

// targets lists what seat's Reaper may capture: the first piece along each
// of the queen's lines, and any piece a knight's jump away.
func (p *hpos) targets(seat int) []int {
	from := p.reaper[seat]
	if from < 0 {
		return nil
	}
	var out []int
	// A king's eight steps are the queen's eight lines.
	for _, d := range kingSteps {
		for g, ok := step(from, d[0], d[1]); ok; g, ok = step(g, d[0], d[1]) {
			if p.cell[g] != hEmpty {
				out = append(out, g)
				break
			}
		}
	}
	for _, d := range knightSteps {
		if g, ok := step(from, d[0], d[1]); ok && p.cell[g] != hEmpty {
			out = append(out, g)
		}
	}
	return out
}

// harvestPieOffered reports whether seat may swap now: Blue, before placing its
// Reaper, in a game played with the pie rule.
func harvestPieOffered(game *catalog.CompiledGame, d *harvestData, p *hpos, seat int) bool {
	return seat == hBlue && !d.Swapped && p.reaper[hBlue] < 0 && p.reaper[hBlack] >= 0 &&
		game != nil && catalog.PieRuleOn(game.Definition)
}

func (p *hpos) legal(game *catalog.CompiledGame, d *harvestData, seat int) []state.Selection {
	var out []state.Selection
	if from := p.reaper[seat]; from >= 0 {
		for _, g := range p.targets(seat) {
			to := board.PositionID(cellName(g))
			out = append(out, state.Selection{Action: actMove, Piece: pieceReaper, From: board.PositionID(cellName(from)), To: to, Aim: to})
		}
		return out
	}
	for g, c := range p.cell {
		if c == hEmpty {
			out = append(out, state.Selection{Action: actDrop, Piece: pieceReaper, To: board.PositionID(cellName(g))})
		}
	}
	if harvestPieOffered(game, d, p, seat) {
		out = append(out, state.Selection{Action: catalog.ActionSwap})
	}
	return out
}

// harvestSquares draws the squares of the gravestones from seed: the first
// harvestGraves of the 64 squares shuffled.
func harvestSquares(seed uint64) []int {
	sq := make([]int, 64)
	for i := range sq {
		sq[i] = i
	}
	r := &cards.RNG{State: seed}
	for i := len(sq) - 1; i > 0; i-- {
		j := r.Intn(i + 1)
		sq[i], sq[j] = sq[j], sq[i]
	}
	return sq[:harvestGraves]
}

func harvestStart(seed uint64) *state.BoardState {
	st := state.NewBoardState()
	for _, g := range harvestSquares(seed) {
		st.Set(board.PositionID(cellName(g)), state.Occupant{Piece: pieceGrave, Color: colorGrave})
	}
	st.SetExt(&harvestData{Turn: hBlack})
	return st
}

func harvestLegal(game *catalog.CompiledGame, st *state.BoardState, seat int) []state.Selection {
	d, err := harvestDataOf(st)
	if err != nil || d.Turn == 0 || seat != d.Turn {
		return nil
	}
	return decodeHarvest(st).legal(game, d, seat)
}

// harvestMatches reports whether a selection, perhaps read from notation that
// leaves things out (d5, Rxd5), names the legal move m.
func harvestMatches(s, m state.Selection) bool {
	if s.Action == catalog.ActionSwap || m.Action == catalog.ActionSwap {
		return s.Action == m.Action
	}
	return s.To == m.To && (s.From == "" || s.From == m.From) &&
		(s.Action == "" || s.Action == m.Action) && (s.Piece == "" || s.Piece == m.Piece)
}

func harvestApply(game *catalog.CompiledGame, st *state.BoardState, seat int, mv state.Selection) (*state.MoveResult, error) {
	d, err := harvestDataOf(st)
	if err != nil {
		return nil, err
	}
	if d.Turn == 0 {
		return nil, fmt.Errorf("chess: the game is over")
	}
	if seat != d.Turn {
		return nil, fmt.Errorf("chess: it is %s's move", harvestLabel[d.Turn])
	}
	p := decodeHarvest(st)
	var m state.Selection
	found := false
	for _, l := range p.legal(game, d, seat) {
		if harvestMatches(mv, l) {
			m, found = l, true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("chess: %q is not a legal move", harvestFormat(mv))
	}

	nd := *d
	ns := st.Clone()
	ns.SetPly(st.Ply() + 1)
	res := &state.MoveResult{NewState: ns, Move: m, Notation: harvestFormat(m)}
	foe := 3 - seat
	switch m.Action {
	case catalog.ActionSwap:
		// The players exchange seats; the board and the turn stay.
		nd.Swapped = true
	case actDrop:
		ns.Set(m.To, state.Occupant{Piece: pieceReaper, Color: harvestColor[seat]})
		nd.Turn = foe
	default:
		taken := p.cell[mustCell(m.To)]
		ns.Remove(m.From)
		ns.Set(m.To, state.Occupant{Piece: pieceReaper, Color: harvestColor[seat]})
		res.Captures = []board.PositionID{m.To}
		res.Captured = &res.Captures[0]
		nd.Turn = foe
		if taken == hReaperBlack || taken == hReaperBlue {
			nd.Turn, nd.Winner, nd.Reason = 0, seat, "reaper"
		}
	}
	// A Reaper on the board with nothing to capture loses, whoever's
	// Reaper is still in reserve.
	if nd.Turn != 0 && m.Action != catalog.ActionSwap {
		np := decodeHarvest(ns)
		if np.reaper[nd.Turn] >= 0 && len(np.targets(nd.Turn)) == 0 {
			nd.Turn, nd.Winner, nd.Reason = 0, seat, "no-moves"
		}
	}
	ns.SetExt(&nd)
	res.NextImpulseSeat = nd.Turn
	if nd.Turn == 0 {
		res.GameEnded = true
		res.NextImpulseSeat = seat
		res.EndReason = nd.Reason
		w := nd.Winner
		res.WinnerSeat = &w
	}
	return res, nil
}

func mustCell(id board.PositionID) int {
	g, _ := cellOf(string(id))
	return g
}

func harvestImpulseSeat(st *state.BoardState) int {
	d, err := harvestDataOf(st)
	if err != nil {
		return 0
	}
	return d.Turn
}

func harvestOutcome(st *state.BoardState) state.Outcome {
	d, err := harvestDataOf(st)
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

// harvestValidate checks a position document: gravestones and at most one
// Reaper of each seat's color, on the board's squares, with a turn in range.
func harvestValidate(game *catalog.CompiledGame, st *state.BoardState) error {
	d, err := harvestDataOf(st)
	if err != nil {
		return err
	}
	if d.Turn < 0 || d.Turn > 2 {
		return fmt.Errorf("chess: bad turn %d", d.Turn)
	}
	reapers := map[string]int{}
	for _, id := range st.Occupied() {
		occ, _ := st.Get(id)
		switch {
		case !game.Board.HasPosition(id):
			return fmt.Errorf("chess: no square %s", id)
		case occ.Piece == pieceGrave && occ.Color == colorGrave:
		case occ.Piece == pieceReaper && (occ.Color == harvestColor[hBlack] || occ.Color == harvestColor[hBlue]):
			reapers[occ.Color]++
		default:
			return fmt.Errorf("chess: unknown piece %s/%s at %s", occ.Color, occ.Piece, id)
		}
	}
	for color, n := range reapers {
		if n > 1 {
			return fmt.Errorf("chess: %s has %d Reapers, not one", color, n)
		}
	}
	return nil
}

// Notation: a Reaper placed is R@ and its square, as in the rules' own
// example (R@h8); a capture is R, the square it leaves, x and the square it
// takes (Rc4xd5); the pie rule's swap is "swap". Parse also reads a capture
// without the square left (Rxd5), and a bare square (d5), which is the one
// legal move to that square, a placement or a capture.

func harvestFormat(mv state.Selection) string {
	switch mv.Action {
	case catalog.ActionSwap:
		return "swap"
	case actDrop:
		return "R@" + string(mv.To)
	}
	return "R" + string(mv.From) + "x" + string(mv.To)
}

var (
	harvestDrop    = regexp.MustCompile(`^R?@([a-h][1-8])$`)
	harvestCapture = regexp.MustCompile(`^R?([a-h][1-8])?([x-]?)([a-h][1-8])$`)
)

func harvestParse(text string) (state.Selection, error) {
	t := strings.TrimRight(strings.TrimSpace(text), "+#!?")
	if strings.EqualFold(t, "swap") {
		return state.Selection{Action: catalog.ActionSwap}, nil
	}
	if m := harvestDrop.FindStringSubmatch(t); m != nil {
		return state.Selection{Action: actDrop, Piece: pieceReaper, To: board.PositionID(m[1])}, nil
	}
	if m := harvestCapture.FindStringSubmatch(t); m != nil {
		to := board.PositionID(m[3])
		if m[1] == "" && m[2] == "" {
			// A bare square: a placement or a capture, whichever is legal.
			return state.Selection{To: to}, nil
		}
		return state.Selection{Action: actMove, Piece: pieceReaper, From: board.PositionID(m[1]), To: to, Aim: to}, nil
	}
	return state.Selection{}, fmt.Errorf("chess: cannot read %q as a move (try R@e4, Rc4xd5 or swap)", text)
}

// harvestGestures: a Reaper is placed by clicking its square, and captures
// by clicking itself and then what it takes; the swap is a button.
func harvestGestures(mv state.Selection) []state.Gesture {
	pos := func(id board.PositionID) state.Gesture {
		return state.Gesture{Kind: state.GesturePos, Value: string(id)}
	}
	switch mv.Action {
	case catalog.ActionSwap:
		return []state.Gesture{{Kind: state.GestureAction, Value: catalog.ActionSwap}}
	case actDrop:
		return []state.Gesture{pos(mv.To)}
	}
	return []state.Gesture{pos(mv.From), pos(mv.To)}
}

func harvestDescribe(game *catalog.CompiledGame) state.RulesetInfo {
	info := state.RulesetInfo{
		WinRules: []string{
			"Take the other Reaper to win, or leave the other player no capture to make: a Reaper on the board with nothing to capture loses.",
		},
		NotationHelp: []string{
			"Placing your Reaper is R@ and the square: R@h8.",
			"A capture is R, the square your Reaper leaves, x and the square it takes: Rc4xd5. Rxd5, or just d5, is read too.",
		},
	}
	if r := game.Definition.PieRule; r != "" && r != catalog.PieOff {
		info.NotationHelp = append(info.NotationHelp, "Blue's swap, instead of placing, is 'swap'.")
		info.Actions = []state.RulesetAction{{ID: catalog.ActionSwap, Label: "Swap sides", Hint: "Take Black, with its Reaper where it stands: the other player places the Blue Reaper."}}
	}
	return info
}

func harvestRedact(game *catalog.CompiledGame, st *state.BoardState) *state.BoardState {
	d, err := harvestDataOf(st)
	if err != nil {
		return st
	}
	c := *d
	out := st.Clone()
	out.SetExt(&harvestPublic{harvestData: &c, View: harvestView(game, st, d)})
	return out
}

func harvestView(game *catalog.CompiledGame, st *state.BoardState, d *harvestData) *View {
	v := &View{Phase: "play", ImpulseSeat: d.Turn}
	switch {
	case d.Turn == 0 && d.Reason == "reaper":
		v.Prompt = harvestLabel[d.Winner] + " took the " + harvestLabel[3-d.Winner] + " Reaper"
		return v
	case d.Turn == 0:
		v.Prompt = harvestLabel[3-d.Winner] + " had no capture to make"
		return v
	}
	p := decodeHarvest(st)
	name := harvestLabel[d.Turn]
	if p.reaper[d.Turn] < 0 {
		v.Phase = "deploy"
		v.Prompt = name + ": place your Reaper"
		v.Impulse = "Place your Reaper on any empty square."
		if harvestPieOffered(game, d, p, d.Turn) {
			v.Prompt = name + ": place your Reaper, or swap and take Black"
			v.Impulse = "Place your Reaper on any empty square, or swap and take Black."
		}
		return v
	}
	v.Prompt = name + " to capture"
	v.Impulse = "Capture a gravestone or the other Reaper."
	return v
}

// harvestHeuristic values a position for seat in [-1, 1]: a finished game
// by its result, the side to move able to take the other Reaper as won, and
// otherwise how many more captures seat's Reaper has than the other's.
func harvestHeuristic(st *state.BoardState, seat int) float64 {
	d, err := harvestDataOf(st)
	if err != nil {
		return 0
	}
	if d.Turn == 0 {
		if d.Winner == seat {
			return 1
		}
		return -1
	}
	p := decodeHarvest(st)
	mine, theirs := p.targets(seat), p.targets(3-seat)
	foe := p.reaper[3-seat]
	for _, g := range mine {
		if g == foe && d.Turn == seat {
			return 0.9
		}
	}
	for _, g := range theirs {
		if g == p.reaper[seat] && d.Turn != seat {
			return -0.9
		}
	}
	x := float64(len(mine)-len(theirs)) / 16
	return max(-0.8, min(0.8, x))
}
