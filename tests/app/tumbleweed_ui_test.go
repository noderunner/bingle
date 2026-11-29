package app_test

import (
	"sync"
	"testing"
	"time"
)

// tumbleweedStepJS clicks the first hex the page offers.
const tumbleweedStepJS = `(function () {
	if (!document.querySelector("#impulse-card.acting")) return "wait";
	var hit = document.querySelector("#board .cell.clickable .cell-hit") || document.querySelector("#board .cell.clickable");
	if (!hit) return "stuck";
	hit.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
	return "cell";
})()`

// twSeq is how many selections the game in room has had.
func twSeq(t *testing.T, base, room string) int {
	t.Helper()
	var st struct {
		MoveSeq int `json:"move_seq"`
	}
	if code := doJSON(t, "GET", base+"/api/games/"+room+"/state", nil, &st); code != 200 {
		t.Fatalf("state: %d", code)
	}
	return st.MoveSeq
}

// Tumbleweed is played in the page: every stack is drawn as one token with
// its height on it (the look's board.stacks: count), the neutral stack's 2
// in the middle from the start; Red's opening is two clicks, and the view
// says what is asked.
func TestWebTumbleweed_StacksShowTheirHeight(t *testing.T) {
	baseURL := newRESTTestServer(t)
	var created struct {
		RoomCode string `json:"room_code"`
	}
	if code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": "tumbleweed-6", "player_name": "Alice", "opponent": "random"}, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(ctx, &mu, &jsErrors)
	openGameAs(t, ctx, baseURL, created.RoomCode, "tumbleweed-6", "Alice")
	waitJS(t, ctx, "91 hexes", `document.querySelectorAll('#board .cell').length === 91`, 15*time.Second)
	waitJS(t, ctx, "the neutral stack as one token marked 2", `document.querySelectorAll('#board .piece').length === 1 && document.querySelector('#board .piece').dataset.color === 'grey' && [...document.querySelectorAll('#board .stack-count')].map((c) => c.textContent).join() === '2'`, 5*time.Second)
	waitJS(t, ctx, "the opening asked for", `document.querySelector('#impulse-card').textContent.includes('opening Red stack')`, 5*time.Second)
	for i := 0; i < 100; i++ {
		var what string
		if err := runSteps(ctx, stepEvalTo(tumbleweedStepJS, &what)); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		time.Sleep(80 * time.Millisecond)
		if twSeq(t, baseURL, created.RoomCode) >= 4 {
			break
		}
	}
	if n := twSeq(t, baseURL, created.RoomCode); n < 4 {
		t.Fatalf("the opening and the bot's reply were not played: %d selections", n)
	}
	// Every stack on the board is one token with its height on it.
	waitJS(t, ctx, "a count on every stack", `(() => { const cells = [...document.querySelectorAll('#board .cell')].filter((c) => c.querySelector('.piece')); return cells.length >= 3 && cells.every((c) => c.querySelectorAll('.piece').length === 1 && /^[1-6]$/.test((c.querySelector('.stack-count') || {}).textContent)); })()`, 10*time.Second)
	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("uncaught JS exceptions: %v", jsErrors)
	}
}
