package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/engine/board"
)

// rimSegments reads what the page drew as the board's rim: for each color, the
// midpoint of every side (the first two corners of each segment's band are the
// side's own), in the board's picture, and for each cell the middle of its hexagon.
const rimSegmentsJS = `(function () {
	var out = {segments: {}, cells: {}, filled: 0, paint: {}};
	document.querySelectorAll("#board path.board-rim").forEach(function (p) {
		var color = p.getAttribute("data-color");
		var list = out.segments[color] = out.segments[color] || [];
		p.getAttribute("d").split("M").slice(1).forEach(function (seg) {
			var n = seg.match(/-?[\d.]+/g).map(Number);
			list.push([(n[0] + n[2]) / 2, (n[1] + n[3]) / 2]);
		});
		out.paint[color] = getComputedStyle(p).fill;
	});
	document.querySelectorAll("#board .cell").forEach(function (g) {
		var b = g.querySelector("polygon.cell-hit").getBBox();
		out.cells[g.getAttribute("data-position")] = [b.x + b.width / 2, b.y + b.height / 2];
	});
	out.filled = document.querySelectorAll('#board .cell-bg[class*="edge-"]').length;
	// The paint a stone of each color has on this page, read off a stone made for the purpose.
	var svg = document.getElementById("board-svg");
	["red", "blue"].forEach(function (c) {
		var g = document.createElementNS("http://www.w3.org/2000/svg", "g");
		g.setAttribute("class", "piece color-" + c);
		var d = document.createElementNS("http://www.w3.org/2000/svg", "circle");
		d.setAttribute("class", "piece-body");
		g.appendChild(d);
		svg.appendChild(g);
		out.paint["stone-" + c] = getComputedStyle(d).fill;
		svg.removeChild(g);
	});
	return JSON.stringify(out);
})()`

type rimRead struct {
	Segments map[string][][2]float64
	Cells    map[string][2]float64
	Filled   int
	Paint    map[string]string
}

