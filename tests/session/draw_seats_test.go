// A draw is agreed between two players: at a larger table one player's yes would
// end the game for everybody (#534).

package session_test

import (
	"context"
	"errors"
	"testing"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/games/tak"
	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/tests/testdata/tricks"
	"github.com/noderunner/bingle/tests/testdb"
)

func drawWorld(t *testing.T) (*session.Manager, *store.Store) {
	t.Helper()
	st, err := store.Open(testdb.Path(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cat := catalog.NewCatalog()
	for _, mod := range []catalog.Module{tricks.Module(), tak.Module()} {
		if err := cat.RegisterModule(mod); err != nil {
			t.Fatal(err)
		}
	}
	return session.NewManager(st, cat), st
}

func TestDraw_NotAtATableOfThree(t *testing.T) {
	m, st := drawWorld(t)
	ctx := context.Background()
	room := table(t, m, session.CreateOptions{}, "Ann", "Ben", "Cal")
	if _, err := m.Draw(ctx, room, "Ann", "offer"); !errors.Is(err, session.ErrDrawNotAllowed) {
		t.Fatalf("an offer at three seats: %v", err)
	}
	// An offer stored before this rule cannot be accepted, and can still be cleared.
	game, err := st.GetGame(ctx, room)
	if err != nil {
		t.Fatal(err)
	}
	seat := 1
	if err := st.SetDrawOffer(ctx, game.ID, &seat); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Draw(ctx, room, "Ben", "accept"); !errors.Is(err, session.ErrDrawNotAllowed) {
		t.Fatalf("accepting at three seats: %v", err)
	}
	if s := stateOf(t, m, room); s.Status != "active" {
		t.Fatalf("one player's yes ended the game: %s", s.Status)
	}
	s, err := m.Draw(ctx, room, "Cal", "decline")
	if err != nil || s.DrawOfferSeat != nil || s.Status != "active" {
		t.Errorf("declining the old offer: %v, %+v", err, s.DrawOfferSeat)
	}
}

func TestDraw_StillAtTwoSeats(t *testing.T) {
	m, _ := drawWorld(t)
	ctx := context.Background()
	room := table(t, m, session.CreateOptions{GameDefID: "tak-5x5"}, "Ann", "Ben")
	if s, err := m.Draw(ctx, room, "Ann", "offer"); err != nil || s.DrawOfferSeat == nil {
		t.Fatalf("an offer: %v", err)
	}
	s, err := m.Draw(ctx, room, "Ben", "accept")
	if err != nil || s.Status != "finished" || s.EndReason != "agreement" || s.WinnerSeat != nil {
		t.Errorf("accepting: %v, %s %s", err, s.Status, s.EndReason)
	}
}
