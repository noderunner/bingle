package catalog

import (
	"fmt"

	"github.com/noderunner/bingle/internal/engine/dsl"
)

// The bounds of a game's own search settings (dsl.BotsDef): the ceilings a
// batch has by default (batch.DefaultLimits), which a test holds them to. They
// are checked once, here, and an operator's ceilings do not apply to them
// (ADR 0181).
const (
	MaxBotsMinimaxDepth     = 64
	MaxBotsMCTSPlayoutPlies = 1000
	MaxBotsMCTSExploration  = 100
)

// checkBots refuses a game whose bots block is out of bounds. Zero is "not
// set"; what the block may not name at all (a budget) the strict decoder has
// already refused.
func checkBots(id string, b *dsl.BotsDef) error {
	if b == nil {
		return nil
	}
	if d := b.MinimaxDepth; d < 0 || d > MaxBotsMinimaxDepth {
		return fmt.Errorf("catalog: game %q has bots.minimax_depth %d (1 to %d)", id, d, MaxBotsMinimaxDepth)
	}
	if p := b.MCTSPlayoutPlies; p < 0 || p > MaxBotsMCTSPlayoutPlies {
		return fmt.Errorf("catalog: game %q has bots.mcts_playout_plies %d (1 to %d)", id, p, MaxBotsMCTSPlayoutPlies)
	}
	if e := b.MCTSExploration; e < 0 || e > MaxBotsMCTSExploration {
		return fmt.Errorf("catalog: game %q has bots.mcts_exploration %g (above 0, up to %d)", id, e, MaxBotsMCTSExploration)
	}
	return nil
}
