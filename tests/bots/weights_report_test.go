package bots_test

import (
	"context"
	"math"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// TestWeightsReport plays MCTS with a game's weights against MCTS without
// them, in the playouts, in the tree and in both, at equal iterations and at
// equal time (#482). It is a development aid, not an assertion: run it with
//
//	BINGLE_WEIGHTS=1 go test ./tests/bots -run WeightsReport -v -timeout 0
//
// BINGLE_WEIGHTS_GAME (default chess), BINGLE_WEIGHTS_GAMES (400),
// BINGLE_WEIGHTS_ITERATIONS (100), BINGLE_WEIGHTS_MS (100, the time a move),
// BINGLE_WEIGHTS_PLIES (40, a playout's length), BINGLE_WEIGHTS_CAP (300, a
// game's), BINGLE_WEIGHTS_WORKERS (8) and BINGLE_WEIGHTS_ONLY (one row's name)
// change it. A game still going at the cap is won by a seat the game's
// heuristic puts 0.15 ahead (three pawns in chess), and is otherwise a draw.
func TestWeightsReport(t *testing.T) {
	if os.Getenv("BINGLE_WEIGHTS") == "" {
		t.Skip("set BINGLE_WEIGHTS=1 to compare MCTS with and without a game's weights")
	}
	g, ok := weighCatalog(t).Get(envOr("BINGLE_WEIGHTS_GAME", "chess"))
	if !ok {
		t.Fatal("no such game")
	}
	games, _ := strconv.Atoi(envOr("BINGLE_WEIGHTS_GAMES", "400"))
	iterations, _ := strconv.Atoi(envOr("BINGLE_WEIGHTS_ITERATIONS", "100"))
	ms, _ := strconv.Atoi(envOr("BINGLE_WEIGHTS_MS", "100"))
	plies, _ := strconv.Atoi(envOr("BINGLE_WEIGHTS_PLIES", "40"))
	limit, _ := strconv.Atoi(envOr("BINGLE_WEIGHTS_CAP", "300"))
	workers, _ := strconv.Atoi(envOr("BINGLE_WEIGHTS_WORKERS", "8"))
	none := bots.WeighPlayouts | bots.WeighTree
	rows := []struct {
		name string
		with bots.Weighing // what the weighed side leaves out
		time bool
	}{
		{"playouts, equal iterations", bots.WeighTree, false},
		{"playouts, equal time", bots.WeighTree, true},
		{"tree, equal iterations", bots.WeighPlayouts, false},
		{"tree, equal time", bots.WeighPlayouts, true},
		{"both, equal iterations", 0, false},
		{"both, equal time", 0, true},
	}
	for _, r := range rows {
		if only := os.Getenv("BINGLE_WEIGHTS_ONLY"); only != "" && only != r.name {
			continue
		}
		opts := func(unweighed bots.Weighing, seed int64) bots.MCTSOptions {
			o := bots.MCTSOptions{Unweighed: unweighed, Seed: seed, MaxPlayoutPlies: plies}
			if r.time {
				o.Budget = time.Duration(ms) * time.Millisecond
			} else {
				o.MaxIterations = iterations
			}
			return o
		}
		start := time.Now()
		res := weighMatch(t, g, games, workers, limit, func(i int) (bots.Bot, bots.Bot) {
			return bots.NewMCTS(opts(r.with, int64(2*i+1))), bots.NewMCTS(opts(none, int64(2*i+2)))
		})
		t.Logf("%-28s %s", r.name, res)
		t.Logf("%-28s %s", "", time.Since(start).Round(time.Second))
	}
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// weighResult is a match's score for the weighed side, and how fast each
// side searched.
type weighResult struct {
	wins, losses, draws, unfinished int
	// playouts and searching are each side's playouts and time.
	playouts  [2]int
	searching [2]time.Duration
}

func (r weighResult) String() string {
	n := r.wins + r.losses + r.draws
	score := (float64(r.wins) + float64(r.draws)/2) / float64(n)
	// A 95% interval of the score, from the spread of each game's result.
	var sq float64
	for _, x := range []struct {
		v float64
		k int
	}{{1, r.wins}, {0, r.losses}, {0.5, r.draws}} {
		sq += float64(x.k) * (x.v - score) * (x.v - score)
	}
	ci := 1.96 * math.Sqrt(sq/float64(n)/float64(n))
	rate := func(i int) float64 { return float64(r.playouts[i]) / r.searching[i].Seconds() }
	return strconv.Itoa(r.wins) + "-" + strconv.Itoa(r.losses) + "-" + strconv.Itoa(r.draws) +
		" (" + strconv.Itoa(r.unfinished) + " at the cap): score " + strconv.FormatFloat(score, 'f', 3, 64) +
		" ± " + strconv.FormatFloat(ci, 'f', 3, 64) +
		"; playouts/s weighed " + strconv.FormatFloat(rate(0), 'f', 0, 64) +
		", unweighed " + strconv.FormatFloat(rate(1), 'f', 0, 64)
}

// weighMatch plays games of g between the bots pair makes for each, the first
// of them the weighed one, which plays the first seat in the even games and
// the second in the odd ones.
func weighMatch(t *testing.T, g *catalog.CompiledGame, games, workers, limit int, pair func(i int) (bots.Bot, bots.Bot)) weighResult {
	var (
		mu  sync.Mutex
		out weighResult
		wg  sync.WaitGroup
	)
	next := make(chan int)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				weighed, other := pair(i)
				sides := [2]bots.Bot{weighed, other}
				first := i % 2 // the side that plays the first seat
				res := weighGame(t, g, int64(i+1), sides, first, limit)
				mu.Lock()
				switch {
				case !res.ended:
					out.unfinished++
					switch {
					case res.lead >= adjudicate:
						out.wins++
					case res.lead <= -adjudicate:
						out.losses++
					default:
						out.draws++
					}
				case res.winner == 0:
					out.draws++
				case res.winner == 1:
					out.wins++
				default:
					out.losses++
				}
				for s := range 2 {
					out.playouts[s] += res.playouts[s]
					out.searching[s] += res.searching[s]
				}
				mu.Unlock()
			}
		}()
	}
	for i := range games {
		next <- i
	}
	close(next)
	wg.Wait()
	return out
}

