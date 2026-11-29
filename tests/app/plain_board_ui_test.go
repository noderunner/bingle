package app_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/internal/engine/catalog"
)

// A look may draw a board of squares as a plain grid (web.yaml's board.plain):
// every square in the board's light paint, ruled apart, with the squares of
// its marked regions in the other paint, as a printed board marks where the
// pieces start. And a piece with a color of its own is drawn in it in the
// hand, not in its seat's.
func TestWebLook_APlainBoardItsMarkedSquaresAndAPieceOfItsOwnColor(t *testing.T) {
	cfg := newTestConfig(t)
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	registerFixtures(t, a)
	mod := catalog.Module{ID: "plain", Definition: []byte(`{
		"id": "plain", "name": "Plain", "version": "0.1.0",
		"board": {"generator": {"type": "grid", "width": 4, "height": 4, "adjacency": "orthogonal4", "labels": "algebraic"},
			"regions": {"start": ["a1", "d4"]}},
		"seats": [{"seat": 1, "color": "red", "colors": ["red", "yellow"]}, {"seat": 2, "color": "blue"}],
		"pieces": {"stone": {"label": "Stone"}, "sun": {"label": "Sun", "color": "yellow"}},
		"reserves": {"stone": 3, "sun": 2},
		"actions": [{"id": "place", "type": "place", "pieces": ["stone", "sun"], "source": "reserve"}],
		"turn_order": {"type": "round-robin", "seats": [1, 2]},
		"win_condition": {"type": "none"}
	}`), Web: []byte(`{"board": {"plain": true, "marked": ["start"]}}`)}
	if err := a.Catalog().RegisterModule(mod); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Router())
	t.Cleanup(srv.Close)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	openNewGame(t, ctx, srv.URL, "plain")

	waitJS(t, ctx, "the board", `document.querySelectorAll('#board .cell-bg').length === 16`, 15*time.Second)
	got := evalString(t, ctx, `(function () {
		var out = [];
		var dark = [...document.querySelectorAll('#board .cell-bg.dark')].map(function (r) { return r.parentNode.dataset.position; }).sort().join(" ");
		if (dark !== "a1 d4") out.push("the dark squares are " + dark);
		if (document.querySelectorAll('#board .cell-bg.light').length !== 14) out.push("not every other square is light");
		if (document.querySelectorAll('#board .cell-bg.ruled').length !== 16) out.push("the squares are not ruled apart");
		var line = getComputedStyle(document.querySelector('#board .cell-bg.ruled')).stroke;
		if (!line || line === "none") out.push("a ruled square has no line");
		return out.join("; ") || "ok";
	})()`)
	if got != "ok" {
		t.Error(got)
	}
	// The hand: the stone in the seat's red, the sun in its own yellow.
	waitJS(t, ctx, "the hand", `document.querySelector('.hand [data-piece="sun"]') !== null`, 10*time.Second)
	for piece, color := range map[string]string{"stone": "red", "sun": "yellow"} {
		if !evalBool(t, ctx, `document.querySelector('.hand [data-piece="`+piece+`"] .piece.color-`+color+`') !== null`) {
			t.Errorf("the %s in hand is not %s: %s", piece, color, evalString(t, ctx, `document.querySelector('.hand [data-piece="`+piece+`"]').innerHTML.slice(0, 120)`))
		}
	}
}

// A chequered board is as it was: no square is ruled, and the squares alternate.
func TestWebLook_AChequeredBoardIsNotRuled(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	openNewGame(t, ctx, baseURL, "breakthrough")
	waitJS(t, ctx, "the board", `document.querySelectorAll('#board .cell-bg').length === 64`, 15*time.Second)
	if got := evalString(t, ctx, `document.querySelectorAll('#board .cell-bg.ruled').length + " " + document.querySelectorAll('#board .cell-bg.dark').length`); got != "0 32" {
		t.Errorf("ruled and dark squares: %s", got)
	}
}
