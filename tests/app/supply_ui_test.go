package app_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/internal/engine/catalog"
)

// A look may draw regions off the board (web.yaml's board.hidden and
// board.supply): a hidden region's cells are not drawn, and a supply region's
// are a row of the Supply card under the players' card, its piece and how many
// there are. A row a move can start from is a button, and pressing it is a
// click on the region's cell; the move being made names it by its piece, since
// the cell is not on the board. Here each player leaps a stone out of a pool.
func TestWebSupply_ARowOfTheSupplyStartsAMove(t *testing.T) {
	cfg := newTestConfig(t)
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	registerFixtures(t, a)
	mod := catalog.Module{ID: "supplied", Definition: []byte(`{
		"id": "supplied", "name": "Supplied", "version": "0.1.0",
		"board": {"generator": {"type": "grid", "width": 7, "height": 1, "adjacency": "orthogonal4"},
			"regions": {"pool": ["0,0", "1,0"], "spare": ["6,0"]}},
		"seats": [{"seat": 1, "color": "red"}, {"seat": 2, "color": "blue"}],
		"pieces": {"stone": {"label": "Stone"}},
		"setup": [{"position": "0,0", "piece": "stone", "color": "red"}, {"position": "1,0", "piece": "stone", "color": "red"},
			{"position": "6,0", "piece": "stone", "color": "blue"}],
		"actions": [{"id": "move", "type": "leap", "pieces": ["stone"], "max_distance": 4}],
		"turn_order": {"type": "round-robin", "seats": [1, 2]},
		"win_condition": {"type": "none"}
	}`), Web: []byte(`{"board": {"hidden": ["spare"], "supply": [{"region": "pool", "piece": "stone", "color": "red"}]}}`)}
	if err := a.Catalog().RegisterModule(mod); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Router())
	t.Cleanup(srv.Close)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	openNewGame(t, ctx, srv.URL, "supplied")

	waitJS(t, ctx, "the supply card", `document.querySelector('#supply-card .supply-row[data-region="pool"]') !== null`, 15*time.Second)
	for _, pos := range []string{"0,0", "1,0", "6,0"} {
		if evalBool(t, ctx, `document.querySelector('#board .cell[data-position="`+pos+`"]') !== null`) {
			t.Errorf("%s is drawn on the board", pos)
		}
	}
	if !evalBool(t, ctx, `document.querySelector('#board .cell[data-position="2,0"]') !== null`) {
		t.Error("2,0 is not drawn on the board")
	}
	// Under the players' card.
	if !evalBool(t, ctx, `document.getElementById("players-card").nextElementSibling === document.getElementById("supply-card")`) {
		t.Error("the supply card is not under the players' card")
	}
	row := `document.querySelector('#supply-card .supply-row[data-region="pool"]')`
	if got := evalString(t, ctx, row+`.textContent.trim() + " | " + `+row+`.getAttribute("aria-label")`); got != "2 | red stone: 2 left" {
		t.Errorf("the row reads %q", got)
	}
	waitJS(t, ctx, "the row offered", row+`.tagName === "BUTTON" && !`+row+`.disabled`, 10*time.Second)
	clickSel(t, ctx, `#supply-card .supply-row[data-region="pool"]`)
	waitJS(t, ctx, "the row chosen", `(function () {
		var r = `+row+`;
		return r.getAttribute("aria-pressed") === "true" && document.querySelector('#board .cell.clickable[data-position="3,0"]') !== null;
	})()`, 10*time.Second)
	if got := evalString(t, ctx, `(document.getElementById("pending-move") || {}).textContent || ""`); got != "red stone" {
		t.Errorf("the move being made reads %q, want its piece", got)
	}
	evalString(t, ctx, `(function () {
		document.querySelector('#board .cell.clickable[data-position="3,0"]').dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
		return "ok";
	})()`)
	waitJS(t, ctx, "Submit", `document.getElementById("submit-move") !== null && !document.getElementById("submit-move").disabled`, 10*time.Second)
	clickSel(t, ctx, "#submit-move")
	waitJS(t, ctx, "the stone out of the pool", `document.querySelector('#board .piece[data-position="3,0"]') !== null && `+row+`.textContent.trim() === "1"`, 15*time.Second)
	// Blue's impulse: the pool is red's, so no move starts there.
	waitJS(t, ctx, "the row not offered", row+`.disabled`, 10*time.Second)
}

