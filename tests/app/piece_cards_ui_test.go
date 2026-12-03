package app_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/internal/engine/catalog"
)

// A made-up game of two kinds of piece with a rules text and one without: a stack of embers, an
// ember that can leap, a drop of the opponent's with no space beside it (a tint), a post, tiles of
// which only the drop may be laid, and a supply of which only red's row can be used. dropRules
// is the second kind's text; empty, the game has one kind with rules.
func cardedGame(dropRules string) catalog.Module {
	return catalog.Module{ID: "carded", Definition: fmt.Appendf(nil, `{
		"id": "carded", "name": "Carded", "version": "0.1.0",
		"board": {"generator": {"type": "grid", "width": 5, "height": 5, "adjacency": "orthogonal4"},
			"regions": {"reds": ["4,0"], "blues": ["3,0"], "low": ["0,4", "1,4"]}},
		"seats": [{"seat": 1, "color": "red"}, {"seat": 2, "color": "blue"}],
		"reserves": {"ember": 3, "drop": 3},
		"pieces": {"ember": {"label": "Ember", "code": "E", "rules": "Leaps two spaces. %s"}, "drop": {"label": "Drop", "code": "D", "rules": %q}, "post": {"label": "Post", "code": "P"}},
		"display": {"tints": {"shut": {"label": "Shut in", "text": "No empty space beside it."}}},
		"end_of_turn": [{"effect": "remove-groups", "condition": "no-liberties", "whose": "opponents", "tint": "shut"}],
		"setup": [
			{"position": "0,0", "piece": "ember", "color": "red"}, {"position": "0,0", "piece": "ember", "color": "red"},
			{"position": "0,2", "piece": "drop", "color": "blue"}, {"position": "0,2", "piece": "ember", "color": "red"},
			{"position": "2,2", "piece": "ember", "color": "red"},
			{"position": "4,4", "piece": "drop", "color": "blue"}, {"position": "3,4", "piece": "ember", "color": "red"}, {"position": "4,3", "piece": "ember", "color": "red"},
			{"position": "1,3", "piece": "post", "color": "blue"},
			{"position": "4,0", "piece": "ember", "color": "red"}, {"position": "3,0", "piece": "drop", "color": "blue"}],
		"actions": [{"id": "move", "type": "leap", "pieces": ["ember"], "max_distance": 2},
			{"id": "lay", "type": "place", "pieces": ["drop"], "source": "reserve", "region": "low"}],
		"turn_order": {"type": "round-robin", "seats": [1, 2]},
		"win_condition": {"type": "none"}
	}`, strings.Repeat("It burns what it lands beside. ", 12), dropRules), Web: []byte(`{"board": {"supply": [{"region": "reds", "piece": "ember", "color": "red"}, {"region": "blues", "piece": "drop", "color": "blue"}]}}`)}
}

func openCarded(t *testing.T, ctx context.Context, dropRules string) {
	t.Helper()
	openModule(t, ctx, cardedGame(dropRules))
	waitJS(t, ctx, "the moves", `document.querySelector('#board .cell.clickable[data-position="2,2"]') !== null`, 15*time.Second)
}

func openModule(t *testing.T, ctx context.Context, m catalog.Module) {
	t.Helper()
	a, err := app.New(newTestConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	registerFixtures(t, a)
	if err := a.Catalog().RegisterModule(m); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Router())
	t.Cleanup(srv.Close)
	openNewGame(t, ctx, srv.URL, m.ID)
}

func squareSel(pos string) string { return `#board .cell[data-position="` + pos + `"] .cell-hit` }

func middle(t *testing.T, ctx context.Context, sel string) (float64, float64) {
	t.Helper()
	var at []float64
	if err := runSteps(ctx, stepEvalTo(fmt.Sprintf(`(function () { var e = document.querySelector(%q); if (!e) return []; var r = e.getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; })()`, sel), &at)); err != nil {
		t.Fatal(err)
	}
	if len(at) != 2 {
		t.Fatalf("nothing at %s", sel)
	}
	return at[0], at[1]
}

func pointAt(t *testing.T, ctx context.Context, sel string) {
	t.Helper()
	x, y := middle(t, ctx, sel)
	if err := runSteps(ctx, stepMouseMove(x-2, y), stepMouseMove(x, y)); err != nil {
		t.Fatal(err)
	}
}

