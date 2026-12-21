package app_test

import (
	"context"
	"math/rand"
	"sync"
	"testing"
	"time"
)

// autoStepJS performs one UI action for the player: finish a pending
// selection (count, verb, hex) or start one (hex, unit from hand, verb).
const autoStepJS = `(function () {
	if (!document.querySelector("#impulse-card.acting")) return "wait";
	var pending = !!document.getElementById("pending-move");
	function click(el, what) {
		el.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
		return what;
	}
	var count = document.querySelector("#count-picker button");
	var act = document.querySelector(".action-buttons button");
	var cell = document.querySelector("#board .cell.clickable");
	var piece = document.querySelector(".hand-piece.choosable");
	if (count) return click(count, "count " + count.textContent);
	if (pending) {
		if (act) return click(act, "action " + act.getAttribute("data-action"));
		if (cell) return click(cell, "cell " + cell.getAttribute("data-position"));
	}
	if (cell) return click(cell, "cell " + cell.getAttribute("data-position"));
	if (piece) return click(piece, "piece " + piece.getAttribute("data-piece"));
	if (act) return click(act, "action " + act.getAttribute("data-action"));
	return "stuck";
})()`

func TestWebCourtfall_PlayThroughSetupIntoTheGame(t *testing.T) {
	baseURL := newRESTTestServer(t)
	var created struct {
		RoomCode string `json:"room_code"`
	}
	if code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": "courtfall", "player_name": "Alice", "opponent": "random"}, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(ctx, &mu, &jsErrors)
	openGameAs(t, ctx, baseURL, created.RoomCode, "courtfall", "Alice")
	waitJS(t, ctx, "board", `document.querySelectorAll('#board .cell').length === 37`, 15*time.Second)

	last := cfPlayByUI(t, ctx, baseURL, created.RoomCode, func(st cfState) bool { return st.State.Ext.Phase == "play" && st.MoveSeq >= 36 })
	st := cfGet(t, baseURL, created.RoomCode)
	if st.State.Ext.Phase != "play" || st.MoveSeq < 24 {
		t.Fatalf("the UI should have driven the game into play: phase %q after %d moves; last steps %v", st.State.Ext.Phase, st.MoveSeq, last)
	}
	// The board shows terrain tints, ten units and the scoreboards.
	waitJS(t, ctx, "ten units", `document.querySelectorAll('#board .piece').length === 10`, 10*time.Second)
	if n := evalInt(t, ctx, `document.querySelectorAll('#board .cell-bg.tint').length`); n < 10 {
		t.Errorf("only %d tinted hexes", n)
	}
	// Each in its tint's paint, from the web file (ADR 0154).
	if n := evalInt(t, ctx, `[...document.querySelectorAll('#board .cell-bg.tint')].filter(e => !/color-mix\(in srgb, #[0-9a-f]{6} 78%/.test(e.getAttribute('style') || "")).length`); n != 0 {
		t.Errorf("%d tinted hexes are not in their tint's paint", n)
	}
	waitJS(t, ctx, "scoreboards", `document.querySelectorAll('.seat-strip [data-counter="momentum"]').length === 2 && document.querySelectorAll('.seat-strip .court-tag').length === 2`, 5*time.Second)
	waitJS(t, ctx, "the history tab", `document.getElementById("events") !== null && document.getElementById("history-friendly") !== null && document.getElementById("history-notation") !== null`, 5*time.Second)
	// The terrain legend is in the rules window now, as its Key tab.
	clickSel(t, ctx, "#show-rules")
	waitJS(t, ctx, "the key", `document.querySelector('.rules-tab[data-tab="key"]') !== null`, 5*time.Second)
	clickSel(t, ctx, `.rules-tab[data-tab="key"]`)
	waitJS(t, ctx, "key rows", `document.querySelectorAll('#rules-panel-key tbody tr').length >= 3`, 5*time.Second)
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("uncaught JS exceptions: %v", jsErrors)
	}
}

// cfPlayByUI plays Alice's side through the page against the bot until done
// says the game has gone far enough, the game ends or the page is stuck, and
// returns the last steps it took.
func cfPlayByUI(t *testing.T, ctx context.Context, baseURL, room string, done func(cfState) bool) []string {
	t.Helper()
	// Patience is by the clock, not by tries: beside other tests, a reply can keep the page
	// with nothing to click for a few seconds.
	var stuckSince time.Time
	var log []string
	for acted := 0; acted < 260 && (stuckSince.IsZero() || time.Since(stuckSince) < 20*time.Second); {
		var what string
		if err := runSteps(ctx, stepEvalTo(autoStepJS, &what)); err != nil {
			t.Fatalf("after %d steps: %v", acted, err)
		}
		log = append(log, what)
		switch what {
		case "wait", "stuck":
			if stuckSince.IsZero() {
				stuckSince = time.Now()
			}
			time.Sleep(80 * time.Millisecond)
		default:
			stuckSince = time.Time{}
			acted++
			time.Sleep(60 * time.Millisecond)
		}
		st := cfGet(t, baseURL, room)
		if done(st) || st.Status == "finished" {
			break
		}
	}
	return log[max(0, len(log)-12):]
}

