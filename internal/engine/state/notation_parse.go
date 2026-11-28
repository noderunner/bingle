package state

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
)

// ParseMove parses text in game's notation (see FormatMove) into a Move. It
// only checks syntax and that named squares exist; legality is Apply's job.
// A bare position-less token, or one the game's notation cannot express,
// yields an error.
func ParseMove(game *catalog.CompiledGame, text string) (Selection, error) {
	if rs, ok := RulesetOf(game); ok {
		return rs.Parse(game, text)
	}
	s := strings.TrimSpace(text)
	// Strip annotation marks PTN allows: "!", "?", "'" and the "*"
	// flatten marker.
	s = strings.TrimRight(s, "!?'*")
	if s == "" {
		return Selection{}, fmt.Errorf("state: empty move")
	}

	if game.Patience != nil {
		return parsePatience(s)
	}

	forms := [...]notationForm{
		parseWord, parsePTNToken, parseCardMove, parseBareSquare, parsePlacement,
		parseSlideWithAim, parseStackMove, parseJump, parseStep,
	}
	for _, form := range forms {
		if mv, ok, err := form(game, s, text); ok {
			return mv, err
		}
	}
	return Selection{}, fmt.Errorf("state: cannot parse move %q in this game's notation", text)
}

// A notationForm reads s, the text trimmed of spaces and annotation marks, as
// one form of notation. ok says the form claims the text: its selection or
// error is then ParseMove's answer, and no later form is tried.
type notationForm func(game *catalog.CompiledGame, s, text string) (mv Selection, ok bool, err error)

// parseWord reads the words swap, done and pass.
func parseWord(game *catalog.CompiledGame, s, _ string) (Selection, bool, error) {
	if strings.EqualFold(s, "swap") {
		for _, a := range game.Actions {
			if a.Type == catalog.ActionSwap {
				return Selection{Action: a.ID}, true, nil
			}
		}
		return Selection{}, true, fmt.Errorf("state: this game has no swap action")
	}

	if strings.EqualFold(s, catalog.ActionDone) {
		if _, ok := game.Action(catalog.ActionDone); ok {
			return Selection{Action: catalog.ActionDone}, true, nil
		}
		return Selection{}, true, fmt.Errorf("state: this game's turn is one selection: there is nothing to end with done")
	}

	if strings.EqualFold(s, "pass") {
		for _, a := range game.Actions {
			if a.Type == catalog.ActionPass {
				return Selection{Action: a.ID}, true, nil
			}
		}
		return Selection{}, true, fmt.Errorf("state: this game has no pass action")
	}
	return Selection{}, false, nil
}

// parsePTNToken reads PTN in a game written in it (see parsePTN).
func parsePTNToken(game *catalog.CompiledGame, s, _ string) (Selection, bool, error) {
	if game.Definition.Notation != "ptn" {
		return Selection{}, false, nil
	}
	mv, ok, err := parsePTN(game, s)
	return mv, ok || err != nil, err
}

// parseCardMove reads a card move: card:from-to, or card:pass (ADR 0120).
func parseCardMove(game *catalog.CompiledGame, s, text string) (Selection, bool, error) {
	g := game.Board
	if i := strings.IndexByte(s, ':'); i > 0 && game.Cards != nil && game.Cards.Type(s[:i]) != nil {
		for _, a := range game.Actions {
			if a.Type != catalog.ActionCardMove {
				continue
			}
			card, rest := s[:i], s[i+1:]
			if strings.EqualFold(rest, "pass") {
				return Selection{Action: a.ID, Card: card}, true, nil
			}
			from, to, ok := strings.Cut(rest, "-")
			if !ok || !g.HasPosition(board.PositionID(from)) || !g.HasPosition(board.PositionID(to)) {
				return Selection{}, true, fmt.Errorf("state: cannot read %q as a card move (card:from-to)", text)
			}
			return Selection{Action: a.ID, Card: card, From: board.PositionID(from), To: board.PositionID(to)}, true, nil
		}
	}
	return Selection{}, false, nil
}

// parseBareSquare reads a bare square as a placement when exactly one place
// action exists and it places a single kind of piece.
func parseBareSquare(game *catalog.CompiledGame, s, _ string) (Selection, bool, error) {
	g := game.Board
	if g.HasPosition(board.PositionID(s)) {
		var only *catalog.ResolvedAction
		count := 0
		for i := range game.Actions {
			if game.Actions[i].Type == catalog.ActionPlace {
				count++
				only = &game.Actions[i]
			}
		}
		if count == 1 && len(only.Pieces) == 1 {
			return Selection{Action: only.ID, Piece: only.Pieces[0], To: board.PositionID(s)}, true, nil
		}
	}
	return Selection{}, false, nil
}

