package dicechess

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/noderunner/bingle/internal/engine/state"
)

// Seats: White moves first.
const (
	white = 1
	black = 2
)

// The board is 12×12: a square is rank*size + file, a1 = 0, l12 = 143.
const (
	size    = 12
	squares = size * size
)

// Piece kinds, numbered as the die that moves them: 1 pawn ... 6 king.
const (
	kNone uint8 = iota
	kPawn
	kKnight
	kBishop
	kRook
	kQueen
	kKing
)

// kindName is a kind's key in the definition's pieces, and kindLetter its
// letter in the notation (a pawn has none).
var (
	kindName   = [...]string{"", "pawn", "knight", "bishop", "rook", "queen", "king"}
	kindLetter = [...]string{"", "", "N", "B", "R", "Q", "K"}
	sideColor  = [3]string{"", "white", "black"}
	sideLabel  = [3]string{"", "White", "Black"}
)

func kindOf(name string) uint8 {
	for k := kPawn; k <= kKing; k++ {
		if kindName[k] == name {
			return k
		}
	}
	return kNone
}

func kindOfLetter(l byte) uint8 {
	for k := kKnight; k <= kKing; k++ {
		if kindLetter[k][0] == l {
			return k
		}
	}
	return kNone
}

func sideOf(color string) uint8 {
	switch color {
	case "white":
		return white
	case "black":
		return black
	}
	return 0
}

func other(seat int) int { return 3 - seat }

// sideOfSeat is the side seat plays, and false for any number that is not
// White's or Black's seat. Every seat number that reaches the board goes
// through it, so none is narrowed to a side unchecked.
func sideOfSeat(seat int) (uint8, bool) {
	switch seat {
	case white:
		return white, true
	case black:
		return black, true
	}
	return 0, false
}

// cellName is a square's name: a file a–l and a rank 1–12.
func cellName(g int) string {
	return string(rune('a'+g%size)) + strconv.Itoa(g/size+1)
}

// cellOf reads a square's name.
func cellOf(s string) (int, bool) {
	if len(s) < 2 || len(s) > 3 || s[0] < 'a' || s[0] >= 'a'+size {
		return 0, false
	}
	r, err := strconv.ParseUint(s[1:], 10, 8)
	if err != nil || r < 1 || r > size || s[1] == '0' {
		return 0, false
	}
	return int(r-1)*size + int(s[0]-'a'), true
}

// Die is one of the four dice of the turn: its number (1 pawn, 2 knight, 3
// bishop, 4 rook, 5 queen, 6 king) and whether a piece has moved for it.
type Die struct {
	Value int  `json:"value"`
	Used  bool `json:"used,omitempty"`
}

// Data is the game's own part of a position; the pieces are on the board.
type Data struct {
	// Turn is the seat to move, 0 once the game is over.
	Turn int `json:"turn"`
	// Dice are the four dice of the turn, thrown for Turn when the other
	// seat's turn ended.
	Dice []Die `json:"dice"`
	// RNG is the dice generator's state, from which the next throw comes:
	// secret in every view (Redact), and redrawn for the bots (Determinize).
	RNG uint64 `json:"rng"`
	// Quiet counts the moves (whole turns, of either seat) since the last
	// one with a capture or a pawn move: DrawMoves of them draw the game.
	Quiet int `json:"quiet,omitempty"`
	// Active says the turn under way has captured or moved a pawn already.
	Active bool `json:"active,omitempty"`
	// The result of a finished game: "kings" when the last king of a side
	// was taken, "quiet" for the draw.
	Winner int    `json:"winner,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// CloneExt implements state.ExtClone.
func (d *Data) CloneExt() any { return d.clone() }

func (d *Data) clone() *Data {
	c := *d
	c.Dice = append([]Die(nil), d.Dice...)
	return &c
}

// publicExt is a position as clients get it: the data, with the generator
// hidden, and the derived view.
type publicExt struct {
	*Data
	View *View `json:"view"`
}

// CloneExt implements state.ExtClone for positions with a view.
func (p *publicExt) CloneExt() any { return &publicExt{Data: p.clone(), View: p.View} }

func dataOf(st *state.BoardState) (*Data, error) {
	switch v := st.Ext().(type) {
	case *Data:
		return v, nil
	case *publicExt:
		return v.Data, nil
	case json.RawMessage:
		d := &Data{}
		if err := json.Unmarshal(v, d); err != nil {
			return nil, fmt.Errorf("dicechess: bad position payload: %w", err)
		}
		return d, nil
	case nil:
		return nil, fmt.Errorf("dicechess: the position carries no game data")
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("dicechess: %w", err)
		}
		d := &Data{}
		if err := json.Unmarshal(raw, d); err != nil {
			return nil, fmt.Errorf("dicechess: %w", err)
		}
		return d, nil
	}
}
