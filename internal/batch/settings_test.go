package batch_test

// One bot at two settings (#477): a batch sets each player's search, its report
// counts the two apart, and the same spec and seed play the same games again.

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/batch"
	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/games/classics"
	"github.com/noderunner/bingle/internal/games/meridians"
	"github.com/noderunner/bingle/internal/store"
)

// finished starts spec on m and waits for it: its report and, in the order of
// the games, every game's moves.
func finished(t *testing.T, m *batch.Manager, spec batch.Spec) (batch.Report, [][]batch.Event) {
	t.Helper()
	ctx := as("p_ann", false)
	id, err := m.Start(ctx, "", spec)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Minute)
	for {
		info, err := m.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if info.Status == "done" {
			break
		}
		if time.Now().After(deadline) || (info.Status != "queued" && info.Status != "running") {
			t.Fatalf("the batch is %s after %d games: %s", info.Status, info.Done, info.Error)
		}
		time.Sleep(10 * time.Millisecond)
	}
	rep, err := m.Report(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	moves := make([][]batch.Event, spec.Games)
	for i := range moves {
		if moves[i], err = m.Events(context.Background(), id, i); err != nil || len(moves[i]) == 0 {
			t.Fatalf("game %d: %d moves, %v", i, len(moves[i]), err)
		}
	}
	return rep, moves
}

// wonBy is how many games each of the two players of m's newest batch won,
// counted from the games themselves.
func wonBy(t *testing.T, m *batch.Manager, spec batch.Spec) [2]int {
	t.Helper()
	all, err := m.List(context.Background())
	if err != nil || len(all) == 0 {
		t.Fatalf("the batches: %v", err)
	}
	games, err := m.Games(context.Background(), all[0].ID)
	if err != nil || len(games) != spec.Games {
		t.Fatalf("the games: %d, %v", len(games), err)
	}
	var won [2]int
	for _, g := range games {
		if g.Winner != 0 {
			won[(g.Winner-1+g.Index)%2]++
		}
	}
	return won
}

func TestABatchOfOneBotAtTwoSettingsReportsEachAndRepeats(t *testing.T) {
	m := newLimitedManager(t, batch.Limits{})
	for name, c := range map[string]struct {
		a, b batch.Player
		// rows are the report's names for a and b.
		rows []string
	}{
		"minimax at two depths": {
			a:    batch.Player{Bot: "minimax", MinimaxDepth: 1, MinimaxNodes: 600},
			b:    batch.Player{Bot: "minimax", MinimaxDepth: 3, MinimaxNodes: 600},
			rows: []string{"minimax nodes=600 depth=1", "minimax nodes=600 depth=3"},
		},
		"mcts at two exploration constants": {
			a:    batch.Player{Bot: "mcts", MCTSIterations: 40, MCTSPlayoutPlies: 20, MCTSExploration: 0.1},
			b:    batch.Player{Bot: "mcts", MCTSIterations: 40, MCTSPlayoutPlies: 20, MCTSExploration: 8},
			rows: []string{"mcts iterations=40 playout_plies=20 exploration=0.1", "mcts iterations=40 playout_plies=20 exploration=8"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			spec := batch.Spec{Base: "tak-3x3", Players: []batch.Player{c.a, c.b}, Games: 4, Seed: 11, Rotate: true, EventGames: 4, Workers: 2}
			rep, moves := finished(t, m, spec)
			if len(rep.Bots) != 2 {
				t.Fatalf("the report has %+v, want a row for each setting", rep.Bots)
			}
			var names []string
			wins := 0
			for _, row := range rep.Bots {
				names = append(names, row.Name)
				wins += row.Wins
				if row.Bot != c.a.Bot || row.Games != spec.Games {
					t.Errorf("row %+v, want %s in all %d games", row, c.a.Bot, spec.Games)
				}
			}
			slices.Sort(names)
			if !slices.Equal(names, c.rows) {
				t.Errorf("rows %q, want %q", names, c.rows)
			}
			if wins != rep.Decided {
				t.Errorf("the rows won %d games, %d were decided", wins, rep.Decided)
			}
			// Each row has its own player's wins: the players move one seat
			// round the table with every game.
			won := wonBy(t, m, spec)
			for _, row := range rep.Bots {
				if i := slices.Index(c.rows, row.Name); i < 0 || row.Wins != won[i] {
					t.Errorf("row %+v: the players won %v (in the order %q)", row, won, c.rows)
				}
			}
			again, movesAgain := finished(t, m, spec)
			if !reflect.DeepEqual(moves, movesAgain) {
				t.Error("the same spec and seed played other games")
			}
			if !reflect.DeepEqual(rep.Bots, again.Bots) {
				t.Errorf("the same spec and seed reported %+v, then %+v", rep.Bots, again.Bots)
			}
			// The settings reach the bots: the same table with both players at
			// the first one's plays other games.
			same := spec
			same.Players = []batch.Player{c.a, c.a}
			one, other := finished(t, m, same)
			if len(one.Bots) != 1 || one.Bots[0].Name != c.rows[0] || one.Bots[0].Games != 2*spec.Games {
				t.Errorf("two players with the same settings: %+v, want one row", one.Bots)
			}
			if reflect.DeepEqual(moves, other) {
				t.Error("the games are the same whether or not the settings differ")
			}
		})
	}
}

// A bot nothing was set for is reported as it was before there were settings:
// by its id alone. What is set of another bot's search is not part of its name.
func TestABotWithNothingSetIsReportedByItsIDAlone(t *testing.T) {
	m := newLimitedManager(t, batch.Limits{})
	spec := hex9(2)
	spec.EventGames = 2
	spec.Players[1].MinimaxDepth = 3
	rep, _ := finished(t, m, spec)
	if len(rep.Bots) != 1 || rep.Bots[0].Name != "" || rep.Bots[0].Bot != "random" || rep.Bots[0].Games != 4 {
		t.Errorf("rows %+v, want one: random, named by its id", rep.Bots)
	}
	if got := (bots.Config{MinimaxNoConnectivity: true, MCTSExploration: 2}).Name("minimax"); got != "minimax no_connectivity" {
		t.Errorf("name %q", got)
	}
}

// A report says once how the game's bots searched it, as the game said when
// the batch was queued (#479), and nothing of a game that says nothing.
func TestAReportRecordsTheGamesOwnSettings(t *testing.T) {
	m := meridians.Module()
	var def map[string]any
	if err := json.Unmarshal(m.Definition, &def); err != nil {
		t.Fatal(err)
	}
	def["bots"] = map[string]any{"mcts_playout_plies": 45}
	m.Definition, _ = json.Marshal(def)
	cat := catalog.NewCatalog()
	for _, mod := range append(classics.Modules(), m) {
		if err := cat.RegisterModule(mod); err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	mgr := batch.NewManager(st, cat)

	spec := batch.Spec{Base: "meridians", Games: 1, Seed: 1, MaxPlies: 2, EventGames: 1, Players: []batch.Player{{Bot: "random"}, {Bot: "random"}}}
	// A request cannot say it for the game.
	spec.GameBots = &dsl.BotsDef{MinimaxDepth: 3}
	rep, _ := finished(t, mgr, spec)
	if want := (dsl.BotsDef{MCTSPlayoutPlies: 45}); rep.GameBots == nil || *rep.GameBots != want {
		t.Errorf("the report has %+v, want %+v", rep.GameBots, want)
	}
	hex := hex9(1)
	hex.EventGames = 1
	if plain, _ := finished(t, mgr, hex); plain.GameBots != nil {
		t.Errorf("hex-9's report has %+v", plain.GameBots)
	}
}
