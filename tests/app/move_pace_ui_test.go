package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// paceHarness makes a queue of game-pace.js with a hand clock in a page, and the
// functions the checks below call: push(seq, ply, ends, opts), advance(ms), shown().
// Nothing is measured: the clock moves only when told.
const paceHarness = `
	const P = await import("/static/js/game-pace.js");
	const clock = P.handClock();
	const shown = [];
	let pace = "normal";
	let cap = P.CAP_MS;
	let join = () => false;
	const q = P.makeQueue({
		clock,
		show: async (group, { last }) => { shown.push(group.map((x) => x.seq).join("+") + (last ? "." : "")); },
		gaps: () => P.PACES[pace] || null,
		cap: () => cap,
		join: (a, b) => join(a, b),
	});
	const push = (seq, ply, ends = true, opts) => q.push({ seq, ply, ends_impulse: ends }, opts);
	const at = async (ms) => { clock.advance(ms); await q.settled(); return shown.join(" "); };
`

func runPace(t *testing.T, body string) map[string]string {
	t.Helper()
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepNavigate(baseURL+"/")); err != nil {
		t.Fatal(err)
	}
	out := evalStringAwait(t, ctx, `(async () => {`+paceHarness+`
		const r = {};
		`+body+`
		return JSON.stringify(r);
	})()`)
	got := map[string]string{}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return got
}

// The queue alone (docs/ui.md, ADR 0178): a move that arrives alone is shown at once, the
// next one an impulse's gap later and a selection of the same impulse a shorter gap later,
// in order; the player's own move at once with everything ahead of it; a catch-up shares
// the cap; a flush and a clear empty it; and with no pace nothing waits.
func TestWebMovePace_TheQueue(t *testing.T) {
	got := runPace(t, `
		push(1, 1);                       // alone: at once
		await q.settled(); r.alone = shown.join(" ");
		push(2, 2); push(3, 2, false); push(4, 3);  // Normal: 800 between impulses, 300 within one
		r.t0 = await at(0);
		r.t799 = await at(799);
		r.t800 = await at(1);
		r.t1099 = await at(299);
		r.t1100 = await at(1);
		r.t1900 = await at(800);
		r.empty = String(q.waiting());

		// Later than a gap: at once.
		shown.length = 0;
		await at(5000); push(5, 4); await q.settled(); r.late = shown.join(" ");

		// The player's own move: at once, and what waits ahead of it first.
		shown.length = 0;
		push(6, 5); push(7, 6, true, { now: true }); await q.settled(); r.own = shown.join(" ");

		// A catch-up of eight impulses at Slow (1500 each) is held to the 5 s cap: each
		// waits a share of what is left, and all are shown within it.
		shown.length = 0;
		await at(5000);
		pace = "slow";
		for (let i = 0; i < 8; i++) push(10 + i, 10 + i);
		r.cap4999 = String((await at(4999)) .split(" ").length);
		r.cap5000 = await at(1);

		// Shares under 100 ms show the rest at once.
		shown.length = 0;
		await at(5000);
		cap = 250;
		for (let i = 0; i < 4; i++) push(20 + i, 20 + i);
		r.tiny = await at(0);
		cap = P.CAP_MS;

		// A gesture (flush) shows the rest; a load (clear) drops them.
		shown.length = 0;
		await at(5000);
		pace = "normal";
		push(30, 30); push(31, 31); push(32, 32);
		await q.flush(); r.flush = shown.join(" ");
		shown.length = 0;
		await at(5000);
		push(40, 40); push(41, 41); push(42, 42);
		await q.settled();
		q.clear();
		r.clear = (await at(10000)) + "|" + q.waiting();

		// No pace: as it comes.
		shown.length = 0;
		await at(5000);
		pace = "off";
		push(50, 50); push(51, 51); await q.settled(); r.off = shown.join(" ");

		// A selection that finished a trick has an impulse's gap after it.
		shown.length = 0;
		await at(5000);
		pace = "normal";
		q.push({ seq: 55, ply: 55, holds: true }); push(56, 55);
		r.held799 = await at(799);
		r.held800 = await at(1);

		// A selection inside an impulse joined to its end is shown with it.
		shown.length = 0;
		await at(5000);
		pace = "normal";
		join = (a, b) => !a.ends_impulse && b.ply === a.ply;
		push(60, 60); push(61, 61, false); push(62, 61, true);
		r.joined = await at(800);
	`)
	want := map[string]string{
		"alone":   "1.",
		"t0":      "1.",
		"t799":    "1.",
		"t800":    "1. 2",
		"t1099":   "1. 2",
		"t1100":   "1. 2 3",
		"t1900":   "1. 2 3 4.",
		"empty":   "0",
		"late":    "5.",
		"own":     "6 7.",
		"cap5000": "10. 11 12 13 14 15 16 17.",
		"tiny":    "20. 21 22 23.",
		"flush":   "30. 31 32.",
		"clear":   "40.|0",
		"off":     "50. 51.",
		"held799": "55.",
		"held800": "55. 56.",
		"joined":  "60. 61+62.",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: shown %q, want %q", k, got[k], v)
		}
	}
	if got["cap4999"] == "8" {
		t.Errorf("the catch-up ended before its cap: %q", got["cap4999"])
	}
}

