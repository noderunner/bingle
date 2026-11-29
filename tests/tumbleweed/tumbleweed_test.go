// Package tumbleweed_test checks Tumbleweed's rules: the neutral stack, the
// opening and the pie rule, seeing along the six lines, heights, captures,
// reinforcement and the neutral stack's taking, and the score at the end.
package tumbleweed_test

import (
	"math/rand"
	"slices"
	"sort"
	"testing"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/games/tumbleweed"
)

const (
	red   = 1
	white = 2
)

func game(t testing.TB, id string) *catalog.CompiledGame {
	t.Helper()
	cat := catalog.NewCatalog()
	if err := cat.RegisterModule(tumbleweed.Module()); err != nil {
		t.Fatal(err)
	}
	g, ok := cat.Get(id)
	if !ok {
		t.Fatalf("%s is not registered", id)
	}
	return g
}

// hex is the hex dq, dr from the middle of a board of size n (axial steps).
func hex(t testing.TB, g *catalog.CompiledGame, n, dq, dr int) string {
	t.Helper()
	id, ok := g.Board.At(board.Coord{X: n - 1 + dq, Y: n - 1 + dr})
	if !ok {
		t.Fatalf("no hex %d,%d from the middle", dq, dr)
	}
	return string(id)
}

// stack is a stack placed by hand: its hex, owner ("red", "white", "grey")
// and height.
type stack struct {
	at     string
	color  string
	height int
}

// build is a position after the opening, with the neutral stack in the
// middle unless keepNeutral is false, the stacks given, and seat to move.
func build(t testing.TB, g *catalog.CompiledGame, seat int, stacks ...stack) *state.BoardState {
	t.Helper()
	st := state.NewBoardState()
	for _, s := range stacks {
		occ := make([]state.Occupant, s.height)
		for i := range occ {
			occ[i] = state.Occupant{Piece: "token", Color: s.color}
		}
		st.SetStack(board.PositionID(s.at), occ)
	}
	st.SetExt(&tumbleweed.Data{Turn: seat, Opening: 2, Turns: [2]int{3, 3}})
	if err := state.Validate(g, st); err != nil {
		t.Fatalf("the position is not valid: %v", err)
	}
	return st
}

func legal(t testing.TB, g *catalog.CompiledGame, st *state.BoardState, seat int) []string {
	t.Helper()
	var out []string
	for _, mv := range state.LegalSelections(g, st, seat) {
		out = append(out, state.FormatMove(g, mv))
	}
	sort.Strings(out)
	return out
}

func play(t testing.TB, g *catalog.CompiledGame, st *state.BoardState, seat int, text string) *state.MoveResult {
	t.Helper()
	mv, err := state.ParseMove(g, text)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	res, err := state.Apply(g, st, seat, mv)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return res
}

func height(st *state.BoardState, at string) (string, int) {
	s := st.Stack(board.PositionID(at))
	if len(s) == 0 {
		return "", 0
	}
	return s[0].Color, len(s)
}

func TestStart_TheNeutralStackIsTwoHighInTheMiddle(t *testing.T) {
	for id, n := range map[string]int{"tumbleweed": 8, "tumbleweed-6": 6, "tumbleweed-11": 11} {
		g := game(t, id)
		if want := 3*n*(n-1) + 1; len(g.Board.Positions()) != want {
			t.Errorf("%s has %d hexes, want %d", id, len(g.Board.Positions()), want)
		}
		st, err := state.InitialStateSeeded(g, 1)
		if err != nil {
			t.Fatal(err)
		}
		mid := hex(t, g, n, 0, 0)
		if c, h := height(st, mid); c != "grey" || h != 2 || len(st.Occupied()) != 1 {
			t.Errorf("%s: the middle %s holds %s %d, and %d hexes are occupied", id, mid, c, h, len(st.Occupied()))
		}
	}
}

