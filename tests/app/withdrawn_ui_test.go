package app_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/app"
)

// The page does not offer a withdrawn game: the list of variants leaves it out, and
// a finished game of it offers a new game of its family in place of a rematch.
func TestWebWithdrawn_NoNewGameIsOffered(t *testing.T) {
	a, err := app.New(newTestConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	srv := httptest.NewServer(a.Router())
	t.Cleanup(srv.Close)
	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()

	var created struct {
		RoomCode string `json:"room_code"`
	}
	if code := doJSON(t, "POST", srv.URL+"/api/games", map[string]any{"game_def_id": "hex-13", "player_name": "Ana", "opponent": "random"}, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	// Withdrawn once the game is made, as hex-7 was under games already being played.
	a.Catalog().Withdraw("hex-13")

	if err := runSteps(ctx, stepNavigate(srv.URL+"/?game=hex-11")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the variants", `document.querySelector("#setup-variant") !== null`, 20*time.Second)
	if got, want := evalString(t, ctx, `[...document.querySelectorAll("#setup-variant option")].map((o) => o.value).join(" ")`), "hex-9 hex-11 hex-15 hex-17 hex-19"; got != want {
		t.Errorf("the variants offered: %q, want %q", got, want)
	}
	if n := evalInt(t, ctx, `document.querySelectorAll('#game_def_id option[value="hex-7"], #game_def_id option[value="hex-13"]').length`); n != 0 {
		t.Errorf("%d withdrawn games can be chosen", n)
	}

	openGameAs(t, ctx, srv.URL, created.RoomCode, "hex-13", "Ana")
	waitJS(t, ctx, "resign", `document.getElementById("resign") && !document.getElementById("resign").disabled`, 20*time.Second)
	clickSel(t, ctx, "#resign")
	clickSel(t, ctx, "#resign")
	waitJS(t, ctx, "a new game", `document.getElementById("new-game") !== null`, 15*time.Second)
	if got := evalString(t, ctx, `document.getElementById("new-game").getAttribute("href")`); got != "/?game=hex-11" {
		t.Errorf("the new game is %q, want the family's", got)
	}
	if n := evalInt(t, ctx, `document.querySelectorAll("#rematch").length`); n != 0 {
		t.Error("a rematch of a withdrawn game is offered")
	}
}
