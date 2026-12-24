// Positions laid by hand (ADR 0187): POST /game-defs/{id}/arrange changes a position a client
// keeps, says what may be changed next, plays a fight out, and what it answers starts a game.

package app_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/noderunner/bingle/internal/auth"
)

type arranged struct {
	GameDefID string          `json:"game_def_id"`
	Position  json.RawMessage `json:"position"`
	State     struct {
		Cells    map[string][]json.RawMessage `json:"cells"`
		Reserves map[string]map[string]int    `json:"reserves"`
		Ext      map[string]any               `json:"ext"`
		Ply      int                          `json:"ply"`
	} `json:"state"`
	Seat int `json:"seat"`
	Kit  struct {
		Things []struct {
			ID, Label, Color, Piece, Badge string
			Left                           *int
		} `json:"things"`
		Settings []struct {
			ID    string
			Seat  int
			Value int
		} `json:"settings"`
		Fights []struct {
			ID, At string
			Seat   int
		} `json:"fights"`
	} `json:"kit"`
	Moves []struct {
		Seq         int             `json:"seq"`
		Seat        int             `json:"seat"`
		Action      string          `json:"action"`
		ImpulseSeat *int            `json:"impulse_seat"`
		State       json.RawMessage `json:"state"`
	} `json:"moves"`
	Error string `json:"error"`
}

func arrange(t *testing.T, base, game string, from *arranged, more map[string]any, changes ...map[string]any) (arranged, int) {
	t.Helper()
	body := map[string]any{"changes": changes}
	if from != nil {
		body["position"], body["seat"] = from.Position, from.Seat
	}
	for k, v := range more {
		body[k] = v
	}
	var out arranged
	code := doJSON(t, "POST", base+"/api/game-defs/"+game+"/arrange", body, &out)
	return out, code
}

func (a arranged) left(t *testing.T, thing, color string) int {
	t.Helper()
	for _, x := range a.Kit.Things {
		if x.ID == thing && x.Color == color {
			if x.Left == nil {
				return -1
			}
			return *x.Left
		}
	}
	t.Fatalf("no %s %s in the kit", color, thing)
	return 0
}

func TestArrange_ADeclaredGamesPiecesArePutAndTaken(t *testing.T) {
	base := newRESTTestServer(t)
	at, code := arrange(t, base, "tak-5x5", nil, nil)
	if code != 200 || at.Seat != 1 || at.left(t, "flat", "white") != 21 || at.left(t, "cap", "black") != 1 {
		t.Fatalf("the start: %d %+v", code, at.Kit)
	}
	at, code = arrange(t, base, "tak-5x5", &at, nil,
		map[string]any{"do": "put", "thing": "flat", "color": "white", "at": "a1"},
		map[string]any{"do": "put", "thing": "wall", "color": "black", "at": "a1"},
		map[string]any{"do": "put", "thing": "cap", "color": "black", "at": "c3"},
		map[string]any{"do": "move", "thing": "cap", "color": "black", "at": "c3", "to": "d4"},
		map[string]any{"do": "turn", "seat": 2})
	if code != 200 || len(at.State.Cells["a1"]) != 2 || len(at.State.Cells["d4"]) != 1 || len(at.State.Cells["c3"]) != 0 || at.Seat != 2 {
		t.Fatalf("laid: %d %+v seat %d", code, at.State.Cells, at.Seat)
	}
	// Both kinds of a pool are counted in it, and a piece put twice over is refused in words.
	if at.left(t, "flat", "white") != 20 || at.left(t, "wall", "black") != 20 || at.left(t, "cap", "black") != 0 {
		t.Errorf("left: %+v", at.State.Reserves)
	}
	refused, code := arrange(t, base, "tak-5x5", &at, nil, map[string]any{"do": "put", "thing": "cap", "color": "black", "at": "e5"})
	if code != 400 || refused.Error != "No Capstone is left" {
		t.Errorf("a second capstone: %d %q", code, refused.Error)
	}
	// What is laid starts a game, with the seat it says.
	var made createGameResponse
	if code := doJSON(t, "POST", base+"/api/games", map[string]any{"game_def_id": at.GameDefID, "player_name": "Ana", "seat": 1,
		"opponent": "random", "start_state": at.Position, "start_seat": at.Seat}, &made); code != 200 {
		t.Fatalf("a game from it: %d", code)
	}
	at, code = arrange(t, base, "tak-5x5", &at, nil,
		map[string]any{"do": "take", "thing": "wall", "color": "black", "at": "a1"})
	if code != 200 || len(at.State.Cells["a1"]) != 1 || at.left(t, "wall", "black") != 21 {
		t.Errorf("taken: %d %+v", code, at.State.Cells)
	}
	at, code = arrange(t, base, "tak-5x5", &at, nil, map[string]any{"do": "clear"})
	if code != 200 || len(at.State.Cells) != 0 || at.left(t, "flat", "white") != 21 || at.left(t, "cap", "black") != 1 {
		t.Errorf("cleared: %d %+v", code, at.State)
	}
}

