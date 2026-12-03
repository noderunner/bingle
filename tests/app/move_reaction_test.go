package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/noderunner/bingle/internal/app"
)

type reactionRow struct {
	Seq      int  `json:"seq"`
	Seat     int  `json:"seat"`
	Auto     bool `json:"auto"`
	Reaction bool `json:"reaction"`
}

type reactionMove struct {
	reactionRow
	Selections []reactionRow `json:"selections"`
}

// rows are the stored selections of the moves listing, each with its own seq.
func reactionRows(moves []reactionMove) []reactionRow {
	var out []reactionRow
	for _, m := range moves {
		if len(m.Selections) > 0 {
			out = append(out, m.Selections...)
		} else {
			out = append(out, m.reactionRow)
		}
	}
	return out
}

// playImpulse plays one whole impulse for seat 1 ("Alice"): the first option at each step, or
// the option called prefer when there is one.
func playImpulse(t *testing.T, base, room, prefer string) {
	t.Helper()
	var made []string
	for {
		var v struct {
			Complete bool `json:"complete"`
			Options  []struct {
				Notation string `json:"notation"`
			} `json:"options"`
		}
		if code := doJSON(t, "GET", fmt.Sprintf("%s/api/games/%s/selections?made=%s&player_name=Alice", base, room, strings.Join(made, "%3B%20")), nil, &v); code != 200 {
			t.Fatalf("selections: %d", code)
		}
		if v.Complete || len(v.Options) == 0 {
			break
		}
		pick := v.Options[0].Notation
		for _, o := range v.Options {
			if o.Notation == prefer {
				pick = prefer
			}
		}
		made = append(made, pick)
	}
	if code := doJSON(t, "POST", base+"/api/games/"+room+"/moves", map[string]any{"player_name": "Alice", "notation": strings.Join(made, "; ")}, nil); code != 200 {
		t.Fatalf("move %q: %d", strings.Join(made, "; "), code)
	}
}

// moveSeq is the number of moves played.
func moveSeq(t *testing.T, base, room string) int {
	t.Helper()
	var st struct {
		Seq int `json:"move_seq"`
	}
	doJSON(t, "GET", base+"/api/games/"+room+"/state", nil, &st)
	return st.Seq
}

// waitAlice waits until a move after `after` leaves Alice to decide, and says whether she is asked
// a reaction.
func waitAlice(t *testing.T, base, room string, after int) (asked bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		var st struct {
			Impulse *int   `json:"impulse_seat"`
			Seq     int    `json:"move_seq"`
			Status  string `json:"status"`
		}
		doJSON(t, "GET", base+"/api/games/"+room+"/state", nil, &st)
		if st.Status != "active" {
			t.Fatal("the game ended")
		}
		if st.Seq > after && st.Impulse != nil && *st.Impulse == 1 {
			var r struct {
				Pending *struct{} `json:"pending"`
			}
			doJSON(t, "GET", base+"/api/games/"+room+"/reactions?player_name=Alice", nil, &r)
			return r.Pending != nil
		}
	}
	t.Fatal("Alice's turn did not come")
	return false
}

