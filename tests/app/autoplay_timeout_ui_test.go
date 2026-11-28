package app_test

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/app"
)

// Saves of the Auto-Play Timeout overlap in the page (an older save's answer is shown
// before a newer save's): the tests let each one finish. The counter is
// window.__autoplaySaves, up to the PUT's answer.
const countAutoPlaySaves = `(function(){
	const real = window.fetch;
	window.__autoplaySaves = 0;
	window.fetch = function(input, init) {
		const url = typeof input === "string" ? input : input.url;
		if (!(init && init.method === "PUT" && url.indexOf("/autoplay") >= 0)) return real.call(this, input, init);
		window.__autoplaySaves++;
		return real.call(this, input, init).finally(() => setTimeout(() => window.__autoplaySaves--, 150));
	};
	return true;
})()`

// The Auto-Play Timeout (game-autoplay.js) is set in the options window: off with a
// day, a "?" that explains it, the switch, and the days, hours and minutes saved
// with Set. The page shows the saved value again when it is opened afresh.
func TestWebGame_TheAutoPlayTimeoutIsSetInTheOptionsWindow(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room := botRoom(t, baseURL, "Alice")
	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(ctx, &mu, &jsErrors)
	rememberGames(t, ctx, baseURL, "Alice", map[string]string{room: "tic-tac-toe"})
	if err := runSteps(ctx, stepNavigate(baseURL+"/game/"+room), stepWaitReady("#board-svg")); err != nil {
		t.Fatal(err)
	}
	clickWhenReady(t, ctx, "#open-options")
	waitJS(t, ctx, "the section", `document.getElementById("autoplay-on") !== null`, 15*time.Second)
	if evalBool(t, ctx, `document.getElementById("autoplay-on").checked`) {
		t.Error("the option should start off")
	}
	if got := evalString(t, ctx, `["days", "hours", "minutes"].map(k => document.getElementById("autoplay-" + k).value).join(",")`); got != "1,0,0" {
		t.Errorf("default timeout (days,hours,minutes) = %q", got)
	}
	clickSel(t, ctx, "#autoplay-help")
	waitJS(t, ctx, "the modal", `document.getElementById("autoplay-help-dialog") && document.getElementById("autoplay-help-dialog").open`, 5*time.Second)
	if text := evalString(t, ctx, `document.getElementById("autoplay-help-dialog").textContent`); !strings.Contains(text, "tactical bot") {
		t.Errorf("the explanation lacks the bot: %s", text)
	}
	clickSel(t, ctx, "#autoplay-help-dialog-close")
	waitJS(t, ctx, "closed", `document.getElementById("autoplay-help-dialog") === null`, 5*time.Second)

	if err := runSteps(ctx, stepEval(countAutoPlaySaves)); err != nil {
		t.Fatal(err)
	}
	clickSel(t, ctx, "#autoplay-on")
	waitJS(t, ctx, "on", `document.getElementById("autoplay-state").textContent.indexOf("On.") === 0`, 10*time.Second)
	waitJS(t, ctx, "the save finished", `window.__autoplaySaves === 0`, 10*time.Second)
	if err := runSteps(ctx, stepEval(`(function () {
		var set = function (id, v) { var e = document.getElementById("autoplay-" + id); e.value = String(v); e.dispatchEvent(new Event("input", { bubbles: true })); };
		set("days", 0); set("hours", 0); set("minutes", 2);
		return true;
	})()`)); err != nil {
		t.Fatal(err)
	}
	if evalBool(t, ctx, `document.getElementById("autoplay-save").disabled`) {
		t.Error("Set should be enabled after an edit")
	}
	clickSel(t, ctx, "#autoplay-save")
	waitJS(t, ctx, "saved", `document.getElementById("autoplay-save").disabled && window.__autoplaySaves === 0`, 10*time.Second)

	// Less than a minute is refused, and the fields keep what was typed.
	if err := runSteps(ctx, stepEval(`(function () { var e = document.getElementById("autoplay-minutes"); e.value = "0"; e.dispatchEvent(new Event("input", { bubbles: true })); return true; })()`)); err != nil {
		t.Fatal(err)
	}
	clickSel(t, ctx, "#autoplay-save")
	waitJS(t, ctx, "the refusal", `document.getElementById("toast") && document.getElementById("toast").classList.contains("error")`, 5*time.Second)
	if evalBool(t, ctx, `document.getElementById("autoplay-save").disabled`) {
		t.Error("a refused value should leave Set enabled")
	}

	// What was saved is what a fresh page shows.
	if err := runSteps(ctx, stepNavigate(baseURL+"/game/"+room), stepWaitReady("#board-svg")); err != nil {
		t.Fatal(err)
	}
	clickWhenReady(t, ctx, "#open-options")
	waitJS(t, ctx, "the saved value", `document.getElementById("autoplay-on") && document.getElementById("autoplay-on").checked && document.getElementById("autoplay-minutes").value === "2" && document.getElementById("autoplay-days").value === "0"`, 15*time.Second)
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("JS errors: %v", jsErrors)
	}
}