func TestArrange_WhereNothingStacksAPieceTakesThePlaceOfWhatStoodThere(t *testing.T) {
	base := newRESTTestServer(t)
	at, code := arrange(t, base, "breakthrough", nil, nil,
		map[string]any{"do": "put", "thing": "pawn", "color": "white", "at": "a8"})
	if code != 200 || len(at.State.Cells["a8"]) != 1 || !strings.Contains(string(at.State.Cells["a8"][0]), "white") || at.left(t, "pawn", "white") != -1 {
		t.Fatalf("%d %s %s", code, at.State.Cells["a8"], at.Error)
	}
}

func TestArrange_ARulesetsPositionIsItsOwnToChange(t *testing.T) {
	base := newRESTTestServer(t)
	at, code := arrange(t, base, "test-council", nil, nil,
		map[string]any{"do": "move", "thing": "envoy", "color": "red", "at": "north", "to": "hall"},
		map[string]any{"do": "put", "thing": "claimed", "color": "blue", "at": "south"},
		map[string]any{"do": "turn", "seat": 3})
	if code != 200 || at.Seat != 3 || len(at.State.Cells["hall"]) != 1 {
		t.Fatalf("laid: %d seat %d %+v %s", code, at.Seat, at.State.Cells, at.Error)
	}
	if at.State.Ext["view"] == nil {
		t.Error("the state to draw has no view")
	}
	if strings.Contains(string(at.Position), `"view"`) {
		t.Error("the position to keep has a view, which is worked out")
	}
	if n := at.Kit.Settings[1]; n.Seat != 2 || n.Value != 1 {
		t.Errorf("a claim is not counted: %+v", at.Kit.Settings)
	}
	for what, change := range map[string]map[string]any{
		"There is no area \"moon\".":            {"do": "put", "thing": "claimed", "color": "blue", "at": "moon"},
		"The red envoy is on the map.":          {"do": "put", "thing": "envoy", "color": "red", "at": "south"},
		"\"juggle\" is no change to a council.": {"do": "juggle"},
	} {
		if out, code := arrange(t, base, "test-council", &at, nil, change); code != 400 || out.Error != what {
			t.Errorf("%v: %d %q, want %q", change, code, out.Error, what)
		}
	}
}

