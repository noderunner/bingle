package bots

import (
	"testing"

	"github.com/noderunner/bingle/internal/engine/state"
)

// After a pass cut short, the move played is the best of those that pass
// searched, never one it did not reach, whose score is a pass shallower; and
// the moves it did not reach are not alternatives (#478).
func TestACutPassChoosesAmongTheMovesItSearched(t *testing.T) {
	a, b, c := state.Selection{To: "a1"}, state.Selection{To: "b1"}, state.Selection{To: "c1"}
	before := []rootScore{{a, 30, true}, {b, 20, true}, {c, 10, true}}
	// The pass cut short searched a, the best of the pass before, and found
	// it worse at this depth than b and c were at the last.
	cur := []rootScore{{a, -50, true}}
	list := cutPass(cur, before)
	if top := list[0]; !sameSelection(top.mv, a) || top.score != -50 {
		t.Errorf("played %+v, want a at -50", top)
	}
	for _, r := range list[1:] {
		if r.exact {
			t.Errorf("%+v was not searched by the cut pass, yet counts as exact", r)
		}
	}
}