// historyWatchJS counts, from the first time the history card has its tabs, each
// time the tabs go and each time its pane says there is nothing to tell (#531).
const historyWatchJS = `(function () {
	var w = window.__historyWatch = { told: false, gone: 0, empty: 0 };
	new MutationObserver(function () {
		var tabs = !!document.getElementById("history-notation");
		if (tabs) w.told = true;
		else if (w.told) w.gone++;
		if (w.told && document.getElementById("history-empty")) w.empty++;
	}).observe(document.body, { childList: true, subtree: true });
	return true;
})()`

// After each turn the game is loaded again from the server, whose answer has
// no ply: until the position comes, the history must not take every move for
// one of a turn still open, and so tell nothing (#531). The tiles are laid one
// to a turn, so no turn of the draft is ever open on the page.
func TestWebCourtfall_TheHistoryStaysThroughTheBotsTurns(t *testing.T) {
	baseURL := newRESTTestServer(t)
	var created struct {
		RoomCode string `json:"room_code"`
	}
	if code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": "courtfall", "player_name": "Alice", "opponent": "random"}, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(ctx, &mu, &jsErrors)
	openGameAs(t, ctx, baseURL, created.RoomCode, "courtfall", "Alice")
	waitJS(t, ctx, "board", `document.querySelectorAll('#board .cell').length === 37`, 15*time.Second)
	if err := runSteps(ctx, stepEval(historyWatchJS)); err != nil {
		t.Fatal(err)
	}
	// Eight tiles of the ten: the last two come with the choice of a court.
	last := cfPlayByUI(t, ctx, baseURL, created.RoomCode, func(st cfState) bool { return st.MoveSeq >= 8 })
	if st := cfGet(t, baseURL, created.RoomCode); st.MoveSeq < 8 {
		t.Fatalf("the UI should have laid the tiles: %d moves; last steps %v", st.MoveSeq, last)
	}
	if evalInt(t, ctx, `window.__historyWatch.told ? 1 : 0`) != 1 {
		t.Fatal("the history never had its tabs")
	}
	if n := evalInt(t, ctx, `window.__historyWatch.gone`); n != 0 {
		t.Errorf("the history's tabs went %d times after the game had told something", n)
	}
	if n := evalInt(t, ctx, `window.__historyWatch.empty`); n != 0 {
		t.Errorf("the history said there was nothing to tell %d times after the game had told something", n)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("uncaught JS exceptions: %v", jsErrors)
	}
}

func TestWebCourtfall_TheTargetAnswersAStrikeAndSeesTheDice(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room := newTakRoom(t, baseURL, "courtfall", "Alice")
	joinRoom(t, baseURL, room, "Bob")
	rng := rand.New(rand.NewSource(11))
	seat, strike := cfToStrike(t, baseURL, room, rng)
	attacker, defender := cfNames[seat], cfNames[3-seat]
	if code, out := moveNotation(t, baseURL, room, attacker, strike); code != 200 {
		t.Fatalf("strike %s: %d %v", strike, code, out)
	}

	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(ctx, &mu, &jsErrors)
	openGameAs(t, ctx, baseURL, room, "courtfall", defender)
	waitJS(t, ctx, "answer prompt", `document.querySelectorAll("#count-picker button").length >= 1`, 15*time.Second)
	waitJS(t, ctx, "committed in secret", `document.getElementById("exchange") && document.getElementById("exchange").textContent.indexOf("committed in secret") >= 0 && document.getElementById("exchange").getAttribute("data-resolved") === "0"`, 5*time.Second)
	if err := runSteps(ctx, stepEval(`document.querySelector("#count-picker button").click(); true`)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "resolved exchange with dice", `document.getElementById("exchange") && document.getElementById("exchange").getAttribute("data-resolved") === "1" && document.querySelectorAll("#exchange .die").length >= 2`, 15*time.Second)
	waitJS(t, ctx, "narration", `document.querySelectorAll("#events li").length >= 2`, 5*time.Second)

	// The attacker's page shows the same resolved dice after the answer.
	openGameAs(t, ctx, baseURL, room, "courtfall", attacker)
	waitJS(t, ctx, "attacker sees dice", `document.querySelectorAll("#exchange .die").length >= 2`, 15*time.Second)
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("uncaught JS exceptions: %v", jsErrors)
	}
}

// Friendly tells the whole story of a game that narrates each move only in its
// position (ADR 0103), not just what the latest move did.
func TestWebCourtfall_FriendlyTellsEveryMove(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room := newTakRoom(t, baseURL, "courtfall", "Alice")
	joinRoom(t, baseURL, room, "Bob")
	rng := rand.New(rand.NewSource(5))
	for range 4 {
		cfPlay(t, baseURL, room, rng)
	}
	var hist []struct {
		Ply   int      `json:"ply"`
		Lines []string `json:"lines"`
	}
	if code := doJSON(t, "GET", baseURL+"/api/games/"+room+"/history", nil, &hist); code != 200 {
		t.Fatalf("history: %d", code)
	}
	if len(hist) < 2 {
		t.Fatalf("the story of four moves has %d entries: %+v", len(hist), hist)
	}

	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	openGameAs(t, ctx, baseURL, room, "courtfall", "Alice")
	waitJS(t, ctx, "the first move told", `document.getElementById("events") && document.getElementById("events").innerText.includes(`+jsQuoted(hist[0].Lines[0])+`)`, 15*time.Second)
	if !evalBool(t, ctx, `document.getElementById("events").innerText.includes(`+jsQuoted(hist[len(hist)-1].Lines[0])+`)`) {
		t.Error("the latest move is not told")
	}
}
