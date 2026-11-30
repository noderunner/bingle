// Package dicechess_test checks Grand Dice Chess's rules: the setup, the
// moves of each piece on the 12×12 board, the dice and which pieces they move,
// the pawn's die that may not be left unused, promotion, the end at the last
// king and the draw, the hidden dice generator, and whole games played at
// random.
package dicechess_test

import (
	"context"
	"encoding/json"
	"math/rand"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/games/dicechess"
)

const (
	white = 1
	black = 2
	id    = "grand-dice-chess"
)

func game(t testing.TB) *catalog.CompiledGame {
	t.Helper()
	cat := catalog.NewCatalog()
	if err := cat.RegisterModule(dicechess.Module()); err != nil {
		t.Fatal(err)
	}
	g, ok := cat.Get(id)
	if !ok {
		t.Fatalf("%s is not registered", id)
	}
	return g
}

var kinds = map[byte]string{'K': "king", 'Q': "queen", 'R': "rook", 'B': "bishop", 'N': "knight", 'P': "pawn"}

// build is a position with pieces given as "wKf2 bPa7 ...", seat to move
// and its dice.
func build(t testing.TB, g *catalog.CompiledGame, seat int, dice []int, pieces string) *state.BoardState {
	t.Helper()
	st := state.NewBoardState()
	for _, p := range strings.Fields(pieces) {
		color := map[byte]string{'w': "white", 'b': "black"}[p[0]]
		st.Set(board.PositionID(p[2:]), state.Occupant{Piece: kinds[p[1]], Color: color})
	}
	d := &dicechess.Data{Turn: seat, RNG: 12345}
	for _, v := range dice {
		d.Dice = append(d.Dice, dicechess.Die{Value: v})
	}
	st.SetExt(d)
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

func data(t testing.TB, st *state.BoardState) *dicechess.Data {
	t.Helper()
	raw, err := json.Marshal(st.Ext())
	if err != nil {
		t.Fatal(err)
	}
	d := &dicechess.Data{}
	if err := json.Unmarshal(raw, d); err != nil {
		t.Fatal(err)
	}
	return d
}

func at(st *state.BoardState, sq string) string {
	o, ok := st.Get(board.PositionID(sq))
	if !ok {
		return ""
	}
	return o.Color + " " + o.Piece
}

// The armies stand as the rules' diagram shows: White on ranks 1 to 6, Black
// mirroring it on 12 to 7, 56 pieces each; White moves first with four dice.
func TestStart_TheDiagramsSetup(t *testing.T) {
	g := game(t)
	if n := len(g.Board.Positions()); n != 144 {
		t.Fatalf("the board has %d squares", n)
	}
	st, err := state.InitialStateSeeded(g, 1)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[int]string{1: "R..RQ..QR..R", 2: "NNBB.KK.BBNN", 3: "NNBB.KK.BBNN", 4: "R..RQ..QR..R", 5: "PPPPPPPPPPPP", 6: "PPPPPPPPPPPP"}
	count := map[string]int{}
	for r, row := range rows {
		for f := range 12 {
			sq := string(rune('a'+f)) + strconv.Itoa(r)
			mirror := string(rune('a'+f)) + strconv.Itoa(13-r)
			want, wantB := "", ""
			if row[f] != '.' {
				want, wantB = "white "+kinds[row[f]], "black "+kinds[row[f]]
				count[kinds[row[f]]]++
			}
			if got := at(st, sq); got != want {
				t.Errorf("%s holds %q, want %q", sq, got, want)
			}
			if got := at(st, mirror); got != wantB {
				t.Errorf("%s holds %q, want %q", mirror, got, wantB)
			}
		}
	}
	want := map[string]int{"king": 4, "queen": 4, "rook": 8, "bishop": 8, "knight": 8, "pawn": 24}
	for k, n := range want {
		if count[k] != n {
			t.Errorf("White has %d %ss, want %d", count[k], k, n)
		}
	}
	if n := len(st.Occupied()); n != 112 {
		t.Errorf("%d pieces on the board, want 112", n)
	}
	d := data(t, st)
	if d.Turn != white || len(d.Dice) != 4 {
		t.Fatalf("the start is %d's turn with %d dice", d.Turn, len(d.Dice))
	}
	for _, x := range d.Dice {
		if x.Value < 1 || x.Value > 6 || x.Used {
			t.Errorf("a die of the start: %+v", x)
		}
	}
	again, _ := state.InitialStateSeeded(g, 1)
	if !slices.Equal(data(t, again).Dice, d.Dice) {
		t.Error("the same seed throws other dice")
	}
}

// Each piece moves as in chess, over the whole 12×12 board.
func TestMoves_EachPieceOnTheBigBoard(t *testing.T) {
	g := game(t)
	cases := []struct {
		piece, sq string
		die, want int
	}{
		{"R", "a1", 4, 22},
		{"B", "a1", 3, 11},
		{"Q", "f6", 5, 11 + 11 + 11 + 10}, // rank 11, file 11, diagonals 11 and 10
		{"N", "a1", 2, 2},
		{"N", "f6", 2, 8},
		{"K", "a1", 6, 3},
		{"K", "f6", 6, 8},
	}
	for _, c := range cases {
		st := build(t, g, white, []int{c.die, c.die, c.die, c.die}, "w"+c.piece+c.sq+" bKl12")
		got := legal(t, g, st, white)
		moves := slices.DeleteFunc(slices.Clone(got), func(m string) bool { return m == "done" })
		if len(moves) != c.want {
			t.Errorf("%s on %s has %d moves, want %d: %v", c.piece, c.sq, len(moves), c.want, moves)
		}
	}
	// A slider stops at the first piece, and takes it if it is the other side's.
	st := build(t, g, white, []int{4, 4, 4, 4}, "wRa1 wPa4 bPd1 bKl12")
	got := legal(t, g, st, white)
	for _, m := range []string{"Ra1-a2", "Ra1-a3", "Ra1-b1", "Ra1-c1", "Ra1xd1"} {
		if !slices.Contains(got, m) {
			t.Errorf("%s is not offered: %v", m, got)
		}
	}
	for _, m := range []string{"Ra1-a5", "Ra1xa4", "Ra1-e1"} {
		if slices.Contains(got, m) {
			t.Errorf("%s is offered", m)
		}
	}
}

// A pawn steps one square forward, never two, and captures one square
// diagonally forward.
func TestPawns_OneStepAndDiagonalCaptures(t *testing.T) {
	g := game(t)
	st := build(t, g, white, []int{1, 2, 2, 2}, "wPc2 wPf5 bPg6 bPf6 bKl12 wKa12")
	// f5 is blocked by f6; done is not offered while c2 can move.
	pawns := slices.DeleteFunc(legal(t, g, st, white), func(m string) bool { return m[0] == 'N' })
	if !slices.Equal(pawns, []string{"c2-c3", "f5xg6"}) {
		t.Errorf("White's pawns may play %v", pawns)
	}
	st = build(t, g, black, []int{1, 3, 3, 3}, "bPc11 wPd10 wKa1 bKl1")
	if got := legal(t, g, st, black); !slices.Equal(got, []string{"c11-c10", "c11xd10"}) {
		t.Errorf("Black's pawn may play %v", got)
	}
}

// A pawn on the last rank becomes a queen, rook, bishop or knight, never a
// king, and may then move as one for a later die of that kind.
func TestPromotion_ToFourKindsThenMoveAgain(t *testing.T) {
	g := game(t)
	st := build(t, g, white, []int{1, 5, 6, 6}, "wPg11 bKa1 wKl1")
	got := legal(t, g, st, white)
	for _, m := range []string{"g11-g12=Q", "g11-g12=R", "g11-g12=B", "g11-g12=N"} {
		if !slices.Contains(got, m) {
			t.Errorf("%s is not offered: %v", m, got)
		}
	}
	for _, m := range got {
		if strings.HasSuffix(m, "=K") || m == "g11-g12" {
			t.Errorf("%s is offered", m)
		}
	}
	res := play(t, g, st, white, "g11-g12=Q")
	if at(res.NewState, "g12") != "white queen" || res.NextImpulseSeat != white {
		t.Fatalf("after the promotion g12 holds %q and it is %d's impulse", at(res.NewState, "g12"), res.NextImpulseSeat)
	}
	if !slices.Contains(legal(t, g, res.NewState, white), "Qg12-a6") {
		t.Errorf("the new queen may not move for the 5: %v", legal(t, g, res.NewState, white))
	}
	// Black promotes on the first rank.
	st = build(t, g, black, []int{1, 1, 1, 1}, "bPc2 wKl12 bKa12")
	if !slices.Contains(legal(t, g, st, black), "c2-c1=N") {
		t.Errorf("Black may not promote: %v", legal(t, g, st, black))
	}
}

// A die moves a piece of its kind; dice of one kind may move the same piece
// twice; a die whose kind has no move is lost, and the turn ends by itself
// when no die left has a move.
func TestDice_WhichPiecesMove(t *testing.T) {
	g := game(t)
	st := build(t, g, white, []int{4, 4, 2, 2}, "wRa1 wNb1 wBc1 wQd1 bKl12 wKf1")
	got := legal(t, g, st, white)
	for _, m := range got {
		if m != "done" && m[0] != 'R' && m[0] != 'N' {
			t.Errorf("%s is offered with a 4 and a 2", m)
		}
	}
	res := play(t, g, st, white, "Ra1-a2")
	res = play(t, g, res.NewState, white, "Ra2-a3")
	if at(res.NewState, "a3") != "white rook" || res.NextImpulseSeat != white {
		t.Fatalf("the rook did not move twice for two 4s")
	}
	if slices.ContainsFunc(legal(t, g, res.NewState, white), func(m string) bool { return m[0] == 'R' }) {
		t.Error("the rook may move a third time")
	}
	// Nothing of the kinds thrown: the only selection is the end of the turn.
	st = build(t, g, white, []int{5, 5, 5, 5}, "wRa1 bKl12 wKf1")
	if got := legal(t, g, st, white); !slices.Equal(got, []string{"done"}) {
		t.Errorf("with no queen White may play %v", got)
	}
	res = play(t, g, st, white, "done")
	if res.NextImpulseSeat != black || !state.ImpulseEnds(g, st, white, res.Move, res) {
		t.Errorf("the end of the turn leaves it with %d", res.NextImpulseSeat)
	}
	// A knight's move, and the three 5s have nothing to move: the turn ends
	// with the knight's move, and Black's dice are thrown.
	st = build(t, g, white, []int{2, 5, 5, 5}, "wNb1 bKl12 wKf1")
	res = play(t, g, st, white, "Nb1-c3")
	if res.NextImpulseSeat != black {
		t.Fatalf("the turn did not end when no die had a move left")
	}
	d := data(t, res.NewState)
	if len(d.Dice) != 4 || slices.ContainsFunc(d.Dice, func(x dicechess.Die) bool { return x.Used }) {
		t.Errorf("Black's dice: %+v", d.Dice)
	}
	if state.CanTakeBack(g, st, res.NewState) {
		t.Error("a turn that threw the next dice can be taken back")
	}
}

// The turn may not end while a pawn's die is unused and a pawn can move; it
// may when the pawns are blocked, even by the player's own earlier move, and
// not once they are free again.
func TestPawnDie_MayNotBeLeftWhileAPawnCanMove(t *testing.T) {
	g := game(t)
	st := build(t, g, white, []int{1, 2, 3, 3}, "wPe5 wNd4 wBc1 bKl12 wKa1")
	if slices.Contains(legal(t, g, st, white), "done") {
		t.Fatal("the turn may end with the pawn's die unused and e5 free")
	}
	if _, err := state.Apply(g, st, white, state.Selection{Action: "done"}); err == nil {
		t.Fatal("done is accepted while the pawn can move")
	}
	blocked := play(t, g, st, white, "Nd4-e6").NewState
	if !slices.Contains(legal(t, g, blocked, white), "done") {
		t.Errorf("the turn may not end with the pawn blocked: %v", legal(t, g, blocked, white))
	}
	// Blocked at the start, then freed by the knight: the 1 must be used.
	st = build(t, g, white, []int{1, 2, 3, 3}, "wPe5 wNe6 wBc1 bKl12 wKa1")
	if !slices.Contains(legal(t, g, st, white), "done") {
		t.Fatal("the turn may not end with the pawn blocked")
	}
	freed := play(t, g, st, white, "Ne6-c7").NewState
	if slices.Contains(legal(t, g, freed, white), "done") {
		t.Errorf("the turn may end with the pawn free again: %v", legal(t, g, freed, white))
	}
	// A pawn that cannot step but can capture is not blocked.
	st = build(t, g, white, []int{1, 3, 3, 3}, "wPe5 bPe6 bNf6 wBc1 bKl12 wKa1")
	if got := legal(t, g, st, white); slices.Contains(got, "done") || !slices.Contains(got, "e5xf6") {
		t.Errorf("a pawn with a capture: %v", got)
	}
}

// Taking the last king ends the game at once, with dice left over; a king
// stands where it can be taken, and is taken like any piece.
func TestEnd_TheLastKingTaken(t *testing.T) {
	g := game(t)
	st := build(t, g, white, []int{4, 3, 6, 6}, "wRa1 bKa8 wKf1 bKl12 wBk11")
	res := play(t, g, st, white, "Ra1xa8")
	if res.GameEnded || res.NextImpulseSeat != white {
		t.Fatal("the game or the turn ended with a black king left")
	}
	st = res.NewState
	res = play(t, g, st, white, "Bk11xl12")
	if !res.GameEnded || res.WinnerSeat == nil || *res.WinnerSeat != white || res.EndReason != "kings" {
		t.Fatalf("taking the last king: ended %v, winner %v, reason %q", res.GameEnded, res.WinnerSeat, res.EndReason)
	}
	rs, _ := state.RulesetOf(g)
	if out := rs.Outcome(g, res.NewState); !out.Ended || out.Winner == nil || *out.Winner != white {
		t.Errorf("the outcome of the position: %+v", out)
	}
	// The kings may stand next to each other, and walk into attack.
	st = build(t, g, white, []int{6, 6, 6, 6}, "wKe5 bKe7 bRa6")
	if got := legal(t, g, st, white); !slices.Contains(got, "Ke5-e6") || !slices.Contains(got, "Ke5-d6") {
		t.Errorf("the king may not step into attack: %v", got)
	}
}

// DrawMoves moves in a row, of either side, with no capture and no pawn move
// draw the game. A move is a whole turn: its selections count once.
func TestDraw_TwentyMovesWithoutACaptureOrAPawnMove(t *testing.T) {
	g := game(t)
	if dicechess.DrawMoves != 20 {
		t.Fatalf("the draw comes after %d moves", dicechess.DrawMoves)
	}
	quiet := func(n int, pieces string) *state.BoardState {
		st := build(t, g, white, []int{4, 4, 2, 2}, pieces)
		d := data(t, st)
		d.Quiet = n
		st.SetExt(d)
		return st
	}
	// Two selections of a quiet turn count as one move.
	st := quiet(0, "wRa1 wNb1 bKl12 wKf1 bPl8")
	st = play(t, g, st, white, "Ra1-a2").NewState
	st = play(t, g, st, white, "Nb1-c3").NewState
	res := play(t, g, st, white, "done")
	if d := data(t, res.NewState); d.Quiet != 1 || d.Turn != black {
		t.Fatalf("after one quiet turn the count is %d, the turn %d's", d.Quiet, d.Turn)
	}
	// The twentieth quiet move draws.
	res = play(t, g, quiet(dicechess.DrawMoves-1, "wRa1 bKl12 wKf1"), white, "Ra1-a2")
	res = play(t, g, res.NewState, white, "done")
	if !res.GameEnded || res.WinnerSeat != nil || res.EndReason != "quiet" {
		t.Fatalf("the twentieth quiet move: ended %v, winner %v, reason %q", res.GameEnded, res.WinnerSeat, res.EndReason)
	}
	// A capture, or a pawn move, starts the count again.
	res = play(t, g, quiet(dicechess.DrawMoves-1, "wRa1 bKl12 wKf1 bNa5"), white, "Ra1xa5")
	res = play(t, g, res.NewState, white, "done")
	if d := data(t, res.NewState); res.GameEnded || d.Quiet != 0 {
		t.Fatalf("a turn with a capture: ended %v, count %d", res.GameEnded, d.Quiet)
	}
	st = build(t, g, white, []int{1, 4, 4, 4}, "wRa1 bKl12 wKf1 wPc3")
	d := data(t, st)
	d.Quiet = dicechess.DrawMoves - 1
	st.SetExt(d)
	res = play(t, g, st, white, "c3-c4")
	res = play(t, g, res.NewState, white, "done")
	if d := data(t, res.NewState); res.GameEnded || d.Quiet != 0 {
		t.Fatalf("a turn with a pawn move: ended %v, count %d", res.GameEnded, d.Quiet)
	}
}

// Nobody sees the dice generator: not either seat, not a spectator. They see
// the dice of the turn under way, as the moves obey them, and selections
// before the last of a turn can be taken back; the last cannot.
func TestSecrets_TheNextThrowIsHidden(t *testing.T) {
	g := game(t)
	st, err := state.InitialStateSeeded(g, 99)
	if err != nil {
		t.Fatal(err)
	}
	if data(t, st).RNG == 0 {
		t.Fatal("the start has no generator")
	}
	for _, viewer := range []int{0, white, black} {
		pub := state.Public(g, st, viewer)
		raw, _ := json.Marshal(pub.Ext())
		var ext struct {
			RNG  uint64 `json:"rng"`
			View struct {
				Dice []struct {
					Value int    `json:"value"`
					Piece string `json:"piece"`
					Used  bool   `json:"used"`
				} `json:"dice"`
			} `json:"view"`
		}
		if err := json.Unmarshal(raw, &ext); err != nil {
			t.Fatal(err)
		}
		if ext.RNG != 0 {
			t.Errorf("viewer %d sees the generator", viewer)
		}
		if len(ext.View.Dice) != 4 {
			t.Fatalf("viewer %d sees %d dice", viewer, len(ext.View.Dice))
		}
		for i, x := range ext.View.Dice {
			if x.Value != data(t, st).Dice[i].Value || x.Piece != []string{"", "pawn", "knight", "bishop", "rook", "queen", "king"}[x.Value] {
				t.Errorf("viewer %d sees die %d as %+v", viewer, i, x)
			}
		}
	}
	// Within a turn nothing is thrown.
	for _, mv := range state.LegalSelections(g, st, white) {
		res, err := state.Apply(g, st, white, mv)
		if err != nil {
			t.Fatal(err)
		}
		if res.NextImpulseSeat == white && !state.CanTakeBack(g, st, res.NewState) {
			t.Errorf("%s keeps the turn but cannot be taken back", state.FormatMove(g, mv))
		}
		if res.NextImpulseSeat != white && state.CanTakeBack(g, st, res.NewState) {
			t.Errorf("%s ends the turn but can be taken back", state.FormatMove(g, mv))
		}
	}
	// What a selection that throws dice would take is never shown early.
	end := build(t, g, white, []int{4, 5, 5, 5}, "wRa1 bNa5 bKl12 wKf1")
	if caps := state.SelectionCaptures(g, end, white, state.Selection{Action: "move", Piece: "rook", From: "a1", To: "a5", Aim: "a5"}); caps != nil {
		t.Errorf("the capture that ends the turn is shown: %v", caps)
	}
	mid := build(t, g, white, []int{4, 4, 5, 5}, "wRa1 bNa5 bKl12 wKf1")
	if caps := state.SelectionCaptures(g, mid, white, state.Selection{Action: "move", Piece: "rook", From: "a1", To: "a5", Aim: "a5"}); len(caps) != 1 {
		t.Errorf("the capture within the turn is not shown: %v", caps)
	}
}

// Every selection's notation reads back as the same selection.
func TestNotation_RoundTrips(t *testing.T) {
	g := game(t)
	st, _ := state.InitialStateSeeded(g, 3)
	positions := []*state.BoardState{st,
		build(t, g, white, []int{1, 2, 3, 4}, "wPg11 bNh12 wNb1 wBc1 wRd1 bKl1 wKa12"),
		build(t, g, black, []int{1, 5, 6, 6}, "bPb2 wRa1 bQf10 bKl12 wKa12"),
	}
	for _, p := range positions {
		seat := data(t, p).Turn
		for _, mv := range state.LegalSelections(g, p, seat) {
			text := state.FormatMove(g, mv)
			back, err := state.ParseMove(g, text)
			if err != nil {
				t.Errorf("%s: %v", text, err)
				continue
			}
			if again := state.FormatMove(g, back); again != text {
				t.Errorf("%s reads back as %s", text, again)
			}
			if _, err := state.Apply(g, p, seat, back); err != nil {
				t.Errorf("%s read back is not legal: %v", text, err)
			}
		}
	}
	for _, bad := range []string{"m1-m2", "a0-a1", "a13-a12", "Kf2", "pass"} {
		if mv, err := state.ParseMove(g, bad); err == nil {
			if _, err := state.Apply(g, st, white, mv); err == nil {
				t.Errorf("%q is read and played", bad)
			}
		}
	}
}

// Whole games played at random, from many seeds: every selection offered is
// legal, a piece moves only for an unused die of its kind, as the view shows
// the dice, and every game ends by the kings or by the draw.
func TestRandomGames_EndByTheKingsOrTheDraw(t *testing.T) {
	g := game(t)
	seeds := 24
	if testing.Short() {
		seeds = 6
	}
	ends := map[string]int{}
	turns := 0
	rs, _ := state.RulesetOf(g)
	for seed := 1; seed <= seeds; seed++ {
		rng := rand.New(rand.NewSource(int64(seed))) //nolint:gosec // a repeatable choice of moves
		st, err := state.InitialStateSeeded(g, uint64(seed))
		if err != nil {
			t.Fatal(err)
		}
		for step := 0; ; step++ {
			if step > 20000 {
				t.Fatalf("seed %d: no end after %d selections", seed, step)
			}
			seat := rs.ImpulseSeat(g, st)
			if seat == 0 {
				break
			}
			moves := state.LegalSelections(g, st, seat)
			if len(moves) == 0 {
				t.Fatalf("seed %d: seat %d has no selection", seed, seat)
			}
			if step%25 == 0 {
				for _, mv := range moves {
					if _, err := state.Apply(g, st, seat, mv); err != nil {
						t.Fatalf("seed %d: %s is offered and refused: %v", seed, state.FormatMove(g, mv), err)
					}
				}
			}
			// The dice as the seat sees them.
			view := publicDice(t, g, st, seat)
			mv := moves[rng.Intn(len(moves))]
			res, err := state.Apply(g, st, seat, mv)
			if err != nil {
				t.Fatalf("seed %d: %v", seed, err)
			}
			if mv.Action != "done" {
				k := map[string]int{"pawn": 1, "knight": 2, "bishop": 3, "rook": 4, "queen": 5, "king": 6}[mv.Piece]
				free := 0
				for _, x := range view {
					if x.Value == k && !x.Used {
						free++
					}
				}
				if free == 0 {
					t.Fatalf("seed %d: %s moved with no unused %d among %+v", seed, state.FormatMove(g, mv), k, view)
				}
				if res.NextImpulseSeat == seat && !res.GameEnded {
					after := publicDice(t, g, res.NewState, seat)
					left := 0
					for _, x := range after {
						if x.Value == k && !x.Used {
							left++
						}
					}
					if left != free-1 {
						t.Fatalf("seed %d: %s left %d unused %ds of %d", seed, state.FormatMove(g, mv), left, k, free)
					}
				}
			}
			if res.NextImpulseSeat != seat || res.GameEnded {
				turns++
			}
			st = res.NewState
		}
		out := rs.Outcome(g, st)
		switch out.Reason {
		case "kings":
			loser := 3 - *out.Winner
			color := map[int]string{white: "white", black: "black"}[loser]
			for _, sq := range st.Occupied() {
				if o, _ := st.Get(sq); o.Piece == "king" && o.Color == color {
					t.Errorf("seed %d: %s won by the kings, but %s has a king on %s", seed, map[int]string{white: "White", black: "Black"}[*out.Winner], color, sq)
				}
			}
		case "quiet":
			if out.Winner != nil {
				t.Errorf("seed %d: the draw has a winner", seed)
			}
		default:
			t.Errorf("seed %d: the game ended by %q", seed, out.Reason)
		}
		ends[out.Reason]++
	}
	t.Logf("%d games: %v, %d turns in all (%.0f a game)", seeds, ends, turns, float64(turns)/float64(seeds))
}

type die struct {
	Value int  `json:"value"`
	Used  bool `json:"used"`
}

func publicDice(t testing.TB, g *catalog.CompiledGame, st *state.BoardState, seat int) []die {
	t.Helper()
	raw, err := json.Marshal(state.Public(g, st, seat).Ext())
	if err != nil {
		t.Fatal(err)
	}
	var ext struct {
		View struct {
			Dice []die `json:"dice"`
		} `json:"view"`
	}
	if err := json.Unmarshal(raw, &ext); err != nil {
		t.Fatal(err)
	}
	return ext.View.Dice
}

// Each built-in bot plays a legal selection on the opening, searching through
// Determinize, within a few seconds.
func TestBots_EachPlaysALegalSelection(t *testing.T) {
	if testing.Short() {
		t.Skip("a search of each bot")
	}
	g := game(t)
	st, err := state.InitialStateSeeded(g, 5)
	if err != nil {
		t.Fatal(err)
	}
	legal := state.GuidedMoves(g, st, white, state.LegalSelections(g, st, white))
	for _, id := range []string{"random", "tactical", "minimax", "mcts"} {
		b, ok := bots.Make(id, 1)
		if !ok {
			t.Fatalf("no bot %s", id)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		start := time.Now()
		mv, err := b.Choose(ctx, g, st, white, legal)
		cancel()
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if _, err := state.Apply(g, st, white, mv); err != nil {
			t.Errorf("%s chose %s: %v", id, state.FormatMove(g, mv), err)
		}
		t.Logf("%s: %s in %v", id, state.FormatMove(g, mv), time.Since(start).Round(time.Millisecond))
	}
}

// The notation help's example is a whole first turn, played as one impulse.
func TestNotation_TheExampleIsAWholeTurn(t *testing.T) {
	g := game(t)
	info, ok := state.DescribeRuleset(g)
	if !ok {
		t.Fatal("no description")
	}
	var example string
	for _, line := range info.NotationHelp {
		if _, rest, found := strings.Cut(line, "Example of a legal first turn: '"); found {
			example = strings.TrimSuffix(rest, "'.")
		}
	}
	if example == "" {
		t.Fatalf("no example in %v", info.NotationHelp)
	}
	sels, err := state.ParseImpulse(g, example)
	if err != nil {
		t.Fatalf("%s: %v", example, err)
	}
	st, _ := state.InitialStateSeeded(g, 1)
	if _, err := state.ApplyImpulse(g, st, white, sels); err != nil {
		t.Errorf("%s is not a whole first turn: %v", example, err)
	}
	t.Log(example)
}

// Nothing out of range is acted on: a square off the board, a rank that
// would wrap round in a byte (300 is 44, 268 is 12), a seat that is not
// White's or Black's (258 is 2 in a byte), a die that is not 1 to 6.
func TestOutOfRange_IsRefusedNotWrapped(t *testing.T) {
	g := game(t)
	st := build(t, g, white, []int{2, 4, 4, 6}, "wNb1 wRa1 bKl12 wKf1")
	for _, sel := range []state.Selection{
		{Action: "move", Piece: "knight", From: "b1", To: "c300"},
		{Action: "move", Piece: "knight", From: "b1", To: "c268"},
		{Action: "move", Piece: "rook", From: "a1", To: "a300"},
		{Action: "move", Piece: "rook", From: "a1", To: "a268"},
		{Action: "move", Piece: "rook", From: "a257", To: "a2"},
		{Action: "move", Piece: "rook", From: "a1", To: "m1"},
		{Action: "move", Piece: "rook", From: "a1", To: "a0"},
	} {
		if _, err := state.Apply(g, st, white, sel); err == nil {
			t.Errorf("%s-%s is played", sel.From, sel.To)
		}
	}
	for _, text := range []string{"Nb1-c300", "Nb1-c268", "Ra1-a300", "Ra1-a13"} {
		if mv, err := state.ParseMove(g, text); err == nil {
			if _, err := state.Apply(g, st, white, mv); err == nil {
				t.Errorf("%s is played", text)
			}
		}
	}
	rs, _ := state.RulesetOf(g)
	for _, seat := range []int{0, 3, 257, 258, -1, -255} {
		if got := rs.Legal(g, st, seat); got != nil {
			t.Errorf("seat %d has selections: %v", seat, got)
		}
		if _, err := rs.Apply(g, st, seat, state.Selection{Action: "move", Piece: "rook", From: "a1", To: "a2"}); err == nil {
			t.Errorf("seat %d moves White's rook", seat)
		}
	}
	// A position whose dice, turn or winner are out of range is not valid.
	for _, ext := range []*dicechess.Data{
		{Turn: white, Dice: []dicechess.Die{{Value: 7}, {Value: 1}, {Value: 1}, {Value: 1}}},
		{Turn: white, Dice: []dicechess.Die{{Value: 262}, {Value: 1}, {Value: 1}, {Value: 1}}},
		{Turn: 258, Dice: []dicechess.Die{{Value: 1}, {Value: 1}, {Value: 1}, {Value: 1}}},
		{Turn: 0, Winner: 258},
	} {
		bad := st.Clone()
		bad.SetExt(ext)
		if err := state.Validate(g, bad); err == nil {
			t.Errorf("%+v is valid", ext)
		}
	}
	bad := state.NewBoardState()
	bad.Set("a300", state.Occupant{Piece: "rook", Color: "white"})
	bad.SetExt(&dicechess.Data{Turn: white, Dice: []dicechess.Die{{Value: 4}, {Value: 4}, {Value: 4}, {Value: 4}}})
	if err := state.Validate(g, bad); err == nil {
		t.Error("a rook on a300 is valid")
	}
}

// The selections query sends the position after a whole move only where the
// last selection throws nothing (#447): a turn's last selection throws the
// next seat's dice, so a complete turn carries none, whatever ends it, while
// an open turn still does and a move that ends the game carries one.
func TestSelectionsQuery_ACompleteTurnCarriesNoPosition(t *testing.T) {
	g := game(t)
	next := func(st *state.BoardState, made ...string) state.Selections {
		t.Helper()
		var sels []state.Selection
		for _, m := range made {
			mv, err := state.ParseMove(g, m)
			if err != nil {
				t.Fatal(err)
			}
			sels = append(sels, mv)
		}
		out, err := state.NextSelections(g, st, white, sels)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// Ended by "done".
	st := build(t, g, white, []int{5, 5, 5, 5}, "wRa1 bKl12 wKf1")
	if out := next(st, "done"); !out.Complete || out.Position != nil {
		t.Errorf("done: complete %v, position %v", out.Complete, out.Position != nil)
	}
	// Ended by the last die with a move left.
	st = build(t, g, white, []int{2, 5, 5, 5}, "wNb1 bKl12 wKf1")
	if out := next(st, "Nb1-c3"); !out.Complete || out.Position != nil {
		t.Errorf("the last move: complete %v, position %v", out.Complete, out.Position != nil)
	}
	// Open: the turn goes on, and its position is the engine's.
	st = build(t, g, white, []int{4, 4, 2, 2}, "wRa1 wNb1 bKl12 wKf1")
	if out := next(st, "Ra1-a2"); out.Complete || out.Position == nil {
		t.Errorf("an open turn: complete %v, position %v", out.Complete, out.Position != nil)
	}
	// Ended by the last king: no dice are thrown, so the position may be sent.
	st = build(t, g, white, []int{4, 3, 6, 6}, "wRa1 bKa8 wKf1 wBk11 bKl12")
	if out := next(st, "Ra1xa8", "Bk11xl12"); !out.Complete || out.Position == nil {
		t.Errorf("taking the last king: complete %v, position %v", out.Complete, out.Position != nil)
	}
}
