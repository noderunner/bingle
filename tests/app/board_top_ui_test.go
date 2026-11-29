package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

// boardTopJS measures where the board's cells start and end inside the board's column.
const boardTopJS = `(function () {
	var col = document.querySelector(".board-column").getBoundingClientRect();
	var cells = [...document.querySelectorAll("#board .cell")].map(function (c) { return c.getBoundingClientRect(); });
	var box = document.getElementById("board").getBoundingClientRect();
	var svg = document.querySelector("#board svg").getBoundingClientRect();
	var inspector = document.getElementById("inspector");
	return JSON.stringify({
		column: {top: col.top, bottom: col.bottom, left: col.left, right: col.right},
		box: {top: box.top, bottom: box.bottom, width: box.width},
		svg: {top: svg.top, bottom: svg.bottom, width: svg.width, height: svg.height},
		cellsTop: Math.min.apply(null, cells.map(function (r) { return r.top; })),
		cellsBottom: Math.max.apply(null, cells.map(function (r) { return r.bottom; })),
		inspectorTop: inspector ? inspector.getBoundingClientRect().top : 0,
	});
})()`

type boardTop struct {
	Column                              struct{ Top, Bottom, Left, Right float64 }
	Box                                 struct{ Top, Bottom, Width float64 }
	SVG                                 struct{ Top, Bottom, Width, Height float64 }
	CellsTop, CellsBottom, InspectorTop float64
}

// openFitted opens a game of def against a bot in a window of w by h and measures its board.
func openFitted(t *testing.T, ctx context.Context, base, def string, w, h int64) boardTop {
	t.Helper()
	var created struct {
		RoomCode string `json:"room_code"`
	}
	if code := doJSON(t, "POST", base+"/api/games", map[string]any{"game_def_id": def, "player_name": "Alice", "opponent": "random"}, &created); code != 200 {
		t.Fatalf("create %s: %d", def, code)
	}
	if err := runSteps(ctx, stepViewport(w, h)); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, ctx, base, created.RoomCode, def, "Alice")
	waitJS(t, ctx, "the cells", `document.querySelectorAll("#board .cell").length > 0 && document.getElementById("inspector") !== null`, 15*time.Second)
	var m boardTop
	if err := json.Unmarshal([]byte(evalString(t, ctx, boardTopJS)), &m); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("BINGLE_PICTURES"); dir != "" {
		var png []byte
		if err := runSteps(ctx, stepViewportScreenshot(&png)); err == nil {
			_ = os.WriteFile(fmt.Sprintf("%s/%s-%dx%d.png", dir, def, w, h), png, 0o644)
		}
	}
	t.Logf("%s at %dx%d: %+v", def, w, h, m)
	return m
}

// A board that is limited by its width starts at the top of its column, and the height
// left over is under it; a board limited by its height is as it was.
func TestWebFitScreen_TheBoardStartsAtTheTopOfItsColumn(t *testing.T) {
	base := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	for _, c := range []struct {
		def  string
		w, h int64
	}{
		{"hex-11", 1280, 800}, // wide picture, limited by its width
		{"chess", 1100, 800},  // square, limited by its width in a narrow window
		{"chess", 1920, 800},  // square, limited by its height
		{"hex-11", 1920, 800},
	} {
		m := openFitted(t, ctx, base, c.def, c.w, c.h)
		// The cells start within a few pixels of the picture's own top edge (its frame and
		// coordinates are a little way in), which is the top of the column.
		if gap := m.SVG.Top - m.Column.Top; gap > 3 {
			t.Errorf("%s at %dx%d: the picture starts %.0fpx below the top of its column", c.def, c.w, c.h, gap)
		}
		if gap := m.CellsTop - m.SVG.Top; gap > 0.07*m.SVG.Height {
			t.Errorf("%s at %dx%d: the cells start %.0fpx inside the picture", c.def, c.w, c.h, gap)
		}
		// What is drawn under the board stays against it.
		if gap := m.InspectorTop - m.CellsBottom; gap > 0.07*m.SVG.Height+4 {
			t.Errorf("%s at %dx%d: the line under the board is %.0fpx below the cells", c.def, c.w, c.h, gap)
		}
	}
}