// A save of the game left that is still on its way when the player follows a link to
// another game during a call (a soft navigation, nav.js) never finishes for the page
// that sent it, so the saves of the next game must not wait for it.
func TestVoiceUI_TheAutoPlayTimeoutOfTheNextGameIsSavedAfterASoftNavigation(t *testing.T) {
	baseURL := newRESTTestServer(t)
	left := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	joinRoom(t, baseURL, left, "Bob")
	next := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	joinRoom(t, baseURL, next, "Bob")

	alice, cancel := newChromedpContextWith(t, 120*time.Second, fakeMic...)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(alice, &mu, &jsErrors)
	rememberGames(t, alice, baseURL, "Alice", map[string]string{left: "tic-tac-toe", next: "tic-tac-toe"})
	if err := runSteps(alice, stepNavigate(baseURL+"/game/"+left), stepWaitReady("#board-svg")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, alice, "the game "+left, gamePageReady(left, true), 20*time.Second)
	clickWhenReady(t, alice, "#voice-join")
	waitJS(t, alice, "Alice in the call", `document.getElementById("voice-join").getAttribute("aria-pressed") === "true" && !document.getElementById("voice-join").classList.contains("joining")`, 15*time.Second)
	if err := runSteps(alice, stepEval(`window.__marker = 42; true`), stepEval(holdAnswerOf("PUT", "/api/games/"+left+"/autoplay"))); err != nil {
		t.Fatal(err)
	}

	// The switch is flipped in the game that is left, and its save waits.
	clickWhenReady(t, alice, "#open-options")
	clickWhenReady(t, alice, "#autoplay-on")
	waitJS(t, alice, "the save on its way", `window.__held && window.__held.started`, 10*time.Second)

	goToGame(t, alice, next, true)
	if !evalBool(t, alice, `window.__marker === 42`) {
		t.Fatal("the document was reloaded: the navigation was not soft")
	}
	clickWhenReady(t, alice, "#open-options")
	waitJS(t, alice, "the section of the next game", `document.getElementById("autoplay-on") !== null`, 15*time.Second)
	if evalBool(t, alice, `document.getElementById("autoplay-on").checked`) {
		t.Fatal("the next game shows the switch of the game left")
	}
	clickWhenReady(t, alice, "#autoplay-on")

	key := browserGuestKey(t, alice)
	deadline := time.Now().Add(10 * time.Second)
	for {
		var s struct {
			Enabled bool `json:"enabled"`
		}
		doJSONAs(t, key, "GET", baseURL+"/api/games/"+next+"/autoplay?player_name=Alice", nil, &s)
		if s.Enabled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the switch of the next game was not saved: its save waits for the one of the game left")
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("JS errors: %v", jsErrors)
	}
}

