package tumbleweed

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// Notation: a stack is the hex it goes on and the height it is placed at,
// e5=3 (the opening's two stacks are e5=1 and the like); a turn passed is
// "pass", and the pie rule's swap "swap". The height may be left out (e5):
// a hex has one height it can be placed at.

// Format renders mv.
func (rs *Ruleset) Format(game *catalog.CompiledGame, mv state.Selection) string {
	switch mv.Action {
	case actPass, actSwap:
		return mv.Action
	}
	if mv.Count == 0 {
		return string(mv.To)
	}
	return fmt.Sprintf("%s=%d", mv.To, mv.Count)
}

// sameMove reports whether mv is the legal move cand: the same action and
// hex, and the same height if mv gives one.
func sameMove(mv, cand state.Selection) bool {
	if mv.Action == "" && mv.To != "" {
		mv.Action = actPlace
	}
	return mv.Action == cand.Action && mv.To == cand.To && (mv.Count == 0 || mv.Count == cand.Count)
}

// Parse reads notation produced by Format (case-insensitively).
func (rs *Ruleset) Parse(game *catalog.CompiledGame, text string) (state.Selection, error) {
	t := strings.ToLower(strings.TrimSpace(text))
	switch t {
	case actPass, actSwap:
		return state.Selection{Action: t}, nil
	}
	hex, height, hasHeight := strings.Cut(t, "=")
	sel := state.Selection{Action: actPlace, Piece: token, To: board.PositionID(hex)}
	if !game.Board.HasPosition(sel.To) {
		return state.Selection{}, fmt.Errorf("tumbleweed: %q is not a hex of this board (expected e5=3, e5, pass or swap)", text)
	}
	if hasHeight {
		n, err := strconv.Atoi(height)
		if err != nil || n < 1 || n > 6 {
			return state.Selection{}, fmt.Errorf("tumbleweed: %q: a stack is 1 to 6 high", text)
		}
		sel.Count = n
	}
	return sel, nil
}

// Gestures: a stack is one click on its hex; a pass and a swap are buttons.
func (rs *Ruleset) Gestures(game *catalog.CompiledGame, mv state.Selection) []state.Gesture {
	switch mv.Action {
	case actPass, actSwap:
		return []state.Gesture{{Kind: state.GestureAction, Value: mv.Action}}
	}
	return []state.Gesture{{Kind: state.GesturePos, Value: string(mv.To)}}
}

// Describe labels the decisions for clients.
func (rs *Ruleset) Describe(game *catalog.CompiledGame) state.RulesetInfo {
	info := state.RulesetInfo{
		WinRules: []string{
			"Two passes in a row end the game. Each player scores the hexes they occupy and the empty hexes more of their stacks see than the opponent's; the higher score wins, and an equal score is a draw.",
			fmt.Sprintf("After %d plies an unfinished game is scored as it stands.", game.ParamInt("max_plies", 1000)),
		},
		NotationHelp: []string{
			"A stack is its hex and its height: e5=3. The height may be left out, since a hex has one height it can be placed at.",
			"Red's opening is two stacks one high, Red's then White's: e5=1; k9=1. A turn passed is 'pass', and White's swap after the opening 'swap'.",
		},
		Actions: []state.RulesetAction{
			{ID: actPass, Label: "Pass", Hint: "Place nothing this turn. Two passes in a row end the game."},
			{ID: actSwap, Label: "Swap sides", Hint: "Take Red, with the opening as it is: the opener plays on as White."},
		},
	}
	if st, err := rs.Start(game, 0); err == nil {
		if moves := rs.Legal(game, st, red); len(moves) > 0 {
			info.NotationHelp = append(info.NotationHelp, "Example of a legal first move: '"+rs.Format(game, moves[0])+"'.")
		}
	}
	return info
}