// A seat's counter that names a color is that color's piece and its count,
// out of its most, and is read out with the color's name.
func TestWebSupply_ACounterOfAColor(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepNavigate(baseURL+"/")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the page", `document.readyState === "complete"`, 15*time.Second)
	got := evalStringAwait(t, ctx, `(async () => {
		const { colorCounter } = await import("/static/js/game-supply.js");
		const info = { seats: [{ seat: 1, color: "red" }], pieces: [], extra_colors: ["white"] };
		const out = [];
		const shown = colorCounter(info, { id: "white", color: "white", value: 2, max: 4, show_max: true });
		if (!shown || shown.querySelector("svg") === null) out.push("no piece drawn");
		else if (shown.textContent !== "2/4") out.push("reads " + shown.textContent);
		else if (shown.getAttribute("aria-label") !== "White: 2 of 4") out.push("is heard as " + shown.getAttribute("aria-label"));
		if (colorCounter(info, { id: "vp", label: "VP", value: 3 }) !== null) out.push("a counter of no color is drawn as one");
		return out.join("\n") || "ok";
	})()`)
	if got != "ok" {
		t.Errorf("the counter of a color:\n%s", got)
	}
}

// A ruleset whose supply is not on the board (a bag of stones) says what it
// holds in its view, and each entry is a row of the Supply card: its piece in
// its color and the count, nothing to press.
func TestWebSupply_WhatTheViewSaysTheSupplyHolds(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepNavigate(baseURL+"/")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the page", `document.readyState === "complete"`, 15*time.Second)
	got := evalStringAwait(t, ctx, `(async () => {
		const { supplyCard } = await import("/static/js/game-supply.js");
		const info = { seats: [{ seat: 1, color: "green" }], extra_colors: ["red", "blue"], board: { regions: {} },
			pieces: [{ type: "ember", label: "Ember", shape: "disc" }, { type: "drop", label: "Drop", shape: "disc" }] };
		const out = [];
		if (supplyCard(info, {}) !== null) out.push("a card with nothing in it");
		const card = supplyCard(info, {}, { held: [{ piece: "ember", color: "red", count: 7 }, { piece: "drop", color: "blue", count: 0 }] });
		if (!card || card.id !== "supply-card") return "no card";
		const rows = [...card.querySelectorAll(".supply-row")];
		if (rows.length !== 2) out.push(rows.length + " rows");
		const [ember, drop] = rows;
		if (ember.tagName !== "SPAN" || ember.dataset.piece !== "ember") out.push("the first row is " + ember.outerHTML.slice(0, 80));
		if (ember.textContent.trim() !== "7" || ember.getAttribute("aria-label") !== "red ember: 7 left") out.push("it reads " + ember.textContent + " | " + ember.getAttribute("aria-label"));
		if (ember.querySelector(".piece.color-red") === null) out.push("the ember is not red");
		if (!drop.classList.contains("empty") || drop.querySelector(".piece.color-blue") === null) out.push("the empty row is " + drop.className);
		return out.join("; ") || "ok";
	})()`)
	if got != "ok" {
		t.Error(got)
	}
}

// A game's page script may draw what the bag holds its own way (heldSupply): its
// picture is the card, with no title and no rows. One that draws nothing leaves
// the rows.
func TestWebSupply_APageScriptDrawsWhatTheSupplyHolds(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepNavigate(baseURL+"/")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the page", `document.readyState === "complete"`, 15*time.Second)
	got := evalStringAwait(t, ctx, `(async () => {
		const { supplyCard } = await import("/static/js/game-supply.js");
		const info = { seats: [{ seat: 1, color: "green" }], extra_colors: ["red"], board: { regions: {} },
			pieces: [{ type: "ember", label: "Ember", shape: "disc" }] };
		const held = [{ piece: "ember", color: "red", count: 7 }];
		const out = [];
		let given = null;
		const draw = (h, i, { withCard }) => {
			given = [h, i];
			const el = document.createElement("div");
			el.className = "own-bag";
			const stone = document.createElement("span");
			el.append(withCard(stone, h[0]));
			return el;
		};
		const card = supplyCard(info, {}, { held, draw, card: () => () => document.createTextNode("Ember rules") });
		if (!card || card.id !== "supply-card") return "no card";
		if (!given || given[0] !== held || given[1] !== info) out.push("the script was not given what the bag holds");
		if (!card.querySelector(".own-bag")) out.push("the script's picture is not in the card");
		if (card.querySelector("h3")) out.push("the card has a title");
		const stone = card.querySelector(".own-bag span");
		if (!stone || stone.getAttribute("aria-label") !== "red ember: 7 left" || stone.tabIndex !== 0) out.push("the stone has no card: " + (stone && stone.outerHTML));
		if (card.querySelector(".supply-row")) out.push("the card has rows");
		if (card.getAttribute("aria-label") !== "Supply") out.push("the card is heard as " + card.getAttribute("aria-label"));
		const plain = supplyCard(info, {}, { held, draw: () => null });
		if (!plain || plain.querySelectorAll(".supply-row").length !== 1) out.push("a script that draws nothing left no rows");
		return out.join("; ") || "ok";
	})()`)
	if got != "ok" {
		t.Error(got)
	}
}