// Red places a Red stack and then a White one, one high, on any empty hexes,
// in one impulse; then White plays or swaps.
func TestOpening_RedPlacesOneOfEachThenWhiteMayswap(t *testing.T) {
	g := game(t, "tumbleweed-6")
	st, _ := state.InitialStateSeeded(g, 1)
	if n := len(legal(t, g, st, red)); n != 90 {
		t.Errorf("Red's first stack may go on %d hexes, want every empty one, 90", n)
	}
	a, b := hex(t, g, 6, -2, 0), hex(t, g, 6, 2, 0)
	res := play(t, g, st, red, a+"=1")
	if res.NextImpulseSeat != red || res.GameEnded {
		t.Fatalf("after the first opening stack the impulse is %d's", res.NextImpulseSeat)
	}
	res = play(t, g, res.NewState, red, b)
	if res.NextImpulseSeat != white {
		t.Fatalf("after the opening it is %d's turn", res.NextImpulseSeat)
	}
	if c, h := height(res.NewState, a); c != "red" || h != 1 {
		t.Errorf("%s holds %s %d", a, c, h)
	}
	if c, h := height(res.NewState, b); c != "white" || h != 1 {
		t.Errorf("%s holds %s %d", b, c, h)
	}
	after := res.NewState
	if !slices.Contains(legal(t, g, after, white), "swap") {
		t.Fatal("White may not swap after the opening")
	}
	swapped := play(t, g, after, white, "swap")
	if swapped.NextImpulseSeat != white || !state.IsPieSwap(g, swapped.Move) {
		t.Errorf("after the swap it is %d's turn (a pie swap: %v)", swapped.NextImpulseSeat, state.IsPieSwap(g, swapped.Move))
	}
	if slices.Contains(legal(t, g, swapped.NewState, white), "swap") {
		t.Error("the swap is offered twice")
	}
	// Played without the pie rule there is no swap.
	nopie := game(t, "tumbleweed-6~nopie")
	st, _ = state.InitialStateSeeded(nopie, 1)
	st = play(t, nopie, st, red, a).NewState
	st = play(t, nopie, st, red, b).NewState
	if slices.Contains(legal(t, nopie, st, white), "swap") {
		t.Error("a game without the pie rule offers the swap")
	}
}

// A hex is seen along each of six lines by the first stack on it, and a new
// stack is as high as the stacks of the mover's that see its hex.
func TestSight_HeightIsTheStacksOfYoursThatSee(t *testing.T) {
	g := game(t, "tumbleweed")
	h := func(dq, dr int) string { return hex(t, g, 8, dq, dr) }
	target := h(0, 3)
	st := build(t, g, red,
		stack{h(0, 0), "grey", 2},
		stack{h(-3, 3), "red", 1}, // along the row, to the left
		stack{h(3, 3), "red", 1},  // along the row, to the right
		stack{h(0, 5), "red", 1},  // below, along the column
		stack{h(3, 0), "red", 1},  // along the other diagonal
		stack{h(2, 3), "white", 1},
	)
	moves := legal(t, g, st, red)
	// The White stack at (2,3) blocks the right; the left, below and the
	// diagonal see it: three.
	if !slices.Contains(moves, target+"=3") {
		t.Errorf("Red's moves do not place 3 on %s: %v", target, moves)
	}
	// White sees it once, from beside it.
	if !slices.Contains(legal(t, g, build(t, g, white, stack{h(0, 0), "grey", 2}, stack{h(-3, 3), "red", 1}, stack{h(2, 3), "white", 1}), white), target+"=1") {
		t.Error("White does not place 1 on the hex its stack sees")
	}
	// A hex nobody of Red's sees is not a move.
	far := h(-7, 0) // on the row of (3,0), behind the neutral stack
	for _, m := range moves {
		if len(m) > len(far) && m[:len(far)+1] == far+"=" {
			t.Errorf("Red may place on %s, which none of its stacks sees", far)
		}
	}
}