// adjudicate is the heuristic's lead that wins a game still going at the cap.
const adjudicate = 0.15

type weighedGame struct {
	ended bool
	// lead is the game's heuristic for the weighed side where it did not end.
	lead      float64
	winner    int // the side that won, 1 or 2 (0: a draw)
	playouts  [2]int
	searching [2]time.Duration
}

// weighGame plays one game of g, sides[first] in the first seat.
func weighGame(t *testing.T, g *catalog.CompiledGame, seed int64, sides [2]bots.Bot, first, limit int) weighedGame {
	st, err := state.InitialStateSeeded(g, uint64(seed))
	if err != nil {
		t.Error(err)
		return weighedGame{}
	}
	seat := state.StartSeat(g, st)
	firstSeat := seat
	var out weighedGame
	for range limit {
		side := first
		if seat != firstSeat {
			side = 1 - first
		}
		legal := state.LegalSelections(g, st, seat)
		if len(legal) == 0 {
			return out
		}
		start := time.Now()
		ev, err := sides[side].(bots.Evaluator).Evaluate(context.Background(), g, st, seat, legal)
		if err != nil {
			t.Error(err)
			return out
		}
		out.searching[side] += time.Since(start)
		out.playouts[side] += ev.Visits
		res, err := state.Apply(g, st, seat, ev.Move)
		if err != nil {
			t.Error(err)
			return out
		}
		if res.GameEnded {
			out.ended = true
			if res.WinnerSeat != nil {
				if (*res.WinnerSeat == firstSeat) == (first == 0) {
					out.winner = 1
				} else {
					out.winner = 2
				}
			}
			return out
		}
		st, seat = res.NewState, res.NextImpulseSeat
	}
	weighedSeat := firstSeat
	if first == 1 {
		weighedSeat = 3 - firstSeat // a game of two seats
	}
	out.lead, _ = state.HeuristicValue(g, st, weighedSeat)
	return out
}
