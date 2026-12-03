// A game's definition answers the same every time (ADR 0164, #524): a client that keeps a picture of a game's
// start can rely on it. A game of Chess960 or The Final Harvest is still set up anew at each start.

package app_test

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/noderunner/bingle/internal/app"
)

func definitionAnswers(t *testing.T) map[string]string {
	t.Helper()
	a, err := app.New(newTestConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	srv := httptest.NewServer(a.Router())
	t.Cleanup(srv.Close)

	_, raw := getJSON(t, srv.URL, "/api/game-defs")
	var defs []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &defs); err != nil || len(defs) == 0 {
		t.Fatalf("GET /api/game-defs: %v (%d games)", err, len(defs))
	}
	out := map[string]string{"": string(raw)}
	for _, d := range defs {
		_, first := getJSON(t, srv.URL, "/api/game-defs/"+d.ID)
		_, again := getJSON(t, srv.URL, "/api/game-defs/"+d.ID)
		if string(first) != string(again) {
			t.Errorf("%s: its definition differs between two requests", d.ID)
		}
		out[d.ID] = string(first)
	}
	return out
}

func TestGameDefinition_IsTheSameEveryTime(t *testing.T) {
	one, two := definitionAnswers(t), definitionAnswers(t)
	for id, want := range one {
		if two[id] != want {
			t.Errorf("%q: its definition differs between two server starts", id)
		}
	}
	if len(one) != len(two) {
		t.Errorf("%d games, then %d", len(one), len(two))
	}
}

func TestChessShuffledGames_AreStillSetUpAnew(t *testing.T) {
	base := newRESTTestServer(t)
	for _, id := range []string{"chess-960", "chess-harvest"} {
		starts := map[string]bool{}
		for range 12 {
			_, raw := postGame(t, base, map[string]string{"game_def_id": id, "player_name": "Alice"}, "")
			var made createGameResponse
			if err := json.Unmarshal(raw, &made); err != nil || made.RoomCode == "" {
				t.Fatalf("%s: POST /api/games: %v (%s)", id, err, raw)
			}
			_, st := getJSON(t, base, "/api/games/"+made.RoomCode+"/state")
			var s getGameStateResponse
			if err := json.Unmarshal(st, &s); err != nil {
				t.Fatal(err)
			}
			starts[string(s.BoardState)] = true
		}
		if len(starts) < 2 {
			t.Errorf("%s: twelve new games began alike", id)
		}
	}
}