// A bot plays the turn of a person whose Auto-Play Timeout ran out (the server's
// AutoPlayDue). The page, whose options window also holds the reactions dock of this
// game, marks the move and counts the wait again, with no script error.
func TestWebCouncil_TheAutoPlayTimeoutPlaysAliceTurnAndTheOptionsKeepWorking(t *testing.T) {
	cfg := newTestConfig(t)
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	registerFixtures(t, a)
	t.Cleanup(func() { _ = a.Close() })
	srv := httptest.NewServer(a.Router())
	t.Cleanup(srv.Close)
	base := srv.URL

	var created createGameResponse
	if code := doJSON(t, "POST", base+"/api/games", map[string]any{"game_def_id": "test-council", "player_name": "Alice", "seat_bots": map[string]string{"2": "random", "3": "random", "4": "random"}}, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	room := created.RoomCode
	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(ctx, &mu, &jsErrors)
	openGameAs(t, ctx, base, room, "test-council", "Alice")
	waitJS(t, ctx, "a move to make", `document.querySelectorAll("#board .cell.clickable").length > 0`, 15*time.Second)
	clickWhenReady(t, ctx, "#open-options")
	waitJS(t, ctx, "the section", `document.getElementById("autoplay-on") !== null`, 15*time.Second)
	if got := evalString(t, ctx, `["reactions", "autoplay"].map(k => { const s = document.querySelector('#game-options .options-section[data-section="' + k + '"]'); return k + "=" + (!!s && !s.hidden); }).join(" ")`); got != "reactions=true autoplay=true" {
		t.Errorf("the sections of the options window: %s", got)
	}
	if err := runSteps(ctx, stepEval(countAutoPlaySaves)); err != nil {
		t.Fatal(err)
	}
	clickSel(t, ctx, "#autoplay-on")
	waitJS(t, ctx, "on", `document.getElementById("autoplay-state").textContent.indexOf("On.") === 0`, 10*time.Second)
	waitJS(t, ctx, "the save finished", `window.__autoplaySaves === 0`, 10*time.Second)
	if err := runSteps(ctx, stepEval(`(function () {
		var set = function (id, v) { var e = document.getElementById("autoplay-" + id); e.value = String(v); e.dispatchEvent(new Event("input", { bubbles: true })); };
		set("days", 0); set("hours", 0); set("minutes", 2);
		return true;
	})()`)); err != nil {
		t.Fatal(err)
	}
	clickSel(t, ctx, "#autoplay-save")
	waitJS(t, ctx, "saved", `document.getElementById("autoplay-save").disabled && window.__autoplaySaves === 0`, 10*time.Second)

	db, err := sql.Open("sqlite", cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	// The bots play the other seats in the background; age the game once it is Alice's turn.
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		var turn struct {
			ImpulseSeat *int `json:"impulse_seat"`
		}
		doJSON(t, "GET", base+"/api/games/"+room+"/state", nil, &turn)
		if turn.ImpulseSeat != nil && *turn.ImpulseSeat == 1 {
			if _, err := db.Exec(`UPDATE games SET updated_at = datetime('now', '-300 seconds') WHERE room_code = ?`, room); err != nil {
				t.Fatal(err)
			}
			if len(a.Manager().AutoPlayDue(context.Background())) == 1 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("no auto-play came due")
		}
	}
	waitJS(t, ctx, "the bot's move marked auto-play", `[...document.querySelectorAll("#move-list .mv")].some(b => b.textContent.indexOf("(auto-play)") >= 0)`, 20*time.Second)
	waitJS(t, ctx, "the count begun again", `/(plays for you in|2 minutes)/.test(document.getElementById("autoplay-state").textContent)`, 10*time.Second)
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("JS errors: %v", jsErrors)
	}
}

// The page shows what the player set in the Auto-Play Timeout, and the fields read
// "days,hours,minutes".
const autoPlayFields = `["days", "hours", "minutes"].map(k => document.getElementById("autoplay-" + k).value).join(",")`

// What the player set stays on the page when a refresh of the setting, which the
// server answered before the saves, comes in after them: it knows nothing of them.
func TestWebGame_AStaleRefreshDoesNotUndoTheAutoPlayTimeoutThePlayerSet(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room := botRoom(t, baseURL, "Alice")
	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(ctx, &mu, &jsErrors)
	rememberGames(t, ctx, baseURL, "Alice", map[string]string{room: "tic-tac-toe"})
	if err := runSteps(ctx, stepEval(`localStorage.setItem("bingle.confirm", "false"); true`), stepNavigate(baseURL+"/game/"+room), stepWaitReady("#board-svg")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "Alice to play", `document.getElementById("status-message").textContent.indexOf("Your turn") === 0`, 10*time.Second)
	clickWhenReady(t, ctx, "#open-options")
	waitJS(t, ctx, "the section", `document.getElementById("autoplay-on") !== null`, 15*time.Second)
	if err := runSteps(ctx, stepEval(holdAnswerOf("GET", "/api/games/"+room+"/autoplay")), stepEval(countAutoPlaySaves)); err != nil {
		t.Fatal(err)
	}
	// Alice's move makes the page ask for the setting again: the answer is held.
	waitJS(t, ctx, "a1", `document.querySelector('#board .cell.clickable[data-position="a1"] .cell-hit') !== null`, 10*time.Second)
	clickCell(t, ctx, "a1")
	waitJS(t, ctx, "the refresh on its way", `window.__held && window.__held.started`, 10*time.Second)

	clickSel(t, ctx, "#autoplay-on")
	waitJS(t, ctx, "the switch saved", `document.getElementById("autoplay-on").checked && window.__autoplaySaves === 0`, 10*time.Second)
	if err := runSteps(ctx, stepEval(`(function () {
		var set = function (id, v) { var e = document.getElementById("autoplay-" + id); e.value = String(v); e.dispatchEvent(new Event("input", { bubbles: true })); };
		set("days", 0); set("hours", 0); set("minutes", 2);
		return true;
	})()`)); err != nil {
		t.Fatal(err)
	}
	clickSel(t, ctx, "#autoplay-save")
	waitJS(t, ctx, "the time saved", `document.getElementById("autoplay-save").disabled && window.__autoplaySaves === 0`, 10*time.Second)

	if err := runSteps(ctx, stepEval(`window.__held.release(); true`)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the stale answer read", `window.__held.read`, 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	if !evalBool(t, ctx, `document.getElementById("autoplay-on").checked`) {
		t.Error("the stale answer switched the Auto-Play Timeout off on the page")
	}
	if got := evalString(t, ctx, autoPlayFields); got != "0,0,2" {
		t.Errorf("days,hours,minutes = %q after the stale answer, want 0,0,2", got)
	}
	var s struct {
		Enabled        bool `json:"enabled"`
		TimeoutSeconds int  `json:"timeout_seconds"`
	}
	doJSONAs(t, browserGuestKey(t, ctx), "GET", baseURL+"/api/games/"+room+"/autoplay?player_name=Alice", nil, &s)
	if !s.Enabled || s.TimeoutSeconds != 120 {
		t.Errorf("the server holds %+v, want on with 120 seconds", s)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("JS errors: %v", jsErrors)
	}
}

