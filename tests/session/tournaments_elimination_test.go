// Tests of single elimination: who goes through, what decides a level match, and what
// a match nobody comes to leaves.

package session_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/store"
)

// knockout starts a correspondence knockout of these players.
func (w *ratedWorld) knockout(games int, players ...player) (int64, player) {
	w.t.Helper()
	org := w.account("org")
	s := tournamentSettings("elimination")
	s.GamesPerPairing = games
	id := w.openTournament(s, org, players...)
	if _, err := w.m.StartTournament(org.ctx, id); err != nil {
		w.t.Fatal(err)
	}
	return id, org
}

// list makes an account's rating one anybody may see.
func (w *ratedWorld) list(p player, rating float64, games, opponents int) {
	w.t.Helper()
	if _, err := w.st.DB().Exec(`INSERT INTO ratings (account_id, family, family_name, rating, deviation, volatility, games, opponents, last_game_at)
		VALUES (?, 'yavalath', 'Yavalath', ?, 80, 0.06, ?, ?, ?)`, p.id, rating, games, opponents, w.clock.Now().UTC().Format(time.RFC3339)); err != nil {
		w.t.Fatal(err)
	}
}

func seedsOf(d session.TournamentDetail) map[string]int {
	out := map[string]int{}
	for _, s := range d.Standings {
		out[s.Handle] = s.Seed
	}
	return out
}

func placesOf(d session.TournamentDetail) map[string]int {
	out := map[string]int{}
	for _, s := range d.Standings {
		out[s.Handle] = s.Place
	}
	return out
}

func TestElimination_Settings(t *testing.T) {
	w := newRatedWorld(t)
	org := w.account("org")
	s := tournamentSettings("elimination")
	s.Rounds = 3
	if _, err := w.m.CreateTournament(org.ctx, s); !errors.Is(err, session.ErrInvalidTournament) {
		t.Errorf("rounds of its own: %v", err)
	}
	s.Rounds = 0
	if _, err := w.m.CreateTournament(org.ctx, s); err != nil {
		t.Error(err)
	}
}

func TestElimination_PlaysToItsEnd(t *testing.T) {
	w := newRatedWorld(t)
	ana, bea, cyd, dia, eve := w.account("ana"), w.account("bea"), w.account("cyd"), w.account("dia"), w.account("eve")
	who := handles(ana, bea, cyd, dia, eve)
	// Dia and Cyd are listed. Ana's rating is the highest, and nobody may see it.
	w.list(ana, 2400, 4, 3)
	w.list(cyd, 1500, 9, 5)
	w.list(dia, 1700, 9, 5)
	id, org := w.knockout(1, ana, bea, cyd, dia, eve)
	d := w.detail(org.ctx, id)
	seeds := seedsOf(d)
	if seeds["dia"] != 1 || seeds["cyd"] != 2 {
		t.Fatalf("seeds: %v", seeds)
	}
	if d.TotalRounds != 3 || len(d.Bracket) != 3 || len(d.Bracket[0].Matches) != 4 || len(d.Bracket[2].Matches) != 1 {
		t.Fatalf("the bracket: %+v", d.Bracket)
	}
	byes := 0
	for _, m := range d.Bracket[0].Matches {
		if m.Bye {
			if byes++; seeds[m.Winner] > 3 || !m.Done {
				t.Errorf("a bye: %+v", m)
			}
		}
	}
	if open := openGames(d); byes != 3 || len(open) != 1 {
		t.Fatalf("%d byes, games %+v", byes, open)
	}
	for round := 1; round <= 3; round++ {
		for _, g := range openGames(w.detail(org.ctx, id)) {
			if seeds[g.First] < seeds[g.Second] {
				t.Errorf("the better seed has the first seat: %+v", g)
			}
			if w.detail(org.ctx, id).CurrentRound != round {
				t.Fatalf("not round %d", round)
			}
			w.finishGame(g, who, false) // to the worse seed
		}
	}
	d = w.detail(ana.ctx, id)
	if d.Status != store.TournamentFinished || d.Bracket[2].Matches[0].Winner != d.Standings[0].Handle || seeds[d.Standings[0].Handle] != 5 {
		t.Fatalf("the end: %+v", d)
	}
	want := []int{1, 2, 3, 3, 5}
	for i, s := range d.Standings {
		if s.Place != want[i] || s.Out != (i > 0) {
			t.Errorf("standing %d: %+v", i, s)
		}
	}
}

