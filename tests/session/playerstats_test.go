// Tests of a player's statistics (ADR 0188): which finished games count, what a
// report says to whom, and that it outlives the games it was added up from.

package session_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/tests/testdata/council"
)

// councilWorld is a rated world with the Council fixture in its catalog, whose
// study reports on players.
func councilWorld(t *testing.T) *ratedWorld {
	w := newRatedWorld(t)
	if err := w.cat.RegisterModule(council.Module()); err != nil {
		t.Fatal(err)
	}
	return w
}

// table makes a game of Council with by in seat 1, who claims North; the others
// are people who join in turn, or bots for the seats left.
func (w *ratedWorld) table(opts session.CreateOptions, by player, others ...player) string {
	w.t.Helper()
	opts.CreatorName, opts.Seat = by.handle, 1
	if opts.GameDefID == "" {
		opts.GameDefID = council.ID
	}
	created, err := w.m.CreateGameWithOptions(by.ctx, opts)
	if err != nil {
		w.t.Fatal(err)
	}
	for i, p := range others {
		if _, err := w.m.JoinGameAt(p.ctx, created.RoomCode, p.handle, session.RolePlayer, i+2, created.SeatCode); err != nil {
			w.t.Fatal(err)
		}
	}
	w.claim(created.RoomCode, by, "north")
	return created.RoomCode
}

func (w *ratedWorld) claim(room string, p player, area string) {
	w.t.Helper()
	if _, err := w.m.Play(p.ctx, room, p.handle, state.Selection{Action: "claim", To: board.PositionID(area)}); err != nil {
		w.t.Fatal(err)
	}
}

// over ends a game with seat as its winner and has it read.
func (w *ratedWorld) over(room string, seat int) {
	w.t.Helper()
	w.finish(room, seat)
	w.m.RecordSummaries(context.Background())
}

func (w *ratedWorld) report(reader player, handle string, q session.PlayerStatsQuery) (session.PlayerStats, council.PlayerReport) {
	w.t.Helper()
	if q.GameDefID == "" {
		q.GameDefID = council.ID
	}
	got, err := w.m.PlayerStats(reader.ctx, handle, q)
	if err != nil {
		w.t.Fatal(err)
	}
	var r council.PlayerReport
	if got.Report.Stats != nil {
		if err := json.Unmarshal(got.Report.Stats, &r); err != nil {
			w.t.Fatal(err)
		}
	}
	return got, r
}

var threeBots = map[int]string{2: "random", 3: "random", 4: "random"}

