package app_test

import (
	"testing"
	"time"
)

// A look's display may say where a piece's card opens (piece_cards) and which of
// the view's seat counters the page leaves out (hide_counters): applyLook puts
// both on the game's info, beside what the definition's display says.
func TestWebLookSaysWhereCardsOpenAndWhichCountersHide(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepNavigate(baseURL+"/")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the page", `document.readyState === "complete"`, 15*time.Second)
	got := evalStringAwait(t, ctx, `(async () => {
		const { applyLook } = await import("/static/js/look.js");
		const base = { id: "made-up", seats: [{ seat: 1, color: "red" }], pieces: [{ type: "stone", label: "Stone" }],
			board: { kind: "grid", positions: [] }, display: { tints: { hot: { label: "Hot" } } } };
		const out = [];
		const info = applyLook(base, { display: { piece_cards: ["supply"], hide_counters: ["steps"] } });
		if (JSON.stringify(info.display.piece_cards) !== '["supply"]') out.push("piece_cards " + JSON.stringify(info.display.piece_cards));
		if (JSON.stringify(info.display.hide_counters) !== '["steps"]') out.push("hide_counters " + JSON.stringify(info.display.hide_counters));
		if (!info.display.tints || !info.display.tints.hot) out.push("the definition's tints were lost");
		const plain = applyLook(base, { display: { tints: { hot: { paint: "#f00" } } } });
		if ("piece_cards" in plain.display || "hide_counters" in plain.display) out.push("a look without them has them");
		return out.join("; ") || "ok";
	})()`)
	if got != "ok" {
		t.Error(got)
	}
}