// paceScript sets the pace before the page runs, and gives it a hand clock
// (window.bingleTest.clock) so that a test moves time itself.
func paceScript(pace string) string {
	return `try { localStorage.setItem("bingle.movePace", JSON.stringify("` + pace + `")); localStorage.setItem("bingle.confirm", "false"); } catch (_) {} window.bingleTest = { handClock: true };`
}

// playFirstOption plays, as the page's own player, the first option at each step of their
// impulse, through the API as the page would.
const playFirstOption = `(async () => {
	const { api } = await import("/static/js/api.js");
	const code = document.body.dataset.roomCode;
	const made = [];
	for (;;) {
		const v = await api.selections(code, made.join("; "));
		if (v.complete) break;
		made.push(v.options[0].notation);
	}
	await api.move(code, "Alice", made.join("; "));
	return made.join("; ");
})()`

// councilWithBots opens a game of the Council fixture for Alice against three random bots,
// with the pace and the hand clock set, and plays Alice's first impulse. It waits until every
// bot's reply has arrived in the page, and gives the room.
func councilWithBots(t *testing.T, ctx context.Context, baseURL, pace string, extra map[string]any) string {
	t.Helper()
	return withBots(t, ctx, baseURL, "test-council", pace, extra)
}

// withBots is councilWithBots for any game of def whose other seats are random bots and
// whose first impulse is Alice's.
func withBots(t *testing.T, ctx context.Context, baseURL, def, pace string, extra map[string]any) string {
	t.Helper()
	body := map[string]any{"game_def_id": def, "player_name": "Alice", "opponent": "random"}
	for k, v := range extra {
		body[k] = v
	}
	var created createGameResponse
	if code := doJSON(t, "POST", baseURL+"/api/games", body, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	if err := runSteps(ctx, stepAddScript(paceScript(pace))); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, ctx, baseURL, created.RoomCode, def, "Alice")
	waitJS(t, ctx, "Alice's impulse", `document.querySelector("#impulse-card.acting") !== null`, 15*time.Second)
	// A bot whose turn ends where Alice stands would have her asked about it, and the impulse
	// would be hers again before the other bots had played.
	evalStringAwait(t, ctx, `(async () => {
		const { api } = await import("/static/js/api.js");
		await api.setReactions(document.body.dataset.roomCode, "Alice", { targeted: false, ask_all: false, ask_seats: [] });
		return "ok";
	})()`)
	evalStringAwait(t, ctx, playFirstOption)
	// The bots answer inside the move's request: their events are all sent once Alice's turn
	// comes back to her.
	var st struct {
		Impulse int `json:"impulse_seat"`
		Seq     int `json:"move_seq"`
	}
	for deadline := time.Now().Add(20 * time.Second); ; {
		doJSON(t, "GET", baseURL+"/api/games/"+created.RoomCode+"/state", nil, &st)
		if st.Impulse == 1 && st.Seq >= 1 || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var moves []struct {
		Selections []json.RawMessage `json:"selections"`
	}
	doJSON(t, "GET", baseURL+"/api/games/"+created.RoomCode+"/moves", nil, &moves)
	rows := 0
	for _, m := range moves {
		rows += max(1, len(m.Selections))
	}
	waitJS(t, ctx, "every reply taken", fmt.Sprintf(`window.bingleTest.taken() === %d`, rows), 10*time.Second)
	return created.RoomCode
}

// In a game against three bots, Alice's move is shown at once and each bot's reply in
// turn after it, one step of the clock at a time; a click on the board shows the rest; and
// at "At once" everything is shown as it comes.
func TestWebMovePace_EachReplyIsSeenInTurn(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	councilWithBots(t, ctx, baseURL, "normal", nil)
	taken := evalInt(t, ctx, `window.bingleTest.taken()`)
	shown := evalInt(t, ctx, `window.bingleTest.shown()`)
	if shown >= taken {
		t.Fatalf("all %d moves shown at once", taken)
	}
	// Alice's own move was shown at once, the replies wait.
	if shown == 0 {
		t.Error("Alice's own move waits")
	}
	// Each step of the clock shows at most one more; together they show them all.
	steps := 0
	for shown < taken && steps < 50 {
		evalString(t, ctx, `window.bingleTest.clock.advance(300); "ok"`)
		evalStringAwait(t, ctx, `window.bingleTest.pace.settled().then(() => "ok")`)
		next := evalInt(t, ctx, `window.bingleTest.shown()`)
		if next > shown+1 {
			t.Errorf("a step of 300 ms showed %d moves", next-shown)
		}
		shown = next
		steps++
	}
	if shown != taken {
		t.Fatalf("shown %d of %d", shown, taken)
	}
	if steps < 3 {
		t.Errorf("three bots' replies were shown in %d steps", steps)
	}
	// Alice's turn again, once the last is shown.
	waitJS(t, ctx, "Alice's turn", `document.querySelector("#impulse-card.acting") !== null`, 10*time.Second)

	// A click on the board shows what waits.
	evalStringAwait(t, ctx, playFirstOption)
	waitJS(t, ctx, "replies waiting", `window.bingleTest.pace.waiting() > 0`, 10*time.Second)
	evalString(t, ctx, `document.querySelector("#board svg").dispatchEvent(new MouseEvent("click", { bubbles: true })); "ok"`)
	waitJS(t, ctx, "all shown", `window.bingleTest.pace.waiting() === 0`, 5*time.Second)

	// At once: nothing waits.
	ctx2, cancel2 := newChromedpContext(t, 120*time.Second)
	defer cancel2()
	councilWithBots(t, ctx2, baseURL, "off", nil)
	waitJS(t, ctx2, "everything shown", `window.bingleTest.shown() === window.bingleTest.taken()`, 5*time.Second)
}

// In a timed game the whole catch-up is held to 3 s of the clock.
func TestWebMovePace_ATimedGameCatchesUpWithinTheCap(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	councilWithBots(t, ctx, baseURL, "slow", map[string]any{"clock_seconds": 600})
	if evalInt(t, ctx, `window.bingleTest.shown()`) >= evalInt(t, ctx, `window.bingleTest.taken()`) {
		t.Fatal("nothing waited")
	}
	evalString(t, ctx, `window.bingleTest.clock.advance(3000); "ok"`)
	evalStringAwait(t, ctx, `window.bingleTest.pace.settled().then(() => "ok")`)
	if shown, taken := evalInt(t, ctx, `window.bingleTest.shown()`), evalInt(t, ctx, `window.bingleTest.taken()`); shown != taken {
		t.Errorf("after 3 s of the clock %d of %d moves are shown", shown, taken)
	}
}

// A move made in the page is shown at once, and the bot's reply, which came before the
// move's answer, waits its turn: the page does not jump to it when it settles the move.
func TestWebMovePace_AMoveMadeInThePageDoesNotSkipTheReply(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
	var created createGameResponse
	if code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": "gomoku~nopie", "player_name": "Alice", "opponent": "random"}, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	if err := runSteps(ctx, stepAddScript(paceScript("normal"))); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, ctx, baseURL, created.RoomCode, "gomoku", "Alice")
	waitJS(t, ctx, "a cell to play", `document.querySelector("#board .cell.clickable") !== null`, 15*time.Second)
	evalString(t, ctx, `document.querySelector('#board .cell.clickable[data-position="h8"]').dispatchEvent(new MouseEvent("click", { bubbles: true })); "ok"`)
	waitJS(t, ctx, "the reply taken", `window.bingleTest.taken() === 2`, 15*time.Second)
	// The move's answer is in, and the page has settled it.
	time.Sleep(500 * time.Millisecond)
	if shown := evalInt(t, ctx, `window.bingleTest.shown()`); shown != 1 {
		t.Fatalf("%d moves shown, want Alice's alone while the reply waits", shown)
	}
	if n := evalInt(t, ctx, `document.querySelectorAll("#board .piece").length`); n != 1 {
		t.Errorf("%d stones on the board, want Alice's", n)
	}
	evalString(t, ctx, `window.bingleTest.clock.advance(800); "ok"`)
	evalStringAwait(t, ctx, `window.bingleTest.pace.settled().then(() => "ok")`)
	waitJS(t, ctx, "the reply shown, and Alice to play", `window.bingleTest.shown() === 2 && document.querySelectorAll("#board .piece").length === 2 && document.querySelector("#board .cell.clickable") !== null`, 10*time.Second)
}

// In a game with secrets the player's own hand stays on the table through a catch-up: each
// position shown is read in their own view (?at_ply), not only the public one.
func TestWebMovePace_ThePlayersHandStaysThroughACatchUp(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	withBots(t, ctx, baseURL, "test-tricks", "normal", nil)
	const faces = `document.querySelectorAll('#card-table .ct-seat.me .zone-hand .pcard.face').length`
	shown, taken := evalInt(t, ctx, `window.bingleTest.shown()`), evalInt(t, ctx, `window.bingleTest.taken()`)
	if shown >= taken {
		t.Fatalf("nothing waited (%d of %d shown)", shown, taken)
	}
	for steps := 0; shown < taken && steps < 50; steps++ {
		if n := evalInt(t, ctx, faces); n == 0 {
			t.Fatalf("with %d of %d moves shown, the player's hand is not on the table", shown, taken)
		}
		evalString(t, ctx, `window.bingleTest.clock.advance(300); "ok"`)
		evalStringAwait(t, ctx, `window.bingleTest.pace.settled().then(() => "ok")`)
		shown = evalInt(t, ctx, `window.bingleTest.shown()`)
	}
	if shown != taken {
		t.Fatalf("shown %d of %d", shown, taken)
	}
	waitJS(t, ctx, "the hand at the end", faces+` > 0`, 5*time.Second)
}
