// Tests of an impulse sent whole (ADR 0114): its selections are recorded together or not at all, nobody
// reads a part of them, and the record is the one they leave when each is sent on its own.

package session_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/games/dicechess"
	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/tests/testdb"
)

// moveEvents are the move events waiting in events, as a client gets them.
func moveEvents(t *testing.T, events <-chan session.Event) []string {
	t.Helper()
	var out []string
	for len(events) > 0 {
		ev := <-events
		if ev.Type != "move" {
			continue
		}
		b, err := json.Marshal(ev.Data)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(b))
	}
	return out
}

// A database that refuses the second selection leaves nothing of the first, tells nobody of it, and the
// same impulse can be sent again.
func TestWholeImpulse_AFailedWriteLeavesNoneOfIt(t *testing.T) {
	path := testdb.Path(t)
	m := undoManagerAt(t, path)
	ctx := context.Background()
	room := twoPlayers(t, m, session.CreateOptions{GameDefID: "blooms"})
	playMove(t, m, room, "Alice", "red@e5")

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`CREATE TRIGGER refuse BEFORE INSERT ON moves WHEN NEW.seq = 3 BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	events, stop := m.Subscribe(room)
	defer stop()
	if _, err := m.PlayNotation(ctx, room, "Bob", "blue@d4; black@f6"); err == nil {
		t.Fatal("the impulse was accepted with a selection of it refused by the database")
	}
	if rows, played := plies(t, m, room); !samePlies(rows, []int{1}) || played != 1 {
		t.Errorf("after the failure: plies %v, played %d; want [1], 1", rows, played)
	}
	if got := moveEvents(t, events); len(got) != 0 {
		t.Errorf("the room was told of %v", got)
	}

	if _, err := db.Exec(`DROP TRIGGER refuse`); err != nil {
		t.Fatal(err)
	}
	playMove(t, m, room, "Bob", "blue@d4; black@f6")
	if rows, played := plies(t, m, room); !samePlies(rows, []int{1, 2, 2}) || played != 2 {
		t.Errorf("sent again: plies %v, played %d; want [1 2 2], 2", rows, played)
	}
	if got := moveEvents(t, events); len(got) != 2 {
		t.Errorf("%d move events, want one for each selection", len(got))
	}
}

// Whoever reads the moves while an impulse is recorded sees all of it or none.
func TestWholeImpulse_NobodyReadsAPartOfIt(t *testing.T) {
	m := undoManager(t)
	ctx := context.Background()
	for range 10 {
		room := twoPlayers(t, m, session.CreateOptions{GameDefID: "blooms"})
		playMove(t, m, room, "Alice", "red@e5")
		sent := make(chan error, 1)
		go func() {
			_, err := m.PlayNotation(ctx, room, "Bob", "blue@d4; black@f6")
			sent <- err
		}()
		for done := false; !done; {
			select {
			case err := <-sent:
				if err != nil {
					t.Fatal(err)
				}
				done = true
			default:
			}
			moves, err := m.ListMoves(ctx, room, 1)
			if err != nil {
				t.Fatal(err)
			}
			if len(moves) == 1 {
				t.Fatalf("read %s alone, a part of the impulse", moves[0].Notation)
			}
		}
	}
}

// Sent whole or one selection at a time, an impulse leaves the same rows, tells the room the same and
// charges the clock the same.
func TestWholeImpulse_LeavesWhatItsSelectionsLeaveOneByOne(t *testing.T) {
	m := undoManager(t)
	clock := &fakeClock{now: time.Now()}
	m.SetClock(clock.Now)
	ctx := context.Background()

	type left struct {
		moves  []session.MoveRecord
		events []string
		clock  *session.ClockSnapshot
		state  string
		ply    int
	}
	rooms := []string{}
	for range 2 {
		rooms = append(rooms, twoPlayers(t, m, session.CreateOptions{GameDefID: "blooms", ClockSeconds: []int{300, 300}, ClockIncrementSeconds: 5}))
	}
	var got []left
	var channels []<-chan session.Event
	for _, room := range rooms {
		playMove(t, m, room, "Alice", "red@e5")
		events, stop := m.Subscribe(room)
		defer stop()
		channels = append(channels, events)
	}
	clock.Advance(7 * time.Second)
	playMove(t, m, rooms[0], "Bob", "blue@d4; black@f6")
	playMove(t, m, rooms[1], "Bob", "blue@d4")
	playMove(t, m, rooms[1], "Bob", "black@f6")
	for i, room := range rooms {
		moves, err := m.ListMoves(ctx, room, 0)
		if err != nil {
			t.Fatal(err)
		}
		for j := range moves {
			moves[j].CreatedAt = ""
		}
		snap, err := m.GetState(ctx, room, nil)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, left{moves, moveEvents(t, channels[i]), snap.Clock, snap.State, snap.Ply})
	}
	if len(got[0].moves) != 3 || len(got[0].events) != 2 {
		t.Fatalf("sent whole: %d rows and %d events, want 3 and 2", len(got[0].moves), len(got[0].events))
	}
	if !reflect.DeepEqual(got[0], got[1]) {
		t.Errorf("sent whole:\n%+v\none by one:\n%+v", got[0], got[1])
	}
	if l := clockLeft(t, session.StateSnapshot{Clock: got[0].clock}, 2); l != 298 {
		t.Errorf("Bob has %v seconds left, want 300 less the 7 taken and with the 5 gained once", l)
	}
}

// What a seat does straight after a roll is kept as part of it, every selection of an impulse sent whole
// too. White's first turn of Grand Dice Chess is four moves: the first is sent alone and marked by hand as
// having rolled, and the other three follow as one impulse.
func TestWholeImpulse_AllOfItIsLockedAfterARoll(t *testing.T) {
	path := testdb.Path(t)
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cat := catalog.NewCatalog()
	if err := cat.RegisterModule(dicechess.Module()); err != nil {
		t.Fatal(err)
	}
	m := session.NewManager(st, cat)
	ctx := context.Background()
	room := twoPlayers(t, m, session.CreateOptions{GameDefID: "grand-dice-chess"})
	// more is made with the first legal selection after it, and whether that ends the impulse.
	more := func(made string) (string, bool) {
		t.Helper()
		v, err := m.Selections(ctx, room, made, nil)
		if err != nil || len(v.Options) == 0 {
			t.Fatalf("after %q: %d options, %v", made, len(v.Options), err)
		}
		if made != "" {
			made += state.SelectionSeparator
		}
		made += v.Options[0].Notation
		if v, err = m.Selections(ctx, room, made, nil); err != nil {
			t.Fatal(err)
		}
		return made, v.Complete
	}
	first, _ := more("")
	playMove(t, m, room, "Alice", first)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`UPDATE moves SET locked = 1`); err != nil {
		t.Fatal(err)
	}

	rest := ""
	for whole := false; !whole; {
		rest, whole = more(rest)
	}
	playMove(t, m, room, "Alice", rest)
	var rows, locked int
	if err := db.QueryRow(`SELECT COUNT(*), SUM(locked) FROM moves`).Scan(&rows, &locked); err != nil {
		t.Fatal(err)
	}
	if rows != 4 || locked != 4 {
		t.Errorf("%q after a roll: %d of %d rows are locked, want 4 of 4", rest, locked, rows)
	}
}
