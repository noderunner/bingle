package chess_test

import (
	"encoding/json"
	"math/rand"
	"slices"
	"testing"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/games/chess"
)

// The Final Harvest's seats.
const (
	hBlack = 1
	hBlue  = 2
)

// graveyard is a position of The Final Harvest: gravestones on the squares
// given, Reapers by color, and seat to move.
func graveyard(t testing.TB, g *catalog.CompiledGame, seat int, graves []string, reapers map[string]string) *state.BoardState {
	t.Helper()
	st := state.NewBoardState()
	for _, sq := range graves {
		st.Set(board.PositionID(sq), state.Occupant{Piece: "gravestone", Color: "grey"})
	}
	for color, sq := range reapers {
		st.Set(board.PositionID(sq), state.Occupant{Piece: "reaper", Color: color})
	}
	ext, _ := json.Marshal(map[string]int{"turn": seat})
	st.SetExt(json.RawMessage(ext))
	if err := chess.New().Validate(g, st); err != nil {
		t.Fatalf("the position is not valid: %v", err)
	}
	return st
}

func harvestPlay(t testing.TB, g *catalog.CompiledGame, st *state.BoardState, seat int, text string) *state.MoveResult {
	t.Helper()
	rs := chess.New()
	mv, err := rs.Parse(g, text)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	res, err := rs.Apply(g, st, seat, mv)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return res
}

// The board of the rules' example game, before either Reaper is placed.
var exampleGraves = []string{
	"b8", "d8", "g8",
	"b7", "d7", "e7", "f7", "g7", "h7",
	"b6", "c6", "f6", "h6",
	"b5", "c5", "f5", "g5", "h5",
	"d4", "g4",
	"b3", "f3", "g3", "h3",
	"d2", "f2", "g2",
	"a1", "b1", "f1", "g1", "h1",
}

// The game starts with 32 gravestones drawn from the seed, both Reapers off
// the board and Black to place theirs on any of the 32 empty squares.
func TestFinalHarvest_Start(t *testing.T) {
	g := variant(t, "chess-harvest")
	rs := chess.New()
	if got := g.Definition.Designers; !slices.Equal(got, []string{"Vadrya Pokshtya"}) {
		t.Errorf("designers %v", got)
	}
	boards := map[string]bool{}
	for seed := uint64(0); seed < 50; seed++ {
		st, err := rs.Start(g, seed)
		if err != nil {
			t.Fatal(err)
		}
		if err := rs.Validate(g, st); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		again, _ := rs.Start(g, seed)
		var key []byte
		for _, id := range st.Occupied() {
			if o, _ := st.Get(id); o.Piece != "gravestone" || o.Color != "grey" {
				t.Fatalf("seed %d: %s holds %s %s", seed, id, o.Color, o.Piece)
			}
			if _, ok := again.Get(id); !ok {
				t.Fatalf("seed %d draws two boards", seed)
			}
			key = append(key, id...)
		}
		boards[string(key)] = true
		if n := len(st.Occupied()); n != 32 {
			t.Fatalf("seed %d: %d gravestones, want 32", seed, n)
		}
		if got := rs.ImpulseSeat(g, st); got != hBlack {
			t.Fatalf("seed %d: seat %d starts", seed, got)
		}
		if n := len(legalIn(g, st, hBlack)); n != 32 {
			t.Fatalf("seed %d: Black may place on %d squares, want 32", seed, n)
		}
		if n := len(legalIn(g, st, hBlue)); n != 0 {
			t.Fatalf("seed %d: Blue has %d moves on Black's turn", seed, n)
		}
	}
	if len(boards) < 45 {
		t.Errorf("50 seeds drew only %d different graveyards", len(boards))
	}
}

