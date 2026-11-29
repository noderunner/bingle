package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// A board of hexagons is drawn in three shades that are only just apart, in every
// board theme the page has and in both color schemes, while a board of squares keeps
// the whole contrast of its two.
//
// A plain theme fills a cell with a color, which is measured as it computes. An
// illustrated theme fills it with a pattern, and the test reads the pattern's base
// paint (the fill of its first rectangle, the paint the shade is made of), which
// is what the page exposes of it; the weave drawn over it is the same in all three.
func TestWebHexBoard_ThreeShadesCloseTogether(t *testing.T) {
	baseURL := newRESTTestServer(t)
	const gapJS = `(function (sel) {
		function paint(el) {
			var f = getComputedStyle(el).fill, m = /url\("?#([^")]+)"?\)/.exec(f);
			if (m) { var r = document.querySelector('#' + CSS.escape(m[1]) + ' rect'); f = getComputedStyle(r).fill; }
			var n = f.match(/[\d.]+/g).map(Number);
			if (/^color\(/.test(f)) n = n.map(function (v) { return v * 255; });
			return [n[0], n[1], n[2], (n.length > 3 ? n[3] : 1) * 255];
		}
		function pick(cls) { return paint(document.querySelector('#board ' + sel + '.cell-bg.' + cls + ':not([class*="edge-"])')); }
		function gap(a, b) { return Math.max.apply(null, a.map(function (v, i) { return Math.abs(v - b[i]); })); }
		var l = pick("light"), d = pick("dark");
		if (sel === "rect") return JSON.stringify({gap: gap(l, d), distinct: true});
		var m = pick("mid");
		return JSON.stringify({gap: gap(l, d), distinct: gap(l, m) > 0 && gap(m, d) > 0});
	})`
	type result struct {
		Gap      float64
		Distinct bool
	}
	measure := func(ctx context.Context, sel string) result {
		var r result
		if err := json.Unmarshal([]byte(evalString(t, ctx, gapJS+`("`+sel+`")`)), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	open := func(def string) (context.Context, func()) {
		var created struct {
			RoomCode string `json:"room_code"`
		}
		if code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": def, "player_name": "Alice", "opponent": "random"}, &created); code != 200 {
			t.Fatalf("create %s: %d", def, code)
		}
		ctx, cancel := newChromedpContext(t, 90*time.Second)
		openGameAs(t, ctx, baseURL, created.RoomCode, def, "Alice")
		waitJS(t, ctx, def+": cells", `document.querySelector('#board .cell-bg.light') !== null && document.querySelector('#board .cell-bg.dark') !== null`, 15*time.Second)
		return ctx, cancel
	}
	hexCtx, cancelHex := open("hex-7")
	defer cancelHex()
	sqCtx, cancelSq := open("chess")
	defer cancelSq()
	// Every theme the page has: the ones its stylesheets select, and the default.
	var themes []string
	if err := json.Unmarshal([]byte(evalString(t, hexCtx, `JSON.stringify(["wood"].concat([...document.styleSheets].flatMap(function (ss) { return [...ss.cssRules]; }).flatMap(function (r) { var m = r.selectorText && r.selectorText.match(/data-board="([a-z]+)"/); return m ? [m[1]] : (r.cssRules ? [...r.cssRules].flatMap(function (q) { var k = q.selectorText && q.selectorText.match(/data-board="([a-z]+)"/); return k ? [k[1]] : []; }) : []); }).filter(function (v, i, a) { return a.indexOf(v) === i && v !== "wood"; })))`)), &themes); err != nil || len(themes) < 10 {
		t.Fatalf("themes %v: %v", themes, err)
	}
	for _, scheme := range []string{"light", "dark"} {
		for _, theme := range themes {
			for _, ctx := range []context.Context{hexCtx, sqCtx} {
				if err := runSteps(ctx, stepColorScheme(scheme), stepEval(fmt.Sprintf(`document.documentElement.dataset.board = %q; true`, theme))); err != nil {
					t.Fatal(err)
				}
			}
			h, q := measure(hexCtx, "polygon"), measure(sqCtx, "rect")
			t.Logf("%s, %s: hexagons %.1f, squares %.1f of 255", theme, scheme, h.Gap, q.Gap)
			if h.Gap <= 0 || h.Gap > 14 || !h.Distinct {
				t.Errorf("%s, %s: the lightest and darkest hexagon differ by %.1f of 255 (three shades: %v), want more than 0 and at most 14", theme, scheme, h.Gap, h.Distinct)
			}
			if q.Gap < 25 || h.Gap > q.Gap/2 {
				t.Errorf("%s, %s: squares differ by %.1f, hexagons by %.1f", theme, scheme, q.Gap, h.Gap)
			}
		}
	}
}
