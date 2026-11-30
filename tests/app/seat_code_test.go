// Tests of an invite-only game's seat code (ADR 0173): who needs it to take an open seat, through
// each front door, and the limit on wrong codes.

package app_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/noderunner/bingle/internal/auth"
)

// seatCodeGame is what the one asking sees of an invite-only game's seat code.
type seatCodeGame struct {
	InviteOnly     bool   `json:"invite_only"`
	SeatCode       string `json:"seat_code"`
	SeatCodeNeeded bool   `json:"seat_code_needed"`
}

// inviteOnly makes an invite-only game of def as b, with body's other fields, and returns its room
// and seat code.
func inviteOnly(t *testing.T, b *browser, def string, body map[string]any) (string, string) {
	t.Helper()
	var created struct {
		RoomCode string `json:"room_code"`
		SeatCode string `json:"seat_code"`
	}
	if body == nil {
		body = map[string]any{}
	}
	body["game_def_id"], body["invite_only"] = def, true
	if body["player_name"] == nil {
		body["player_name"] = "Ana"
	}
	if code := b.do("POST", "/api/games", body, &created); code != 200 {
		t.Fatalf("making an invite-only game: %d", code)
	}
	if len(created.SeatCode) != 6 {
		t.Fatalf("seat code %q, want six digits", created.SeatCode)
	}
	for _, r := range created.SeatCode {
		if r < '0' || r > '9' {
			t.Fatalf("seat code %q, want six digits", created.SeatCode)
		}
	}
	return created.RoomCode, created.SeatCode
}

func seatCodeOf(t *testing.T, b *browser, room string) seatCodeGame {
	t.Helper()
	var g seatCodeGame
	if code := b.do("GET", "/api/games/"+room, nil, &g); code != 200 {
		t.Fatalf("GET the game: %d", code)
	}
	return g
}

func sit(b *browser, room, name, seatCode string) int {
	body := map[string]any{"player_name": name}
	if seatCode != "" {
		body["seat_code"] = seatCode
	}
	return b.do("POST", "/api/games/"+room+"/join", body, nil)
}

// A guest with no code is refused an open seat, and one with the code takes it; watching needs none,
// and the seat is theirs again without it.
func TestSeatCode_AGuestNeedsIt(t *testing.T) {
	_, base := membersServer(t)
	host := newBrowser(t, base)
	room, seatCode := inviteOnly(t, host, "test-council", nil)

	if g := seatCodeOf(t, host, room); g.SeatCode != seatCode || g.SeatCodeNeeded {
		t.Errorf("as its creator sees it: %+v", g)
	}
	gus := newBrowser(t, base)
	if g := seatCodeOf(t, gus, room); g.SeatCode != "" || !g.SeatCodeNeeded || !g.InviteOnly {
		t.Errorf("as a guest sees it: %+v", g)
	}

	if code := sit(gus, room, "Gus", ""); code != 403 {
		t.Errorf("a guest sits with no code: %d, want 403", code)
	}
	wrong := "000000"
	if seatCode == wrong {
		wrong = "111111"
	}
	if code := sit(gus, room, "Gus", wrong); code != 403 {
		t.Errorf("a guest sits with a wrong code: %d, want 403", code)
	}
	if code := gus.do("POST", "/api/games/"+room+"/join", map[string]any{"player_name": "Gus", "role": "spectator"}, nil); code != 200 {
		t.Errorf("a guest watches: %d", code)
	}
	// Spaces read out between the digits do not matter.
	if code := sit(gus, room, "Gus", seatCode[:3]+" "+seatCode[3:]); code != 200 {
		t.Fatalf("a guest sits with the code: %d", code)
	}
	// Coming back to the seat is no new seat: it needs no code.
	if code := sit(gus, room, "Gus", ""); code != 200 {
		t.Errorf("Gus comes back: %d", code)
	}
	// Nobody else can come back as Gus, code or not.
	if code := sit(newBrowser(t, base), room, "Gus", seatCode); code == 200 {
		t.Error("another guest takes Gus's seat")
	}
}

