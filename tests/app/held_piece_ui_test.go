package app_test

import (
	"testing"
	"time"
)

// A stack is a pile unless the look says its bottom piece holds the top one
// (web.yaml's pieces.<name>.holds): then the two are drawn in one place with no
// height badge, and described as one with the other. On a free board and a
// square one, with the same two pieces both ways round, since only one way is
// held.
func TestWebHeldPiecesAreNotAPile(t *testing.T) {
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
		const out = [];
		for (const style of ["free", "squares"]) {
			const info = applyLook({
				id: "made-up-hoops",
				seats: [{ seat: 1, color: "white", label: "White" }, { seat: 2, color: "black", label: "Black" }],
				pieces: [{ type: "hoop", label: "Hoop" }, { type: "ball", label: "Ball" }],
				board: { kind: "grid", width: 2, height: 1, positions: [{ id: "a1", x: 0, y: 0 }, { id: "b1", x: 1, y: 0 }] },
			}, { board: { style }, pieces: { hoop: { shape: "ring", holds: ["ball"] }, ball: { shape: "disc" } } });
			const hoop = { piece: "hoop", color: "black" };
			const ball = { piece: "ball", color: "white" };
			const host = document.createElement("div");
			document.body.append(host);
			renderBoard(host, info, { cells: { a1: [hoop, ball], b1: [ball, hoop] }, flipped: false, interactive: false, showCoords: false }, {});
			const cell = (id) => host.querySelector('.cell[data-position="' + id + '"]');
			const places = (id) => new Set([...cell(id).querySelectorAll(".piece")].map((p) => p.getAttribute("transform"))).size;
			const badge = (id) => cell(id).querySelector(".height-badge") !== null;
			const label = (id) => cell(id).getAttribute("aria-label");
			if (cell("a1").querySelectorAll(".piece").length !== 2) out.push(style + ": the held pair is not two pieces");
			if (places("a1") !== 1) out.push(style + ": the held pair is offset");
			if (badge("a1")) out.push(style + ": the held pair has a height badge");
			if (!label("a1").includes("black hoop with white ball")) out.push(style + ": the held pair is " + label("a1"));
			if (places("b1") !== 2) out.push(style + ": the pile is not offset");
			if (!badge("b1")) out.push(style + ": the pile has no height badge");
			if (!label("b1").includes("stack of 2")) out.push(style + ": the pile is " + label("b1"));
			host.remove();
		}
		return out.join("\n") || "ok";
	})()`
	if got := evalStringAwait(t, ctx, script); got != "ok" {
		t.Errorf("held pieces drawn wrong:\n%s", got)
	}
}