// A report adds up the finished games of every table of the family, narrowed by
// faction and by who was at the other seats; the factions listed are of all of them.
func TestPlayerStats_AddUpTheFamilysFinishedGames(t *testing.T) {
	w := councilWorld(t)
	ana, ben, cy, dee := w.account("ana"), w.account("ben"), w.account("cy"), w.account("dee")
	owl, err := w.cat.Derive(council.ID, map[string]any{"houses": []any{"owl", "stag", "wolf", "ram"}})
	if err != nil {
		t.Fatal(err)
	}
	w.over(w.table(session.CreateOptions{SeatBots: threeBots}, ana), 1)
	w.over(w.table(session.CreateOptions{}, ana, ben, cy, dee), 2)
	w.over(w.table(session.CreateOptions{GameDefID: owl}, ana, ben, cy, dee), 1)
	w.table(session.CreateOptions{}, ana, ben, cy, dee) // still being played

	got, r := w.report(ana, "ana", session.PlayerStatsQuery{})
	all := got.Report.Results
	if all.Games != 3 || all.Won != 2 || r.Claims != 3 {
		t.Errorf("all her games: %+v %+v", all, r)
	}
	tallies := func(what string, got []session.StatsTally, want ...session.StatsTally) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
	}
	tallies("her favorites", all.Favorites, session.StatsTally{Key: "crow", Games: 2, Won: 1}, session.StatsTally{Key: "owl", Games: 1, Won: 1})
	tallies("by faction", all.Factions, all.Favorites...)
	tallies("by players", all.Players, session.StatsTally{Key: "4", Games: 3, Won: 2})
	tallies("how they ended", all.Endings, session.StatsTally{Key: "test", Games: 3, Won: 2})
	// A bot is called what the interface calls it, once a game; people are counted together and not named.
	tallies("by opponent", all.Opponents, session.StatsTally{Key: "", Games: 2, Won: 1}, session.StatsTally{Key: "Random", Games: 1, Won: 1})
	if all.Streak != 1 || all.LongestStreak != 1 {
		t.Errorf("her streaks: %+v", all)
	}
	if want := []session.PlayerStatsGame{{Family: council.ID, GameDefID: council.ID, Name: "Council", Games: 3}}; !slices.Equal(got.Games, want) {
		t.Errorf("the games she has statistics in: %+v", got.Games)
	}

	got, r = w.report(ana, "ana", session.PlayerStatsQuery{Opponents: session.OpponentsBots})
	if got.Report.Results.Games != 1 || r.Claims != 1 || !slices.Equal(got.Report.Factions, []string{"crow", "owl"}) {
		t.Errorf("against bots: %+v %+v", got.Report, r)
	}
	got, r = w.report(ana, "ana", session.PlayerStatsQuery{Opponents: session.OpponentsPeople, Faction: "owl"})
	if got.Report.Results.Games != 1 || r.Claims != 1 {
		t.Errorf("as the Owl against people: %+v %+v", got.Report, r)
	}
	tallies("her favorites against people", got.Report.Results.Favorites, session.StatsTally{Key: "crow", Games: 1}, session.StatsTally{Key: "owl", Games: 1, Won: 1})
	got, _ = w.report(ana, "ana", session.PlayerStatsQuery{Opponents: session.OpponentsBots, Faction: "owl"})
	if got.Report.Results.Games != 0 || got.Report.Stats != nil {
		t.Errorf("as the Owl against bots: %+v", got.Report)
	}
	if _, err := w.m.PlayerStats(ana.ctx, "ana", session.PlayerStatsQuery{GameDefID: council.ID, Opponents: "ben"}); !errors.Is(err, session.ErrStatsFilter) {
		t.Errorf("narrowed to a player: %v", err)
	}
	if _, err := w.m.PlayerStats(ana.ctx, "ana", session.PlayerStatsQuery{GameDefID: "yavalath"}); !errors.Is(err, session.ErrNoPlayerStats) {
		t.Errorf("a game with no statistics: %v", err)
	}
}

// Anybody may read a report, and only its own player is told where the games
// are; nobody is told who the others were.
func TestPlayerStats_OnlyTheirPlayerIsToldTheRooms(t *testing.T) {
	w := councilWorld(t)
	ana, ben, cy, dee := w.account("ana"), w.account("ben"), w.account("cy"), w.account("dee")
	room := w.table(session.CreateOptions{InviteOnly: true}, ana, ben, cy, dee)
	w.over(room, 1)

	if _, r := w.report(ana, "ana", session.PlayerStatsQuery{}); r.Most.Room != room {
		t.Errorf("her own report leads to %q, want %s", r.Most.Room, room)
	}
	guest := player{ctx: auth.WithPrincipal(context.Background(), auth.Principal{ID: "p-guest", Kind: store.KindGuest})}
	for who, p := range map[string]player{"another player": ben, "a guest": guest, "nobody": {ctx: context.Background()}} {
		got, r := w.report(p, "ANA", session.PlayerStatsQuery{})
		if r.Claims != 1 || r.Most.Claims != 1 {
			t.Errorf("%s reads %+v", who, r)
		}
		raw, _ := json.Marshal(got)
		for _, private := range []string{room, "ben", "cy", "dee", "p-ana"} {
			if strings.Contains(string(raw), private) {
				t.Errorf("%s is told %q: %s", who, private, raw)
			}
		}
	}
	for _, handle := range []string{"nobody", "p-ana"} {
		if _, err := w.m.PlayerStats(ana.ctx, handle, session.PlayerStatsQuery{}); !errors.Is(err, session.ErrNoAccount) {
			t.Errorf("%q: %v", handle, err)
		}
	}
}