// A level match has deciders with the seats swapped, one at a time, and then the
// better seed goes through. A restart does not lose one.
func TestElimination_ALevelMatch(t *testing.T) {
	w := newRatedWorld(t)
	ana, bea := w.account("ana"), w.account("bea")
	who := handles(ana, bea)
	id, org := w.knockout(1, ana, bea)
	first := openGames(w.detail(org.ctx, id))[0]
	for n := 1; n <= 3; n++ {
		open := openGames(w.detail(org.ctx, id))
		if len(open) != 1 || open[0].RoomCode == "" {
			t.Fatalf("game %d: %+v", n, open)
		}
		if (open[0].First == first.First) != (n%2 == 1) {
			t.Errorf("game %d: seats %+v", n, open[0])
		}
		if n == 1 {
			// The decider's line is written, and the server stops before its game is made.
			if _, err := w.m.Draw(who[open[0].First].ctx, open[0].RoomCode, open[0].First, "offer"); err != nil {
				t.Fatal(err)
			}
			if _, err := w.m.Draw(who[open[0].Second].ctx, open[0].RoomCode, open[0].Second, "accept"); err != nil {
				t.Fatal(err)
			}
			if _, err := w.st.AddTournamentGame(context.Background(), id, 1, store.NewTournamentGame{Board: 1, GameNo: 2, PlayerA: who[open[0].Second].id, PlayerB: who[open[0].First].id}); err != nil {
				t.Fatal(err)
			}
			w.m.AdvanceTournaments(context.Background())
			continue
		}
		w.finishGame(open[0], who, true)
	}
	d := w.detail(org.ctx, id)
	seeds := seedsOf(d)
	if d.Status != store.TournamentFinished || seeds[d.Standings[0].Handle] != 1 || d.Standings[0].Place != 1 || d.Standings[1].Place != 2 {
		t.Errorf("after three draws: %+v", d.Standings)
	}
	if m := d.Bracket[0].Matches[0]; *m.Scores != [2]float64{1.5, 1.5} || len(d.Games[0].Games) != 3 {
		t.Errorf("the match: %+v", m)
	}
}

