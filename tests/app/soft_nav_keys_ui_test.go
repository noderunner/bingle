package app_test

import (
	"sync"
	"testing"
	"time"
)

// The keys of a game page (game-keyboard.js) are listened for by the page that is
// on the screen: after a soft navigation to another game (nav.js, a call is up) the
// listener of the page left is gone, and the new page's one acts once per key.
func TestVoiceUI_TheKeysOfTheNextGameActOnceAfterASoftNavigation(t *testing.T) {
	baseURL := newRESTTestServer(t)
	left := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	joinRoom(t, baseURL, left, "Bob")
	next := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	joinRoom(t, baseURL, next, "Bob")
	for _, m := range []struct{ who, at string }{{"Alice", "a1"}, {"Bob", "b1"}, {"Alice", "c3"}} {
		if code, out := moveNotation(t, baseURL, next, m.who, m.at); code != 200 {
			t.Fatalf("%s at %s: %d %v", m.who, m.at, code, out)
		}
	}

	alice, cancel := newChromedpContextWith(t, 120*time.Second, fakeMic...)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(alice, &mu, &jsErrors)
	rememberGames(t, alice, baseURL, "Alice", map[string]string{left: "tic-tac-toe", next: "tic-tac-toe"})
	if err := runSteps(alice, stepNavigate(baseURL+"/game/"+left), stepWaitReady("#board-svg")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, alice, "the microphone in the chat", `document.getElementById("voice-join")`, 15*time.Second)
	clickSel(t, alice, "#voice-join")
	waitJS(t, alice, "Alice in the call", `document.getElementById("voice-join").getAttribute("aria-pressed") === "true"`, 15*time.Second)
	if err := runSteps(alice, stepEval(`window.__marker = 42; true`)); err != nil {
		t.Fatal(err)
	}
	clickSel(t, alice, "#open-active-games")
	waitJS(t, alice, "the list", `document.querySelector('#my-games li[data-code="`+next+`"] a') !== null`, 10*time.Second)
	clickSel(t, alice, `#my-games li[data-code="`+next+`"] a`)
	waitJS(t, alice, "the next game, with its three moves", `location.pathname === "/game/`+next+`" && document.body.dataset.roomCode === "`+next+`" && document.querySelectorAll('#move-list button.mv').length === 3`, 20*time.Second)
	if !evalBool(t, alice, `window.__marker === 42`) {
		t.Fatal("the document was reloaded: the navigation was not soft")
	}

	// Each position the page puts in the address is counted: a key that acted twice would count twice.
	if err := runSteps(alice, stepEval(`window.__marks = []; const real = history.replaceState.bind(history);
		history.replaceState = (s, u, url) => { window.__marks.push(String(url)); return real(s, u, url); }; true`)); err != nil {
		t.Fatal(err)
	}
	press := func(key string) {
		t.Helper()
		if err := runSteps(alice, stepEval(`document.dispatchEvent(new KeyboardEvent("keydown", {key: "`+key+`", bubbles: true})); true`)); err != nil {
			t.Fatal(err)
		}
	}
	marks := func() string { return evalString(t, alice, `window.__marks.join(" ")`) }
	press("ArrowLeft")
	waitJS(t, alice, "the move before the last", `window.__marks.length > 0`, 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	if got, want := marks(), "/game/"+next+"#move=2"; got != want {
		t.Errorf("after ArrowLeft the page went to %q, want once %q", got, want)
	}
	press("Home")
	waitJS(t, alice, "the first position", `window.__marks.length > 1`, 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	if got, want := marks(), "/game/"+next+"#move=2 /game/"+next+"#move=0"; got != want {
		t.Errorf("after Home the page went through %q, want %q", got, want)
	}
	press("End")
	time.Sleep(300 * time.Millisecond)
	if got, want := marks(), "/game/"+next+"#move=2 /game/"+next+"#move=0 /game/"+next; got != want {
		t.Errorf("after End the page went through %q, want %q", got, want)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("uncaught JS exceptions: %v", jsErrors)
	}
}
