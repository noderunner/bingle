package dicechess

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// A selection is one piece's move in long algebraic notation, as chess
// writes it (ADR 0144): the piece's letter (none for a pawn), the square it
// leaves, - or x for a capture, the square it reaches, and = with what a pawn
// becomes. The end of a turn with dice left unused is "done". A move is its
// selections joined by "; ".
//
//	f6-f7  Nb2-c4  Rd1xd7  g11-g12=Q  done

// Format renders mv.
func (rs *Ruleset) Format(game *catalog.CompiledGame, mv state.Selection) string {
	if mv.Action == actDone {
		return actDone
	}
	var b strings.Builder
	if k := kindOf(mv.Piece); k != kNone {
		b.WriteString(kindLetter[k])
	}
	b.WriteString(string(mv.From))
	if mv.Aim != "" {
		b.WriteByte('x')
	} else {
		b.WriteByte('-')
	}
	b.WriteString(string(mv.To))
	if k := kindOf(mv.Action); k != kNone {
		b.WriteString("=" + kindLetter[k])
	}
	return b.String()
}

const square = `[a-l](?:1[0-2]|[1-9])`

var longForm = regexp.MustCompile(`^([KQRBNP]?)(` + square + `)([-x])(` + square + `)(?:=?([QRBNqrbn]))?$`)

// Parse reads a selection written as Format writes it.
func (rs *Ruleset) Parse(game *catalog.CompiledGame, text string) (state.Selection, error) {
	t := strings.TrimRight(strings.TrimSpace(text), "+#!?")
	if strings.EqualFold(t, actDone) {
		return doneSelection, nil
	}
	m := longForm.FindStringSubmatch(t)
	if m == nil {
		return state.Selection{}, fmt.Errorf("dicechess: cannot read %q as a move (try f6-f7, Nb2-c4, Rd1xd7, g11-g12=Q or done)", text)
	}
	piece := kindName[kPawn]
	if m[1] != "" && m[1] != "P" {
		piece = kindName[kindOfLetter(m[1][0])]
	}
	sel := state.Selection{Action: actMove, Piece: piece, From: board.PositionID(m[2]), To: board.PositionID(m[4])}
	if m[3] == "x" {
		sel.Aim = sel.To
	}
	if m[5] != "" {
		sel.Action = kindName[kindOfLetter(strings.ToUpper(m[5])[0])]
	}
	return sel, nil
}

// Gestures: a piece is moved by clicking it and then its square, and a pawn's
// promotion by naming what it becomes; the end of the turn is a button.
func (rs *Ruleset) Gestures(game *catalog.CompiledGame, mv state.Selection) []state.Gesture {
	if mv.Action == actDone {
		return []state.Gesture{{Kind: state.GestureAction, Value: actDone}}
	}
	out := []state.Gesture{{Kind: state.GesturePos, Value: string(mv.From)}, {Kind: state.GesturePos, Value: string(mv.To)}}
	if kindOf(mv.Action) != kNone {
		out = append(out, state.Gesture{Kind: state.GestureAction, Value: mv.Action})
	}
	return out
}

// exampleTurn is a whole first turn from the start of seed 1: the first
// selection offered each time, until the turn ends.
func (rs *Ruleset) exampleTurn(game *catalog.CompiledGame) string {
	st, err := rs.Start(game, 1)
	if err != nil {
		return ""
	}
	var parts []string
	for range Dice + 1 {
		moves := rs.Legal(game, st, white)
		if len(moves) == 0 {
			break
		}
		res, err := rs.Apply(game, st, white, moves[0])
		if err != nil {
			return ""
		}
		parts = append(parts, res.Notation)
		if res.NextImpulseSeat != white || res.GameEnded {
			return strings.Join(parts, "; ")
		}
		st = res.NewState
	}
	return ""
}

// Describe labels the decisions for clients.
func (rs *Ruleset) Describe(game *catalog.CompiledGame) state.RulesetInfo {
	info := state.RulesetInfo{
		WinRules: []string{
			"Take all four of the other side's kings to win. There is no check: a king is taken like any other piece.",
			fmt.Sprintf("%d moves in a row, of either side, with no capture and no pawn move draw the game.", DrawMoves),
		},
		NotationHelp: []string{
			"A piece's move is its letter (none for a pawn), the square it leaves, - or x for a capture, and the square it reaches: f6-f7, Nb2-c4, Rd1xd7.",
			"A pawn reaching the last rank names what it becomes: g11-g12=Q. 'done' ends the turn with the dice left unused.",
			"A turn's moves are joined by '; ': f6-f7; Nb2-c4; done.",
			"Pieces: K king, Q queen, R rook, B bishop, N knight.",
		},
		Actions: []state.RulesetAction{{ID: actDone, Label: "End turn", Hint: "Leave the dice that are left unused."}},
	}
	if turn := rs.exampleTurn(game); turn != "" {
		info.NotationHelp = append(info.NotationHelp, "Example of a legal first turn: '"+turn+"'.")
	}
	for _, k := range promoKinds {
		info.Actions = append(info.Actions, state.RulesetAction{
			ID: kindName[k], Label: strings.ToUpper(kindName[k][:1]) + kindName[k][1:], Hint: "The pawn becomes a " + kindName[k] + ".",
		})
	}
	return info
}
