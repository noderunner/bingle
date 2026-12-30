package app_test

import (
	"testing"
	"time"
)

// twoFactions has the server's answer on Hex say that each of its two seats chooses a faction: no game of the public
// build has both.
const twoFactions = `(() => {
	const real = window.fetch;
	window.fetch = async (url, init) => {
		const res = await real(url, init);
		if (!String(url).endsWith("/api/game-defs/hex-11")) return res;
		const info = await res.json();
		info.options = [...(info.options || []), {id: "factions", kind: "seat-choice", label: "Factions", choices: [{id: "a", label: "A"}, {id: "b", label: "B"}]}];
		return new Response(JSON.stringify(info), {status: 200, headers: {"Content-Type": "application/json"}});
	};
})()`

// Two seats that choose factions are set up one by one and gather in a lobby, as at a larger table; any other game of
// two still asks for an opponent and who begins.
func TestWebSetup_TwoFactionsAreSetUpSeatBySeat(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepAddScript(twoFactions), stepNavigate(baseURL+"/?game=hex-11")); err != nil {
		t.Fatal(err)
	}
	const (
		asked = `!document.getElementById("opponent-choices").closest(".field").hidden && !document.getElementById("seat-choices").closest(".field").hidden`
		moves = `!document.getElementById("start-mode-field").hidden`
		lobby = `document.getElementById("lobby").checked`
	)
	waitJS(t, ctx, "two seats", `document.querySelectorAll("#slots-field .slot-select").length === 2`, 20*time.Second)
	if evalBool(t, ctx, asked) || evalBool(t, ctx, moves) {
		t.Error("the page asks for an opponent, who begins or a move log besides the seats")
	}
	if !evalBool(t, ctx, lobby) {
		t.Error("two factions do not gather in a lobby")
	}
	if !evalBool(t, ctx, `document.querySelector("#slots-field #option-pie-rule") !== null && document.getElementById("setup-options").hidden`) {
		t.Error("the game's options are not under its seats")
	}
	if err := runSteps(ctx, stepNavigate(baseURL+"/?game=gomoku")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the opponent and who begins", `document.getElementById("slots-field") === null && `+asked+` && `+moves+` && !`+lobby, 20*time.Second)
}
