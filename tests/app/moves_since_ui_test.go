package app_test

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// sinceMove is one record of GET /games/{code}/moves, as far as the marks need it.
type sinceMove struct {
	Seat     int         `json:"seat"`
	From     string      `json:"from"`
	To       string      `json:"to"`
	Aim      string      `json:"aim"`
	Auto     bool        `json:"auto"`
	AutoPlay bool        `json:"auto_play"`
	Reaction bool        `json:"reaction"`
	Path     []string    `json:"path"`
	Selects  []sinceMove `json:"selections"`
}

func (m sinceMove) squares() []string {
	var out []string
	add := func(s string) {
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	each := m.Selects
	if len(each) == 0 {
		each = []sinceMove{m}
	}
	for _, x := range each {
		add(x.From)
		if len(x.Path) > 0 {
			for _, p := range x.Path {
				add(p)
			}
		} else {
			add(x.To)
		}
		add(x.Aim)
	}
	return out
}

// sinceMark is one expected badge: the number of the move and the seat that played it, on a square.
type sinceMark struct {
	N, Seat int
	At      string
}

// sinceOf is what the page marks for the player of seat `me`, worked out from the server's
// record: the others' moves after the player's last full turn (a move chosen by them, which
// answered no reaction, as the server says), numbered in order, and the number of moves that turn leaves the game at.
func sinceOf(moves []sinceMove, me int) (from int, marks []sinceMark, count int) {
	for i := len(moves) - 1; i >= 0; i-- {
		if m := moves[i]; m.Seat == me && !m.Auto && !m.AutoPlay && !m.Reaction {
			from = i + 1
			break
		}
	}
	for i := from; i < len(moves); i++ {
		if moves[i].Seat == me {
			continue
		}
		count++
		for _, at := range moves[i].squares() {
			marks = append(marks, sinceMark{N: count, Seat: moves[i].Seat, At: at})
		}
	}
	return from, marks, count
}

func readMoves(t *testing.T, baseURL, room string) []sinceMove {
	t.Helper()
	var moves []sinceMove
	if code := doJSON(t, "GET", baseURL+"/api/games/"+room+"/moves", nil, &moves); code != 200 {
		t.Fatalf("moves: %d", code)
	}
	return moves
}

func (m sinceMark) String() string { return fmt.Sprintf("%s:%d:%d", m.At, m.N, m.Seat) }

func markList(marks []sinceMark, upTo int) string {
	var out []string
	for _, m := range marks {
		if m.N <= upTo {
			out = append(out, m.String())
		}
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// drawnMarks lists "<square>:<n>:<seat>" of every badge on the board.
const drawnMarks = `Array.from(document.querySelectorAll("#board .cell")).flatMap((c) => Array.from(c.querySelectorAll(".since-badge")).map((b) => c.getAttribute("data-position") + ":" + b.dataset.n + ":" + b.dataset.seat)).sort().join(",")`

// tintedSquares lists the squares tinted as the last move.
const tintedSquares = `Array.from(document.querySelectorAll("#board .cell")).filter((c) => c.querySelector(".last-move")).map((c) => c.getAttribute("data-position")).sort().join(",")`

var councilLabels = map[int]string{1: "Crow", 2: "Stag", 3: "Wolf", 4: "Ram"}

// pieceList is piecesJS for a public position of the room at the given move count.
func pieceList(t *testing.T, baseURL, room string, at int) string {
	t.Helper()
	var st struct {
		State struct {
			Cells map[string][]struct {
				Piece string `json:"piece"`
				Color string `json:"color"`
			} `json:"cells"`
		} `json:"state"`
	}
	if code := doJSON(t, "GET", fmt.Sprintf("%s/api/games/%s/state?at_ply=%d", baseURL, room, at), nil, &st); code != 200 {
		t.Fatalf("state at %d: %d", at, code)
	}
	var out []string
	for pos, stack := range st.State.Cells {
		for _, pc := range stack {
			out = append(out, pos+":"+pc.Color+":"+pc.Piece)
		}
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// A table of four against three bots: each move the bots played since Alice's own is marked
// on its squares with its number and its seat, in the words of a screen reader as well; with
// the last-move setting off nothing is marked; a spectator and a table of two have none.
func TestWebMovesSince_MarkedAndTold(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepAddScript(countFetches)); err != nil {
		t.Fatal(err)
	}
	room := councilWithBots(t, ctx, baseURL, "off", nil)
	quiet(t, ctx)
	moves := readMoves(t, baseURL, room)
	_, marks, count := sinceOf(moves, 1)
	if count < 1 {
		t.Fatalf("the bots played %d moves since Alice's", count)
	}
	want := markList(marks, count)
	waitJS(t, ctx, "the marks", drawnMarks+` === `+jsString(want), 10*time.Second)
	var squares []string
	for _, m := range marks {
		squares = append(squares, m.At)
	}
	sort.Strings(squares)
	if got := evalString(t, ctx, tintedSquares); got != strings.Join(uniq(squares), ",") {
		t.Errorf("tinted squares %q, want %q", got, strings.Join(uniq(squares), ","))
	}
	// Each square says whose move it was, in words.
	for _, m := range marks {
		words := fmt.Sprintf("move %d since yours, %s", m.N, councilLabels[m.Seat])
		expr := fmt.Sprintf(`(document.querySelector('#board .cell[data-position="%s"]').getAttribute("aria-label") || "").includes(%s)`, m.At, jsString(words))
		if !evalBool(t, ctx, expr) {
			t.Errorf("%s does not say %q", m.At, words)
		}
	}
	// Each badge's edge is in its seat's paint: a different one for each seat.
	edges := evalString(t, ctx, `Array.from(document.querySelectorAll("#board .since-badge")).map((b) => b.dataset.seat + ":" + b.querySelector(".since-disc").getAttribute("class")).sort().join("|")`)
	seen := map[string]string{}
	for _, e := range strings.Split(edges, "|") {
		seat, class, _ := strings.Cut(e, ":")
		seen[seat] = class
	}
	paints := map[string]bool{}
	for _, class := range seen {
		paints[class] = true
	}
	if len(paints) != len(seen) {
		t.Errorf("seats share a paint: %v", seen)
	}

	// A spectator sees neither the marks nor the button.
	ctx2, cancel2 := newChromedpContext(t, 60*time.Second)
	defer cancel2()
	if err := runSteps(ctx2, stepAddScript(paceScript("off"))); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, ctx2, baseURL, room, "test-council", "Spectator")
	waitJS(t, ctx2, "the board", `document.querySelectorAll("#board .cell").length > 0`, 10*time.Second)
	if n := evalInt(t, ctx2, `document.querySelectorAll(".since-badge, #show-again").length`); n != 0 {
		t.Errorf("a spectator has %d marks or buttons", n)
	}

	// With the last-move setting off, nothing is tinted or numbered; the button stays.
	ctx3, cancel3 := newChromedpContext(t, 120*time.Second)
	defer cancel3()
	if err := runSteps(ctx3, stepAddScript(`try { localStorage.setItem("bingle.lastMove", "false"); } catch (_) {}`)); err != nil {
		t.Fatal(err)
	}
	if err := runSteps(ctx3, stepAddScript(countFetches)); err != nil {
		t.Fatal(err)
	}
	councilWithBots(t, ctx3, baseURL, "off", nil)
	quiet(t, ctx3)
	waitJS(t, ctx3, "the button", `document.getElementById("show-again") !== null`, 10*time.Second)
	if n := evalInt(t, ctx3, `document.querySelectorAll(".since-badge, .last-move").length`); n != 0 {
		t.Errorf("with the setting off, %d marks", n)
	}
}

// quiet waits until the page has no request under way for a while: the load that joining the
// socket may start (a count of selections against a count of plies) is over.
func quiet(t *testing.T, ctx context.Context) {
	t.Helper()
	evalStringAwait(t, ctx, `(async () => {
		await new Promise((ok) => setTimeout(ok, 1500));
		for (let q = 0; q < 15; q = window.fetching ? 0 : q + 1) await new Promise((ok) => setTimeout(ok, 20));
		return "ok";
	})()`)
}

func uniq(l []string) []string {
	var out []string
	for _, s := range l {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}

func jsString(s string) string {
	return "`" + strings.ReplaceAll(s, "`", "\\`") + "`"
}

// A table of two marks the last move as before, with no numbers and no button.
func TestWebMovesSince_ATableOfTwoIsAsBefore(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
	var created createGameResponse
	if code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": "gomoku~nopie", "player_name": "Alice", "opponent": "random"}, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	if err := runSteps(ctx, stepAddScript(paceScript("off"))); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, ctx, baseURL, created.RoomCode, "gomoku", "Alice")
	waitJS(t, ctx, "a cell to play", `document.querySelector("#board .cell.clickable") !== null`, 15*time.Second)
	evalString(t, ctx, `document.querySelector('#board .cell.clickable[data-position="h8"]').dispatchEvent(new MouseEvent("click", { bubbles: true })); "ok"`)
	waitJS(t, ctx, "the reply", `document.querySelectorAll("#board .piece").length === 2 && document.querySelector("#board .last-move") !== null`, 15*time.Second)
	if n := evalInt(t, ctx, `document.querySelectorAll(".since-badge, #show-again").length`); n != 0 {
		t.Errorf("a table of two has %d numbered marks or buttons", n)
	}
}

// startAgain presses the button and waits for the first frame.
func startAgain(t *testing.T, ctx context.Context) {
	t.Helper()
	waitJS(t, ctx, "the button", `document.getElementById("show-again") !== null`, 10*time.Second)
	evalString(t, ctx, `window.bingleTest.again = null; document.getElementById("show-again").click(); "ok"`)
	waitJS(t, ctx, "the first frame", `window.bingleTest.again && window.bingleTest.again.state && window.bingleTest.again.queue`, 10*time.Second)
}

func stepAgain(t *testing.T, ctx context.Context, k int) {
	t.Helper()
	evalString(t, ctx, `window.bingleTest.clock.advance(800); "ok"`)
	evalStringAwait(t, ctx, `window.bingleTest.again.queue.settled().then(() => "ok")`)
	waitJS(t, ctx, fmt.Sprintf("frame %d", k), fmt.Sprintf(`window.bingleTest.again.k === %d`, k), 10*time.Second)
}

// Show again draws the position at the end of Alice's last turn, then the one after each
// move since, with the badges appearing one by one; the game underneath is not touched, nothing
// is offered to play meanwhile, and afterwards the board is as it was.
func TestWebMovesSince_ShownAgainInOrder(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 150*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepAddScript(countFetches)); err != nil {
		t.Fatal(err)
	}
	room := councilWithBots(t, ctx, baseURL, "normal", nil)
	// Everything the bots played is shown, one gap at a time, and Alice may move.
	for steps := 0; steps < 60 && evalInt(t, ctx, `window.bingleTest.shown() < window.bingleTest.taken() ? 1 : 0`) == 1; steps++ {
		advancePace(t, ctx, 800)
	}
	quiet(t, ctx)
	waitJS(t, ctx, "Alice's turn", `document.querySelector("#impulse-card.acting") !== null && window.bingleTest.shown() === window.bingleTest.taken()`, 10*time.Second)
	moves := readMoves(t, baseURL, room)
	from, marks, count := sinceOf(moves, 1)
	live := pieceList(t, baseURL, room, len(moves))
	if got := evalString(t, ctx, piecesJS); got != live {
		t.Fatalf("the board shows %q, the game is at %q", got, live)
	}
	full := markList(marks, count)
	waitJS(t, ctx, "the marks", drawnMarks+` === `+jsString(full), 10*time.Second)
	shown := evalInt(t, ctx, `window.bingleTest.shown()`)

	startAgain(t, ctx)
	// The first frame: where Alice's turn left the game, nothing marked, nothing to play.
	atStart := pieceList(t, baseURL, room, from)
	waitJS(t, ctx, "the start", piecesJS+` === `+jsString(atStart)+` && `+drawnMarks+` === ""`, 10*time.Second)
	if !evalBool(t, ctx, `document.getElementById("show-again").getAttribute("aria-pressed") === "true" && document.querySelector("#board .cell.clickable") === null`) {
		t.Error("something is offered to play while the moves are shown again")
	}
	// Each step shows one more move, and its position.
	k := 0
	for i := from; i < len(moves); i++ {
		if moves[i].Seat == 1 {
			continue
		}
		k++
		stepAgain(t, ctx, k)
		wantPieces, wantMarks := pieceList(t, baseURL, room, i+1), markList(marks, k)
		waitJS(t, ctx, fmt.Sprintf("move %d shown", k), piecesJS+` === `+jsString(wantPieces)+` && `+drawnMarks+` === `+jsString(wantMarks), 10*time.Second)
	}
	if n := evalInt(t, ctx, `window.bingleTest.shown()`); n != shown {
		t.Errorf("the page's moves went from %d to %d", shown, n)
	}
	// An impulse's gap after the last, the board goes back to the game.
	evalString(t, ctx, `window.bingleTest.clock.advance(800); "ok"`)
	waitJS(t, ctx, "the game again", piecesJS+` === `+jsString(live)+` && `+drawnMarks+` === `+jsString(full)+` && document.getElementById("show-again").getAttribute("aria-pressed") === "false"`, 10*time.Second)

	// A click on the board ends it early, and does nothing else.
	startAgain(t, ctx)
	stepAgain(t, ctx, 1)
	evalString(t, ctx, `document.querySelector("#board svg").dispatchEvent(new MouseEvent("click", { bubbles: true })); "ok"`)
	waitJS(t, ctx, "the game again", piecesJS+` === `+jsString(live)+` && `+drawnMarks+` === `+jsString(full)+` && document.getElementById("show-again").getAttribute("aria-pressed") === "false"`, 10*time.Second)
	if n := evalInt(t, ctx, `window.bingleTest.shown()`); n != shown {
		t.Errorf("the page's moves went from %d to %d", shown, n)
	}
	if n := len(readMoves(t, baseURL, room)); n != len(moves) {
		t.Errorf("the game has %d moves, had %d: something was sent", n, len(moves))
	}
}

// A card game has no squares, but the button shows the positions again, and the player's own
// hand stays on the table through them.
func TestWebMovesSince_CardsShownAgain(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 150*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepAddScript(countFetches)); err != nil {
		t.Fatal(err)
	}
	room := withBots(t, ctx, baseURL, "test-tricks", "normal", nil)
	for steps := 0; steps < 60 && evalInt(t, ctx, `window.bingleTest.shown() < window.bingleTest.taken() ? 1 : 0`) == 1; steps++ {
		advancePace(t, ctx, 800)
	}
	quiet(t, ctx)
	waitJS(t, ctx, "Alice's turn", `document.querySelector("#impulse-card.acting") !== null && window.bingleTest.shown() === window.bingleTest.taken()`, 10*time.Second)
	moves := readMoves(t, baseURL, room)
	_, _, count := sinceOf(moves, 1)
	if count == 0 {
		t.Fatal("nobody played after Alice")
	}
	const faces = `document.querySelectorAll('#card-table .ct-seat.me .zone-hand .pcard.face').length`
	startAgain(t, ctx)
	for k := 1; k <= count; k++ {
		stepAgain(t, ctx, k)
		if n := evalInt(t, ctx, faces); n == 0 {
			t.Fatalf("at move %d the player's hand is not on the table", k)
		}
	}
	evalString(t, ctx, `window.bingleTest.clock.advance(800); "ok"`)
	waitJS(t, ctx, "the game again", `document.getElementById("show-again").getAttribute("aria-pressed") === "false" && document.querySelector("#impulse-card.acting") !== null`, 10*time.Second)
}

// Answering a reaction is not a turn of one's own: the marks of the moves since the last turn
// stay (the player's own moves are not marked, but they do not end what came before them).
func TestWebMovesSince_AnAnsweredReactionKeepsTheMarks(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepAddScript(countFetches)); err != nil {
		t.Fatal(err)
	}
	var created createGameResponse
	if code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": "test-council", "player_name": "Alice", "opponent": "random"}, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	room := created.RoomCode
	if err := runSteps(ctx, stepAddScript(paceScript("off"))); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, ctx, baseURL, room, "test-council", "Alice")
	waitJS(t, ctx, "Alice's impulse", `document.querySelector("#impulse-card.acting") !== null`, 15*time.Second)
	// Alice asks to be asked after every other house's turn, then moves; Stag's reply opens her question.
	evalStringAwait(t, ctx, `(async () => {
		const { api } = await import("/static/js/api.js");
		await api.setReactions(document.body.dataset.roomCode, "Alice", { ask_all: true });
		return "ok";
	})()`)
	evalStringAwait(t, ctx, playFirstOption)
	waitJS(t, ctx, "the question", `document.querySelector("#impulse-card.acting") !== null && window.bingleTest.taken() === 2 && window.bingleTest.shown() === 2`, 20*time.Second)
	quiet(t, ctx)
	evalString(t, ctx, `document.getElementById("action-decline").click(); "ok"`)
	// Wolf plays, and the question comes again: Stag's and Wolf's moves are the ones since Alice's turn.
	waitJS(t, ctx, "Wolf's move shown", `window.bingleTest.taken() >= 4 && window.bingleTest.shown() === window.bingleTest.taken() && document.getElementById("action-decline") !== null`, 20*time.Second)
	moves := readMoves(t, baseURL, room)
	_, marks, count := sinceOf(moves, 1)
	if count != 2 {
		t.Fatalf("%d moves since Alice's turn, want Stag's and Wolf's (%+v)", count, moves)
	}
	want := markList(marks, count)
	waitJS(t, ctx, "the marks", drawnMarks+` === `+jsString(want), 10*time.Second)

	// After a reload the server still says which moves answered a reaction, and the marks stay.
	if err := runSteps(ctx, stepNavigate(baseURL+"/game/"+room), stepWaitReady("#board-svg, #card-table")); err != nil {
		t.Fatal(err)
	}
	quiet(t, ctx)
	waitJS(t, ctx, "the marks after a reload", drawnMarks+` === `+jsString(want), 10*time.Second)
}
