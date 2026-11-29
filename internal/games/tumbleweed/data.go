package tumbleweed

import (
	"encoding/json"
	"fmt"

	"github.com/noderunner/bingle/internal/engine/state"
)

// Data is the game's own part of a position. The stacks are on the board, a
// stack of height n as n tokens of its colour.
type Data struct {
	// Turn is the seat to move, 0 once the game is over.
	Turn int `json:"turn"`
	// Opening counts the opening stacks placed (0, 1 or 2): Red's first
	// impulse places one stack of each colour, Red's first.
	Opening int `json:"opening"`
	// Turns counts the turns each seat has taken (index seat-1): White's
	// first may be the pie rule's swap.
	Turns [2]int `json:"turns"`
	// Passes counts the turns passed in a row: two end the game.
	Passes int `json:"passes,omitempty"`
	// Last is where the last stack was placed, for the page to mark.
	Last string `json:"last,omitempty"`

	Winner int    `json:"winner,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Score is each seat's score once the game is over (index seat-1).
	Score [2]int `json:"score,omitempty"`
	// Events narrates what the last selection did.
	Events []string `json:"events,omitempty"`
}

// CloneExt implements state.ExtClone.
func (d *Data) CloneExt() any { return d.clone() }

// publicExt is a position with the derived view attached, as clients get it.
type publicExt struct {
	*Data
	View *View `json:"view"`
}

// CloneExt implements state.ExtClone for positions with a view.
func (p *publicExt) CloneExt() any { return &publicExt{Data: p.clone(), View: p.View} }

func (d *Data) clone() *Data {
	c := *d
	c.Events = append([]string(nil), d.Events...)
	return &c
}

// dataOf reads the game's part of a position.
func dataOf(st *state.BoardState) (*Data, error) {
	switch v := st.Ext().(type) {
	case *Data:
		return v, nil
	case *publicExt:
		return v.Data, nil
	case nil:
		return nil, fmt.Errorf("tumbleweed: the position carries no game data")
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("tumbleweed: %w", err)
		}
		d := &Data{}
		if err := json.Unmarshal(raw, d); err != nil {
			return nil, fmt.Errorf("tumbleweed: %w", err)
		}
		return d, nil
	}
}

// The owners of a stack: a seat, or neutral.
const (
	red     = 1
	white   = 2
	neutral = 3
)

// colorOf is the colour of an owner's tokens, and ownerOf the other way.
var colorOf = [4]string{"", "red", "white", "grey"}

func ownerOf(color string) int {
	for o, c := range colorOf {
		if o > 0 && c == color {
			return o
		}
	}
	return 0
}

// seatLabel names a seat the way the rules do.
func seatLabel(seat int) string {
	if seat == red {
		return "Red"
	}
	return "White"
}

func other(seat int) int { return 3 - seat }