// The creator, a friend with a kept seat, an account invited by the schedule and one invited from the
// friends list all sit without a code.
func TestSeatCode_TheCreatorAndTheInvitedNeedNone(t *testing.T) {
	a, base := membersServer(t)
	ana, bob, cyd, dan, eve := member(t, a, base, "ana"), member(t, a, base, "bob"), member(t, a, base, "cyd"), member(t, a, base, "dan"), member(t, a, base, "eve")
	befriend(t, ana, bob, "bob", "ana")
	befriend(t, ana, eve, "eve", "ana")

	// Bob's seat is kept, Cyd is invited by the schedule, Eve from the friends list.
	room, _ := inviteOnly(t, ana, "test-council", map[string]any{
		"reserved_seats": map[string]string{"2": "bob"},
		"real_time":      map[string]any{},
		"schedule":       map[string]any{"at": inHours(2), "invite": []string{"cyd"}},
	})
	if code := friendPost(ana, "invite", map[string]any{"handle": "eve", "room": room}); code != 200 {
		t.Fatalf("Ana invites Eve: %d", code)
	}
	for name, b := range map[string]*browser{"bob": bob, "cyd": cyd, "eve": eve} {
		if g := seatCodeOf(t, b, room); g.SeatCodeNeeded || g.SeatCode != "" {
			t.Errorf("as @%s sees it: %+v", name, g)
		}
	}
	if g := seatCodeOf(t, dan, room); !g.SeatCodeNeeded || g.SeatCode != "" {
		t.Errorf("as a stranger sees it: %+v", g)
	}

	// The creator leaves her seat and comes back.
	if code := ana.do("POST", "/api/games/"+room+"/leave", map[string]any{"player_name": "Ana"}, nil); code != 200 {
		t.Fatalf("Ana leaves: %d", code)
	}
	if code := sit(ana, room, "Ana", ""); code != 200 {
		t.Errorf("the creator sits: %d", code)
	}
	if code := sit(bob, room, "Bob", ""); code != 200 {
		t.Errorf("Bob sits in his kept seat: %d", code)
	}
	if code := sit(dan, room, "Dan", ""); code != 403 {
		t.Errorf("a stranger sits with no code: %d, want 403", code)
	}
	if code := sit(cyd, room, "Cyd", ""); code != 200 {
		t.Errorf("Cyd, invited by the schedule, sits: %d", code)
	}
	// The table is full now: Eve's turn is in a game of her own.
	room2, _ := inviteOnly(t, ana, "tic-tac-toe", nil)
	if code := friendPost(ana, "invite", map[string]any{"handle": "eve", "room": room2}); code != 200 {
		t.Fatalf("Ana invites Eve: %d", code)
	}
	if code := sit(eve, room2, "Eve", ""); code != 200 {
		t.Errorf("Eve, invited from the friends list, sits: %d", code)
	}
}

// A game that is not invite only has no code, and anybody sits as before.
func TestSeatCode_NotInviteOnlyIsUnchanged(t *testing.T) {
	_, base := membersServer(t)
	host := newBrowser(t, base)
	var created struct {
		RoomCode string `json:"room_code"`
		SeatCode string `json:"seat_code"`
	}
	if code := host.do("POST", "/api/games", map[string]any{"game_def_id": "tic-tac-toe", "player_name": "Ana"}, &created); code != 200 || created.SeatCode != "" {
		t.Fatalf("making a game: %d %+v", code, created)
	}
	gus := newBrowser(t, base)
	if g := seatCodeOf(t, gus, created.RoomCode); g.SeatCode != "" || g.SeatCodeNeeded {
		t.Errorf("as a guest sees it: %+v", g)
	}
	if code := sit(gus, created.RoomCode, "Gus", ""); code != 200 {
		t.Errorf("a guest sits: %d", code)
	}
}

// Wrong codes are limited for each game: past the limit, even the right one is refused for a while,
// so that guessing gains nothing.
func TestSeatCode_WrongCodesAreLimited(t *testing.T) {
	_, base := membersServer(t)
	room, seatCode := inviteOnly(t, newBrowser(t, base), "tic-tac-toe", nil)
	wrong := "000000"
	if seatCode == wrong {
		wrong = "111111"
	}
	for i := 0; i < 5; i++ {
		// From a new browser each time: the limit is the game's, not the guesser's.
		if code := sit(newBrowser(t, base), room, "Gus", wrong); code != 403 {
			t.Fatalf("wrong code %d: %d, want 403", i+1, code)
		}
	}
	if code := sit(newBrowser(t, base), room, "Gus", seatCode); code != http.StatusTooManyRequests {
		t.Errorf("the right code after five wrong: %d, want 429", code)
	}
	// Another game is not held up.
	other, otherCode := inviteOnly(t, newBrowser(t, base), "tic-tac-toe", nil)
	if code := sit(newBrowser(t, base), other, "Gus", otherCode); code != 200 {
		t.Errorf("another game's code: %d", code)
	}
}