// The rules' example: Black places on h8 and Blue on f8, and every capture
// Black can make leaves the black Reaper where Blue takes it.
func TestFinalHarvest_RulesExample(t *testing.T) {
	g := variant(t, "chess-harvest")
	st := graveyard(t, g, hBlack, exampleGraves, nil)
	res := harvestPlay(t, g, st, hBlack, "R@h8")
	if res.NextImpulseSeat != hBlue || res.Notation != "R@h8" {
		t.Fatalf("after R@h8: seat %d, notation %q", res.NextImpulseSeat, res.Notation)
	}
	res = harvestPlay(t, g, res.NewState, hBlue, "R@f8")
	if res.NextImpulseSeat != hBlack {
		t.Fatalf("after R@f8 it is seat %d's turn", res.NextImpulseSeat)
	}
	got := legalIn(g, res.NewState, hBlack)
	slices.Sort(got)
	want := []string{"Rh8xf7", "Rh8xg7", "Rh8xg8", "Rh8xh7"}
	if !slices.Equal(got, want) {
		t.Fatalf("Black's captures %v, want %v", got, want)
	}
	for _, capture := range want {
		after := harvestPlay(t, g, res.NewState, hBlack, capture)
		if after.NextImpulseSeat != hBlue || after.GameEnded {
			t.Fatalf("after %s: seat %d, ended %v", capture, after.NextImpulseSeat, after.GameEnded)
		}
		to := capture[len(capture)-2:]
		if o, _ := after.NewState.Get(board.PositionID(to)); o.Piece != "reaper" || o.Color != "black" {
			t.Errorf("after %s, %s holds %s %s", capture, to, o.Color, o.Piece)
		}
		if _, ok := after.NewState.Get("h8"); ok {
			t.Errorf("after %s the black Reaper is still on h8", capture)
		}
		end := harvestPlay(t, g, after.NewState, hBlue, "Rf8x"+to)
		if !end.GameEnded || end.WinnerSeat == nil || *end.WinnerSeat != hBlue || end.EndReason != "reaper" {
			t.Fatalf("after %s, Rf8x%s: ended %v, reason %q", capture, to, end.GameEnded, end.EndReason)
		}
		out := chess.New().Outcome(g, end.NewState)
		if !out.Ended || out.Winner == nil || *out.Winner != hBlue {
			t.Errorf("the outcome is %+v", out)
		}
	}
}

// A Reaper takes the first piece along each line and stops there, and jumps
// as a knight over anything; it never moves without capturing.
func TestFinalHarvest_Lines(t *testing.T) {
	g := variant(t, "chess-harvest")
	// d4's lines: d6 behind d5, g7 behind f6; b5 is a knight's jump over c4
	// and c5; a1 and h4 are along open lines; nothing on the others.
	st := graveyard(t, g, hBlack, []string{"d5", "d6", "f6", "g7", "c4", "c5", "b5", "a1", "h4"}, map[string]string{"black": "d4", "blue": "h8"})
	got := legalIn(g, st, hBlack)
	slices.Sort(got)
	want := []string{"Rd4xa1", "Rd4xb5", "Rd4xc4", "Rd4xc5", "Rd4xd5", "Rd4xf6", "Rd4xh4"}
	if !slices.Equal(got, want) {
		t.Errorf("d4 captures %v, want %v", got, want)
	}
	// h8 sees g7 on its diagonal, and nothing else.
	if got := legalIn(g, st, hBlue); len(got) != 0 {
		t.Errorf("Blue has moves on Black's turn: %v", got)
	}
}

// A Reaper with nothing to capture loses: Black's on a1 can reach nothing once
// Blue has placed theirs on g4.
func TestFinalHarvest_NoCapture(t *testing.T) {
	g := variant(t, "chess-harvest")
	st := graveyard(t, g, hBlack, []string{"h7", "e2"}, nil)
	st = harvestPlay(t, g, st, hBlack, "R@a1").NewState
	res := harvestPlay(t, g, st, hBlue, "g4")
	if !res.GameEnded || res.WinnerSeat == nil || *res.WinnerSeat != hBlue || res.EndReason != "no-moves" {
		t.Fatalf("ended %v, reason %q, winner %v", res.GameEnded, res.EndReason, res.WinnerSeat)
	}
	if res.Notation != "R@g4" {
		t.Errorf("the bare square g4 was recorded as %q", res.Notation)
	}
}