func clickMouse(t *testing.T, ctx context.Context, sel string) {
	t.Helper()
	x, y := middle(t, ctx, sel)
	if err := runSteps(ctx, stepMouseMove(x, y), stepMouseDown(x, y), stepMouseUp(x, y)); err != nil {
		t.Fatal(err)
	}
}

// pressSel holds a finger on sel: long enough for a long press and for the events a browser makes
// up after it.
func pressSel(t *testing.T, ctx context.Context, sel string) {
	t.Helper()
	x, y := middle(t, ctx, sel)
	if err := runSteps(ctx, stepCommand(input.DispatchTouchEvent, input.DispatchTouchEventParams{Type: input.DispatchTouchEventTypeTouchStart, TouchPoints: []*input.TouchPoint{{X: x, Y: y}}})); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond)
	if err := runSteps(ctx, stepCommand(input.DispatchTouchEvent, input.DispatchTouchEventParams{Type: input.DispatchTouchEventTypeTouchEnd, TouchPoints: []*input.TouchPoint{}})); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
}

const cardText = `((document.querySelector(".hover-card") || {}).textContent || "")`

func waitCard(t *testing.T, ctx context.Context, what, heading string) {
	t.Helper()
	waitJS(t, ctx, what, fmt.Sprintf(`%s.startsWith(%q)`, cardText, heading), 5*time.Second)
}

func noCard(t *testing.T, ctx context.Context, what string) {
	t.Helper()
	if got := evalString(t, ctx, cardText); got != "" {
		t.Errorf("%s: a card is open: %s", what, got)
	}
}

