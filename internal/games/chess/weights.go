package chess

import (
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

var _ state.Weigher = (*Ruleset)(nil)

// weights are the numbers the bots search by. value is each kind's worth in
// pawns, for the heuristic and a capture's weight; pawnAdvance is what a
// pawn gains for each rank it has come forward. A quiet move weighs 1 in a
// search (#482). A capture weighs more the more the piece taken is worth and
// the less the piece that takes it (most valuable victim, least valuable
// attacker), by capture: a pawn taking a queen 19, a queen taking a defended
// pawn about 1.4. A pawn's move to queen weighs promote more.
type weights struct {
	value                         [7]float64
	pawnAdvance, capture, promote float64
}

// fixed is what Crazyhouse, Antichess, Atomic and Alice search by.
var fixed = weights{value: [7]float64{0, 1, 3, 3, 5, 9, 0}, pawnAdvance: 0.05, capture: 4, promote: 10}

// shipped is what standard chess and Chess960 search by, as scripts/tune
// found them (#481): a tuning sets some of them by their knobs' names.
var shipped = fixed

// numbers is what the bots search variant v by.
func (rs *Ruleset) numbers(v variant) *weights {
	switch {
	case v != vStandard && v != v960:
		return &fixed
	case rs.w == nil:
		return &shipped
	}
	return rs.w
}

// Weigh implements state.Weigher. Antichess, where captures are forced and
// losing pieces wins, Atomic, where a capture blows up the taker's own
// pieces too, and The Final Harvest have no weights.
func (rs *Ruleset) Weigh(game *catalog.CompiledGame, st *state.BoardState, seat int, sels []state.Selection) []float64 {
	v := variantOf(game)
	switch v {
	case vAntichess, vAtomic, vHarvest:
		return nil
	}
	d, err := dataOf(st)
	if err != nil {
		return nil
	}
	nw := rs.numbers(v)
	p := decode(st, d, v)
	out := make([]float64, len(sels))
	for i, s := range sels {
		w := 1.0
		if s.Action != actCastle && s.Action != actDrop && s.Aim != "" {
			if sq, ok := cellOf(string(s.Aim)); ok {
				w += nw.capture * nw.value[p.b[sq].kind] / (1 + nw.value[kindOf(s.Piece)])
			}
		}
		if promoOf(s.Action) == kQueen {
			w += nw.promote
		}
		out[i] = w
	}
	return out
}