// A seat counts for an account that held it alone to the end and played it.
func TestPlayerStats_WhichSeatsCount(t *testing.T) {
	w := councilWorld(t)
	ctx := context.Background()
	ana, ben, cy, dee := w.account("ana"), w.account("ben"), w.account("cy"), w.account("dee")
	games := func(p player) int {
		got, _ := w.report(p, p.handle, session.PlayerStatsQuery{})
		return got.Report.Results.Games
	}

	// Only Ana moved before it ended.
	w.over(w.table(session.CreateOptions{}, ana, ben, cy, dee), 1)
	if games(ana) != 1 || games(ben) != 0 {
		t.Errorf("one move: ana %d, ben %d", games(ana), games(ben))
	}
	// A table one person played several seats of is nobody's.
	room := w.table(session.CreateOptions{Also: []int{2}, SeatBots: map[int]string{3: "random", 4: "random"}}, ana)
	w.over(room, 1)
	if games(ana) != 1 {
		t.Errorf("against herself: %d", games(ana))
	}
	// A bot took Ana's seat over.
	room = w.table(session.CreateOptions{}, ana, ben, cy, dee)
	w.claim(room, ben, "east")
	g, _ := w.st.GetGame(ctx, room)
	if err := w.st.ReplaceSeats(ctx, g.ID, []store.SeatTakeover{{Bot: "random", BotName: "Random", Replaced: store.SeatReplacement{Seat: 1, Name: "ana", Reason: "left"}}}, "", false); err != nil {
		t.Fatal(err)
	}
	w.over(room, 1)
	if games(ana) != 1 || games(ben) != 1 {
		t.Errorf("a seat a bot took over: ana %d, ben %d", games(ana), games(ben))
	}
	// Neither does a game that was called off.
	for _, reason := range []string{store.EndReasonRetired, store.EndReasonAbandoned, store.EndReasonNoShows} {
		room = w.table(session.CreateOptions{}, ana, ben, cy, dee)
		g, _ = w.st.GetGame(ctx, room)
		if err := w.st.FinishGame(ctx, g.ID, nil, reason); err != nil {
			t.Fatal(err)
		}
		w.m.RecordSummaries(ctx)
		if games(ana) != 1 {
			t.Errorf("%s counted", reason)
		}
	}
	// A game that ended by a resignation does.
	room = w.table(session.CreateOptions{}, ana, ben, cy, dee)
	w.claim(room, ben, "east")
	g, _ = w.st.GetGame(ctx, room)
	third := 3
	if err := w.st.FinishGame(ctx, g.ID, &third, "resignation"); err != nil {
		t.Fatal(err)
	}
	w.m.RecordSummaries(ctx)
	if games(ana) != 2 || games(ben) != 2 {
		t.Errorf("a resigned game: ana %d, ben %d", games(ana), games(ben))
	}
}