// shot keeps a picture where BINGLE_SHOTS says, for a person to look at.
func cardShot(t *testing.T, ctx context.Context, name string) {
	t.Helper()
	dir := os.Getenv("BINGLE_SHOTS")
	if dir == "" {
		return
	}
	var png []byte
	if err := runSteps(ctx, stepViewportScreenshot(&png)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/"+name+".png", png, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A pointer that rests on a piece opens its card, and one that passes does not. The card says the
// height of a stack and the words of a tint, stands beside the board, describes the square, and
// never takes a move's click, which closes it.
func TestWebPieceCards_RestOnASquare(t *testing.T) {
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepViewport(1600, 900)); err != nil {
		t.Fatal(err)
	}
	openCarded(t, ctx, "Puts out an ember.")

	pointAt(t, ctx, squareSel("0,0"))
	noCard(t, ctx, "at once")
	waitCard(t, ctx, "the stack's card", "Ember × 2Leaps two spaces.")
	cardShot(t, ctx, "desktop-stack")
	if !evalBool(t, ctx, `document.querySelector('#board .cell[data-position="0,0"]').getAttribute("aria-describedby") === document.querySelector(".hover-card").id`) {
		t.Error("the card does not describe its square")
	}
	if !evalBool(t, ctx, `(function () { var c = document.querySelector(".hover-card").getBoundingClientRect(), b = document.querySelector("#board svg").getBoundingClientRect(); return c.right <= b.left || c.left >= b.right; })()`) {
		t.Error("the card is not beside the board")
	}
	// No native title where there is a card; a piece without one keeps its own.
	for pos, want := range map[string]string{"0,0": "0", "2,2": "0", "1,3": "1", "2,0": "1"} {
		if got := evalString(t, ctx, `String(document.querySelectorAll('#board .cell[data-position="`+pos+`"] > title').length)`); got != want {
			t.Errorf("%s has %s titles, want %s", pos, got, want)
		}
	}
	pointAt(t, ctx, squareSel("0,2"))
	waitCard(t, ctx, "a mixed stack's card", "Ember · stack of 2 (bottom to top): blue drop, red ember")
	pointAt(t, ctx, squareSel("4,4"))
	waitCard(t, ctx, "the tint's words", "DropPuts out an ember.Shut in: No empty space beside it.")
	pointAt(t, ctx, squareSel("1,3"))
	waitJS(t, ctx, "the card gone with the pointer", `document.querySelector(".hover-card") === null`, 5*time.Second)
	if evalBool(t, ctx, `document.querySelector("#board [aria-describedby]") !== null`) {
		t.Error("a square is described by a card that is gone")
	}
	// Passing over a piece opens nothing, nor does resting on one with no rules.
	pointAt(t, ctx, squareSel("2,2"))
	pointAt(t, ctx, squareSel("1,3"))
	time.Sleep(900 * time.Millisecond)
	noCard(t, ctx, "a post")

	pointAt(t, ctx, squareSel("2,2"))
	waitCard(t, ctx, "the ember's card", "EmberLeaps")
	clickMouse(t, ctx, squareSel("2,2"))
	waitJS(t, ctx, "the ember chosen", `document.querySelector('#board .cell.clickable[data-position="2,0"]') !== null && document.querySelector("#board .selected-ring, #board .selected") !== null`, 5*time.Second)
	// The redraw leaves the pointer on the square: the card stays away while it does.
	time.Sleep(900 * time.Millisecond)
	noCard(t, ctx, "after the click")
	pointAt(t, ctx, squareSel("2,0"))
	pointAt(t, ctx, squareSel("2,2"))
	waitCard(t, ctx, "the card again after leaving", "EmberLeaps")
	clickMouse(t, ctx, squareSel("2,0"))
	waitJS(t, ctx, "the ember on its way", `document.querySelector('#board .piece[data-position="2,0"]') !== null`, 5*time.Second)
}

// The keyboard's focus opens a square's card at once, and Enter still makes the move and closes it.
func TestWebPieceCards_KeyboardFocus(t *testing.T) {
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepViewport(1600, 900)); err != nil {
		t.Fatal(err)
	}
	openCarded(t, ctx, "Puts out an ember.")
	// The ember in the middle is next to this square, up or down as the board is drawn.
	if err := runSteps(ctx, stepEval(`document.querySelector('#board .cell[data-position="2,1"]').focus(); true`), stepKey(keyArrowUp)); err != nil {
		t.Fatal(err)
	}
	if !evalBool(t, ctx, `document.activeElement.getAttribute("data-position") === "2,2"`) {
		noCard(t, ctx, "on an empty square")
		if err := runSteps(ctx, stepKey(keyArrowDown), stepKey(keyArrowDown)); err != nil {
			t.Fatal(err)
		}
	}
	if got := evalString(t, ctx, cardText); !strings.HasPrefix(got, "EmberLeaps") {
		t.Fatalf("on focus the card reads %q", got)
	}
	if !evalBool(t, ctx, `document.activeElement.getAttribute("aria-describedby") === document.querySelector('.hover-card[role="tooltip"]').id`) {
		t.Error("the card does not describe the square with the focus")
	}
	if err := runSteps(ctx, stepKey("\r")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the ember chosen", `document.querySelector("#board .selected-ring, #board .selected") !== null`, 5*time.Second)
	noCard(t, ctx, "after Enter")
}

// On a touch screen a long press opens the card where a tap is a move and swallows that tap, on the
// board, the hand and the supply; a tap pins the card of a piece no move uses, and moves as ever elsewhere.
func TestWebPieceCards_LongPressAndTap(t *testing.T) {
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepPhone(390, 844, 2)); err != nil {
		t.Fatal(err)
	}
	openCarded(t, ctx, "Puts out an ember.")
	selected := `document.querySelector("#board .selected-ring, #board .selected") !== null`

	pressSel(t, ctx, squareSel("2,2"))
	waitCard(t, ctx, "the card by a long press", "EmberLeaps")
	cardShot(t, ctx, "phone-board")
	if !evalBool(t, ctx, `document.querySelector(".hover-card.pinned") !== null`) {
		t.Error("the card is not pinned")
	}
	if evalBool(t, ctx, selected) {
		t.Error("the long press also chose the ember")
	}
	if !evalBool(t, ctx, `(function () { var c = document.querySelector(".hover-card"), r = c.getBoundingClientRect(); return r.left >= 0 && r.top >= 0 && r.right <= innerWidth && r.bottom <= innerHeight && c.scrollHeight <= c.clientHeight + 1; })()`) {
		t.Error("the card does not fit the phone")
	}
	if got := evalString(t, ctx, `String(getSelection())`); got != "" {
		t.Errorf("the long press selected %q", got)
	}
	// A touch elsewhere closes it; a tap still moves.
	tapAt(t, ctx, 3, 840)
	waitJS(t, ctx, "the card closed", `document.querySelector(".hover-card") === null`, 5*time.Second)
	tapSel(t, ctx, squareSel("2,2"))
	waitJS(t, ctx, "the ember chosen by a tap", selected, 5*time.Second)
	noCard(t, ctx, "after a tap that moves")
	clickSel(t, ctx, "#back")
	waitJS(t, ctx, "the ember let go", `!(`+selected+`)`, 5*time.Second)

	// No move uses the opponent's drop: a tap is enough, and a second closes the card.
	tapSel(t, ctx, squareSel("4,4"))
	waitCard(t, ctx, "the card by a tap", "Drop")
	tapSel(t, ctx, squareSel("4,4"))
	waitJS(t, ctx, "closed by a second tap", `document.querySelector(".hover-card") === null`, 5*time.Second)
	pressSel(t, ctx, squareSel("4,4"))
	waitCard(t, ctx, "a long press there too", "Drop")
	tapAt(t, ctx, 3, 840)
	waitJS(t, ctx, "the card closed", `document.querySelector(".hover-card") === null`, 5*time.Second)

	// A phone's own long press (a menu) under the same finger is the same gesture, and opens no menu.
	x, y := middle(t, ctx, squareSel("2,2"))
	if err := runSteps(ctx, stepCommand(input.DispatchTouchEvent, input.DispatchTouchEventParams{Type: input.DispatchTouchEventTypeTouchStart, TouchPoints: []*input.TouchPoint{{X: x, Y: y}}})); err != nil {
		t.Fatal(err)
	}
	if !evalBool(t, ctx, `!document.querySelector('#board .cell[data-position="2,2"]').dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }))`) {
		t.Error("the phone's menu would open")
	}
	waitCard(t, ctx, "the card by the phone's own long press", "EmberLeaps")
	if err := runSteps(ctx, stepCommand(input.DispatchTouchEvent, input.DispatchTouchEventParams{Type: input.DispatchTouchEventTypeTouchEnd, TouchPoints: []*input.TouchPoint{}})); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if evalBool(t, ctx, selected) {
		t.Error("the phone's long press also chose the ember")
	}
	tapAt(t, ctx, 3, 840)
	waitJS(t, ctx, "the card closed", `document.querySelector(".hover-card") === null`, 5*time.Second)
	// With no press under way a menu is the browser's.
	if !evalBool(t, ctx, `document.querySelector("#board svg").dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }))`) {
		t.Error("a menu is refused with no press under way")
	}

	// The hand: the drop's tile can be used, the ember's cannot.
	if err := runSteps(ctx, stepEval(`document.querySelector("#hand-red").scrollIntoView({ block: "center" }); true`)); err != nil {
		t.Fatal(err)
	}
	pressSel(t, ctx, `#hand-red .tile[data-piece="drop"]`)
	waitCard(t, ctx, "the tile's card", "Drop: 3 left")
	cardShot(t, ctx, "phone-hand")
	if evalBool(t, ctx, `document.querySelector("#hand-red .tile.chosen") !== null`) {
		t.Error("the long press also chose the tile")
	}
	tapAt(t, ctx, 3, 300)
	waitJS(t, ctx, "the card closed", `document.querySelector(".hover-card") === null`, 5*time.Second)
	tapSel(t, ctx, `#hand-red .tile[data-piece="drop"]`)
	waitJS(t, ctx, "the tile chosen by a tap", `document.querySelector('#hand-red .tile.chosen[data-piece="drop"]') !== null`, 5*time.Second)
	noCard(t, ctx, "after a tap that chooses")
	if !evalBool(t, ctx, `document.querySelector('#hand-red .tile[data-piece="ember"]').disabled`) {
		t.Fatal("the ember's tile can be used")
	}
	tapSel(t, ctx, `#hand-red .tile[data-piece="ember"]`)
	waitCard(t, ctx, "a disabled tile's card", "Ember: 3 left")
	tapAt(t, ctx, 3, 300)
	waitJS(t, ctx, "the card closed", `document.querySelector(".hover-card") === null`, 5*time.Second)
	pressSel(t, ctx, `#hand-red .tile[data-piece="ember"]`)
	waitCard(t, ctx, "a disabled tile's card by a long press", "Ember: 3 left")
}