// A move says whether it answered a reaction of its seat, and the live event and the
// listing say the same: a reaction the server declined for Alice, one she answered, and her
// turns that are neither. A game whose rules the server no longer has answers from `auto` alone.
func TestMoveReaction_LiveAndListedAgree(t *testing.T) {
	cfg := newTestConfig(t)
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	registerFixtures(t, a)
	srv := httptest.NewServer(a.Router())
	base := srv.URL

	var created createGameResponse
	if code := doJSON(t, "POST", base+"/api/games", map[string]any{"game_def_id": "test-council", "player_name": "Alice", "opponent": "random"}, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	room := created.RoomCode

	// The live events, as a page gets them.
	conn, err := dialWS(t, base, wsPath(room, "Spectator", true, "spectator", true))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.CloseNow() }()
	var live []reactionRow
	var liveMu sync.Mutex
	liveDone := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	joined := make(chan struct{})
	go func() {
		defer close(liveDone)
		once := false
		for {
			_, b, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var ev struct {
				Type string      `json:"type"`
				Data reactionRow `json:"data"`
			}
			if json.Unmarshal(b, &ev) != nil {
				continue
			}
			if ev.Type == "joined" && !once {
				once = true
				close(joined)
			}
			if ev.Type == "move" {
				liveMu.Lock()
				live = append(live, ev.Data)
				liveMu.Unlock()
			}
		}
	}()
	<-joined

	if code := doJSON(t, "PUT", base+"/api/games/"+room+"/reactions", map[string]any{"player_name": "Alice", "ask_all": false, "targeted": false}, nil); code != 200 {
		t.Fatalf("reactions: %d", code)
	}
	// Alice moves; the others follow, and the server declines her reactions for her.
	playImpulse(t, base, room, "")
	waitAlice(t, base, room, 0)
	// Then she asks to be asked, and answers each question by declining, and plays her turns.
	if code := doJSON(t, "PUT", base+"/api/games/"+room+"/reactions", map[string]any{"player_name": "Alice", "ask_all": true}, nil); code != 200 {
		t.Fatalf("reactions: %d", code)
	}
	for i := 0; i < 6; i++ {
		after := moveSeq(t, base, room)
		if asked := waitAlice(t, base, room, after-1); asked {
			playImpulse(t, base, room, "decline")
		} else {
			playImpulse(t, base, room, "")
		}
	}
	time.Sleep(300 * time.Millisecond) // the last events

	var moves []reactionMove
	doJSON(t, "GET", base+"/api/games/"+room+"/moves", nil, &moves)
	rows := reactionRows(moves)
	var autos, answered, turns int
	liveMu.Lock()
	if len(live) != len(rows) {
		t.Fatalf("%d live events, %d moves listed", len(live), len(rows))
	}
	liveMu.Unlock()
	for i, r := range rows {
		if got := live[i]; got.Reaction != r.Reaction || got.Seat != r.Seat {
			t.Errorf("move %d: live says seat %d reaction=%v, the listing seat %d %v", i+1, got.Seat, got.Reaction, r.Seat, r.Reaction)
		}
		switch {
		case r.Auto && !r.Reaction:
			t.Errorf("move %d was declined for Alice and is not a reaction", r.Seq)
		case r.Auto:
			autos++
		case r.Seat == 1 && r.Reaction:
			answered++
		case r.Seat == 1:
			turns++
		}
	}
	if autos == 0 || answered == 0 || turns == 0 {
		t.Fatalf("declined %d, answered %d, turns %d: want some of each (%+v)", autos, answered, turns, rows)
	}
	cancel()
	<-liveDone
	_ = conn.Close(websocket.StatusNormalClosure, "")

	// The same database read by a server with the rules, which has not seen the game's moves
	// played: every row is worked out from the position before it, and comes out as it did live.
	srv.Close()
	_ = a.Close()
	c, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	registerFixtures(t, c)
	srvC := httptest.NewServer(c.Router())
	var cold []reactionMove
	if code := doJSON(t, "GET", srvC.URL+"/api/games/"+room+"/moves", nil, &cold); code != 200 {
		t.Fatalf("the moves of a cold server: %d", code)
	}
	for i, r := range reactionRows(cold) {
		if r.Reaction != rows[i].Reaction {
			t.Errorf("move %d: a cold listing says reaction=%v, the first said %v", i+1, r.Reaction, rows[i].Reaction)
		}
	}
	srvC.Close()
	_ = c.Close()

	// The same database read by a server without the game's rules: what is known is `auto`.
	b, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	srv2 := httptest.NewServer(b.Router())
	defer srv2.Close()
	var again []reactionMove
	if code := doJSON(t, "GET", srv2.URL+"/api/games/"+room+"/moves", nil, &again); code != 200 {
		t.Fatalf("the moves without the rules: %d", code)
	}
	for _, r := range reactionRows(again) {
		if r.Reaction != r.Auto {
			t.Errorf("move %d, without the rules: reaction=%v auto=%v", r.Seq, r.Reaction, r.Auto)
		}
	}
	if len(reactionRows(again)) != len(rows) {
		t.Errorf("%d moves without the rules, %d with", len(reactionRows(again)), len(rows))
	}
}
