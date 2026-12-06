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

// sinceOf is what show again shows the player of seat `me`, worked out from the server's record:
// the others' moves after the player's last full turn (a move chosen by them, which answered no
// reaction, as the server says), as indexes into the moves, and the number of moves that turn
// leaves the game at.
func sinceOf(moves []sinceMove, me int) (from int, since []int) {
	for i := len(moves) - 1; i >= 0; i-- {
		if m := moves[i]; m.Seat == me && !m.Auto && !m.AutoPlay && !m.Reaction {
			from = i + 1
			break
		}
	}
	for i := from; i < len(moves); i++ {
		if moves[i].Seat != me {
			since = append(since, i)
		}
	}
	return from, since
}

// origins are the squares a move's pieces left, but for those they only passed through (a
// step that lands where the next starts).
func (m sinceMove) origins() []string {
	each := m.Selects
	if len(each) == 0 {
		each = []sinceMove{m}
	}
	var landed, out []string
	for _, x := range each {
		if len(x.Path) > 0 {
			landed = append(landed, x.Path...)
		} else if x.To != "" {
			landed = append(landed, x.To)
		}
	}
	for _, x := range each {
		if x.From != "" && !slices.Contains(landed, x.From) && !slices.Contains(out, x.From) {
			out = append(out, x.From)
		}
	}
	return out
}

func readMoves(t *testing.T, baseURL, room string) []sinceMove {
	t.Helper()
	var moves []sinceMove
	if code := doJSON(t, "GET", baseURL+"/api/games/"+room+"/moves", nil, &moves); code != 200 {
		t.Fatalf("moves: %d", code)
	}
	return moves
}

// noBadges is true when nothing numbers a move on the board.
const noBadges = `document.querySelectorAll(".since-badge, .since-disc, .since-text").length === 0`

// lastMarks lists "<square>:<shade>:<paint>" of every last-move mark on the board: its shade is
// "left", "went" or "plain", its paint the seat's (--move-paint), or none.
const lastMarks = `Array.from(document.querySelectorAll("#board .cell")).flatMap((c) => Array.from(c.querySelectorAll(".last-move")).map((m) => c.getAttribute("data-position") + ":" + (m.classList.contains("left") ? "left" : m.classList.contains("went") ? "went" : "plain") + ":" + m.style.getPropertyValue("--move-paint"))).sort().join(",")`

// lastOnBoard is the index of the last of moves[floor:upTo] played on the board, or -1.
func lastOnBoard(moves []sinceMove, floor, upTo int) int {
	for i := upTo - 1; i >= floor; i-- {
		if len(moves[i].squares()) > 0 {
			return i
		}
	}
	return -1
}