// parsePlacement reads a placement "piece@to".
func parsePlacement(game *catalog.CompiledGame, s, _ string) (Selection, bool, error) {
	g := game.Board
	if i := strings.Index(s, "@"); i >= 0 {
		piece, to := s[:i], board.PositionID(s[i+1:])
		if !g.HasPosition(to) {
			return Selection{}, true, fmt.Errorf("state: unknown position %q", to)
		}
		mv := Selection{Piece: piece, To: to}
		for _, a := range game.Actions {
			if a.Type == catalog.ActionPlace {
				mv.Action = a.ID
				break
			}
		}
		if mv.Action == "" {
			return Selection{}, true, fmt.Errorf("state: game has no place action")
		}
		if piece == "" {
			mv.Piece = ""
		}
		return mv, true, nil
	}
	return Selection{}, false, nil
}

// parseSlideWithAim reads a slide with a follow-up "from-to/aim", in a game
// whose slide has one.
func parseSlideWithAim(game *catalog.CompiledGame, s, text string) (Selection, bool, error) {
	g := game.Board
	if i := strings.LastIndex(s, "/"); i > 0 && !strings.Contains(s[i:], ">") {
		var slide *catalog.ResolvedAction
		for k := range game.Actions {
			if game.Actions[k].Type == catalog.ActionSlide && game.Actions[k].Then != nil {
				slide = &game.Actions[k]
				break
			}
		}
		if slide != nil {
			aim := board.PositionID(s[i+1:])
			left := s[:i]
			for k := 0; k < len(left); k++ {
				if left[k] != '-' {
					continue
				}
				from, to := board.PositionID(left[:k]), board.PositionID(left[k+1:])
				if g.HasPosition(from) && g.HasPosition(to) && g.HasPosition(aim) {
					return Selection{Action: slide.ID, From: from, To: to, Aim: aim}, true, nil
				}
			}
			return Selection{}, true, fmt.Errorf("state: cannot parse slide %q (expected from-to/aim)", text)
		}
	}
	return Selection{}, false, nil
}

// parseStackMove reads a stack move "from/count>p:n>p:n".
func parseStackMove(game *catalog.CompiledGame, s, _ string) (Selection, bool, error) {
	g := game.Board
	if i := strings.Index(s, "/"); i >= 0 {
		from := board.PositionID(s[:i])
		if !g.HasPosition(from) {
			return Selection{}, true, fmt.Errorf("state: unknown position %q", from)
		}
		rest := strings.Split(s[i+1:], ">")
		count, err := strconv.Atoi(rest[0])
		if err != nil {
			return Selection{}, true, fmt.Errorf("state: bad stack move %q: count %q", s, rest[0])
		}
		mv := Selection{From: from, Count: count}
		for _, part := range rest[1:] {
			kv := strings.SplitN(part, ":", 2)
			pos := board.PositionID(kv[0])
			if !g.HasPosition(pos) {
				return Selection{}, true, fmt.Errorf("state: unknown position %q", pos)
			}
			drop := 1
			if len(kv) == 2 {
				if drop, err = strconv.Atoi(kv[1]); err != nil {
					return Selection{}, true, fmt.Errorf("state: bad stack move %q: drop %q", s, kv[1])
				}
			}
			mv.Path = append(mv.Path, pos)
			mv.Drops = append(mv.Drops, drop)
		}
		mv, err = mv.Normalize(game)
		return mv, true, err
	}
	return Selection{}, false, nil
}

// parseJump reads a jump "fromxland[xland...]", in a game that has one.
func parseJump(game *catalog.CompiledGame, s, _ string) (Selection, bool, error) {
	g := game.Board
	if strings.Contains(s, "x") {
		hasJump := false
		for _, a := range game.Actions {
			if a.Type == catalog.ActionJump {
				hasJump = true
			}
		}
		parts := strings.Split(s, "x")
		if hasJump && len(parts) >= 2 {
			ok := true
			for _, p := range parts {
				if !g.HasPosition(board.PositionID(p)) {
					ok = false
				}
			}
			if ok {
				mv := Selection{From: board.PositionID(parts[0])}
				for _, p := range parts[1:] {
					mv.Path = append(mv.Path, board.PositionID(p))
				}
				mv, err := mv.Normalize(game)
				return mv, true, err
			}
		}
	}
	return Selection{}, false, nil
}

// parseStep reads a step "from-to". Position IDs may themselves contain '-',
// so it tries every split point.
func parseStep(game *catalog.CompiledGame, s, _ string) (Selection, bool, error) {
	g := game.Board
	for i := 0; i < len(s); i++ {
		if s[i] != '-' {
			continue
		}
		from, to := board.PositionID(s[:i]), board.PositionID(s[i+1:])
		if g.HasPosition(from) && g.HasPosition(to) {
			return Selection{Action: catalog.ActionStep, From: from, To: to}, true, nil
		}
	}
	return Selection{}, false, nil
}
