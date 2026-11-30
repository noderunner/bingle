package app_test

// Guests in a muster (ADR 0175): whoever holds a seat in its game is counted, a guest who came
// with the seat code above all.

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/mail/fakesmtp"
)

// sameTime says whether two RFC 3339 times are the same moment.
func sameTime(a, b string) bool {
	ta, errA := time.Parse(time.RFC3339, a)
	tb, errB := time.Parse(time.RFC3339, b)
	return errA == nil && errB == nil && ta.Equal(tb)
}

// muster makes an invite-only muster of test-council (three seats) as b, offering times, and
// returns its room and seat code.
func muster(t *testing.T, b *browser, sched map[string]any) (string, string) {
	t.Helper()
	var created struct {
		RoomCode string `json:"room_code"`
		SeatCode string `json:"seat_code"`
	}
	body := map[string]any{"game_def_id": "test-council", "player_name": "Ana", "real_time": map[string]any{}, "invite_only": true, "schedule": sched}
	if code := b.do("POST", "/api/games", body, &created); code != 200 || created.SeatCode == "" {
		t.Fatalf("a muster: %d %+v", code, created)
	}
	return created.RoomCode, created.SeatCode
}

// person is how the schedule shows somebody, by handle or by the name they sit under.
func person(v scheduleView, who string) (status string, answered, seated, found bool) {
	for _, p := range v.People {
		if p.Handle == who || p.Name == who {
			return p.Status, p.Answered, p.Seated, true
		}
	}
	return "", false, false, false
}

// A guest who sat down with the code sees the times, answers them, and is counted in the time
// agreed; one without the code can do neither.
func TestMusterGuests_AGuestWithTheCodeIsCounted(t *testing.T) {
	a, base := membersServer(t)
	ana, bob := member(t, a, base, "ana"), member(t, a, base, "bob")
	room, code := muster(t, ana, map[string]any{"slots": []string{inHours(5), inHours(6), inHours(7)}, "invite": []string{"bob"}})
	slots := scheduleOf(t, ana, room).Slots

	stranger := newBrowser(t, base)
	if c := stranger.do("POST", "/api/games/"+room+"/join", map[string]any{"player_name": "Sam"}, nil); c != http.StatusForbidden {
		t.Errorf("a guest without the code sits: %d", c)
	}
	if c := stranger.do("POST", "/api/games/"+room+"/schedule/vote", map[string]any{"slot": slots[0].ID, "on": true}, nil); c != http.StatusForbidden {
		t.Errorf("a guest without a seat answers: %d, want 403", c)
	}

	gus := newBrowser(t, base)
	if c := gus.do("POST", "/api/games/"+room+"/join", map[string]any{"player_name": "Gus", "seat_code": code}, nil); c != 200 {
		t.Fatalf("Gus sits with the code: %d", c)
	}
	v := scheduleOf(t, gus, room)
	if !v.CanVote || len(v.Slots) != 3 {
		t.Fatalf("as Gus sees it: %+v", v)
	}
	if status, answered, seated, ok := person(v, "Gus"); !ok || !seated || status != "accepted" || answered {
		t.Errorf("Gus in the list: %q %v %v %v", status, answered, seated, ok)
	}

	// Bob can make the two later times; the vote waits for Gus.
	vote(t, bob, room, slots[1].ID, true)
	vote(t, bob, room, slots[2].ID, true)
	if v := scheduleOf(t, ana, room); v.Status != "polling" {
		t.Fatalf("before Gus answers: %s", v.Status)
	}
	// Gus can make only the last: it is the game's.
	vote(t, gus, room, slots[2].ID, true)
	v = scheduleOf(t, gus, room)
	if v.Status != "scheduled" || !sameTime(v.StartAt, slots[2].At) {
		t.Fatalf("after Gus answers: %s at %s, want %s", v.Status, v.StartAt, slots[2].At)
	}
	if len(v.Slots) != 0 {
		t.Errorf("the times are shown once one is agreed: %+v", v.Slots)
	}
}

