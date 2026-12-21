package app_test

import (
	"testing"
	"time"
)

// heldAnswers lets a test hold back the answers to the page's reads of a game:
// from window.hold() they wait, window.held of them, until window.letGo().
const heldAnswers = `(() => {
	let gate = null;
	let open = () => {};
	window.held = 0;
	window.hold = () => { gate = new Promise((ok) => { open = ok; }); };
	window.letGo = () => { gate = null; open(); };
	const plain = window.fetch;
	window.fetch = async (url, init) => {
		const resp = await plain(url, init);
		if (gate && (!init || !init.method || init.method === "GET") && /^\/api\/games\/[^/]+\/(state|moves)/.test(String(url))) {
			window.held++;
			await gate;
			window.held--;
		}
		return resp;
	};
})();`

// After its own move the page reads the game again. A move that comes while it
// reads, and is shown, is not in the answers: they are older than the page, which
// must not go back to them.
func TestWebGame_AnOlderAnswerDoesNotTakeAMoveBack(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room := newTakRoom(t, baseURL, "go-9x9", "Alice")
	joinRoom(t, baseURL, room, "Bob")
	if code, out := moveNotation(t, baseURL, room, "Alice", "e5"); code != 200 {
		t.Fatalf("e5: %d %v", code, out)
	}
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepAddScript(heldAnswers+countFetches)); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, ctx, baseURL, room, "go-9x9", "Bob")
	waitJS(t, ctx, "Bob's turn", `document.getElementById("status-message").textContent.indexOf("Your turn") === 0`, 10*time.Second)

	evalBool(t, ctx, `(window.hold(), true)`)
	clickSel(t, ctx, "#action-pass")
	waitJS(t, ctx, "submit pass", `document.getElementById("submit-move") && document.getElementById("submit-move").textContent.trim() === "Submit"`, 5*time.Second)
	clickSel(t, ctx, "#submit-move")
	waitJS(t, ctx, "the answers held back", `window.held === 2`, 10*time.Second)
	// Alice passes too, which ends the game, and the page shows it.
	if code, out := moveNotation(t, baseURL, room, "Alice", "pass"); code != 200 {
		t.Fatalf("pass: %d %v", code, out)
	}
	over := `/on points/.test(document.getElementById("status-message").textContent)`
	waitJS(t, ctx, "the end of the game", over, 10*time.Second)

	evalBool(t, ctx, `(window.letGo(), true)`)
	waitJS(t, ctx, "the answers taken", `window.held === 0`, 10*time.Second)
	settled(t, ctx)
	if !evalBool(t, ctx, over) {
		t.Errorf("the page went back to the position before the last move: %q", evalString(t, ctx, `document.getElementById("status-message").textContent`))
	}
}
