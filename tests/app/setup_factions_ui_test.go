package app_test

import (
	"fmt"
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

// owlNeedsTheCourt has the server's answer say that one of Council's houses is only for a table with The Court.
const owlNeedsTheCourt = `(() => {
	const real = window.fetch;
	window.fetch = async (url, init) => {
		const res = await real(url, init);
		if (!String(url).endsWith("/api/game-defs/test-council")) return res;
		const info = await res.json();
		info.options.find((o) => o.kind === "seat-choice").choices.find((c) => c.id === "owl").needs = "court";
		return new Response(JSON.stringify(info), {status: 200, headers: {"Content-Type": "application/json"}});
	};
})()`

// A choice that needs an option is offered in the lobby only at a table that has it.
func TestWebLobby_AFactionThatNeedsAnOptionIsOfferedOnlyWithIt(t *testing.T) {
	baseURL := newRESTTestServer(t)
	for _, c := range []struct {
		name  string
		court bool
		want  string
	}{{"without it", false, "crow,stag,wolf,ram"}, {"with it", true, "crow,stag,wolf,ram,owl"}} {
		t.Run(c.name, func(t *testing.T) {
			var created createGameResponse
			body := map[string]any{"game_def_id": "test-council", "player_name": "Alice", "lobby": true, "options": map[string]any{"houses": []string{"stag", "crow", "wolf", "ram"}, "court": c.court}}
			if code := doJSON(t, "POST", baseURL+"/api/games", body, &created); code != 200 {
				t.Fatalf("create: %d", code)
			}
			ctx, cancel := newChromedpContext(t, 60*time.Second)
			defer cancel()
			// openGameAs waits for a board, which a lobby does not have.
			if err := runSteps(ctx,
				stepAddScript(owlNeedsTheCourt),
				stepNavigate(baseURL+"/healthz"),
				stepEval(fmt.Sprintf(`localStorage.setItem("bingle.games", JSON.stringify([{code: %q, def: "test-council", name: "Alice", ts: Date.now()}])); localStorage.setItem("bingle.name", '"Alice"'); true`, created.RoomCode)),
				stepNavigate(baseURL+"/game/"+created.RoomCode),
			); err != nil {
				t.Fatal(err)
			}
			waitJS(t, ctx, "an open seat's houses", `document.querySelector("select.lobby-faction-select") !== null`, 20*time.Second)
			if got := evalString(t, ctx, `[...document.querySelector("select.lobby-faction-select").options].map((o) => o.value).join(",")`); got != c.want {
				t.Errorf("the lobby offers %s, want %s", got, c.want)
			}
		})
	}
}