// Schedule with those who've answered leaves a silent guest out, as it does an invitation; a
// guest who leaves their seat takes their answers with them.
func TestMusterGuests_ASilentGuestIsLeftOutAndALeavingOneForgotten(t *testing.T) {
	a, base := membersServer(t)
	ana, bob := member(t, a, base, "ana"), member(t, a, base, "bob")
	room, code := muster(t, ana, map[string]any{"slots": []string{inHours(5), inHours(6)}, "invite": []string{"bob"}})
	slots := scheduleOf(t, ana, room).Slots
	gus := newBrowser(t, base)
	if c := gus.do("POST", "/api/games/"+room+"/join", map[string]any{"player_name": "Gus", "seat_code": code}, nil); c != 200 {
		t.Fatalf("Gus sits: %d", c)
	}
	vote(t, bob, room, slots[0].ID, true)
	if c := ana.do("POST", "/api/games/"+room+"/schedule/decide", map[string]any{}, nil); c != 200 {
		t.Fatalf("decide: %d", c)
	}
	v := scheduleOf(t, ana, room)
	if v.Status != "scheduled" || !sameTime(v.StartAt, slots[0].At) {
		t.Fatalf("without Gus: %s at %s", v.Status, v.StartAt)
	}
	if status, _, _, _ := person(v, "Gus"); status != "dropped" {
		t.Errorf("Gus is %q, want left out", status)
	}

	// Another muster: Gus answers, then leaves, and the vote no longer has his answer.
	room2, code2 := muster(t, ana, map[string]any{"slots": []string{inHours(5), inHours(6)}, "invite": []string{"bob"}})
	slots2 := scheduleOf(t, ana, room2).Slots
	if c := gus.do("POST", "/api/games/"+room2+"/join", map[string]any{"player_name": "Gus", "seat_code": code2}, nil); c != 200 {
		t.Fatalf("Gus sits again: %d", c)
	}
	vote(t, gus, room2, slots2[1].ID, true)
	if c := gus.do("POST", "/api/games/"+room2+"/leave", map[string]any{"player_name": "Gus"}, nil); c != 200 {
		t.Fatalf("Gus leaves: %d", c)
	}
	if _, _, _, found := person(scheduleOf(t, ana, room2), "Gus"); found {
		t.Error("Gus is still counted after leaving")
	}
	// Bob's answer is the last one waited for: the earliest time all can make, Gus no longer
	// among them.
	vote(t, bob, room2, slots2[0].ID, true)
	if v := scheduleOf(t, ana, room2); v.Status != "scheduled" || !sameTime(v.StartAt, slots2[0].At) {
		t.Errorf("after Gus left: %s at %s, want %s", v.Status, v.StartAt, slots2[0].At)
	}
}

// Somebody who sits down after a time was agreed opens the vote again (the maintainer's choice):
// everybody's answers are kept, the time agreed waits for theirs, and the accounts are told. A
// game set for one time from the start has no vote to open.
func TestMusterGuests_ASeatTakenAfterTheTimeOpensTheVoteAgain(t *testing.T) {
	a, base := membersServer(t)
	ana, bob := member(t, a, base, "ana"), member(t, a, base, "bob")
	befriend(t, ana, bob, "bob", "ana")
	room, code := muster(t, ana, map[string]any{"slots": []string{inHours(5), inHours(6)}, "invite": []string{"bob"}})
	slots := scheduleOf(t, ana, room).Slots
	// Bob's answer is the last waited for: the earliest time is agreed.
	vote(t, bob, room, slots[0].ID, true)
	v := scheduleOf(t, ana, room)
	if v.Status != "scheduled" || !sameTime(v.StartAt, slots[0].At) {
		t.Fatalf("agreed: %s at %s", v.Status, v.StartAt)
	}

	gus := newBrowser(t, base)
	if c := gus.do("POST", "/api/games/"+room+"/join", map[string]any{"player_name": "Gus", "seat_code": code}, nil); c != 200 {
		t.Fatalf("Gus sits: %d", c)
	}
	v = scheduleOf(t, gus, room)
	if v.Status != "polling" || !v.CanVote || len(v.Slots) != 2 {
		t.Fatalf("after Gus sits: %+v", v)
	}
	if v.Slots[0].Count != 2 || v.Slots[1].Count != 1 {
		t.Errorf("the answers before are kept (Ana and Bob, then Ana): %+v", v.Slots)
	}
	notices := friendsOf(t, bob)
	told := false
	for _, inv := range notices.Invites {
		told = told || strings.Contains(inv.Notice, "open again")
	}
	if !told {
		t.Errorf("Bob is not told the time is open again: %+v", notices.Invites)
	}
	// While it is open, Bob can make the later time too, and it is the one Gus can make.
	vote(t, bob, room, slots[1].ID, true)
	if v := scheduleOf(t, ana, room); v.Status != "polling" {
		t.Fatalf("before Gus answers: %s", v.Status)
	}
	vote(t, gus, room, slots[1].ID, true)
	if v := scheduleOf(t, ana, room); v.Status != "scheduled" || !sameTime(v.StartAt, slots[1].At) {
		t.Errorf("agreed again: %s at %s, want %s", v.Status, v.StartAt, slots[1].At)
	}

	// A game set for one time: a guest who sits down is shown the time.
	fixed, code2 := muster(t, ana, map[string]any{"at": inHours(8)})
	if c := newBrowser(t, base).do("POST", "/api/games/"+fixed+"/join", map[string]any{"player_name": "Gil", "seat_code": code2}, nil); c != 200 {
		t.Fatalf("Gil sits: %d", c)
	}
	if v := scheduleOf(t, ana, fixed); v.Status != "scheduled" {
		t.Errorf("a game set for one time: %s", v.Status)
	}
}

