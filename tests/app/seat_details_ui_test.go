package app_test

import (
	"testing"
	"time"
)

// A detail of a seat describes itself by its kind (ADR 0172): the page shows a
// seat detail by the other seat's label, says it to a screen reader, and leaves
// out a detail of a kind it does not know.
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
	if got := evalString(t, ctx, `document.querySelector('#seat-1 [data-detail="across"]').innerText.trim()`); got != "Across: South" {
		t.Errorf("North's detail reads %q", got)
	}
	if got := evalString(t, ctx, `document.querySelector('#seat-2 [data-detail="across"]').getAttribute('aria-label')`); got != "Across: West" {
		t.Errorf("East's detail is said as %q", got)
	}
	if !evalBool(t, ctx, `document.querySelector('#seat-1 [data-detail="across"] .seat-key').dataset.colors === "green"`) {
		t.Error("North's detail has no key in South's color")
	}
	if n := evalInt(t, ctx, `document.querySelectorAll('[data-detail="mood"]').length`); n != 0 {
		t.Errorf("%d details of an unknown kind are shown", n)
	}
	if evalBool(t, ctx, `document.querySelector('.seat-strip').innerText.includes("roses")`) {
		t.Error("a detail of an unknown kind leaks its value")
	}
}
