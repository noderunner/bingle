package app_test

import (
	"context"
	"testing"
	"time"
)

func evalNumber(t *testing.T, ctx context.Context, expr string) float64 {
	t.Helper()
	var v float64
	if err := runSteps(ctx, stepEvalTo(expr, &v)); err != nil {
		t.Fatal(err)
	}
	return v
}

// The width of a1's cell and the height a coordinate is drawn at, in CSS pixels.
const (
	hexCellJS  = `document.querySelector('#board .cell[data-position="a1"] .cell-hit').getBoundingClientRect().width`
	hexCoordJS = `(function () {
		var t = document.querySelector("#board .coord"), svg = t.ownerSVGElement, box = svg.viewBox.baseVal, r = svg.getBoundingClientRect();
		return parseFloat(getComputedStyle(t).fontSize) * Math.min(r.width / box.width, r.height / box.height);
	})()`
	// How far the board is scrolled, and whether it can be, across.
	hexScrollJS   = `(function () { var b = document.getElementById("board"); return b.scrollLeft + "," + b.scrollTop; })()`
	hexAcrossJS   = `(function () { var b = document.getElementById("board"); return b.scrollWidth - b.clientWidth; })()`
	hexPageWideJS = `document.documentElement.scrollWidth - window.innerWidth`
)

// On a phone a 19×19 board keeps its cells big enough to tap and its coordinates
// legible: it scrolls inside its own box, which opens on its middle and stays where
// the player left it when a move redraws the page. A 9×9 board fits as it is.
func TestWebHexBoard_ALargeBoardScrollsOnAPhone(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepPhone(360, 740, 2), stepTouchScreen(1)); err != nil {
		t.Fatal(err)
	}
	openNewGame(t, ctx, baseURL, "hex-19")
	waitJS(t, ctx, "the board, opened on its middle", `document.querySelector("#board .cell-hit") !== null && document.getElementById("board").scrollLeft > 0`, 20*time.Second)
	if w := evalNumber(t, ctx, hexCellJS); w < 23.9 {
		t.Errorf("a cell is %.1f px wide, want at least 24", w)
	}
	waitJS(t, ctx, "coordinates of 8 px or more", hexCoordJS+` >= 8`, 10*time.Second)
	across := evalNumber(t, ctx, hexAcrossJS)
	if mid := evalNumber(t, ctx, `document.getElementById("board").scrollLeft`); mid < across/2-2 || mid > across/2+2 {
		t.Errorf("scrolled %.0f of %.0f, want the middle", mid, across)
	}
	if over := evalNumber(t, ctx, hexPageWideJS); over > 0 {
		t.Errorf("the page itself is %.0f px wider than the phone", over)
	}

	// The far corner: scrolled to, tapped and submitted.
	evalString(t, ctx, `(function () { var b = document.getElementById("board"); b.scrollLeft = b.scrollWidth; b.scrollTop = b.scrollHeight; return "ok"; })()`)
	at := evalString(t, ctx, hexScrollJS)
	const corner = `document.querySelector('#board .cell[data-position="s19"] .cell-hit').getBoundingClientRect()`
	x := evalNumber(t, ctx, corner+`.x + `+corner+`.width / 2`)
	y := evalNumber(t, ctx, corner+`.y + `+corner+`.height / 2`)
	if err := runSteps(ctx, stepTouchTap(x, y)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the preview", `document.querySelector('#board .piece[data-position="s19"]') !== null && document.getElementById("submit-move") !== null`, 15*time.Second)
	clickSel(t, ctx, "#submit-move")
	waitJS(t, ctx, "the move played", `document.getElementById("submit-move") === null && document.querySelectorAll("#board .cell.clickable").length > 0`, 15*time.Second)
	if got := evalString(t, ctx, hexScrollJS); got != at {
		t.Errorf("after the move the board is scrolled to %s, want %s as the player left it", got, at)
	}

	openNewGame(t, ctx, baseURL, "hex-9")
	waitJS(t, ctx, "the small board", `document.querySelector('#board .cell[data-position="i9"]') !== null && document.querySelector('#board .cell[data-position="s19"]') === null`, 20*time.Second)
	if over := evalNumber(t, ctx, hexAcrossJS); over > 0 {
		t.Errorf("9×9 scrolls %.0f px across on a phone", over)
	}
	if w := evalNumber(t, ctx, hexCellJS); w < 23.9 {
		t.Errorf("a cell of 9×9 is %.1f px wide, want at least 24", w)
	}
}

// On a wide screen a board fits whole, and its coordinates stay in proportion: they
// grow only as far as legibility needs.
func TestWebHexBoard_CoordinatesOnAWideScreen(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepViewport(1920, 1080)); err != nil {
		t.Fatal(err)
	}
	for _, def := range []string{"hex-9", "hex-19"} {
		openNewGame(t, ctx, baseURL, def)
		waitJS(t, ctx, def+": sized coordinates", `document.querySelector("#board svg") !== null && document.querySelector("#board svg").style.getPropertyValue("--coord-size") !== ""`, 20*time.Second)
		if over := evalNumber(t, ctx, hexAcrossJS); over > 0 {
			t.Errorf("%s scrolls %.0f px across", def, over)
		}
		if px := evalNumber(t, ctx, hexCoordJS); px < 8.5 || px > 20 {
			t.Errorf("%s: coordinates are %.1f px, want 8.5 to 20", def, px)
		}
	}
}
