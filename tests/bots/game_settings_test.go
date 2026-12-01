package bots_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/noderunner/bingle/internal/batch"
	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/envs"
	"github.com/noderunner/bingle/internal/games/meridians"
	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/store"
)

// spyRules are Meridians whose rules search for themselves, as a pack's do
// (ADR 0147), and keep every request: what a bot asked of its search.
type spyRules struct {
	*meridians.Ruleset
	mu   sync.Mutex
	reqs []state.SearchRequest
}

func (s *spyRules) Search(_ context.Context, game *catalog.CompiledGame, st *state.BoardState, seat int, req state.SearchRequest) (state.SearchResult, error) {
	s.mu.Lock()
	s.reqs = append(s.reqs, req)
	s.mu.Unlock()
	legal := state.LegalSelections(game, st, seat)
	return state.SearchResult{Move: legal[0], WinRate: 0.5}, nil
}

// plies are the playout lengths MCTS asked for since the last call.
func (s *spyRules) plies() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []int
	for _, r := range s.reqs {
		if r.Level == "mcts" && !slices.Contains(out, r.Plies) {
			out = append(out, r.Plies)
		}
	}
	s.reqs = nil
	slices.Sort(out)
	return out
}

// gamePlies is the playout length the tests give Meridians' definition: not
// the default, nor what a test sets on a bot.
const gamePlies = 45

// withBots is m with its definition's bots block set to block.
func withBots(t *testing.T, m catalog.Module, block map[string]any) catalog.Module {
	t.Helper()
	var def map[string]any
	if err := json.Unmarshal(m.Definition, &def); err != nil {
		t.Fatal(err)
	}
	def["bots"] = block
	raw, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	m.Definition = raw
	return m
}

// Every place a built-in bot plays a game searches it with the playout length
// the game's definition sets, and a bot's own setting wins over it: a room's bot
// seat (the registry's bot), match_bots and a batch (#479).
func TestEveryBuiltInBotPlaysWithTheGamesSettings(t *testing.T) {
	spy := &spyRules{Ruleset: meridians.New()}
	m := withBots(t, meridians.Module(), map[string]any{"mcts_playout_plies": gamePlies})
	m.Rules = spy
	cat := catalog.NewCatalog()
	if err := cat.RegisterModule(m); err != nil {
		t.Fatal(err)
	}
	const want, own = gamePlies, 7
	ctx := context.Background()

	// A room with a bot seat that moves first.
	st, err := store.Open(filepath.Join(t.TempDir(), "room.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	room := session.NewManager(st, cat)
	if _, err := room.CreateGameWithOptions(ctx, session.CreateOptions{GameDefID: "meridians", CreatorName: "Ann", Opponent: "mcts", Seat: 2}); err != nil {
		t.Fatal(err)
	}
	if got := spy.plies(); !slices.Equal(got, []int{want}) {
		t.Errorf("a room's bot searched with playouts of %v, want %d", got, want)
	}

	// match_bots: one bot that sets nothing, one that sets its own.
	if _, err := envs.PlayMatch(ctx, cat, envs.MatchOptions{GameDefID: "meridians", BotA: "mcts", BotB: "mcts", Games: 1, MaxPlies: 4,
		BotIterations: 10, SettingsB: bots.Config{MCTSPlayoutPlies: own}}); err != nil {
		t.Fatal(err)
	}
	if got := spy.plies(); !slices.Equal(got, []int{own, want}) {
		t.Errorf("match_bots searched with playouts of %v, want %d and %d", got, own, want)
	}

	// A batch, likewise; its spec records the game's settings for the report.
	spec := batch.Spec{Base: "meridians", Games: 1, Seed: 1, Workers: 1, MaxPlies: 4, Players: []batch.Player{
		{Bot: "mcts", MCTSIterations: 10}, {Bot: "mcts", MCTSIterations: 10, MCTSPlayoutPlies: own},
	}}
	if err := batch.Run(ctx, cat, spec, func(batch.Record) {}, nil); err != nil {
		t.Fatal(err)
	}
	if got := spy.plies(); !slices.Equal(got, []int{own, want}) {
		t.Errorf("a batch searched with playouts of %v, want %d and %d", got, own, want)
	}
	if err := spec.Validate(cat); err != nil {
		t.Fatal(err)
	}
	if spec.GameBots == nil || spec.GameBots.MCTSPlayoutPlies != want {
		t.Errorf("the batch recorded the game's settings as %+v", spec.GameBots)
	}
}

// withSettings is g with bots in place of its own settings.
func withSettings(g *catalog.CompiledGame, b *dsl.BotsDef) *catalog.CompiledGame {
	def := *g.Definition
	def.Bots = b
	out := *g
	out.Definition = &def
	return &out
}

// The bots' own search reads the game's settings too: MCTS with nothing set
// plays a game as it plays the game without its setting with that setting on
// the bot, and minimax keeps to a game's depth unless it has its own.
func TestTheBotsOwnSearchReadsTheGamesSettings(t *testing.T) {
	cat := weighCatalog(t)
	bare, _ := cat.Get("meridians")
	const want = gamePlies
	g := withSettings(bare, &dsl.BotsDef{MCTSPlayoutPlies: want})
	st, err := state.InitialStateSeeded(g, 1)
	if err != nil {
		t.Fatal(err)
	}
	seat := state.StartSeat(g, st)
	// Two stones in, so that the search has a position worth searching.
	for range 2 {
		res, err := state.Apply(g, st, seat, state.LegalSelections(g, st, seat)[0])
		if err != nil {
			t.Fatal(err)
		}
		st, seat = res.NewState, res.NextImpulseSeat
	}
	legal := state.LegalSelections(g, st, seat)
	eval := func(b bots.Bot, g *catalog.CompiledGame) bots.Evaluation {
		ev, err := b.(bots.Evaluator).Evaluate(context.Background(), g, st, seat, legal)
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	mcts := func(plies int) bots.Bot {
		return bots.NewMCTS(bots.MCTSOptions{MaxIterations: 60, MaxPlayoutPlies: plies, Seed: 5})
	}
	shipped, set, unset := eval(mcts(0), g), eval(mcts(want), bare), eval(mcts(0), bare)
	if !reflect.DeepEqual(shipped, set) {
		t.Errorf("MCTS on the game's setting: %+v; with it set on the bot: %+v", shipped.Alternatives, set.Alternatives)
	}
	if reflect.DeepEqual(shipped, unset) {
		t.Error("MCTS searched as it does with the default playout length")
	}

	shallow := withSettings(g, &dsl.BotsDef{MinimaxDepth: 1})
	if ev := eval(bots.NewMinimax(bots.MinimaxOptions{Seed: 1}), shallow); ev.Depth != 1 {
		t.Errorf("minimax on a game of depth 1 searched %d deep", ev.Depth)
	}
	if ev := eval(bots.NewMinimax(bots.MinimaxOptions{Seed: 1, MaxDepth: 2}), shallow); ev.Depth != 2 {
		t.Errorf("minimax of depth 2 on a game of depth 1 searched %d deep", ev.Depth)
	}
}