// The hand and the supply under a mouse and the keyboard: a tile or a row that cannot be used has
// its card too, and every row of the supply is a tab stop without a native title.
func TestWebPieceCards_HandAndSupply(t *testing.T) {
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepViewport(1600, 900)); err != nil {
		t.Fatal(err)
	}
	openCarded(t, ctx, "Puts out an ember.")
	pointAt(t, ctx, `#hand-red .tile[data-piece="ember"]`)
	waitCard(t, ctx, "a disabled tile's card", "Ember: 3 left")
	pointAt(t, ctx, `#supply-card [data-region="blues"]`)
	waitCard(t, ctx, "a disabled row's card", "blue drop: 1 left")
	cardShot(t, ctx, "desktop-supply")
	if evalBool(t, ctx, `document.querySelector("#supply-card [title]") !== null`) {
		t.Error("a row with a card has a native title")
	}
	if err := runSteps(ctx, stepEval(`document.querySelector('#supply-card [data-region="reds"]').focus(); true`)); err != nil {
		t.Fatal(err)
	}
	waitCard(t, ctx, "a row's card on focus", "red ember: 1 left")
	if err := runSteps(ctx, stepKey("\t")); err != nil {
		t.Fatal(err)
	}
	waitCard(t, ctx, "the disabled row is the next tab stop", "blue drop: 1 left")
	if !evalBool(t, ctx, `document.activeElement.getAttribute("aria-describedby") === document.querySelector(".hover-card").id`) {
		t.Error("the card does not describe the row")
	}
	clickMouse(t, ctx, `#supply-card [data-region="reds"]`)
	waitJS(t, ctx, "the row chosen", `document.querySelector('#supply-card [data-region="reds"]').getAttribute("aria-pressed") === "true"`, 5*time.Second)
}