// A guest who signs up keeps their answers: they and their seat are the account's now.
func TestMusterGuests_AGuestWhoSignsUpKeepsTheirAnswers(t *testing.T) {
	e := newNotifyEnv(t, fakesmtp.Options{})
	ana, bob := member(t, e.App, e.URL, "ana"), member(t, e.App, e.URL, "bob")
	// Bob's answer is still to come, so the vote stays open while Gus signs up.
	room, code := muster(t, ana, map[string]any{"slots": []string{inHours(5), inHours(6)}, "invite": []string{"bob"}})
	slots := scheduleOf(t, ana, room).Slots
	gus := newBrowser(t, e.URL)
	if c := gus.do("POST", "/api/games/"+room+"/join", map[string]any{"player_name": "Gus", "seat_code": code}, nil); c != 200 {
		t.Fatalf("Gus sits: %d", c)
	}
	vote(t, gus, room, slots[1].ID, true)

	pw := signUp(t, e, gus, "gus", "gus@example.com")
	if c := gus.login("gus", pw); c != 200 {
		t.Fatalf("Gus signs in: %d", c)
	}
	v := scheduleOf(t, gus, room)
	if !v.CanVote || len(v.Slots) != 2 || v.Slots[0].Mine || !v.Slots[1].Mine {
		t.Fatalf("as Gus's account sees it: %+v", v)
	}
	if _, answered, _, ok := person(v, "Gus"); !ok || !answered {
		t.Errorf("Gus's answer: %+v", v.People)
	}
	// Ana can make both times (she offered them), Bob both, Gus the later one: it is agreed.
	vote(t, bob, room, slots[0].ID, true)
	vote(t, bob, room, slots[1].ID, true)
	if v := scheduleOf(t, ana, room); v.Status != "scheduled" || !sameTime(v.StartAt, slots[1].At) {
		t.Errorf("agreed: %s at %s", v.Status, v.StartAt)
	}
}

// Through the page: a guest takes a seat in a muster's lobby with the code, ticks the time they
// can make, and the lobby then shows the time agreed.
func TestWebMusterGuests_AGuestTicksATimeInTheLobby(t *testing.T) {
	a, base := membersServer(t)
	ana, bob := member(t, a, base, "ana"), member(t, a, base, "bob")
	room, code := muster(t, ana, map[string]any{"slots": []string{inHours(5), inHours(6)}, "invite": []string{"bob"}})
	slots := scheduleOf(t, ana, room).Slots
	vote(t, bob, room, slots[1].ID, true)

	gus, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
	if err := runSteps(gus, stepViewport(1400, 1000), stepNavigate(base+"/game/"+room)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, gus, "the field for the code", `document.getElementById("lobby-seat-code") !== null`, 20*time.Second)
	// In one go: the lobby is drawn again as the game's news comes in.
	evalString(t, gus, `(() => { document.getElementById("lobby-name").value = "Gus"; document.getElementById("lobby-seat-code").value = "`+code+`"; document.getElementById("lobby-take").click(); return "ok"; })()`)
	tick := `#schedule-slot-list input[data-slot="` + strconv.FormatInt(slots[1].ID, 10) + `"]`
	waitJS(t, gus, "the times, to answer", `(() => { const b = document.querySelector('`+tick+`'); return b !== null && !b.disabled && !b.checked; })()`, 20*time.Second)
	if !evalBool(t, gus, `document.getElementById("schedule-people").textContent.includes("Gus")`) {
		t.Errorf("Gus is not among those counted: %q", evalString(t, gus, `document.getElementById("schedule-people").textContent`))
	}
	clickSel(t, gus, tick)
	waitJS(t, gus, "the time agreed", `document.getElementById("schedule-when") !== null && document.getElementById("schedule-slot-list") === null`, 15*time.Second)
	if v := scheduleOf(t, ana, room); v.Status != "scheduled" || !sameTime(v.StartAt, slots[1].At) {
		t.Errorf("agreed: %s at %s", v.Status, v.StartAt)
	}
}
