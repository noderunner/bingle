package state

import (
	"fmt"
	"slices"
	"strings"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
)

// A position laid by hand (ADR 0187): a client asks for one change at a time and is answered
// with the position it makes, so that it needs to know nothing of how a game keeps its own.

// What an ArrangeChange does.
const (
	// ArrangeRest lays aside whatever is under way (an opening, a battle), and whatever chance has
	// drawn but nobody has seen: the seat on impulse is at the start of an ordinary turn.
	ArrangeRest = "rest"
	// ArrangeClear takes everything off the board that may be put there.
	ArrangeClear = "clear"
	// ArrangePut puts one of Thing, in Color, at At; ArrangeTake takes one away, and ArrangeMove
	// has one go from At to To.
	ArrangePut  = "put"
	ArrangeTake = "take"
	ArrangeMove = "move"
	// ArrangeSet gives the setting Setting the value Value.
	ArrangeSet = "set"
	// ArrangeTurn makes it Seat's turn.
	ArrangeTurn = "turn"
	// ArrangeFight begins the fight Fight, by the selection that declares it (Arranger.Fight). It
	// is the last change of a request.
	ArrangeFight = "fight"
)

// ArrangeChange is one change to a position laid by hand.
type ArrangeChange struct {
	Do string `json:"do"`
	// Thing and Color name an ArrangeThing.
	Thing string `json:"thing,omitempty"`
	Color string `json:"color,omitempty"`
	At    string `json:"at,omitempty"`
	To    string `json:"to,omitempty"`
	// Setting names an ArrangeSetting.
	Setting string `json:"setting,omitempty"`
	Value   int    `json:"value,omitempty"`
	Seat    int    `json:"seat,omitempty"`
	// Fight names an ArrangeFightDef.
	Fight string `json:"fight,omitempty"`
}

// ArrangeKit is what may be changed of a position laid by hand, as it stands.
type ArrangeKit struct {
	Things   []ArrangeThing    `json:"things"`
	Settings []ArrangeSetting  `json:"settings,omitempty"`
	Fights   []ArrangeFightDef `json:"fights,omitempty"`
}

// ArrangeThing may be put at a position: a piece, or something else that the game marks one with.
type ArrangeThing struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Color is whose it is, empty for nobody's.
	Color string `json:"color,omitempty"`
	// Piece is the kind of piece it is; Badge, for what is no piece, the key of the game's legend
	// (display.badges) a position that has it is marked with.
	Piece string `json:"piece,omitempty"`
	Badge string `json:"badge,omitempty"`
	// Group is a heading to list it under.
	Group string `json:"group,omitempty"`
	// Left is how many more may be put; absent where there is no end of them.
	Left *int `json:"left,omitempty"`
}

// ArrangeSetting is a number that goes with the position and is not on the board: something a
// seat has, or (Seat 0) the game. One of 0 or 1 is something it has or has not.
type ArrangeSetting struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Group string `json:"group,omitempty"`
	Seat  int    `json:"seat,omitempty"`
	Value int    `json:"value"`
	Most  int    `json:"most"`
}

// ArrangeFightDef is a fight that may begin where the pieces stand.
type ArrangeFightDef struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	At    string `json:"at"`
	// Seat attacks.
	Seat int `json:"seat"`
}

// Arranger is implemented by rulesets whose positions may be laid by hand.
type Arranger interface {
	// ArrangeKit says what may be changed of st.
	ArrangeKit(game *catalog.CompiledGame, st *BoardState) ArrangeKit
	// Arrange returns the position a change makes of st, which it leaves as it is. A change that
	// cannot be made is an error in the player's words (RefuseArrange). It is never ArrangeFight.
	Arrange(game *catalog.CompiledGame, st *BoardState, c ArrangeChange) (*BoardState, error)
	// Fight returns st made ready for a fight of its kit, whose turn that makes it, and the
	// selection that declares it, legal there.
	Fight(game *catalog.CompiledGame, st *BoardState, id string) (*BoardState, int, Selection, error)
	// AtRest says nothing is under way in st: it is as ArrangeRest leaves one.
	AtRest(game *catalog.CompiledGame, st *BoardState) bool
}

