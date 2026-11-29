package app_test

import (
	"fmt"
	"testing"
	"time"
)

// A board of hexagons is drawn in three shades that are only just apart, in every
// board theme and in both color schemes, while a board of squares keeps the whole
// contrast of its two.
func TestWebHexBoard_ThreeShadesCloseTogether(t *testing.T) {
	baseURL := newRESTTestServer(t)
	shades := func(sel string) string {
		return `(function () {
			function rgb(el) {
				var n = getComputedStyle(el).fill.match(/[\d.]+/g).slice(0, 3).map(Number);
				return /^color\(/.test(getComputedStyle(el).fill) ? n.map(function (v) { return v * 255; }) : n;
			}
			function pick(cls) { return rgb(document.querySelector('#board ` + sel + `.cell-bg.' + cls + ':not([class*="edge-"])')); }
			function gap(a, b) { return Math.max.apply(null, a.map(function (v, i) { return Math.abs(v - b[i]); })); }
			return String(gap(pick("light"), pick("dark")));
		})()`
	}
	measure := func(def, sel string) (hexGap float64) {
		var created struct {
			RoomCode string `json:"room_code"`
		}
		if code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": def, "player_name": "Alice", "opponent": "random"}, &created); code != 200 {
			t.Fatalf("create %s: %d", def, code)
		}
		ctx, cancel := newChromedpContext(t, 60*time.Second)
		defer cancel()
		openGameAs(t, ctx, baseURL, created.RoomCode, def, "Alice")
		waitJS(t, ctx, def+": cells", `document.querySelector('#board .cell-bg.light') !== null && document.querySelector('#board .cell-bg.dark') !== null`, 15*time.Second)
		for _, scheme := range []string{"light", "dark"} {
			for _, theme := range []string{"wood", "slate", "green", "paper"} {
				if err := runSteps(ctx, stepColorScheme(scheme), stepEval(fmt.Sprintf(`document.documentElement.dataset.board = %q; true`, theme))); err != nil {
					t.Fatal(err)
				}
				var g float64
				if _, err := fmt.Sscan(evalString(t, ctx, shades(sel)), &g); err != nil {
					t.Fatal(err)
				}
				label := fmt.Sprintf("%s, %s, %s", def, theme, scheme)
				if sel == "polygon" {
					if g <= 0 || g > 40 {
						t.Errorf("%s: the lightest and darkest hexagon differ by %.1f of 255, want more than 0 and at most 40", label, g)
					}
					if evalBool(t, ctx, `new Set(["light","mid","dark"].map(function (c) { return getComputedStyle(document.querySelector('#board polygon.cell-bg.' + c + ':not([class*="edge-"])')).fill; })).size !== 3`) {
						t.Errorf("%s: the three shades are not three", label)
					}
				} else if g < 25 {
					t.Errorf("%s: the two squares differ by only %.1f of 255", label, g)
				}
				hexGap = g
			}
		}
		return hexGap
	}
	measure("hex-7", "polygon")
	measure("chess", "rect")
}
