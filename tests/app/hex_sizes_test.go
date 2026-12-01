package app_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/internal/batch"
)

// Hex is offered on six boards. 7×7 is still listed, to name the games already made
// of it, but no new game can be made of it by any way of making one (ADR 0177).
func TestHex_TheSizesOffered(t *testing.T) {
	a, err := app.New(newTestConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	srv := httptest.NewServer(a.Router())
	t.Cleanup(srv.Close)
	base := srv.URL

	var defs []struct {
		ID        string `json:"id"`
		Family    string `json:"family"`
		Width     int    `json:"board_width"`
		Withdrawn bool   `json:"withdrawn"`
	}
	if code := doJSON(t, "GET", base+"/api/game-defs", nil, &defs); code != 200 {
		t.Fatalf("game-defs: %d", code)
	}
	var offered []int
	var withdrawn []string
	for _, d := range defs {
		if d.Withdrawn {
			withdrawn = append(withdrawn, d.ID)
		} else if d.Family == "hex-11" {
			offered = append(offered, d.Width)
		}
	}
	slices.Sort(offered)
	if want := []int{9, 11, 13, 15, 17, 19}; !slices.Equal(offered, want) {
		t.Errorf("Hex is offered on %v, want %v", offered, want)
	}
	if !slices.Equal(withdrawn, []string{"hex-7"}) {
		t.Errorf("withdrawn: %v, want hex-7 alone", withdrawn)
	}

	// Its definition is still served, to draw the games made of it, and says so.
	for id, want := range map[string]bool{"hex-7": true, "hex-7~nopie": true, "hex-9": false} {
		var info struct {
			Withdrawn bool `json:"withdrawn"`
		}
		if code := doJSON(t, "GET", base+"/api/game-defs/"+id, nil, &info); code != 200 || info.Withdrawn != want {
			t.Errorf("%s: %d, withdrawn %v, want %v", id, code, info.Withdrawn, want)
		}
	}

	for what, call := range map[string]struct {
		path string
		body map[string]any
	}{
		"a game":      {"/api/games", map[string]any{"game_def_id": "hex-7", "player_name": "Ana"}},
		"a bot match": {"/api/bot-matches", map[string]any{"game_def_id": "hex-7", "bot_a": "random", "bot_b": "random"}},
		"an import":   {"/api/games/import", map[string]any{"game_def_id": "hex-7", "text": "1. a1 b1"}},
		"an env":      {"/api/envs", map[string]any{"game_def_id": "hex-7"}},
	} {
		var refused struct {
			Error string `json:"error"`
		}
		if code := doJSON(t, "POST", base+call.path, call.body, &refused); code != 400 || !strings.Contains(refused.Error, "no longer offered") {
			t.Errorf("%s of hex-7: %d %q, want 400 saying it is no longer offered", what, code, refused.Error)
		}
	}
	spec := batch.Spec{Base: "hex-7", Games: 1, Players: []batch.Player{{Bot: "random"}, {Bot: "random"}}}
	if err := spec.Validate(a.Catalog()); err == nil || !strings.Contains(err.Error(), "no longer offered") {
		t.Errorf("a batch of hex-7: %v", err)
	}
	if code := doJSON(t, "POST", base+"/api/games", map[string]any{"game_def_id": "hex-19", "player_name": "Ana"}, nil); code != 200 {
		t.Errorf("a game of hex-19: %d", code)
	}

	resp, err := http.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	page := string(body)
	if resp.StatusCode != 200 || strings.Contains(page, `value="hex-7"`) || !strings.Contains(page, `value="hex-19"`) {
		t.Errorf("the home page (%d) should list hex-19 to choose and not hex-7", resp.StatusCode)
	}
}