// ArrangeError refuses a change, in words for the player who asked for it.
type ArrangeError struct{ Words string }

func (e *ArrangeError) Error() string { return e.Words }

// RefuseArrange is an ArrangeError.
func RefuseArrange(format string, args ...any) error {
	return &ArrangeError{Words: fmt.Sprintf(format, args...)}
}

// Arranges says positions of game may be laid by hand: its ruleset is an Arranger, or it is a
// declared game of pieces on a board (one with cards, or turns of several parts, is not).
func Arranges(game *catalog.CompiledGame) bool {
	if rs, ok := RulesetOf(game); ok {
		_, ok := rs.(Arranger)
		return ok
	}
	def := game.Definition
	return def.Cards == nil && def.Patience == nil && len(game.Pieces) > 0
}

// ArrangeKitOf says what may be changed of st.
func ArrangeKitOf(game *catalog.CompiledGame, st *BoardState) ArrangeKit {
	if rs, ok := RulesetOf(game); ok {
		if a, ok := rs.(Arranger); ok {
			return a.ArrangeKit(game, st)
		}
		return ArrangeKit{Things: []ArrangeThing{}}
	}
	return declaredKit(game, st)
}

// Fight makes st ready for a fight of its kit and says the selection that declares it, and whose.
func Fight(game *catalog.CompiledGame, st *BoardState, id string) (*BoardState, int, Selection, error) {
	if rs, ok := RulesetOf(game); ok {
		if a, ok := rs.(Arranger); ok {
			ready, seat, sel, err := a.Fight(game, st, id)
			return uncounted(ready, err), seat, sel, err
		}
	}
	return nil, 0, Selection{}, RefuseArrange("There are no fights in this game")
}

// Arrange returns the position a change other than ArrangeFight makes of st.
func Arrange(game *catalog.CompiledGame, st *BoardState, c ArrangeChange) (*BoardState, error) {
	if !Arranges(game) {
		return nil, RefuseArrange("Positions of %q are not laid by hand", game.Definition.ID)
	}
	arrange := arrangeDeclared
	if rs, ok := RulesetOf(game); ok {
		arrange = rs.(Arranger).Arrange
	}
	out, err := arrange(game, st, c)
	return uncounted(out, err), err
}

// uncounted has no selection played yet in a position laid by hand, so that what is played from it
// is counted from one, as a game's is: an event log tells which selection did what by that number.
func uncounted(st *BoardState, err error) *BoardState {
	if err != nil {
		return nil
	}
	if st.Ply() != 0 {
		st = st.Clone()
		st.SetPly(0)
	}
	return st
}

// AtRest says nothing is under way in st.
func AtRest(game *catalog.CompiledGame, st *BoardState) bool {
	if rs, ok := RulesetOf(game); ok {
		if a, ok := rs.(Arranger); ok {
			return a.AtRest(game, st)
		}
	}
	return st.Turn() == nil
}

// --- a declared game -----------------------------------------------------------------------------

// poolOf is the reserve pool a kind of piece is drawn from; false for one no reserve holds.
func poolOf(game *catalog.CompiledGame, piece string) (string, bool) {
	pool := game.Definition.Pieces[piece].Pool
	if pool == "" {
		pool = piece
	}
	_, ok := game.Definition.Reserves[pool]
	return pool, ok
}

func stacks(game *catalog.CompiledGame) bool {
	return slices.ContainsFunc(game.Definition.Actions, func(a dsl.ActionDef) bool { return a.Type == "move-stack" })
}

