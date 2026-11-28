package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// The modules that serve one page after another (they are not run again by a
// soft navigation) must not let an answer for the page left land in the next
// one: the chat of a game, and the call's list of who is in it.

func sayInRoom(t *testing.T, baseURL, room, name, text string) {
	t.Helper()
	if code := doJSON(t, "POST", baseURL+"/api/games/"+room+"/chat", map[string]any{"player_name": name, "text": text}, nil); code != 200 {
		t.Fatalf("say %q in %s: %d", text, room, code)
	}
}

// clickWhenReady waits for sel to be on the page and enabled, then clicks it: a
// page drawn after a soft navigation (or a redraw) may not have it yet.
func clickWhenReady(t *testing.T, ctx context.Context, sel string) {
	t.Helper()
	waitJS(t, ctx, sel+" to click", `(function(){ const el = document.querySelector(`+jsQuoted(sel)+`); return !!el && el.isConnected && !el.disabled; })()`, 20*time.Second)
	clickSel(t, ctx, sel)
}

func jsQuoted(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// gamePageReady is true once the page of room is on screen: its address, its
// body and its top bar (made by its scripts), and when drawn is true its board
// and its live socket.
func gamePageReady(room string, drawn bool) string {
	js := `location.pathname === "/game/` + room + `" && document.body.dataset.roomCode === "` + room + `" && document.getElementById("open-active-games") !== null`
	if drawn {
		js += ` && document.getElementById("board-svg") !== null && document.getElementById("conn-badge") !== null && document.getElementById("conn-badge").classList.contains("online")`
	}
	return js
}

// goToGame follows the link to room in the list of the active games, and waits
// for its page (drawn: see gamePageReady).
func goToGame(t *testing.T, ctx context.Context, room string, drawn bool) {
	t.Helper()
	clickWhenReady(t, ctx, "#open-active-games")
	clickWhenReady(t, ctx, `#my-games li[data-code="`+room+`"] a`)
	waitJS(t, ctx, "the game "+room, gamePageReady(room, drawn), 20*time.Second)
}

const chatLines = `[...document.querySelectorAll("#chat-log .chat-line")].map((li) => li.textContent).join(" | ")`

// A game's chat shows its own lines: not those of the game the player was
// opening when they followed a link on, nor the line they had just said there.
func TestVoiceUI_AGamesChatDoesNotShowTheLinesOfTheGameLeft(t *testing.T) {
	baseURL := newRESTTestServer(t)
	call := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	joinRoom(t, baseURL, call, "Bob")
	left, next := botRoom(t, baseURL, "Alice"), botRoom(t, baseURL, "Alice")
	sayInRoom(t, baseURL, call, "Ann", "hello from the call's game")
	sayInRoom(t, baseURL, left, "Ann", "hello from the game left")
	sayInRoom(t, baseURL, next, "Ann", "hello from the next game")

	alice, cancel := newChromedpContextWith(t, 120*time.Second, fakeMic...)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(alice, &mu, &jsErrors)
	rememberGames(t, alice, baseURL, "Alice", map[string]string{call: "tic-tac-toe", left: "tic-tac-toe", next: "tic-tac-toe"})
	if err := runSteps(alice, stepNavigate(baseURL+"/game/"+call), stepWaitReady("#board-svg")); err != nil {
		t.Fatal(err)
	}
	clickWhenReady(t, alice, "#voice-join")
	waitJS(t, alice, "Alice in the call", `document.getElementById("voice-join").getAttribute("aria-pressed") === "true" && !document.getElementById("voice-join").classList.contains("joining")`, 15*time.Second)
	if err := runSteps(alice, stepEval(`window.__marker = 42; true`), stepEval(holdAnswerFrom("GET", "/api/games/"+left+"/chat", "chat.js"))); err != nil {
		t.Fatal(err)
	}

	// On to a game whose chat is on its way, and on again before it has come.
	// (Its page is not drawn until its chat has come.)
	goToGame(t, alice, left, false)
	waitJS(t, alice, "the chat of the game left on its way", `window.__held && window.__held.started`, 15*time.Second)
	goToGame(t, alice, next, true)
	waitJS(t, alice, "the next game's chat", `(`+chatLines+`).indexOf("hello from the next game") >= 0 && document.getElementById("chat-input") !== null`, 20*time.Second)
	if !evalBool(t, alice, `window.__marker === 42`) {
		t.Fatal("the document was reloaded: the navigation was not soft")
	}
	if err := runSteps(alice, stepEval(`window.__held.release(); true`)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, alice, "the held chat read", `window.__held.read`, 10*time.Second)
	// The page draws itself again (End: the live position) from what it knows.
	if err := runSteps(alice, stepEval(`document.dispatchEvent(new KeyboardEvent("keydown", {key: "End", bubbles: true})); true`)); err != nil {
		t.Fatal(err)
	}
	if got := evalString(t, alice, chatLines); strings.Contains(got, "hello from the game left") || !strings.Contains(got, "hello from the next game") {
		t.Errorf("the next game's chat shows %q, want its own line only", got)
	}

	// A line said here, whose answer comes once the player is in the call's game.
	if err := runSteps(alice,
		stepEval(`(function(){ const i = document.getElementById("chat-input"); i.value = "said in the next game"; i.dispatchEvent(new Event("input", {bubbles: true})); return true; })()`),
		stepEval(holdAnswerOf("POST", "/api/games/"+next+"/chat")),
	); err != nil {
		t.Fatal(err)
	}
	clickWhenReady(t, alice, "#chat-send")
	waitJS(t, alice, "the line on its way", `window.__held && window.__held.started`, 10*time.Second)
	openVoicePanel(t, alice)
	clickWhenReady(t, alice, "#voice-pop-go")
	waitJS(t, alice, "the call's game", gamePageReady(call, true)+` && (`+chatLines+`).indexOf("hello from the call's game") >= 0`, 20*time.Second)
	if err := runSteps(alice, stepEval(`window.__held.release(); true`)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, alice, "the held answer read", `window.__held.read`, 10*time.Second)
	if err := runSteps(alice, stepEval(`document.dispatchEvent(new KeyboardEvent("keydown", {key: "End", bubbles: true})); true`)); err != nil {
		t.Fatal(err)
	}
	if got := evalString(t, alice, chatLines); strings.Contains(got, "said in the next game") || !strings.Contains(got, "hello from the call's game") {
		t.Errorf("the call's game's chat shows %q, want its own line only", got)
	}
	// What was said was said, in the game it was said in.
	var lines []struct{ Text string }
	doJSON(t, "GET", baseURL+"/api/games/"+next+"/chat", nil, &lines)
	if len(lines) != 2 || lines[1].Text != "said in the next game" {
		t.Errorf("the next game's chat on the server = %+v", lines)
	}
	if !evalBool(t, alice, `window.__marker === 42`) {
		t.Error("the document was reloaded")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("uncaught JS exceptions: %v", jsErrors)
	}
}

// The list of who is in the call is the call's: one asked for while the call was
// in another game, answered after the player brought the call to this one, does
// not put the other game's players in it.
func TestVoiceUI_TheCallsMembersAreNotThoseOfTheGameItLeft(t *testing.T) {
	baseURL := newRESTTestServer(t)
	first := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	joinRoom(t, baseURL, first, "Bob")
	second := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	joinRoom(t, baseURL, second, "Carol")
	// Bob is in the first game's call (a page of his would keep him there; the test says so itself).
	if code, _ := postVoice(t, baseURL, first, "Bob", true); code != 200 {
		t.Fatalf("Bob joins the call: %d", code)
	}

	alice, cancel := newChromedpContextWith(t, 120*time.Second, fakeMic...)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(alice, &mu, &jsErrors)
	rememberGames(t, alice, baseURL, "Alice", map[string]string{first: "tic-tac-toe", second: "tic-tac-toe"})
	if err := runSteps(alice, stepNavigate(baseURL+"/game/"+first), stepWaitReady("#board-svg")); err != nil {
		t.Fatal(err)
	}
	clickWhenReady(t, alice, "#voice-join")
	waitJS(t, alice, "Alice in the call", `document.getElementById("voice-join").getAttribute("aria-pressed") === "true" && !document.getElementById("voice-join").classList.contains("joining")`, 15*time.Second)
	openVoicePanel(t, alice)
	waitJS(t, alice, "Bob in the call", `document.querySelector('#voice-peers li[data-voice-seat="2"]') !== null`, 10*time.Second)
	clickWhenReady(t, alice, "#voice-chip")
	waitJS(t, alice, "the call's panel closed", `document.getElementById("voice-pop").hidden`, 5*time.Second)

	// To the second game and back to the call's: back there, its page asks who is in the call; the answer is held.
	goToGame(t, alice, second, true)
	if err := runSteps(alice, stepEval(`window.__marker = 42; true`), stepEval(holdAnswerOf("GET", "/api/games/"+first+"/voice"))); err != nil {
		t.Fatal(err)
	}
	goToGame(t, alice, first, true)
	waitJS(t, alice, "who is in the call on its way", `window.__held && window.__held.started`, 15*time.Second)
	// To the second game again, and the call with her.
	goToGame(t, alice, second, true)
	waitJS(t, alice, "the microphone in the chat", `document.getElementById("voice-join") !== null && document.getElementById("voice-chip-code").textContent === "`+first+`"`, 15*time.Second)
	clickWhenReady(t, alice, "#voice-join")
	// Joined, with the server's answer to the join taken (it lists the second game's call).
	waitJS(t, alice, "the call in the second game", `document.getElementById("voice-join").getAttribute("aria-pressed") === "true" && !document.getElementById("voice-join").classList.contains("joining") && document.getElementById("voice-chip-code").textContent === ""`, 15*time.Second)
	if !evalBool(t, alice, `window.__marker === 42`) {
		t.Fatal("the document was reloaded: the navigation was not soft")
	}

	// The first game's answer comes.
	if err := runSteps(alice, stepEval(`window.__held.release(); true`)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, alice, "the held answer read", `window.__held.read`, 10*time.Second)
	openVoicePanel(t, alice)
	if got := evalString(t, alice, `document.getElementById("voice-pop-title").textContent`); !strings.Contains(got, second) {
		t.Errorf("the call's panel is headed %q, want the second game's", got)
	}
	if got := evalString(t, alice, `[...document.querySelectorAll("#voice-peers li:not([data-me])")].map((li) => li.textContent).join(" | ")`); got != "" {
		t.Errorf("the second game's call lists %q, want nobody but Alice (Bob is in the first game's)", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("uncaught JS exceptions: %v", jsErrors)
	}
}
