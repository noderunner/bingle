package chess

import (
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

var _ state.Weigher = (*Ruleset)(nil)

// The weights a search gives a move (#482). A quiet move weighs 1. A capture
// weighs more the more the piece taken is worth and the less the piece that
// takes it (most valuable victim, least valuable attacker): a pawn taking a
// queen 19, a queen taking a defended pawn about 1.4. A pawn's move to queen
// weighs promoteWeight more.
const (
	captureWeight = 4
	promoteWeight = 10
)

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
	p := decode(st, d, v)
	out := make([]float64, len(sels))
	for i, s := range sels {
		w := 1.0
		if s.Action != actCastle && s.Action != actDrop && s.Aim != "" {
			if sq, ok := cellOf(string(s.Aim)); ok {
				w += captureWeight * value[p.b[sq].kind] / (1 + value[kindOf(s.Piece)])
			}
		}
		if promoOf(s.Action) == kQueen {
			w += promoteWeight
		}
		out[i] = w
	}
	return out
}