func TestArrange_AFightIsPlayedOutOrLeftToBePlayed(t *testing.T) {
	base := newRESTTestServer(t)
	at, code := arrange(t, base, "test-council", nil, nil)
	if code != 200 || len(at.Kit.Fights) == 0 {
		t.Fatalf("%d %+v", code, at.Kit)
	}
	quarrel := at.Kit.Fights[1]
	fight := map[string]any{"do": "fight", "fight": quarrel.ID}

	// Begun, it is the asked seat's to answer, and a game may start there.
	begun, code := arrange(t, base, "test-council", &at, nil, fight)
	if code != 200 || begun.Seat != 1 || len(begun.Moves) != 1 || begun.Moves[0].Seat != quarrel.Seat || begun.Moves[0].Action != "claim" {
		t.Fatalf("begun: %d %+v", code, begun)
	}
	var made createGameResponse
	if code := doJSON(t, "POST", base+"/api/games", map[string]any{"game_def_id": "test-council", "player_name": "Ana", "seat": 1,
		"also_seats": []int{2, 3, 4}, "start_state": begun.Position, "start_seat": begun.Seat}, &made); code != 200 {
		t.Fatalf("a game from it: %d", code)
	}
	if code, out := moveNotation(t, base, made.RoomCode, "Ana", "decline"); code != 200 {
		t.Errorf("the answer: %d %v", code, out)
	}

	// Played out, its moves are told as a game's are, and the position is at rest again.
	over, code := arrange(t, base, "test-council", &at, map[string]any{"play": true}, fight)
	if code != 200 || len(over.Moves) != 2 {
		t.Fatalf("played out: %d %+v", code, over)
	}
	if m := over.Moves[1]; m.Seq != 2 || m.Seat != 1 || m.Action != "object" && m.Action != "decline" || m.ImpulseSeat == nil || len(m.State) == 0 {
		t.Errorf("its answer: %+v", over.Moves[1])
	}
	if over.State.Ext["window"] != nil {
		t.Error("the position is not at rest after it")
	}
	// Counted from one each time, as the log of a game that keeps one counts them.
	if len(over.Kit.Fights) == 0 {
		t.Fatal("there is no other quarrel to have")
	}
	again, code := arrange(t, base, "test-council", &over, map[string]any{"play": true}, map[string]any{"do": "fight", "fight": over.Kit.Fights[0].ID})
	if code != 200 || len(again.Moves) == 0 {
		t.Fatalf("another after it: %d %s", code, again.Error)
	}
	var first struct {
		Ply int `json:"ply"`
	}
	if err := json.Unmarshal(again.Moves[0].State, &first); err != nil || over.State.Ply != 0 || again.State.Ply != 0 || first.Ply != 1 || again.Moves[0].Seq != 1 {
		t.Errorf("another after it: ply %d, %d, its first move's %d (%v)", over.State.Ply, again.State.Ply, first.Ply, err)
	}
	// It is the last a request asks for, and one there may be.
	if _, code := arrange(t, base, "test-council", &at, nil, fight, map[string]any{"do": "clear"}); code != 400 {
		t.Errorf("a change after a fight: %d", code)
	}
	if out, code := arrange(t, base, "test-council", &at, nil, map[string]any{"do": "fight", "fight": "quarrel-9"}); code != 400 || out.Error != "There is no such quarrel." {
		t.Errorf("a fight there is not: %d %q", code, out.Error)
	}
	if _, code := arrange(t, base, "tak-5x5", nil, nil, map[string]any{"do": "fight", "fight": "x"}); code != 400 {
		t.Errorf("a fight in a game of none: %d", code)
	}
}

func TestArrange_AGameOfOtherOptionsAndOneThatIsNotLaid(t *testing.T) {
	base := newRESTTestServer(t)
	at, code := arrange(t, base, "test-council", nil, map[string]any{"options": map[string]any{"houses": []string{"owl", "stag", "wolf", "crow"}}})
	if code != 200 || at.GameDefID != "test-council~owl-stag-wolf-crow" {
		t.Fatalf("%d %q %s", code, at.GameDefID, at.Error)
	}
	if again, code := arrange(t, base, at.GameDefID, &at, nil, map[string]any{"do": "clear"}); code != 200 || len(again.State.Cells) != 0 {
		t.Errorf("by its own id: %d %s", code, again.Error)
	}
	if out, code := arrange(t, base, "solitaire", nil, nil); code != 400 {
		t.Errorf("a game of cards: %d %s", code, out.Error)
	}
	if _, code := arrange(t, base, "no-such-game", nil, nil); code != 404 {
		t.Errorf("no such game: %d", code)
	}
	if _, code := arrange(t, base, "breakthrough", nil, map[string]any{"position": map[string]any{"cells": map[string]any{"z9": []map[string]any{{"piece": "pawn", "color": "white"}}}}}); code != 400 {
		t.Errorf("a position with a piece off the board: %d", code)
	}
	var defs []struct {
		ID       string
		Arranges bool
	}
	doJSON(t, "GET", base+"/api/game-defs", nil, &defs)
	arranges := map[string]bool{}
	for _, d := range defs {
		arranges[d.ID] = d.Arranges
	}
	if !arranges["test-council"] || !arranges["breakthrough"] || arranges["chess"] || arranges["solitaire"] || arranges["courtfall"] {
		t.Errorf("the list says: %v", arranges)
	}
}

// Laying a position is work for the server, as a training environment is: it needs the same capability.
func TestArrange_NeedsPlay(t *testing.T) {
	if got := auth.Need("POST", "/api/game-defs/tak-5x5/arrange"); got != auth.CapPlay {
		t.Errorf("it needs %q", got)
	}
}
