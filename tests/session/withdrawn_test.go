// Tests of a game withdrawn from new games (ADR 0177): what was made of it before
// plays on, and nothing new can be made.

package session_test

import (
	"context"
	"errors"
	"testing"

	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/store"
)

func TestWithdrawn_WhatWasAlreadyMadePlaysOn(t *testing.T) {
	w := newRatedWorld(t)
	org, ana, bea := w.account("org"), w.account("ana"), w.account("bea")
	players := handles(ana, bea)

	// Before the game is withdrawn: a rated game under way, a lobby, a draft
	// tournament and an open one.
	opts := ratedOpts(ana)
	opts.GameDefID, opts.Options = "hex-9", map[string]any{"pie-rule": false}
	underWay, err := w.m.CreateGameWithOptions(ana.ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.m.JoinGame(bea.ctx, underWay.RoomCode, bea.handle, session.RolePlayer); err != nil {
		t.Fatal(err)
	}
	lobby, err := w.m.CreateGameWithOptions(ana.ctx, session.CreateOptions{GameDefID: "hex-9", CreatorName: ana.handle, Lobby: true})
	if err != nil {
		t.Fatal(err)
	}
	settings := tournamentSettings("round_robin")
	settings.GameDefID = "hex-9"
	draft, err := w.m.CreateTournament(org.ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	open := w.openTournament(settings, org, ana, bea)
	other, err := w.m.CreateTournament(org.ctx, tournamentSettings("swiss"))
	if err != nil {
		t.Fatal(err)
	}

	w.cat.Withdraw("hex-9")

	if !w.cat.Withdrawn("hex-9") || !w.cat.Withdrawn("hex-9~nopie") || w.cat.Withdrawn("hex-11") {
		t.Error("hex-9 and what is derived from it should be withdrawn, and hex-11 not")
	}
	if _, retired := w.cat.Retired("hex-9"); retired {
		t.Error("a withdrawn game is not retired")
	}

	// Nothing new.
	for what, o := range map[string]session.CreateOptions{
		"a game":              {GameDefID: "hex-9", CreatorName: ana.handle},
		"a lobby":             {GameDefID: "hex-9", CreatorName: ana.handle, Lobby: true},
		"a game with options": {GameDefID: "hex-9", CreatorName: ana.handle, Options: map[string]any{"pie-rule": false}},
		"a derived game":      {GameDefID: "hex-9~nopie", CreatorName: ana.handle},
	} {
		if _, err := w.m.CreateGameWithOptions(ana.ctx, o); !errors.Is(err, session.ErrGameWithdrawn) {
			t.Errorf("%s: %v, want it refused as withdrawn", what, err)
		}
	}
	if _, err := w.m.StartBotMatch(ana.ctx, session.BotMatchOptions{GameDefID: "hex-9", BotA: "random", BotB: "random"}); !errors.Is(err, session.ErrGameWithdrawn) {
		t.Errorf("a bot match: %v", err)
	}
	if _, err := w.m.CreateTournament(org.ctx, settings); !errors.Is(err, session.ErrGameWithdrawn) {
		t.Errorf("a new tournament: %v", err)
	}
	if _, err := w.m.UpdateTournament(org.ctx, other.ID, settings); !errors.Is(err, session.ErrGameWithdrawn) {
		t.Errorf("changing a draft to it: %v", err)
	}

	// A draft made of it before can still be changed, and moved to another game.
	settings.Name = "The old cup"
	if got, err := w.m.UpdateTournament(org.ctx, draft.ID, settings); err != nil || got.Name != "The old cup" {
		t.Errorf("changing an earlier draft of it: %+v, %v", got, err)
	}

	// The game under way is played, ends and is rated.
	for _, mv := range []struct {
		p player
		n string
	}{{ana, "e5"}, {bea, "d4"}} {
		if _, err := w.m.PlayNotation(mv.p.ctx, underWay.RoomCode, mv.p.handle, mv.n); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.m.Resign(bea.ctx, underWay.RoomCode, bea.handle); err != nil {
		t.Fatal(err)
	}
	w.m.RecordResults(context.Background())
	if r, ok, err := w.st.RatingOf(context.Background(), ana.id, "hex-11"); err != nil || !ok || r.Games != 1 {
		t.Errorf("the family's rating after it: %+v, %v, %v", r, ok, err)
	}

	// The lobby fills and starts.
	if _, err := w.m.JoinGame(bea.ctx, lobby.RoomCode, bea.handle, session.RolePlayer); err != nil {
		t.Fatal(err)
	}
	if _, err := w.m.StartGame(ana.ctx, lobby.RoomCode, ana.handle); err != nil {
		t.Fatalf("starting the lobby: %v", err)
	}
	if _, err := w.m.PlayNotation(ana.ctx, lobby.RoomCode, ana.handle, "e5"); err != nil {
		t.Errorf("playing in it: %v", err)
	}

	// The open tournament starts, makes its game and finishes.
	if _, err := w.m.StartTournament(org.ctx, open); err != nil {
		t.Fatalf("starting the tournament: %v", err)
	}
	games := openGames(w.detail(org.ctx, open))
	if len(games) != 1 {
		t.Fatalf("the tournament's games: %+v", games)
	}
	w.finishGame(games[0], players, false)
	if d := w.detail(org.ctx, open); d.Status != store.TournamentFinished {
		t.Errorf("the tournament is %q, want finished", d.Status)
	}
}