// A stack replaces only a lower one: an opponent's is captured, one's own
// reinforced, the neutral one taken by three or more.
func TestReplacing_OnlyALowerStack(t *testing.T) {
	g := game(t, "tumbleweed")
	h := func(dq, dr int) string { return hex(t, g, 8, dq, dr) }
	// Red stacks see (0,3) from the left, the right and below: 3.
	base := []stack{{h(0, 0), "grey", 2}, {h(-3, 3), "red", 1}, {h(3, 3), "red", 1}, {h(0, 5), "red", 1}}
	for _, c := range []struct {
		on     stack
		can    bool
		reason string
	}{
		{stack{h(0, 3), "white", 2}, true, "a lower White stack is captured"},
		{stack{h(0, 3), "white", 3}, false, "a White stack as high is not"},
		{stack{h(0, 3), "red", 2}, true, "a lower Red stack is reinforced"},
		{stack{h(0, 3), "red", 3}, false, "a Red stack as high is not"},
	} {
		st := build(t, g, red, append(base, c.on)...)
		// The stack on the hex blocks nothing it stands on: its seers are the same.
		if got := slices.Contains(legal(t, g, st, red), h(0, 3)+"=3"); got != c.can {
			t.Errorf("%s: placing 3 there is legal: %v", c.reason, got)
		}
	}
	// The neutral stack (2) falls to a stack of 3, not of 2.
	mid := h(0, 0)
	three := build(t, g, red, stack{mid, "grey", 2}, stack{h(-2, 0), "red", 1}, stack{h(2, 0), "red", 1}, stack{h(0, 2), "red", 1})
	if !slices.Contains(legal(t, g, three, red), mid+"=3") {
		t.Error("three Red stacks that see the neutral stack cannot take it")
	}
	res := play(t, g, three, red, mid+"=3")
	if c, n := height(res.NewState, mid); c != "red" || n != 3 {
		t.Errorf("the middle holds %s %d after the take", c, n)
	}
	two := build(t, g, red, stack{mid, "grey", 2}, stack{h(-2, 0), "red", 1}, stack{h(2, 0), "red", 1})
	for _, m := range legal(t, g, two, red) {
		if m == mid+"=2" {
			t.Error("two Red stacks take the neutral stack, as high as they are")
		}
	}
}

// Two passes in a row end the game, which is scored: occupied hexes, and the
// empty hexes more of a side's stacks see.
func TestTheEnd_TwoPassesAndTheScore(t *testing.T) {
	g := game(t, "tumbleweed-6")
	h := func(dq, dr int) string { return hex(t, g, 6, dq, dr) }
	st := build(t, g, red, stack{h(0, 0), "grey", 2}, stack{h(-3, 0), "red", 2}, stack{h(3, 0), "white", 1})
	res := play(t, g, st, red, "pass")
	if res.GameEnded {
		t.Fatal("one pass ended the game")
	}
	res = play(t, g, res.NewState, white, "pass")
	if !res.GameEnded {
		t.Fatal("two passes did not end the game")
	}
	// Work the score out by hand: each empty hex, by who sees it more.
	rs := tumbleweed.New()
	out := rs.Outcome(g, res.NewState)
	var want [2]int
	want[0], want[1] = 1, 1 // the two stacks themselves
	positions := g.Board.Positions()
	occupied := map[string]bool{h(0, 0): true, h(-3, 0): true, h(3, 0): true}
	for _, id := range positions {
		if occupied[string(id)] {
			continue
		}
		r, w := seers(t, g, string(id), occupied, map[string]int{h(-3, 0): red, h(3, 0): white, h(0, 0): 3})
		if r > w {
			want[0]++
		} else if w > r {
			want[1]++
		}
	}
	if out.Detail != itoa(want[0])+"–"+itoa(want[1]) {
		t.Errorf("scored %q, want %d–%d", out.Detail, want[0], want[1])
	}
	switch {
	case want[0] > want[1] && (out.Winner == nil || *out.Winner != red):
		t.Errorf("Red has more and the winner is %v", out.Winner)
	case want[1] > want[0] && (out.Winner == nil || *out.Winner != white):
		t.Errorf("White has more and the winner is %v", out.Winner)
	}
}