func readRim(t *testing.T, ctx context.Context) rimRead {
	t.Helper()
	var r rimRead
	if err := json.Unmarshal([]byte(evalString(t, ctx, rimSegmentsJS)), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// A Hex board draws no goal color in a cell. Each side's outer edge is a line in the
// color of the seat that must join it: one segment for every side of a cell that
// faces off the board, none twice and none left out, a corner showing both colors.
// The line is the paint the stones of that color have, in the dark scheme and on
// another board theme too, and the same on the board turned the other way up and on
// the hex grid.
func TestWebHexRim_TheGoalSidesAreLinesAlongTheEdge(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	openNewGame(t, ctx, baseURL, "hex-9")
	waitJS(t, ctx, "the rim", `document.querySelectorAll("#board path.board-rim").length === 2`, 20*time.Second)

	g, err := board.GenerateHex(9, 9)
	if err != nil {
		t.Fatal(err)
	}
	// The sides facing off the board, from the board's own graph: the cells of the four
	// sides each have as many as they lack of the six neighbours.
	missing := map[string]int{}
	total := 0
	for _, region := range []string{"top", "bottom", "left", "right"} {
		ids, ok := g.Region(region)
		if !ok {
			t.Fatalf("no region %s", region)
		}
		for _, id := range ids {
			if _, seen := missing[string(id)]; !seen {
				missing[string(id)] = 6 - len(g.Neighbors(id))
				total += missing[string(id)]
			}
		}
	}

	check := func(what string) {
		t.Helper()
		r := readRim(t, ctx)
		if r.Filled != 0 {
			t.Errorf("%s: %d cells are filled with a goal color", what, r.Filled)
		}
		red, blue := len(r.Segments["red"]), len(r.Segments["blue"])
		if red+blue != total {
			t.Errorf("%s: %d red and %d blue sides, want %d in all", what, red, blue, total)
		}
		// Red's two sides of the board are the rows' sides that face up and down: the corner
		// cell that faces both ways gives its side to the row, and the other to the column.
		if red != 2*(2*9-1) || blue != total-red {
			t.Errorf("%s: %d red and %d blue sides, want %d red", what, red, blue, 2*(2*9-1))
		}
		// Every cell on the rim has each missing side drawn once, and a corner both colors.
		for id, want := range missing {
			c := r.Cells[id]
			var colors []string
			n := 0
			for color, list := range r.Segments {
				for _, m := range list {
					if d := (m[0]-c[0])*(m[0]-c[0]) + (m[1]-c[1])*(m[1]-c[1]); d > 35*35 && d < 45*45 {
						n++
						colors = append(colors, color)
					}
				}
			}
			if n != want {
				t.Errorf("%s: %s has %d sides drawn, want %d", what, id, n, want)
			}
			if _, corner := map[string]bool{"a1": true, "i1": true, "a9": true, "i9": true}[id]; corner {
				var hasRed, hasBlue bool
				for _, c := range colors {
					hasRed = hasRed || c == "red"
					hasBlue = hasBlue || c == "blue"
				}
				if !hasRed || !hasBlue {
					t.Errorf("%s: the corner %s shows %v, want both colors", what, id, colors)
				}
			}
		}
		for _, color := range []string{"red", "blue"} {
			if r.Paint[color] != r.Paint["stone-"+color] || r.Paint[color] == "" {
				t.Errorf("%s: the %s line is %q, the stones are %q", what, color, r.Paint[color], r.Paint["stone-"+color])
			}
		}
	}
	check("the plain board")

	for _, scheme := range []string{"dark", "light"} {
		if err := runSteps(ctx, stepColorScheme(scheme), stepEval(`document.documentElement.dataset.board = "slate"; true`)); err != nil {
			t.Fatal(err)
		}
		check("slate, " + scheme)
	}

	clickSel(t, ctx, "#open-options")
	waitJS(t, ctx, "the options", `document.getElementById("flip-board") !== null`, 10*time.Second)
	clickSel(t, ctx, "#flip-board")
	waitJS(t, ctx, "the other way up", `document.querySelector('#board .cell[data-position="a1"]') !== null`, 10*time.Second)
	check("flipped")

	setHexStyle(t, ctx, "grid")
	waitJS(t, ctx, "the grid", `document.querySelectorAll("#board .grid-point").length === 81 && document.querySelectorAll("#board path.board-rim").length === 2`, 10*time.Second)
	r := readRim(t, ctx)
	if red, blue := len(r.Segments["red"]), len(r.Segments["blue"]); red+blue != total {
		t.Errorf("the grid: %d red and %d blue sides, want %d in all", red, blue, total)
	}
}

// Brandubh keeps its marked cells filled and draws no rim.
func TestWebHexRim_BrandubhKeepsItsFilledCells(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	openNewGame(t, ctx, baseURL, "brandubh")
	waitJS(t, ctx, "the cells", `document.querySelectorAll("#board .cell-bg").length === 49`, 20*time.Second)
	for sel, want := range map[string]int{"#board rect.cell-bg.edge-red": 4, "#board rect.cell-bg.edge-yellow": 1, "#board .board-rim": 0} {
		if n := evalInt(t, ctx, fmt.Sprintf(`document.querySelectorAll(%q).length`, sel)); n != want {
			t.Errorf("%s: %d, want %d", sel, n, want)
		}
	}
}

// coordRoomJS is the least room, in the picture's units, between a coordinate label and the
// edge of the board's viewBox, over every label, and how many there are.
const coordRoomJS = `(function () {
	var svg = document.getElementById("board-svg"), v = svg.viewBox.baseVal, least = 1e9, n = 0;
	svg.querySelectorAll(".coord").forEach(function (t) {
		var b = t.getBBox();
		n++;
		least = Math.min(least, b.x - v.x, b.y - v.y, v.x + v.width - (b.x + b.width), v.y + v.height - (b.y + b.height));
	});
	return JSON.stringify({least: least, n: n});
})()`

// Every coordinate label lies inside the picture with room to spare, on a board with a rim
// (whose frame grows to make room for it) and on one without, in either view and on the hex grid.
func TestWebHexRim_NoCoordinateIsClippedByTheFrame(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	room := func(what string) {
		t.Helper()
		var r struct {
			Least float64
			N     int
		}
		if err := json.Unmarshal([]byte(evalString(t, ctx, coordRoomJS)), &r); err != nil {
			t.Fatal(err)
		}
		if r.N == 0 || r.Least < 6 {
			t.Errorf("%s: %d labels, the closest %.1f units from the edge of the picture, want at least 6", what, r.N, r.Least)
		}
	}
	// hex-19 in a window this size has the coordinates at their largest in the picture's units.
	for _, def := range []string{"hex-9", "hex-11", "hex-19", "yavalath", "havannah-10"} {
		openNewGame(t, ctx, baseURL, def)
		waitJS(t, ctx, def+": labels", `document.querySelectorAll("#board .coord").length > 0`, 20*time.Second)
		room(def)
		clickSel(t, ctx, "#open-options")
		waitJS(t, ctx, "flip", `document.getElementById("flip-board") !== null`, 10*time.Second)
		clickSel(t, ctx, "#flip-board")
		room(def + " flipped")
		if def == "hex-9" {
			setHexStyle(t, ctx, "grid")
			waitJS(t, ctx, "the grid", `document.querySelectorAll("#board .grid-point").length === 81`, 10*time.Second)
			room(def + " on the grid")
		}
	}
}

// The pointer finds the cell under it on the board whose frame grew for the rim, in both views.
func TestWebHexRim_APointerFindsTheCellUnderIt(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	openNewGame(t, ctx, baseURL, "hex-9")
	waitJS(t, ctx, "the board", `document.querySelectorAll("#board .cell").length === 81`, 20*time.Second)
	const find = `(function () {
		var bad = [];
		document.querySelectorAll("#board .cell").forEach(function (g) {
			var r = g.querySelector(".cell-hit").getBoundingClientRect();
			var hit = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
			var at = hit && hit.closest(".cell");
			if (!at || at.getAttribute("data-position") !== g.getAttribute("data-position")) bad.push(g.getAttribute("data-position"));
		});
		return bad.join(",");
	})()`
	if got := evalString(t, ctx, find); got != "" {
		t.Errorf("cells whose middle is another's: %s", got)
	}
	clickSel(t, ctx, "#open-options")
	waitJS(t, ctx, "flip", `document.getElementById("flip-board") !== null`, 10*time.Second)
	clickSel(t, ctx, "#flip-board")
	clickSel(t, ctx, "#open-options")
	if got := evalString(t, ctx, find); got != "" {
		t.Errorf("flipped, cells whose middle is another's: %s", got)
	}
}