func TestElimination_TwoGamesAndADecider(t *testing.T) {
	w := newRatedWorld(t)
	ana, bea := w.account("ana"), w.account("bea")
	who := handles(ana, bea)
	id, org := w.knockout(2, ana, bea)
	open := openGames(w.detail(org.ctx, id))
	if len(open) != 2 {
		t.Fatalf("a match: %+v", open)
	}
	w.finishGame(open[0], who, false)
	if got := openGames(w.detail(org.ctx, id)); len(got) != 1 {
		t.Fatalf("after one of two: %+v", got)
	}
	w.finishGame(open[1], who, false)
	decider := openGames(w.detail(org.ctx, id))
	if len(decider) != 1 || decider[0].First != open[0].First {
		t.Fatalf("at one each: %+v", decider)
	}
	// A swap changes the seats, and the player is the one who wins.
	g := decider[0]
	first, second := who[g.First], who[g.Second]
	if _, err := w.m.PlayNotation(first.ctx, g.RoomCode, first.handle, "e5"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.m.PlayNotation(second.ctx, g.RoomCode, second.handle, "swap"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.m.Resign(first.ctx, g.RoomCode, first.handle); err != nil {
		t.Fatal(err)
	}
	w.m.AdvanceTournaments(context.Background())
	if d := w.detail(org.ctx, id); d.Status != store.TournamentFinished || d.Standings[0].Handle != second.handle {
		t.Errorf("after the decider: %+v", d.Standings)
	}
}

func TestElimination_Withdrawing(t *testing.T) {
	w := newRatedWorld(t)
	players := []player{w.account("ana"), w.account("bea"), w.account("cyd"), w.account("dia")}
	who := handles(players...)
	id, org := w.knockout(1, players...)
	open := openGames(w.detail(org.ctx, id))
	w.finishGame(open[0], who, false)
	through, beaten := who[open[0].First], who[open[0].Second]

	// Somebody who is out has nothing to withdraw from.
	if d := w.detail(beaten.ctx, id); !d.You.Out || d.You.Withdrawn {
		t.Errorf("the beaten player: %+v", d.You)
	}
	if _, err := w.m.LeaveTournament(beaten.ctx, id, ""); !errors.Is(err, session.ErrOutOfTournament) {
		t.Errorf("leaving when out: %v", err)
	}
	// Between matches, the next opponent has the match.
	if _, err := w.m.LeaveTournament(through.ctx, id, ""); err != nil {
		t.Fatal(err)
	}
	w.finishGame(open[1], who, false)
	d := w.detail(org.ctx, id)
	if d.Status != store.TournamentFinished || d.Standings[0].Handle != open[1].First || placesOf(d)[through.handle] != 2 {
		t.Errorf("after a withdrawal: %s %+v", d.Status, d.Standings)
	}
}

func TestElimination_WithdrawingDuringAMatch(t *testing.T) {
	w := newRatedWorld(t)
	players := []player{w.account("ana"), w.account("bea"), w.account("cyd"), w.account("dia")}
	who := handles(players...)
	id, org := w.knockout(2, players...)
	open := openGames(w.detail(org.ctx, id))
	// They win a game, and leave the other: one each, and the decider is forfeited.
	w.finishGame(open[0], who, false)
	if _, err := w.m.LeaveTournament(who[open[0].First].ctx, id, ""); err != nil {
		t.Fatal(err)
	}
	m := w.detail(org.ctx, id).Bracket[0].Matches[0]
	if m.Winner != open[0].Second || *m.Scores != [2]float64{1, 2} && *m.Scores != [2]float64{2, 1} {
		t.Errorf("the match: %+v", m)
	}
}

// The last player not to leave wins without another game.
func TestElimination_AllButOneLeave(t *testing.T) {
	w := newRatedWorld(t)
	players := []player{w.account("ana"), w.account("bea"), w.account("cyd"), w.account("dia")}
	who := handles(players...)
	id, org := w.knockout(1, players...)
	open := openGames(w.detail(org.ctx, id))
	for _, h := range []string{open[0].First, open[0].Second, open[1].First} {
		if _, err := w.m.LeaveTournament(who[h].ctx, id, ""); err != nil && !errors.Is(err, session.ErrOutOfTournament) {
			t.Fatal(err)
		}
	}
	d := w.detail(org.ctx, id)
	if d.Status != store.TournamentFinished || d.Standings[0].Handle != open[1].Second {
		t.Fatalf("one player left: %s %+v", d.Status, d.Standings)
	}
}

func TestElimination_AFallenFlagAndAMissingGame(t *testing.T) {
	w := newRatedWorld(t)
	ana, bea := w.account("ana"), w.account("bea")
	id, org := w.knockout(1, ana, bea)
	// A game that has gone puts nobody out: it is a draw.
	if _, err := w.st.DB().Exec(`DELETE FROM games`); err != nil {
		t.Fatal(err)
	}
	w.m.AdvanceTournaments(context.Background())
	d := w.detail(org.ctx, id)
	open := openGames(d)
	if d.Status != store.TournamentRunning || len(open) != 1 {
		t.Fatalf("after losing its game: %+v", d)
	}
	w.clock.Advance(2 * time.Hour)
	w.m.AdvanceTournaments(context.Background())
	if d = w.detail(org.ctx, id); d.Status != store.TournamentFinished || d.Standings[0].Handle != open[0].Second {
		t.Errorf("after the flag: %+v", d.Standings)
	}
}

func TestElimination_AbandonedDecidesNothing(t *testing.T) {
	w := newRatedWorld(t)
	ana, bea := w.account("ana"), w.account("bea")
	id, org := w.knockout(1, ana, bea)
	d, err := w.m.AbandonTournament(org.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if m := d.Bracket[0].Matches[0]; m.Done || d.Standings[0].Out || d.Standings[1].Out {
		t.Errorf("abandoned: %+v %+v", m, d.Standings)
	}
}

func TestElimination_RealTime(t *testing.T) {
	w := newRatedWorld(t)
	org := w.account("org")
	players := []player{w.account("ana"), w.account("bea"), w.account("cyd"), w.account("dia")}
	who := handles(players...)
	id := w.runningWith(w.realTimeSettings("elimination", 1), org, players...)
	open := openGames(w.detail(org.ctx, id))
	// Nobody comes to the second match. The first is drawn, and its decider follows.
	w.finishGame(open[0], who, true)
	w.sweep()
	var decider session.TournamentGameInfo
	for _, g := range openGames(w.detail(org.ctx, id)) {
		if g.RoomCode != open[1].RoomCode {
			decider = g
		}
	}
	if decider.RoomCode == "" || decider.First != open[0].Second {
		t.Fatalf("the decider: %+v", decider)
	}
	w.finishGame(decider, who, false)
	w.clock.Advance(121 * time.Second)
	w.sweep()
	d := w.detail(org.ctx, id)
	if m := d.Bracket[0].Matches[1]; !m.Done || m.Winner != "" {
		t.Fatalf("a match nobody came to: %+v", m)
	}
	if d.CurrentRound != 1 || d.NextRoundAt == "" {
		t.Fatalf("round %d, next at %q: want the break", d.CurrentRound, d.NextRoundAt)
	}
	w.clock.Advance(61 * time.Second)
	w.sweep()
	d = w.detail(org.ctx, id)
	if d.Status != store.TournamentFinished || d.Standings[0].Handle != decider.First || !d.Bracket[1].Matches[0].Bye {
		t.Errorf("the final with one player: %s %+v", d.Status, d.Bracket)
	}
	if p := placesOf(d); p[open[1].First] != 3 || p[open[1].Second] != 3 || p[decider.Second] != 3 {
		t.Errorf("places: %v", p)
	}
}

func TestElimination_RealTimeOneOfTwoComes(t *testing.T) {
	w := newRatedWorld(t)
	org, ana, bea := w.account("org"), w.account("ana"), w.account("bea")
	id := w.runningWith(w.realTimeSettings("elimination", 1), org, ana, bea)
	g := openGames(w.detail(org.ctx, id))[0]
	defer w.m.TrackConnection(g.RoomCode, 2)()
	w.clock.Advance(121 * time.Second)
	w.sweep()
	if d := w.detail(org.ctx, id); d.Status != store.TournamentFinished || d.Standings[0].Handle != g.Second {
		t.Errorf("the one who came: %+v", d.Standings)
	}
}
