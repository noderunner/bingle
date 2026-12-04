package app_test

import (
	"testing"
	"time"
)

// A free hex board (Hive's style) draws no space under a piece, but a tint the
// server sends for a space is drawn on it whether or not it holds a piece:
// under the piece, so the piece stays on top. A space with a piece and no tint
// is as before, with nothing under it (issue #530).
func TestWebFreeHexBoardTintsAnOccupiedSpace(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepNavigate(baseURL+"/")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the page", `document.readyState === "complete"`, 15*time.Second)
	script := `(async () => {
		const { renderBoard } = await import("/static/js/render.js");
		const { applyLook } = await import("/static/js/look.js");
		const info = applyLook({
			id: "made-up-tiles",
			seats: [{ seat: 1, color: "white", label: "White" }, { seat: 2, color: "black", label: "Black" }],
			pieces: [{ type: "tile", label: "Tile" }],
			board: { kind: "hex", positions: [{ id: "a", x: 0, y: 0 }, { id: "b", x: 1, y: 0 }, { id: "c", x: 2, y: 0 }] },
		}, { board: { style: "free" }, pieces: { tile: { shape: "hex" } } });
		const tile = { piece: "tile", color: "white" };
		const host = document.createElement("div");
		document.body.append(host);
		renderBoard(host, info, {
			cells: { a: [tile], c: [tile] },
			tints: { a: "hot", b: "hot" },
			legend: { tints: { hot: { label: "Hot", paint: "#d04020" } } },
			flipped: false, interactive: false, showCoords: false,
		}, {});
		const cell = (id) => host.querySelector('.cell[data-position="' + id + '"]');
		const out = [];
		for (const id of ["a", "b"]) {
			const bg = cell(id) && cell(id).querySelector(".cell-bg");
			if (!bg) out.push(id + ": no space drawn for its tint");
			else if (bg.getAttribute("data-tint") !== "hot") out.push(id + ": the space's tint is " + bg.getAttribute("data-tint"));
		}
		const a = cell("a");
		const kids = [...a.children];
		const bg = a.querySelector(".cell-bg");
		const piece = a.querySelector(".piece");
		if (!piece) out.push("a: its piece is not drawn");
		else if (bg && kids.indexOf(bg) > kids.indexOf(piece)) out.push("a: the tint is drawn over the piece");
		if (cell("c").querySelector(".cell-bg")) out.push("c: an untinted space with a piece has a space drawn under it");
		if (!cell("c").querySelector(".piece")) out.push("c: its piece is not drawn");
		host.remove();
		return out.join("\n") || "ok";
	})()`
	if got := evalStringAwait(t, ctx, script); got != "ok" {
		t.Errorf("the free hex board's tints:\n%s", got)
	}
}