// wantLast is lastMarks for a move played by a seat whose paint is given ("" for none).
func wantLast(m sinceMove, paint string) string {
	var out []string
	for _, at := range m.squares() {
		shade := "plain"
		if paint != "" {
			shade = "went"
			if slices.Contains(m.origins(), at) {
				shade = "left"
			}
		}
		out = append(out, at+":"+shade+":"+paint)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// councilPaint is the paint the page draws a seat of the test council in: its color's.
var councilPaint = map[int]string{1: "var(--piece-red-fill)", 2: "var(--piece-blue-fill)", 3: "var(--piece-green-fill)", 4: "var(--piece-yellow-fill)"}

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

// A table of four against three bots: only the last move is marked, tinted in the paint of the
// seat that played it (darker where a piece left, lighter where it went), and nothing numbers it;
// with the last-move setting off nothing is marked; a spectator sees the same mark and no button.
func TestWebLastMove_InItsSeatsPaint(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepAddScript(countFetches)); err != nil {
		t.Fatal(err)
	}
	room := councilWithBots(t, ctx, baseURL, "off", nil)
	quiet(t, ctx)
	moves := readMoves(t, baseURL, room)
	if _, since := sinceOf(moves, 1); len(since) < 2 {
		t.Fatalf("the bots played %d moves since Alice's, want two or more", len(since))
	}
	at := lastOnBoard(moves, 0, len(moves))
	if at < 0 {
		t.Fatal("no move was played on the board")
	}
	last := moves[at]
	want := wantLast(last, councilPaint[last.Seat])
	waitJS(t, ctx, "the last move's mark", lastMarks+` === `+jsString(want), 10*time.Second)
	if !evalBool(t, ctx, noBadges) {
		t.Error("a move is numbered on the board")
	}
	if got := evalString(t, ctx, `(document.querySelector('#board .cell[data-position="`+last.squares()[0]+`"]').getAttribute("aria-label") || "")`); strings.Contains(got, "since yours") {
		t.Errorf("a square still tells the moves since: %q", got)
	}
	// The shades are two: the same paint, darker where a piece left than where it went.
	fills := evalString(t, ctx, `Array.from(document.querySelectorAll("#board .last-move")).map((m) => (m.classList.contains("left") ? "left" : "went") + "=" + getComputedStyle(m).fill).sort().join("|")`)
	shades := map[string]string{}
	for _, f := range strings.Split(fills, "|") {
		shade, fill, _ := strings.Cut(f, "=")
		shades[shade] = fill
	}
	if len(last.origins()) > 0 && shades["left"] == shades["went"] {
		t.Errorf("where a piece left and where it went are tinted alike: %v", shades)
	}

	// A spectator sees the same mark, and no button.
	ctx2, cancel2 := newChromedpContext(t, 60*time.Second)
	defer cancel2()
	if err := runSteps(ctx2, stepAddScript(paceScript("off"))); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, ctx2, baseURL, room, "test-council", "Spectator")
	waitJS(t, ctx2, "the last move's mark", lastMarks+` === `+jsString(want), 10*time.Second)
	if n := evalInt(t, ctx2, `document.querySelectorAll("#show-again").length`); n != 0 {
		t.Errorf("a spectator has %d buttons", n)
	}

	// With the last-move setting off, nothing is tinted; the button stays.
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
	if n := evalInt(t, ctx3, `document.querySelectorAll(".last-move").length`); n != 0 {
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

func jsString(s string) string {
	return "`" + strings.ReplaceAll(s, "`", "\\`") + "`"
}

// A table of two marks the last move as before, in the theme's tint, with no button.
func TestWebLastMove_ATableOfTwoIsAsBefore(t *testing.T) {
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
	if n := evalInt(t, ctx, `document.querySelectorAll(".last-move.by-seat, #show-again").length`); n != 0 {
		t.Errorf("a table of two has %d marks in a seat's paint or buttons", n)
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
// move since, each marked as the last move in its seat's paint; the game underneath is not touched, nothing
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
	from, since := sinceOf(moves, 1)
	live := pieceList(t, baseURL, room, len(moves))
	if got := evalString(t, ctx, piecesJS); got != live {
		t.Fatalf("the board shows %q, the game is at %q", got, live)
	}
	last := moves[lastOnBoard(moves, 0, len(moves))]
	full := wantLast(last, councilPaint[last.Seat])
	waitJS(t, ctx, "the last move's mark", lastMarks+` === `+jsString(full), 10*time.Second)
	shown := evalInt(t, ctx, `window.bingleTest.shown()`)

	startAgain(t, ctx)
	// The first frame: where Alice's turn left the game, nothing marked, nothing to play.
	atStart := pieceList(t, baseURL, room, from)
	waitJS(t, ctx, "the start", piecesJS+` === `+jsString(atStart)+` && `+lastMarks+` === ""`, 10*time.Second)
	if !evalBool(t, ctx, `document.getElementById("show-again").getAttribute("aria-pressed") === "true" && document.querySelector("#board .cell.clickable") === null`) {
		t.Error("something is offered to play while the moves are shown again")
	}
	// Each step shows one more move, and its position.
	for k, i := range since {
		stepAgain(t, ctx, k+1)
		wantPieces, wantMark := pieceList(t, baseURL, room, i+1), ""
		if j := lastOnBoard(moves, from, i+1); j >= 0 {
			wantMark = wantLast(moves[j], councilPaint[moves[j].Seat])
		}
		waitJS(t, ctx, fmt.Sprintf("move %d shown", k+1), piecesJS+` === `+jsString(wantPieces)+` && `+lastMarks+` === `+jsString(wantMark)+` && `+noBadges, 10*time.Second)
	}
	if n := evalInt(t, ctx, `window.bingleTest.shown()`); n != shown {
		t.Errorf("the page's moves went from %d to %d", shown, n)
	}
	// An impulse's gap after the last, the board goes back to the game.
	evalString(t, ctx, `window.bingleTest.clock.advance(800); "ok"`)
	waitJS(t, ctx, "the game again", piecesJS+` === `+jsString(live)+` && `+lastMarks+` === `+jsString(full)+` && document.getElementById("show-again").getAttribute("aria-pressed") === "false"`, 10*time.Second)

	// A click on the board ends it early, and does nothing else.
	startAgain(t, ctx)
	stepAgain(t, ctx, 1)
	evalString(t, ctx, `document.querySelector("#board svg").dispatchEvent(new MouseEvent("click", { bubbles: true })); "ok"`)
	waitJS(t, ctx, "the game again", piecesJS+` === `+jsString(live)+` && `+lastMarks+` === `+jsString(full)+` && document.getElementById("show-again").getAttribute("aria-pressed") === "false"`, 10*time.Second)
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
	_, since := sinceOf(moves, 1)
	count := len(since)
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

// Answering a reaction is not a turn of one's own: show again still shows every move since the
// last turn (the player's own answers are not shown, but they do not end what came before them).
func TestWebMovesSince_AnAnsweredReactionKeepsTheMoves(t *testing.T) {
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
	_, since := sinceOf(moves, 1)
	if len(since) != 2 {
		t.Fatalf("%d moves since Alice's turn, want Stag's and Wolf's (%+v)", len(since), moves)
	}
	const againList = `(async () => { window.bingleTest.again = null; document.getElementById("show-again").click(); for (let i = 0; i < 200 && !(window.bingleTest.again && window.bingleTest.again.queue); i++) await new Promise((ok) => setTimeout(ok, 25)); const n = window.bingleTest.again ? window.bingleTest.again.list.length : -1; document.getElementById("show-again").click(); return String(n); })()`
	waitJS(t, ctx, "the button", `document.getElementById("show-again") !== null`, 10*time.Second)
	if got := evalStringAwait(t, ctx, againList); got != "2" {
		t.Errorf("show again has %s moves, want Stag's and Wolf's", got)
	}

	// After a reload the server still says which moves answered a reaction, and they stay.
	if err := runSteps(ctx, stepNavigate(baseURL+"/game/"+room), stepWaitReady("#board-svg, #card-table")); err != nil {
		t.Fatal(err)
	}
	quiet(t, ctx)
	waitJS(t, ctx, "the button after a reload", `document.getElementById("show-again") !== null`, 10*time.Second)
	if got := evalStringAwait(t, ctx, againList); got != "2" {
		t.Errorf("after a reload, show again has %s moves, want Stag's and Wolf's", got)
	}
}
