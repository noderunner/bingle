// Tests of a game's bots block (ADR 0181): the catalog takes settings within
// fixed bounds and refuses a budget, and a variant's patch can change them.

package catalog_test

import (
	"strings"
	"testing"

	"github.com/noderunner/bingle/internal/batch"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
)

func TestABotsBlockIsCheckedWhenTheGameLoads(t *testing.T) {
	for block, want := range map[string]string{
		`{"minimax_depth": 4, "minimax_no_connectivity": true, "mcts_playout_plies": 60, "mcts_exploration": 1.0}`: "",
		`{"minimax_depth": 64, "mcts_playout_plies": 1000, "mcts_exploration": 100}`:                               "",
		`{"minimax_depth": 65}`:          "bots.minimax_depth",
		`{"minimax_depth": -1}`:          "bots.minimax_depth",
		`{"minimax_depth": 2.5}`:         "minimax_depth",
		`{"mcts_playout_plies": 1001}`:   "bots.mcts_playout_plies",
		`{"mcts_exploration": 100.5}`:    "bots.mcts_exploration",
		`{"mcts_exploration": -0.5}`:     "bots.mcts_exploration",
		`{"mcts_iterations": 500}`:       "mcts_iterations",
		`{"minimax_nodes": 50000}`:       "minimax_nodes",
		`{"mcts_playout_plies": "long"}`: "mcts_playout_plies",
	} {
		doc := pieDefJSON("", `"bots": `+block+`,`)
		err := catalog.NewCatalog().RegisterModule(catalog.Module{ID: "pietest", Definition: []byte(doc)})
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", block, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%s: got %v, want it refused for %s", block, err, want)
		}
	}
}

func TestAVariantPatchesTheBotsBlock(t *testing.T) {
	doc := pieDefJSON("", `"bots": {"mcts_playout_plies": 60, "minimax_depth": 4},
  "variants": [{"id": "pietest-big", "name": "Big", "patch": {"bots": {"mcts_playout_plies": 200}}},
               {"id": "pietest-plain", "name": "Plain", "patch": {"bots": null}}],`)
	cat := pieCatalog(t, doc)
	for id, want := range map[string]*dsl.BotsDef{
		"pietest":       {MCTSPlayoutPlies: 60, MinimaxDepth: 4},
		"pietest-big":   {MCTSPlayoutPlies: 200, MinimaxDepth: 4},
		"pietest-plain": nil,
	} {
		g, ok := cat.Get(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		got := g.Definition.Bots
		if (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("%s: %+v, want %+v", id, got, want)
		}
	}
}

// A game may set what a batch may by default, and no more.
func TestTheBotsBoundsAreABatchsDefaultCeilings(t *testing.T) {
	c := batch.DefaultLimits().Ceilings
	if c.MinimaxDepth != catalog.MaxBotsMinimaxDepth || c.MCTSPlayoutPlies != catalog.MaxBotsMCTSPlayoutPlies || c.MCTSExploration != catalog.MaxBotsMCTSExploration {
		t.Errorf("a batch's ceilings %d, %d, %d; a game's bounds %d, %d, %d", c.MinimaxDepth, c.MCTSPlayoutPlies, c.MCTSExploration,
			catalog.MaxBotsMinimaxDepth, catalog.MaxBotsMCTSPlayoutPlies, catalog.MaxBotsMCTSExploration)
	}
}
