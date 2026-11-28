package app_test

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// holdStateOf makes the page's next request for the position of room wait, after
// its answer has come, until window.__held.release() is called; window.__held.read
// turns true once whoever asked has read the answer. Every other request goes as
// usual. The page keeps the wrapper across a soft navigation (it is the same
// document), so the answer can be let through on the next page.
func holdStateOf(room string) string {
	return holdAnswerOf("", "/api/games/"+room+"/state")
}

// holdAnswerOf is holdStateOf for the next request of method ("" for any) whose
// path starts with prefix. Each call takes the place of the hold before it.
func holdAnswerOf(method, prefix string) string {
	return holdAnswerFrom(method, prefix, "")
}

// holdAnswerFrom is holdAnswerOf for a request that module (a script's name, such
// as "chat.js"; "" for any) makes: one whose call stack passes through it.
func holdAnswerFrom(method, prefix, module string) string {
	return `(function(){
	const method = "` + method + `";
	const prefix = "` + prefix + `";
	const module = "` + module + `";
	const real = (window.__realFetch = window.__realFetch || window.fetch);
	window.__held = null;
	window.fetch = function(input, init) {
		const url = typeof input === "string" ? input : input.url;
		const m = ((init && init.method) || (typeof input === "string" ? "GET" : input.method) || "GET").toUpperCase();
		if (window.__held || !url.startsWith(prefix) || (method && m !== method)) return real.call(this, input, init);
		if (module && !String(new Error().stack).includes("/" + module)) return real.call(this, input, init);
		let release;
		const gate = new Promise((r) => (release = r));
		const held = (window.__held = { release, started: true, read: false });
		return real.call(this, input, init).then(async (resp) => {
			await gate;
			const text = resp.text.bind(resp);
			resp.text = async () => {
				const body = await text();
				held.read = true;
				return body;
			};
			return resp;
		});
	};
	return true;
})()`
}

// A request of a game's page still on its way when the player follows a link to
// another game during a call (a soft navigation, nav.js) must not land in the next
// game's page: before the fix the answer for the game left was written into the
// state the next game's page shares with its modules, and the next game showed the
// moves and the position of the one before.
func TestVoiceUI_AnAnswerForTheGameLeftDoesNotReachTheNextGame(t *testing.T) {
	baseURL := newRESTTestServer(t)
	left := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	joinRoom(t, baseURL, left, "Bob")
	for _, m := range []struct{ who, at string }{{"Alice", "a1"}, {"Bob", "b1"}} {
		if code, out := moveNotation(t, baseURL, left, m.who, m.at); code != 200 {
			t.Fatalf("%s at %s: %d %v", m.who, m.at, code, out)
		}
	}
	next := botRoom(t, baseURL, "Alice")

	alice, cancel := newChromedpContextWith(t, 120*time.Second, fakeMic...)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(alice, &mu, &jsErrors)
	rememberGames(t, alice, baseURL, "Alice", map[string]string{left: "tic-tac-toe", next: "tic-tac-toe"})
	if err := runSteps(alice,
		stepEval(`localStorage.setItem("bingle.confirm", "false"); true`),
		stepNavigate(baseURL+"/game/"+left),
		stepWaitReady("#board-svg"),
	); err != nil {
		t.Fatal(err)
	}
	waitJS(t, alice, "the two moves of the game", `document.querySelectorAll('#move-list button.mv').length === 2`, 15*time.Second)
	if n := evalInt(t, alice, `document.querySelectorAll('#board g.piece[data-piece]').length`); n != 2 {
		t.Fatalf("the board of the game shows %d marks, want 2", n)
	}
	waitJS(t, alice, "Alice to play", `document.getElementById("status-message").textContent.indexOf("Your turn") === 0`, 10*time.Second)
	// Alone in the call is a call: links are followed softly from here on.
	waitJS(t, alice, "the microphone in the chat", `document.getElementById("voice-join")`, 15*time.Second)
	clickSel(t, alice, "#voice-join")
	waitJS(t, alice, "Alice in the call", `document.getElementById("voice-join").getAttribute("aria-pressed") === "true"`, 15*time.Second)
	if err := runSteps(alice, stepEval(`window.__marker = 42; true`), stepEval(holdStateOf(left))); err != nil {
		t.Fatal(err)
	}

	// Alice plays: the page sends the move and asks for the new position, whose answer is held.
	clickCell(t, alice, "c3")
	waitJS(t, alice, "the request for the position on its way", `window.__held && window.__held.started`, 10*time.Second)

	// To the other game, while it is on its way.
	clickSel(t, alice, "#open-active-games")
	waitJS(t, alice, "the list", `document.querySelector('#my-games li[data-code="`+next+`"] a') !== null`, 10*time.Second)
	clickSel(t, alice, `#my-games li[data-code="`+next+`"] a`)
	waitJS(t, alice, "the other game", `location.pathname === "/game/`+next+`" && document.body.dataset.roomCode === "`+next+`" && document.getElementById("board-svg") !== null`, 20*time.Second)
	if !evalBool(t, alice, `window.__marker === 42`) {
		t.Fatal("the document was reloaded: the navigation was not soft")
	}
	waitJS(t, alice, "the other game's page drawn", `document.getElementById("status-message") && document.getElementById("status-message").textContent.indexOf("Your turn") === 0 && document.getElementById("conn-badge") && document.getElementById("conn-badge").classList.contains("online")`, 15*time.Second)

	// The answer for the game left comes, and is read.
	if err := runSteps(alice, stepEval(`window.__held.release(); true`)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, alice, "the held answer read", `window.__held.read`, 10*time.Second)
	// The page draws itself again (End: the live position) from what it knows.
	if err := runSteps(alice, stepEval(`document.dispatchEvent(new KeyboardEvent("keydown", {key: "End", bubbles: true})); true`)); err != nil {
		t.Fatal(err)
	}
	if got := evalString(t, alice, `document.body.dataset.roomCode`); got != next {
		t.Errorf("the page is of room %q, want %q", got, next)
	}
	if got := evalString(t, alice, `document.title`); !strings.Contains(got, next) || strings.Contains(got, left) {
		t.Errorf("title = %q, want the room %s's", got, next)
	}
	if n := evalInt(t, alice, `document.querySelectorAll('#move-list button.mv').length`); n != 0 {
		t.Errorf("the move list of the new game shows %d moves, want none (the game left has 3)", n)
	}
	if n := evalInt(t, alice, `document.querySelectorAll('#board g.piece[data-piece]').length`); n != 0 {
		t.Errorf("the board of the new game shows %d marks, want none (the game left has 3)", n)
	}
	if got := evalString(t, alice, `document.getElementById("status-message").textContent`); !strings.HasPrefix(got, "Your turn") {
		t.Errorf("the status of the new game is %q, want Alice's turn", got)
	}
	if evalBool(t, alice, `(function(){ const el = document.getElementById("toast"); return !!el && !el.classList.contains("hidden") && el.classList.contains("error"); })()`) {
		t.Errorf("an error is shown: %q", evalString(t, alice, `document.getElementById("toast").textContent`))
	}
	if !evalBool(t, alice, `document.getElementById("conn-badge").classList.contains("online")`) {
		t.Errorf("the new game's connection says %q", evalString(t, alice, `document.getElementById("conn-badge").textContent`))
	}
	// The call is still up.
	waitJS(t, alice, "the call's button names its game", `document.getElementById("voice-chip-code").textContent === "`+left+`"`, 10*time.Second)
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("uncaught JS exceptions: %v", jsErrors)
	}
}