// The WebSocket and MCP refuse an open seat without the code, as REST does.
func TestSeatCode_TheSocketAndMCP(t *testing.T) {
	_, base := membersServer(t)
	room, seatCode := inviteOnly(t, newBrowser(t, base), "test-council", nil)

	dial := func(b *browser, name, code string) (*websocket.Conn, *http.Response, error) {
		q := url.Values{"name": {name}, "role": {"player"}}
		if code != "" {
			q.Set("seat_code", code)
		}
		ctx, cancel := context.WithTimeout(context.Background(), wsDialTimeout)
		defer cancel()
		return websocket.Dial(ctx, wsURL(base, "/ws/"+room+"?"+q.Encode()), &websocket.DialOptions{HTTPClient: b.c})
	}
	gus := newBrowser(t, base)
	if conn, resp, err := dial(gus, "Gus", ""); err == nil {
		_ = conn.CloseNow()
		t.Error("the socket seats a guest with no code")
	} else if resp == nil || resp.StatusCode != 403 {
		t.Errorf("the socket with no code: %v, want 403", err)
	}
	conn, _, err := dial(gus, "Gus", seatCode)
	if err != nil {
		t.Fatalf("the socket with the code: %v", err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	if ev := readFirstEvent(t, conn); ev.Type != "joined" {
		t.Errorf("first event: %s", ev.Type)
	}

	c := newMCPClient(t, base)
	if res := callTool(t, c, "join_game", map[string]any{"room_code": room, "player_name": "Moe"}); !res.IsError {
		t.Error("join_game seats a client with no code")
	}
	res := callTool(t, c, "join_game", map[string]any{"room_code": room, "player_name": "Moe", "seat_code": seatCode})
	if res.IsError {
		t.Fatalf("join_game with the code: %s", toolErrorText(res))
	}
	var joined mcpJoinResult
	decodeToolResult(t, res, &joined)
	if joined.Role != "player" || joined.Seat == 0 {
		t.Errorf("join_game: %+v", joined)
	}
}

// Through the page: the lobby shows the creator the code, and a guest who opens the link is asked for
// it, in a lobby and at a table of two.
func TestWebSeatCode_TheLobbyShowsItAndAGuestTypesIt(t *testing.T) {
	a, base := membersServer(t)
	anaB := member(t, a, base, "ana")
	room, seatCode := inviteOnly(t, anaB, "test-council", nil)

	ana, cancelA := newChromedpContext(t, 90*time.Second)
	defer cancelA()
	signInChrome(t, ana, base, anaB.cookie(auth.SessionCookie))
	if err := runSteps(ana, stepViewport(1400, 1000), stepNavigate(base+"/game/"+room)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ana, "the seat code", `document.getElementById("seat-code") !== null && document.getElementById("copy-seat-code") !== null`, 20*time.Second)
	if got := evalString(t, ana, `document.getElementById("seat-code").value`); got != seatCode {
		t.Errorf("the creator's seat code = %q, want %q", got, seatCode)
	}

	gus, cancelG := newChromedpContext(t, 90*time.Second)
	defer cancelG()
	if err := runSteps(gus, stepViewport(1400, 1000), stepNavigate(base+"/game/"+room)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, gus, "the field for the code", `document.getElementById("lobby-seat-code") !== null`, 20*time.Second)
	if evalBool(t, gus, `document.getElementById("seat-code") !== null`) {
		t.Error("a guest is shown the seat code")
	}
	wrong := "000000"
	if seatCode == wrong {
		wrong = "111111"
	}
	if err := runSteps(gus, stepSetValue("#lobby-name", "Gus"), stepSetValue("#lobby-seat-code", wrong), stepClick("#lobby-take")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, gus, "the wrong code refused", `[...document.querySelectorAll(".toast")].some(e => /seat code/.test(e.textContent))`, 10*time.Second)
	if evalBool(t, gus, `document.querySelector("#lobby-seats .lobby-seat.mine") !== null`) {
		t.Error("a wrong code took a seat")
	}
	if err := runSteps(gus, stepSetValue("#lobby-seat-code", seatCode), stepClick("#lobby-take")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, gus, "Gus in the lobby", `document.querySelector("#lobby-seats .lobby-seat.mine") !== null`, 20*time.Second)

	// A table of two has no lobby: the gate asks for the code.
	room2, seatCode2 := inviteOnly(t, anaB, "tic-tac-toe", nil)
	cy, cancelC := newChromedpContext(t, 90*time.Second)
	defer cancelC()
	if err := runSteps(cy, stepViewport(1400, 1000), stepNavigate(base+"/game/"+room2)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, cy, "the gate's field for the code", `document.getElementById("gate-seat-code") !== null`, 20*time.Second)
	if err := runSteps(cy, stepEval(`document.getElementById("gate-name").value = ""`), stepSendKeys("#gate-name", "Cy"), stepSendKeys("#gate-seat-code", seatCode2), stepClick("#gate-join")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, cy, "Cy seated", `!document.getElementById("identity-gate") && [...document.querySelectorAll(".seat-strip .name")].some(e => e.textContent.indexOf("Cy") >= 0)`, 15*time.Second)
}
