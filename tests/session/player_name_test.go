// Tests of the rule for a player's name where it enters the session layer: creating, joining and speaking.

package session_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/noderunner/bingle/internal/session"
)

func TestPlayerName_RefusedWhereItEnters(t *testing.T) {
	mgr := newJoinTestManager(t)
	ctx := context.Background()
	created, err := mgr.CreateGame(ctx, joinFixtureGameDefID, "Host")
	if err != nil {
		t.Fatal(err)
	}
	bad := map[string]error{
		strings.Repeat("n", 41): session.ErrNameTooLong,
		strings.Repeat("é", 41): session.ErrNameTooLong,
		"bad\x07name":           session.ErrNameControl,
	}
	for name, want := range bad {
		if _, err := mgr.CreateGame(ctx, joinFixtureGameDefID, name); !errors.Is(err, want) {
			t.Errorf("create as %q: %v, want %v", name, err, want)
		}
		if _, err := mgr.JoinGame(ctx, created.RoomCode, name, session.RolePlayer); !errors.Is(err, want) {
			t.Errorf("join as %q: %v, want %v", name, err, want)
		}
		if _, err := mgr.SendChat(ctx, created.RoomCode, name, "hello"); !errors.Is(err, want) {
			t.Errorf("chat as %q: %v, want %v", name, err, want)
		}
	}
	if _, err := mgr.JoinGame(ctx, created.RoomCode, strings.Repeat("é", 40), session.RolePlayer); err != nil {
		t.Errorf("join as 40 multi-byte characters: %v", err)
	}
}