// With one kind of piece that has rules, the board and the supply are as they were.
func TestWebPieceCards_OneKindOfPiece(t *testing.T) {
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepViewport(1600, 900), stepTouchScreen(5)); err != nil {
		t.Fatal(err)
	}
	openCarded(t, ctx, "")
	if !evalBool(t, ctx, `document.querySelector('#board .cell[data-position="2,2"] > title') !== null && document.querySelector('#supply-card [data-region="reds"]').title !== "" && document.querySelector(".card-holder") === null`) {
		t.Error("the squares or the supply lost their native titles")
	}
	pointAt(t, ctx, squareSel("2,2"))
	time.Sleep(900 * time.Millisecond)
	noCard(t, ctx, "resting on a piece")
	pressSel(t, ctx, squareSel("4,4"))
	noCard(t, ctx, "a long press")
	tapSel(t, ctx, squareSel("2,2"))
	waitJS(t, ctx, "a tap moves", `document.querySelector("#board .selected-ring, #board .selected") !== null`, 5*time.Second)
	// The hand's tile keeps its card.
	if err := runSteps(ctx, stepEval(`document.activeElement.blur(); true`)); err != nil {
		t.Fatal(err)
	}
	noCard(t, ctx, "after the tap")
	time.Sleep(1100 * time.Millisecond)
	pointAt(t, ctx, `#hand-red .tile[data-piece="ember"]`)
	waitCard(t, ctx, "the tile's card", "Ember: 3 left")
}

// A hexagonal board's squares have the same cards.
func TestWebPieceCards_HexBoard(t *testing.T) {
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepViewport(1600, 900)); err != nil {
		t.Fatal(err)
	}
	openModule(t, ctx, catalog.Module{ID: "carded-hex", Definition: []byte(`{
		"id": "carded-hex", "name": "Carded hexes", "version": "0.1.0",
		"board": {"generator": {"type": "hexhex", "size": 3}},
		"seats": [{"seat": 1, "color": "red"}, {"seat": 2, "color": "blue"}],
		"pieces": {"ember": {"label": "Ember", "code": "E", "rules": "Leaps."}, "drop": {"label": "Drop", "code": "D", "rules": "Stays."}},
		"setup": [{"position": "c3", "piece": "ember", "color": "red"}],
		"actions": [{"id": "move", "type": "leap", "pieces": ["ember"], "max_distance": 2}],
		"turn_order": {"type": "round-robin", "seats": [1, 2]},
		"win_condition": {"type": "none"}
	}`)})
	waitJS(t, ctx, "the moves", `document.querySelector('#board .cell.clickable[data-position="c3"]') !== null`, 15*time.Second)
	if evalBool(t, ctx, `document.querySelector('#board .cell[data-position="c3"] > title') !== null`) {
		t.Error("a hex with a card has a native title")
	}
	pointAt(t, ctx, squareSel("c3"))
	waitCard(t, ctx, "the hex's card", "EmberLeaps.")
}