// A save's answer that comes after the player has saved again does not take back
// what the second save showed at once: the fields keep the time just set.
func TestWebGame_AnOlderAutoPlaySaveDoesNotUndoTheNewerOne(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room := botRoom(t, baseURL, "Alice")
	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(ctx, &mu, &jsErrors)
	rememberGames(t, ctx, baseURL, "Alice", map[string]string{room: "tic-tac-toe"})
	if err := runSteps(ctx, stepNavigate(baseURL+"/game/"+room), stepWaitReady("#board-svg")); err != nil {
		t.Fatal(err)
	}
	clickWhenReady(t, ctx, "#open-options")
	waitJS(t, ctx, "the section", `document.getElementById("autoplay-on") !== null`, 15*time.Second)

	// The switch's save: the server has it, its answer is held.
	if err := runSteps(ctx, stepEval(holdAnswerOf("PUT", "/api/games/"+room+"/autoplay"))); err != nil {
		t.Fatal(err)
	}
	clickSel(t, ctx, "#autoplay-on")
	waitJS(t, ctx, "the save on its way", `window.__held && window.__held.started`, 10*time.Second)
	// The time is set while it waits.
	if err := runSteps(ctx, stepEval(`(function () {
		var set = function (id, v) { var e = document.getElementById("autoplay-" + id); e.value = String(v); e.dispatchEvent(new Event("input", { bubbles: true })); };
		set("days", 0); set("hours", 0); set("minutes", 2);
		return true;
	})()`)); err != nil {
		t.Fatal(err)
	}
	clickSel(t, ctx, "#autoplay-save")
	waitJS(t, ctx, "the time shown at once", `document.getElementById("autoplay-save").disabled && `+autoPlayFields+` === "0,0,2"`, 5*time.Second)

	// The second save's answer is held too, and then the first one's comes in.
	if err := runSteps(ctx, stepEval(`window.__first = window.__held; true`), stepEval(holdAnswerOf("PUT", "/api/games/"+room+"/autoplay")), stepEval(`window.__first.release(); true`)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the first answer read", `window.__first.read`, 10*time.Second)
	waitJS(t, ctx, "the second save on its way", `window.__held && window.__held.started`, 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	if got := evalString(t, ctx, autoPlayFields); got != "0,0,2" {
		t.Errorf("days,hours,minutes = %q once the first save answered, want 0,0,2 (the second is on its way)", got)
	}
	if err := runSteps(ctx, stepEval(`window.__held.release(); true`)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the second answer read", `window.__held.read`, 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	if got := evalString(t, ctx, autoPlayFields); got != "0,0,2" {
		t.Errorf("days,hours,minutes = %q at the end, want 0,0,2", got)
	}
	if !evalBool(t, ctx, `document.getElementById("autoplay-on").checked`) {
		t.Error("the switch is off at the end")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("JS errors: %v", jsErrors)
	}
}