func declaredKit(game *catalog.CompiledGame, st *BoardState) ArrangeKit {
	kit := ArrangeKit{Things: []ArrangeThing{}}
	names := make([]string, 0, len(game.Definition.Pieces))
	for name := range game.Definition.Pieces {
		names = append(names, name)
	}
	slices.Sort(names)
	put := func(color string, seated bool) {
		for _, name := range names {
			def := game.Definition.Pieces[name]
			if def.Color != "" && def.Color != color {
				continue
			}
			label := def.Label
			if label == "" {
				label = strings.ToUpper(name[:1]) + name[1:]
			}
			t := ArrangeThing{ID: name, Label: label, Color: color, Piece: name}
			if pool, ok := poolOf(game, name); ok && seated {
				left := st.Reserve(color, pool)
				t.Left = &left
			}
			kit.Things = append(kit.Things, t)
		}
	}
	for _, seat := range game.Definition.Seats {
		put(seat.Color, true)
		for _, c := range seat.Colors {
			if c != seat.Color {
				put(c, false)
			}
		}
	}
	for _, c := range game.Definition.ExtraColors {
		put(c, false)
	}
	return kit
}

func arrangeDeclared(game *catalog.CompiledGame, before *BoardState, c ArrangeChange) (*BoardState, error) {
	st := before.Clone()
	st.turn, st.passes, st.prev = nil, 0, ""
	// back returns a piece taken off the board to its seat's reserve, where it has one.
	back := func(o Occupant) {
		if pool, ok := poolOf(game, o.Piece); ok && isSeatColor(game, o.Color) {
			st.SetReserve(o.Color, pool, st.Reserve(o.Color, pool)+1)
		}
	}
	at := board.PositionID(c.At)
	if c.Do == ArrangePut || c.Do == ArrangeTake || c.Do == ArrangeMove {
		if !game.Board.HasPosition(at) {
			return nil, RefuseArrange("There is no %q on the board", c.At)
		}
	}
	take := func() error {
		stack := st.Stack(at)
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i] == (Occupant{Piece: c.Thing, Color: c.Color}) {
				st.SetStack(at, slices.Delete(slices.Clone(stack), i, i+1))
				return nil
			}
		}
		return RefuseArrange("There is no such piece at %s", c.At)
	}
	lay := func(to board.PositionID) {
		if !stacks(game) {
			for _, o := range st.Stack(to) {
				back(o)
			}
			st.Remove(to)
		}
		st.Push(to, Occupant{Piece: c.Thing, Color: c.Color})
	}
	switch c.Do {
	case ArrangeRest, ArrangeTurn:
		// Whose turn it is goes beside a declared game's position, not in it.
	case ArrangeClear:
		for _, id := range st.Occupied() {
			for _, o := range st.Stack(id) {
				back(o)
			}
			st.Remove(id)
		}
	case ArrangePut:
		things := declaredKit(game, st).Things
		i := slices.IndexFunc(things, func(t ArrangeThing) bool { return t.ID == c.Thing && t.Color == c.Color })
		if i < 0 {
			return nil, RefuseArrange("The game has no %s %s", c.Color, c.Thing)
		}
		if left := things[i].Left; left != nil {
			if *left == 0 {
				return nil, RefuseArrange("No %s is left", things[i].Label)
			}
			pool, _ := poolOf(game, c.Thing)
			st.SetReserve(c.Color, pool, *left-1)
		}
		lay(at)
	case ArrangeTake:
		if err := take(); err != nil {
			return nil, err
		}
		back(Occupant{Piece: c.Thing, Color: c.Color})
	case ArrangeMove:
		to := board.PositionID(c.To)
		if !game.Board.HasPosition(to) {
			return nil, RefuseArrange("There is no %q on the board", c.To)
		}
		if err := take(); err != nil {
			return nil, err
		}
		lay(to)
	default:
		return nil, RefuseArrange("%q is no change to a position of this game", c.Do)
	}
	return st, nil
}

func isSeatColor(game *catalog.CompiledGame, color string) bool {
	for _, s := range game.Definition.Seats {
		if s.Color == color {
			return true
		}
	}
	return false
}
