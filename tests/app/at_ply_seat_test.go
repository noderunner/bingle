package app_test

import (
	"math/rand"
	"strconv"
	"testing"
)

// playRandom plays random legal moves between Alice and Bob until the game
// ends or limit moves have been made, and returns the number of moves made.
func playRandom(t *testing.T, baseURL, room string, names map[int]string, rng *rand.Rand, limit int) int {
	t.Helper()
	n := 0
	for n < limit {
		var legal struct {
			Seat  int                         `json:"seat"`
			Moves []struct{ Notation string } `json:"options"`
		}
		if code := doJSON(t, "GET", baseURL+"/api/games/"+room+"/selections", nil, &legal); code != 200 || len(legal.Moves) == 0 {
			break // game over
		}
		mv := legal.Moves[rng.Intn(len(legal.Moves))].Notation
		if code, out := moveNotation(t, baseURL, room, names[legal.Seat], mv); code != 200 {
			t.Fatalf("move %s by seat %d: %d %v", mv, legal.Seat, code, out)
		}
		n++
	}
	return n
}

// The seat on impulse at a position asked for by at_ply is the seat that made
// the next impulse's first selection, at every ply of a game with passes (a seat
// that moves twice in a row, each turn a move of its own: ADR 0186), and the
// game's own at the last one.
func TestStateAtPly_ImpulseSeatAtEveryPly(t *testing.T) {
	baseURL := newRESTTestServer(t)
	names := map[int]string{1: "Alice", 2: "Bob"}
	for _, seed := range []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12} {
		room := newTakRoom(t, baseURL, "othello~nopie", "Alice")
		joinRoom(t, baseURL, room, "Bob")
		playRandom(t, baseURL, room, names, rand.New(rand.NewSource(seed)), 200)

		var moves []struct {
			Seat       int   `json:"seat"`
			Ply        int   `json:"ply"`
			Selections []any `json:"selections"`
		}
		doJSON(t, "GET", baseURL+"/api/games/"+room+"/moves", nil, &moves)
		first := map[int]int{} // ply -> seat of its first selection
		again := false         // a pass gives the other seat two moves in a row
		for i, m := range moves {
			first[m.Ply] = m.Seat
			again = again || (i > 0 && moves[i-1].Seat == m.Seat)
		}
		last := moves[len(moves)-1].Ply
		for ply := 0; ply <= last; ply++ {
			var st restState
			if code := doJSON(t, "GET", baseURL+"/api/games/"+room+"/state?at_ply="+strconv.Itoa(ply), nil, &st); code != 200 {
				t.Fatalf("seed %d: state at ply %d: %d", seed, ply, code)
			}
			if ply == last {
				var now restState
				doJSON(t, "GET", baseURL+"/api/games/"+room+"/state", nil, &now)
				if (st.ImpulseSeat == nil) != (now.ImpulseSeat == nil) || (st.ImpulseSeat != nil && *st.ImpulseSeat != *now.ImpulseSeat) {
					t.Errorf("seed %d: last ply's seat %v, the game's %v", seed, st.ImpulseSeat, now.ImpulseSeat)
				}
				continue
			}
			want := first[ply+1]
			if st.ImpulseSeat == nil || *st.ImpulseSeat != want {
				t.Errorf("seed %d: at ply %d the seat is %v, want %d", seed, ply, st.ImpulseSeat, want)
			}
		}
		if again {
			return
		}
	}
	t.Fatal("no seeded game had a pass")
}

// After a move is taken back and others played, every ply of a game for one
// seat still has that seat on impulse, and the last is the game's own.
func TestStateAtPly_ImpulseSeatAfterTakeBacks(t *testing.T) {
	baseURL := newRESTTestServer(t)
	rng := rand.New(rand.NewSource(3))
	move := func(room string) {
		t.Helper()
		var legal struct {
			Options []struct{ Notation string } `json:"options"`
		}
		if code := doJSON(t, "GET", baseURL+"/api/games/"+room+"/selections", nil, &legal); code != 200 || len(legal.Options) == 0 {
			t.Fatalf("selections: %d", code)
		}
		if code, out := moveNotation(t, baseURL, room, "Ana", legal.Options[rng.Intn(len(legal.Options))].Notation); code != 200 {
			t.Fatalf("move: %d %v", code, out)
		}
	}
	// A move that turned a card up cannot be taken back, so try deals until one
	// can. The deals are named, so the same ones are tried in every run.
	for attempt := 1; attempt <= 40; attempt++ {
		var created createGameResponse
		if code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": "solitaire", "player_name": "Ana", "seed": strconv.Itoa(attempt)}, &created); code != 200 {
			t.Fatalf("create solitaire: %d", code)
		}
		room := created.RoomCode
		move(room)
		var out map[string]any
		if code := doJSON(t, "POST", baseURL+"/api/games/"+room+"/undo", map[string]any{"player_name": "Ana"}, &out); code != 200 {
			continue
		}
		var back restState
		doJSON(t, "GET", baseURL+"/api/games/"+room+"/state", nil, &back)
		for i := 0; i < 4; i++ {
			move(room)
		}
		var now restState
		doJSON(t, "GET", baseURL+"/api/games/"+room+"/state", nil, &now)
		if now.State.Ply != back.State.Ply+4 || now.State.Ply < 4 {
			t.Fatalf("ply %d after a take-back to %d and four moves", now.State.Ply, back.State.Ply)
		}
		for ply := 0; ply <= now.State.Ply; ply++ {
			var st restState
			if code := doJSON(t, "GET", baseURL+"/api/games/"+room+"/state?at_ply="+strconv.Itoa(ply), nil, &st); code != 200 {
				t.Fatalf("state at ply %d: %d", ply, code)
			}
			if st.ImpulseSeat == nil || *st.ImpulseSeat != *now.ImpulseSeat {
				t.Errorf("at ply %d the seat is %v, want %d", ply, st.ImpulseSeat, *now.ImpulseSeat)
			}
		}
		return
	}
	t.Fatal("no game could take a move back")
}
