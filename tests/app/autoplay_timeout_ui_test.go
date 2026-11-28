package app_test

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// The Auto-Play Timeout (game-autoplay.js) is set in the options window: off with a
// day, a "?" that explains it, the switch, and the days, hours and minutes saved
// with Set. The page shows the saved value again when it is opened afresh.
func TestWebGame_TheAutoPlayTimeoutIsSetInTheOptionsWindow(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room := botRoom(t, baseURL, "Alice")
	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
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

	clickSel(t, ctx, "#autoplay-on")
	waitJS(t, ctx, "on", `document.getElementById("autoplay-state").textContent.indexOf("On.") === 0`, 10*time.Second)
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
	waitJS(t, ctx, "saved", `document.getElementById("autoplay-save").disabled`, 10*time.Second)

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