// The pie rule is offered, unticked: with it, Blue may swap instead of
// placing, once, and keeps the turn to place the Blue Reaper.
func TestFinalHarvest_PieRule(t *testing.T) {
	g := variant(t, "chess-harvest")
	var offered bool
	for _, o := range g.Definition.Options {
		if o.ID == catalog.PieOption {
			offered = true
			if o.Default != false {
				t.Errorf("the pie rule is ticked by default")
			}
		}
	}
	if !offered {
		t.Fatal("the setup does not offer the pie rule")
	}
	st := graveyard(t, g, hBlack, exampleGraves, nil)
	st = harvestPlay(t, g, st, hBlack, "R@e4").NewState
	if slices.Contains(legalIn(g, st, hBlue), "swap") {
		t.Error("the swap is offered without the pie rule")
	}

	pie := variant(t, "chess-harvest~pie")
	st = graveyard(t, pie, hBlack, exampleGraves, nil)
	if slices.Contains(legalIn(pie, st, hBlack), "swap") {
		t.Error("Black may swap")
	}
	st = harvestPlay(t, pie, st, hBlack, "R@e4").NewState
	if !slices.Contains(legalIn(pie, st, hBlue), "swap") {
		t.Fatal("Blue may not swap")
	}
	res := harvestPlay(t, pie, st, hBlue, "swap")
	if res.NextImpulseSeat != hBlue || !state.IsPieSwap(pie, res.Move) {
		t.Fatalf("after the swap it is seat %d's turn (a pie swap: %v)", res.NextImpulseSeat, state.IsPieSwap(pie, res.Move))
	}
	if o, _ := res.NewState.Get("e4"); o.Color != "black" {
		t.Errorf("the swap moved the black Reaper: e4 holds %+v", o)
	}
	after := legalIn(pie, res.NewState, hBlue)
	if slices.Contains(after, "swap") || len(after) != 31 {
		t.Errorf("after the swap Blue has %d moves (%v)", len(after), slices.Contains(after, "swap"))
	}
}

// Notation reads the long and short forms, and random games end with a winner
// within 34 plies, every position valid.
func TestFinalHarvest_RandomGames(t *testing.T) {
	g := variant(t, "chess-harvest~pie")
	rs := chess.New()
	for _, text := range []string{"R@h8", "@h8", "Rh8xg8", "h8xg8", "Rxg8", "xg8", "g8", "swap"} {
		mv, err := rs.Parse(g, text)
		if err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		if mv.Action != "" && mv.Action != "swap" && rs.Format(g, mv) == "" {
			t.Errorf("%s formats as nothing", text)
		}
	}
	rng := rand.New(rand.NewSource(7))
	for game := range 200 {
		st, _ := rs.Start(g, uint64(game))
		for ply := 0; ; ply++ {
			seat := rs.ImpulseSeat(g, st)
			if seat == 0 {
				out := rs.Outcome(g, st)
				if !out.Ended || out.Winner == nil {
					t.Fatalf("game %d ended without a winner: %+v", game, out)
				}
				break
			}
			if ply > 35 {
				t.Fatalf("game %d is still going after %d plies", game, ply)
			}
			moves := rs.Legal(g, st, seat)
			if len(moves) == 0 {
				t.Fatalf("game %d: seat %d has no move and the game goes on", game, seat)
			}
			mv := moves[rng.Intn(len(moves))]
			back, err := rs.Parse(g, rs.Format(g, mv))
			if err != nil {
				t.Fatalf("game %d: %s does not read back: %v", game, rs.Format(g, mv), err)
			}
			res, err := rs.Apply(g, st, seat, back)
			if err != nil {
				t.Fatalf("game %d: %s: %v", game, rs.Format(g, mv), err)
			}
			if err := rs.Validate(g, res.NewState); err != nil {
				t.Fatalf("game %d after %s: %v", game, res.Notation, err)
			}
			if pub := rs.Redact(g, res.NewState, 0); pub == nil {
				t.Fatalf("game %d: no view", game)
			}
			st = res.NewState
		}
	}
}
