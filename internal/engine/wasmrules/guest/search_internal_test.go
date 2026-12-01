package guest

import "testing"

// After a pass cut short, the selection played is the best of those that
// pass searched, never one it did not reach, whose score is a pass
// shallower; and the ones it did not reach are not alternatives (#478).
func TestACutPassChoosesAmongTheSelectionsItSearched(t *testing.T) {
	a, b, c := Selection{To: "a1"}, Selection{To: "b1"}, Selection{To: "c1"}
	before := []rootScore{{a, 30, true}, {b, 20, true}, {c, 10, true}}
	cur := []rootScore{{a, -50, true}}
	list := cutPass(cur, before)
	if top := list[0]; !sameSelection(top.sel, a) || top.score != -50 {
		t.Errorf("played %+v, want a at -50", top)
	}
	for _, r := range list[1:] {
		if r.exact {
			t.Errorf("%+v was not searched by the cut pass, yet counts as exact", r)
		}
	}
}
