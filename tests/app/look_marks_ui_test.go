// A look draws a piece as a hex tile with a glyph printed on it and its
// outline in a paint of its own, and gives its family a picture in the list
// of games, with no page script: what an install pack's look can say (#411).

package app_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/tests/testdata"
)

const tilesLook = `{"board": {"style": "free"},
  "pieces": {"ring": {"shape": "hex", "glyph": "🐝", "edge_paint": "#e0a800"}, "marker": {"shape": "chip"}},
  "picture": "list.svg"}`

// newTilesServer serves the shipped games plus test-tiles, the Table fixture
// drawn by tilesLook.
func newTilesServer(t *testing.T) string {
	t.Helper()
	a, err := app.New(newTestConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	mod := testdata.Table()
	mod.ID = "test-tiles"
	mod.Definition = []byte(strings.ReplaceAll(string(mod.Definition), `"test-table"`, `"test-tiles"`))
	mod.Web = []byte(tilesLook)
	mod.Assets = fstest.MapFS{"list.svg": {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><circle cx="5" cy="5" r="4"/></svg>`)}}
	if err := a.Catalog().RegisterModule(mod); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Router())
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestWebLook_MarksAPieceAndPicturesTheGame(t *testing.T) {
	base := newTilesServer(t)
	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()

	// The list of games shows the look's picture, served from the game's files.
	if err := runSteps(ctx, stepNavigate(base+"/")); err != nil {
		t.Fatal(err)
	}
	img := `document.querySelector('.game-card[data-family="test-tiles"] .game-card-preview img')`
	// It loads lazily, once its card is in view.
	waitJS(t, ctx, "the game's card", img, 20*time.Second)
	evalBool(t, ctx, `(document.querySelector('.game-card[data-family="test-tiles"]').scrollIntoView(), true)`)
	waitJS(t, ctx, "the list picture", img+` && `+img+`.complete && `+img+`.naturalWidth > 0`, 20*time.Second)
	if src := evalString(t, ctx, img+`.getAttribute("src")`); src != "/api/game-defs/test-tiles/assets/list.svg" {
		t.Errorf("the list picture is %q", src)
	}

	// In a game, the hand draws the ring as a hex tile edged in its paint,
	// with the glyph on it; the marker is drawn as before.
	var created struct {
		RoomCode string `json:"room_code"`
	}
	if code := doJSON(t, "POST", base+"/api/games", map[string]any{"game_def_id": "test-tiles", "player_name": "Alice", "opponent": "random"}, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	openGameAs(t, ctx, base, created.RoomCode, "test-tiles", "Alice")
	waitJS(t, ctx, "the hand", `document.querySelectorAll("#impulse-card .hand button").length >= 2`, 15*time.Second)
	if got := evalString(t, ctx, `[...document.querySelectorAll("#impulse-card .hand .piece-mark")].map((m) => m.textContent).join(",")`); got != "🐝" {
		t.Errorf("the hand's glyphs: %q, want one bee", got)
	}
	tile := `[...document.querySelectorAll("#impulse-card .hand button")].map((b) => b.querySelector(".piece-mark")).find(Boolean).parentNode.querySelector("polygon.piece-body")`
	if got := evalString(t, ctx, `getComputedStyle(`+tile+`).stroke`); got != "rgb(224, 168, 0)" {
		t.Errorf("the tile's edge is %q", got)
	}
	if n := evalString(t, ctx, `String(`+tile+`.getAttribute("points").split(" ").length)`); n != "6" {
		t.Errorf("the tile has %s corners", n)
	}
}
