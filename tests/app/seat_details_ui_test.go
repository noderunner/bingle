package app_test

import (
	"testing"
	"time"
)

// A detail of a seat describes itself by its kind (ADR 0172): the page shows a
// seat detail by the other seat's key in its paint, says its label to a screen
// reader, and leaves out a detail of a kind it does not know.
func TestWebSeatDetails_ASeatIsShownAndAnUnknownKindLeftOut(t *testing.T) {
	baseURL := newRESTTestServer(t)
	var created struct {
		RoomCode string `json:"room_code"`
	}
	if code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": "test-tricks", "player_name": "Ana", "also_seats": []int{2, 3, 4}}, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	openGameAs(t, ctx, baseURL, created.RoomCode, "test-tricks", "Ana")
	waitJS(t, ctx, "the details", `document.querySelectorAll('.seat-strip [data-detail="across"]').length === 4`, 15*time.Second)
	// The key in the other seat's paint says which seat; its label is only said.
	if got := evalString(t, ctx, `document.querySelector('#seat-1 [data-detail="across"]').innerText.trim()`); got != "Across:" {
		t.Errorf("North's detail reads %q", got)
	}
	if got := evalString(t, ctx, `document.querySelector('#seat-2 [data-detail="across"]').getAttribute('aria-label')`); got != "Across: West" {
		t.Errorf("East's detail is said as %q", got)
	}
	if !evalBool(t, ctx, `document.querySelector('#seat-1 [data-detail="across"] .seat-key').dataset.colors === "green"`) {
		t.Error("North's detail has no key in South's color")
	}
	paint := `(() => { const d = document.body.appendChild(document.createElement("i")); d.style.background = "var(--piece-green-fill)"; const c = getComputedStyle(d).backgroundColor; d.remove(); return c; })()`
	if !evalBool(t, ctx, `getComputedStyle(document.querySelector('#seat-1 [data-detail="across"] .seat-key')).backgroundColor === `+paint) {
		t.Error("North's detail key is not in South's paint")
	}
	if n := evalInt(t, ctx, `document.querySelectorAll('[data-detail="mood"]').length`); n != 0 {
		t.Errorf("%d details of an unknown kind are shown", n)
	}
	if evalBool(t, ctx, `document.querySelector('.seat-strip').innerText.includes("roses")`) {
		t.Error("a detail of an unknown kind leaks its value")
	}
}

// A seat's pieces and rows (ADR 0172) are drawn under its line, folded as a seat's cards are:
// each kind of piece as its piece and how many, each row with its mark, if it has one.
func TestWebSeatDetails_PiecesAndRowsUnderTheSeat(t *testing.T) {
	baseURL := newRESTTestServer(t)
	var created struct {
		RoomCode string `json:"room_code"`
	}
	if code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": "test-tricks", "player_name": "Ana", "also_seats": []int{2, 3, 4}}, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	openGameAs(t, ctx, baseURL, created.RoomCode, "test-tricks", "Ana")
	waitJS(t, ctx, "the toggle", `!!document.querySelector('#seat-1 .expand-toggle')`, 15*time.Second)
	if n := evalInt(t, ctx, `document.querySelectorAll('.seat-head [data-detail="tokens"], .seat-head [data-detail="terms"]').length`); n != 0 {
		t.Errorf("%d pieces or rows are drawn in a seat's line", n)
	}
	if !evalBool(t, ctx, `document.querySelector('#seat-1 [data-detail="tokens"]').closest('.seat-more').hidden`) {
		t.Error("North's details are not folded")
	}
	clickSel(t, ctx, "#seat-1 .expand-toggle")
	waitJS(t, ctx, "the details unfolded", `!document.querySelector('#seat-1 [data-detail="tokens"]').closest('.seat-more').hidden`, 5*time.Second)
	if got := evalString(t, ctx, `document.querySelector('#seat-1 [data-detail="tokens"]').getAttribute('aria-label')`); got != "Tokens: Token 0 of 8" {
		t.Errorf("North's tokens are said as %q", got)
	}
	if got := evalString(t, ctx, `(() => { const p = document.querySelector('#seat-1 [data-detail="tokens"] .detail-piece'); return p.dataset.piece + " " + p.dataset.color + " " + p.innerText.trim(); })()`); got != "token red 0/8" {
		t.Errorf("North's tokens read %q", got)
	}
	if got := evalString(t, ctx, `[...document.querySelectorAll('#seat-1 [data-detail="terms"] li')].map((li) => (li.className || "-") + ":" + li.querySelector('.row-text').innerText).join(" ")`); got != "todo:Trump todo:Points -:Play out the hand" {
		t.Errorf("North's terms read %q", got)
	}
	if got := evalString(t, ctx, `document.querySelector('#seat-1 [data-detail="terms"] li .row-mark').getAttribute('aria-label')`); got != "Not yet" {
		t.Errorf("a row not done is said as %q", got)
	}
}