// Retention leaves a finished game until it was read, and the report is the same
// without it; it goes when the account's statistics are deleted.
func TestPlayerStats_OutliveTheirGames(t *testing.T) {
	w := councilWorld(t)
	ctx := context.Background()
	ana, ben, cy, dee := w.account("ana"), w.account("ben"), w.account("cy"), w.account("dee")
	room := w.table(session.CreateOptions{}, ana, ben, cy, dee)
	w.finish(room, 1)
	later := time.Now().Add(time.Hour)
	if n, err := w.st.DeleteInactiveGames(ctx, later); err != nil || n != 0 {
		t.Fatalf("a game not read yet: %d deleted, %v", n, err)
	}
	w.m.RecordSummaries(ctx)
	before, _ := w.report(ben, "ana", session.PlayerStatsQuery{})
	if n, err := w.st.DeleteInactiveGames(ctx, later); err != nil || n != 1 {
		t.Fatalf("once read: %d deleted, %v", n, err)
	}
	after, _ := w.report(ben, "ana", session.PlayerStatsQuery{})
	if string(before.Report.Stats) != string(after.Report.Stats) || after.Report.Results.Games != 1 {
		t.Errorf("the report was %s and is %s", before.Report.Stats, after.Report.Stats)
	}
	if _, r := w.report(ana, "ana", session.PlayerStatsQuery{}); r.Most.Room != "" {
		t.Errorf("a game that is gone is linked to: %s", r.Most.Room)
	}
	if err := w.m.DeletePlayerStatsOf(ctx, ana.id); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.report(ana, "ana", session.PlayerStatsQuery{}); got.Report.Results.Games != 0 || got.Report.Stats != nil || len(got.Games) != 0 {
		t.Errorf("deleted, and still %+v", got)
	}
}

// A guest's finished games are read again once they are an account's.
func TestPlayerStats_AGuestsGamesCountOnceTheyJoin(t *testing.T) {
	w := councilWorld(t)
	ctx := context.Background()
	ana, ben, cy := w.account("ana"), w.account("ben"), w.account("cy")
	if err := w.st.CreateGuest(ctx, "p-guest", "hash"); err != nil {
		t.Fatal(err)
	}
	guest := player{ctx: auth.WithPrincipal(ctx, auth.Principal{ID: "p-guest", Kind: store.KindGuest}), handle: "Visitor"}
	w.over(w.table(session.CreateOptions{}, guest, ana, ben, cy), 1)
	id, err := w.st.CreateAccount(ctx, store.NewAccount{Handle: "gia", DisplayName: "gia", Email: "gia@example.test", PrincipalID: "p-guest", Verified: true})
	if err != nil {
		t.Fatal(err)
	}
	w.m.RecordSummaries(ctx)
	if got, _ := w.report(ana, "gia", session.PlayerStatsQuery{}); got.Report.Results.Games != 1 {
		t.Errorf("account %d has %d games", id, got.Report.Results.Games)
	}
}

// A game that cannot be read is set aside, so that it is not read again every
// minute and retention may have it; the others are read all the same. It is
// looked at again when a server starts.
func TestPlayerStats_AGameThatCannotBeRead(t *testing.T) {
	w := councilWorld(t)
	ctx := context.Background()
	ana, ben, cy, dee := w.account("ana"), w.account("ben"), w.account("cy"), w.account("dee")
	broken, sound := w.table(session.CreateOptions{}, ana, ben, cy, dee), w.table(session.CreateOptions{}, ana, ben, cy, dee)
	w.finish(broken, 1)
	w.finish(sound, 1)
	g, _ := w.st.GetGame(ctx, broken)
	moves, _ := w.st.ListMoves(ctx, g.ID, 0)
	raw, err := sql.Open("sqlite", w.path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	whole := moves[0].ResultingState
	set := func(doc string) {
		if _, err := raw.Exec(`UPDATE moves SET resulting_state = ? WHERE id = ?`, doc, moves[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	set("{")
	w.m.RecordSummaries(ctx)
	if got, _ := w.report(ana, "ana", session.PlayerStatsQuery{}); got.Report.Results.Games != 1 {
		t.Errorf("%d games, want the sound one", got.Report.Results.Games)
	}
	if left, _ := w.st.GamesToSummarize(ctx, 0, 10); len(left) != 0 {
		t.Errorf("still to read: %v", left)
	}
	set(whole)
	start, stop := context.WithCancel(ctx)
	defer stop()
	go w.m.RunSummaries(start)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if got, _ := w.report(ana, "ana", session.PlayerStatsQuery{}); got.Report.Results.Games == 2 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the game put right was not read at the start")
		}
	}
}
