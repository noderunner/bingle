package council

import (
	"fmt"
	"slices"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/engine/state"
)

// Positions of the fixture laid by hand (state.Arranger): an envoy of each house, its claims,
// which are marks and no pieces, and a quarrel, which is a claim that another house may object to.

const claimed = "claimed"

// ArrangeKit implements state.Arranger.
func (rs *Ruleset) ArrangeKit(game *catalog.CompiledGame, st *state.BoardState) state.ArrangeKit {
	kit := state.ArrangeKit{Things: []state.ArrangeThing{}}
	d, err := dataOf(st)
	if err != nil {
		return kit
	}
	for _, s := range game.Definition.Seats {
		left := 1
		if d.Envoys[s.Seat] != "" {
			left = 0
		}
		kit.Things = append(kit.Things,
			state.ArrangeThing{ID: piece, Label: "Envoy", Color: s.Color, Piece: piece, Group: "Envoys", Left: &left},
			state.ArrangeThing{ID: claimed, Label: "Claim", Color: s.Color, Badge: claimed, Group: "Claims"})
		kit.Settings = append(kit.Settings, state.ArrangeSetting{ID: fmt.Sprintf("claims-%d", s.Seat), Label: "Claims",
			Seat: s.Seat, Value: len(d.Claims[s.Seat]), Most: 2})
		if at := d.Envoys[s.Seat]; at != "" && claimedBy(d, at) == 0 && len(d.Claims[s.Seat]) < 2 && rs.asks(game, d, s.Seat) {
			kit.Fights = append(kit.Fights, state.ArrangeFightDef{ID: fmt.Sprintf("quarrel-%d", s.Seat), Label: "Quarrel with " + s.Label,
				At: at, Seat: s.Seat})
		}
	}
	return kit
}

// asks says a claim of seat's asks another house something.
func (rs *Ruleset) asks(game *catalog.CompiledGame, d *Data, seat int) bool {
	return slices.ContainsFunc(game.Definition.Seats, func(s dsl.SeatDef) bool {
		return s.Seat != seat && len(held(game, d, s.Seat)) > 0
	})
}

// Fight implements state.Arranger.
func (rs *Ruleset) Fight(game *catalog.CompiledGame, before *state.BoardState, id string) (*state.BoardState, int, state.Selection, error) {
	for _, f := range rs.ArrangeKit(game, before).Fights {
		if f.ID == id {
			st, err := rs.Arrange(game, before, state.ArrangeChange{Do: state.ArrangeTurn, Seat: f.Seat})
			return st, f.Seat, state.Selection{Action: actClaim, To: board.PositionID(f.At)}, err
		}
	}
	return nil, 0, state.Selection{}, state.RefuseArrange("There is no such quarrel.")
}

// Arrange implements state.Arranger.
func (rs *Ruleset) Arrange(game *catalog.CompiledGame, before *state.BoardState, c state.ArrangeChange) (*state.BoardState, error) {
	was, err := dataOf(before)
	if err != nil {
		return nil, err
	}
	d, st := was.clone(), before.Clone()
	seat := 0
	for _, s := range game.Definition.Seats {
		if s.Color == c.Color {
			seat = s.Seat
		}
	}
	there := func(at string) error {
		if !game.Board.HasPosition(board.PositionID(at)) {
			return state.RefuseArrange("There is no area %q.", at)
		}
		return nil
	}
	switch c.Do {
	case state.ArrangeRest:
		d.Window = nil
	case state.ArrangeClear:
		d.Window, d.Envoys, d.Claims = nil, map[int]string{}, map[int][]string{}
	case state.ArrangeTurn:
		d.Turn, d.Window = c.Seat, nil
	case state.ArrangePut:
		if err := there(c.At); err != nil {
			return nil, err
		}
		switch {
		case seat != 0 && c.Thing == claimed:
			d.Claims[seat] = append(d.Claims[seat], c.At)
		case seat != 0 && c.Thing == piece && d.Envoys[seat] == "":
			d.Envoys[seat] = c.At
		default:
			return nil, state.RefuseArrange("The %s envoy is on the map.", c.Color)
		}
	case state.ArrangeTake:
		switch i := slices.Index(d.Claims[seat], c.At); {
		case c.Thing == claimed && i >= 0:
			d.Claims[seat] = slices.Delete(d.Claims[seat], i, i+1)
		case c.Thing == piece && d.Envoys[seat] == c.At:
			delete(d.Envoys, seat)
		default:
			return nil, state.RefuseArrange("There is none at %s.", c.At)
		}
	case state.ArrangeMove:
		if err := there(c.To); err != nil {
			return nil, err
		}
		if c.Thing != piece || seat == 0 || d.Envoys[seat] != c.At {
			return nil, state.RefuseArrange("There is none at %s.", c.At)
		}
		d.Envoys[seat] = c.To
	default:
		return nil, state.RefuseArrange("%q is no change to a council.", c.Do)
	}
	save(game, st, d)
	return st, nil
}

// AtRest implements state.Arranger.
func (rs *Ruleset) AtRest(game *catalog.CompiledGame, st *state.BoardState) bool {
	d, err := dataOf(st)
	return err != nil || d.Window == nil
}