// seers counts the stacks of each side that see hex id, walking the board's
// coordinates: the test's own reading of the rule.
func seers(t testing.TB, g *catalog.CompiledGame, id string, occupied map[string]bool, owner map[string]int) (r, w int) {
	t.Helper()
	c, _ := g.Board.Coord(board.PositionID(id))
	for _, d := range [6][2]int{{1, 0}, {1, -1}, {0, -1}, {-1, 0}, {-1, 1}, {0, 1}} {
		for k := 1; ; k++ {
			next, ok := g.Board.At(board.Coord{X: c.X + k*d[0], Y: c.Y + k*d[1]})
			if !ok {
				break
			}
			if occupied[string(next)] {
				switch owner[string(next)] {
				case red:
					r++
				case white:
					w++
				}
				break
			}
		}
	}
	return r, w
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// Random games, on every board, stay valid and end, and every move written
// reads back as itself.
func TestRandomGamesEnd(t *testing.T) {
	for _, id := range []string{"tumbleweed-6", "tumbleweed", "tumbleweed-11"} {
		g := game(t, id)
		rng := rand.New(rand.NewSource(7))
		for n := 0; n < 4; n++ {
			st, err := state.InitialStateSeeded(g, uint64(n))
			if err != nil {
				t.Fatal(err)
			}
			seat := red
			for ply := 0; ; ply++ {
				if ply > 1100 {
					t.Fatalf("%s: the game did not end", id)
				}
				moves := state.LegalSelections(g, st, seat)
				// Pass rarely, so the board fills.
				var mv state.Selection
				for {
					mv = moves[rng.Intn(len(moves))]
					if mv.Action != "pass" || rng.Intn(20) == 0 || len(moves) == 1 {
						break
					}
				}
				text := state.FormatMove(g, mv)
				back, err := state.ParseMove(g, text)
				if err != nil || state.FormatMove(g, back) != text {
					t.Fatalf("%s: %q reads back as %q (%v)", id, text, state.FormatMove(g, back), err)
				}
				res, err := state.Apply(g, st, seat, mv)
				if err != nil {
					t.Fatalf("%s: %s: %v", id, text, err)
				}
				if err := state.Validate(g, res.NewState); err != nil {
					t.Fatalf("%s: after %s: %v", id, text, err)
				}
				if res.GameEnded {
					break
				}
				st, seat = res.NewState, res.NextImpulseSeat
			}
		}
	}
}

func TestNotation_ABareHexIsItsOneHeight(t *testing.T) {
	g := game(t, "tumbleweed")
	h := func(dq, dr int) string { return hex(t, g, 8, dq, dr) }
	st := build(t, g, red, stack{h(0, 0), "grey", 2}, stack{h(-3, 3), "red", 1}, stack{h(3, 3), "red", 1})
	res := play(t, g, st, red, h(0, 3))
	if res.Notation != h(0, 3)+"=2" {
		t.Errorf("the move is written %q", res.Notation)
	}
	if _, err := state.ParseMove(g, h(0, 3)+"=7"); err == nil {
		t.Error("a stack of 7 reads")
	}
}

// Apply takes exactly the moves Legal lists: every hex at every height, a
// pass and a swap, through a random game, the opening included.
func TestApplyTakesExactlyTheLegalMoves(t *testing.T) {
	g := game(t, "tumbleweed-6")
	rng := rand.New(rand.NewSource(3))
	st, _ := state.InitialStateSeeded(g, 1)
	seat := red
	for ply := 0; ply < 40; ply++ {
		listed := map[string]bool{}
		moves := state.LegalSelections(g, st, seat)
		for _, mv := range moves {
			listed[state.FormatMove(g, mv)] = true
		}
		tries := []string{"pass", "swap"}
		for _, id := range g.Board.Positions() {
			for h := 1; h <= 6; h++ {
				tries = append(tries, string(id)+"="+itoa(h))
			}
		}
		for _, text := range tries {
			mv, err := state.ParseMove(g, text)
			if err != nil {
				t.Fatal(err)
			}
			_, err = state.Apply(g, st, seat, mv)
			if (err == nil) != listed[text] {
				t.Fatalf("selection %d: %s is listed %v, and Apply says %v", ply, text, listed[text], err)
			}
		}
		var mv state.Selection
		for mv = moves[rng.Intn(len(moves))]; mv.Action == "pass" && len(moves) > 1; mv = moves[rng.Intn(len(moves))] {
		}
		res, err := state.Apply(g, st, seat, mv)
		if err != nil {
			t.Fatal(err)
		}
		if res.GameEnded {
			break
		}
		st, seat = res.NewState, res.NextImpulseSeat
	}
}
