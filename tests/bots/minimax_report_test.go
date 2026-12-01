package bots_test

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// TestMinimaxOrderReport plays minimax against the search it replaced
// (MinimaxOptions.Unordered) and reports how deep each reached a move (#478).
// It is a development aid, not an assertion: run it with
//
//	BINGLE_MINIMAX=1 go test ./tests/bots -run MinimaxOrderReport -v -timeout 0
//
// BINGLE_MINIMAX_GAMES (default tak-5x5,othello,draughts,chess,hex-11, the
// games to play), BINGLE_MINIMAX_N (400 a game), BINGLE_MINIMAX_NODES (30000,
// the budget a move), BINGLE_MINIMAX_CAP (300 plies a game) and
// BINGLE_MINIMAX_WORKERS (8) change it, and BINGLE_MINIMAX_FIRST (0) skips
// that many seeds, to add games to a sample. The seats alternate from game to game;
// a game still going at the cap is adjudicated as in TestWeightsReport.
func TestMinimaxOrderReport(t *testing.T) {
	if os.Getenv("BINGLE_MINIMAX") == "" {
		t.Skip("set BINGLE_MINIMAX=1 to compare minimax with the search it replaced")
	}
	n, _ := strconv.Atoi(envOr("BINGLE_MINIMAX_N", "400"))
	nodes, _ := strconv.Atoi(envOr("BINGLE_MINIMAX_NODES", "30000"))
	limit, _ := strconv.Atoi(envOr("BINGLE_MINIMAX_CAP", "300"))
	workers, _ := strconv.Atoi(envOr("BINGLE_MINIMAX_WORKERS", "8"))
	first, _ := strconv.Atoi(envOr("BINGLE_MINIMAX_FIRST", "0"))
	cat := weighCatalog(t)
	for _, id := range strings.Split(envOr("BINGLE_MINIMAX_GAMES", "tak-5x5,othello,draughts,chess,hex-11"), ",") {
		g, ok := cat.Get(id)
		if !ok {
			t.Fatalf("no game %q", id)
		}
		start := time.Now()
		var depth [2]depthCount
		res := weighMatchDepth(t, g, n, workers, limit, &depth, func(i int) (bots.Bot, bots.Bot) {
			i += first
			return bots.NewMinimax(bots.MinimaxOptions{Seed: int64(2*i + 1), NodeBudget: nodes}),
				bots.NewMinimax(bots.MinimaxOptions{Seed: int64(2*i + 2), NodeBudget: nodes, Unordered: true})
		})
		t.Logf("%-8s new v old %s", id, res)
		t.Logf("%-8s depth a move: new %.2f, old %.2f; positions a move: new %.0f, old %.0f (%d and %d searched moves); %s", id,
			depth[0].mean(), depth[1].mean(), depth[0].perMove(), depth[1].perMove(), depth[0].moves, depth[1].moves, time.Since(start).Round(time.Second))
	}
}

// depthCount sums the depth of one side's searches.
type depthCount struct{ sum, nodes, moves int }

func (d depthCount) mean() float64 {
	if d.moves == 0 {
		return 0
	}
	return float64(d.sum) / float64(d.moves)
}

func (d depthCount) perMove() float64 {
	if d.moves == 0 {
		return 0
	}
	return float64(d.nodes) / float64(d.moves)
}

// weighMatchDepth is weighMatch, adding up each side's depth a move into
// depth: the first side's at 0.
func weighMatchDepth(t *testing.T, g *catalog.CompiledGame, games, workers, limit int, depth *[2]depthCount, pair func(i int) (bots.Bot, bots.Bot)) weighResult {
	var mu sync.Mutex
	return weighMatch(t, g, games, workers, limit, func(i int) (bots.Bot, bots.Bot) {
		a, b := pair(i)
		return depthBot{a.(evaluatingBot), 0, depth, &mu}, depthBot{b.(evaluatingBot), 1, depth, &mu}
	})
}

type evaluatingBot interface {
	bots.Bot
	bots.Evaluator
}

// depthBot counts the depth of the searches of the bot it wraps.
type depthBot struct {
	evaluatingBot
	side  int
	depth *[2]depthCount
	mu    *sync.Mutex
}

func (d depthBot) Evaluate(ctx context.Context, g *catalog.CompiledGame, st *state.BoardState, seat int, legal []state.Selection) (bots.Evaluation, error) {
	ev, err := d.evaluatingBot.Evaluate(ctx, g, st, seat, legal)
	if err == nil && ev.Depth > 0 {
		d.mu.Lock()
		d.depth[d.side].sum += ev.Depth
		d.depth[d.side].nodes += ev.Visits
		d.depth[d.side].moves++
		d.mu.Unlock()
	}
	return ev, err
}
