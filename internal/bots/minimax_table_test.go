package bots_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/games/chess"
	"github.com/noderunner/bingle/internal/games/classics"
	"github.com/noderunner/bingle/internal/games/tak"
	"github.com/noderunner/bingle/tests/testdata"
)

// TestMinimaxTableReport counts, in seeded games of minimax against itself,
// how many of the positions each search looks at it has searched before in
// the same search, and what a table of them could save at most (#480). It is
// a development aid, not an assertion: run it with
//
//	BINGLE_TABLE=1 go test ./internal/bots -run MinimaxTableReport -v -timeout 0
//
// BINGLE_TABLE_GAMES (default tak-5x5,othello,draughts,chess,hex-11,connect-four),
// BINGLE_TABLE_N (8 games each), BINGLE_TABLE_PLIES (80 plies a game at most),
// BINGLE_TABLE_NODES (30000, the budget a move), BINGLE_TABLE_DEPTH (6, the
// depth cap), BINGLE_TABLE_WORKERS (8) and BINGLE_TABLE_UNORDERED (search as
// before #478) change it.
//
// A position is the board, the reserves, the seat to move, a turn in progress,
// the counters and passes, and a ruleset's own data, but not the ply; for
// chess, its own repetition key (the pieces, side, castling rights and a real
// en passant), as an engine's table would use.
func TestMinimaxTableReport(t *testing.T) {
	if os.Getenv("BINGLE_TABLE") == "" {
		t.Skip("set BINGLE_TABLE=1 to count the positions minimax searches twice")
	}
	n, _ := strconv.Atoi(envOr("BINGLE_TABLE_N", "8"))
	plies, _ := strconv.Atoi(envOr("BINGLE_TABLE_PLIES", "80"))
	opts := bots.MinimaxOptions{Unordered: os.Getenv("BINGLE_TABLE_UNORDERED") != ""}
	opts.NodeBudget, _ = strconv.Atoi(envOr("BINGLE_TABLE_NODES", "30000"))
	opts.MaxDepth, _ = strconv.Atoi(envOr("BINGLE_TABLE_DEPTH", "6"))
	workers, _ := strconv.Atoi(envOr("BINGLE_TABLE_WORKERS", "8"))
	cat := catalog.NewCatalog()
	for _, m := range append([]catalog.Module{chess.Module(), tak.Module(), testdata.ConnectFour()}, classics.Modules()...) {
		if err := cat.RegisterModule(m); err != nil {
			t.Fatal(err)
		}
	}
	bots.SetSearchProbe(func(ctx context.Context, g *catalog.CompiledGame) bots.SearchProbe {
		if sl, ok := ctx.Value(slotKey{}).(*slot); ok {
			sl.p = newTableProbe(g)
			return sl.p
		}
		return nil
	})
	defer bots.SetSearchProbe(nil)
	for _, id := range strings.Split(envOr("BINGLE_TABLE_GAMES", "tak-5x5,othello,draughts,chess,hex-11,connect-four"), ",") {
		g, ok := cat.Get(id)
		if !ok {
			t.Fatalf("no game %q", id)
		}
		start := time.Now()
		var (
			mu  sync.Mutex
			sum tableStats
			wg  sync.WaitGroup
		)
		next := make(chan int)
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range next {
					s := tableGame(t, g, i, plies, opts)
					mu.Lock()
					sum.add(s)
					mu.Unlock()
				}
			}()
		}
		for i := range n {
			next <- i
		}
		close(next)
		wg.Wait()
		t.Logf("%s (%s)\n%s", id, time.Since(start).Round(time.Second), sum)
	}
}

// tableGame plays game i of g, minimax against itself, counting each search.
func tableGame(t *testing.T, g *catalog.CompiledGame, i, plies int, opts bots.MinimaxOptions) tableStats {
	var out tableStats
	st, err := state.InitialStateSeeded(g, uint64(i+1))
	if err != nil {
		t.Error(err)
		return out
	}
	seat := state.StartSeat(g, st)
	side := map[int]bots.Bot{}
	for ply := range plies {
		legal := state.LegalSelections(g, st, seat)
		if len(legal) == 0 {
			break
		}
		b, ok := side[seat]
		if !ok {
			o := opts
			o.Seed = int64(2*i + len(side) + 1)
			b = bots.NewMinimax(o)
			side[seat] = b
		}
		sl := &slot{}
		ctx := context.WithValue(context.Background(), slotKey{}, sl)
		ev, err := b.(bots.Evaluator).Evaluate(ctx, g, st, seat, legal)
		if err != nil {
			t.Error(err)
			return out
		}
		if sl.p != nil {
			out.addSearch(sl.p, ev)
			// Every tenth search, the time a position takes without the
			// probe, and what a key of it costs.
			if ply%10 == 0 {
				o := opts
				o.Seed = 1
				timer := bots.NewMinimax(o)
				begin := time.Now()
				ev2, err := timer.(bots.Evaluator).Evaluate(context.Background(), g, st, seat, legal)
				took := time.Since(begin)
				if err == nil && ev2.Visits > 0 {
					out.timedNodes += ev2.Visits
					out.timed += took
					const reps = 200
					begin = time.Now()
					for range reps {
						positionKey(g, st, seat)
					}
					out.keyed += reps
					out.keyTime += time.Since(begin)
				}
			}
		}
		res, err := state.Apply(g, st, seat, ev.Move)
		if err != nil {
			t.Error(err)
			return out
		}
		if res.GameEnded {
			break
		}
		st, seat = res.NewState, res.NextImpulseSeat
	}
	out.games++
	return out
}

type slotKey struct{}

// slot holds the probe of the one search of a context.
type slot struct{ p *tableProbe }

// tableStats adds up what the probes saw.
type tableStats struct {
	games, searches, visits, depth int
	// entered is the positions searched (each call of the search, leaves
	// included); again the ones searched before in the same search, this
	// pass (thisPass) or only in a pass before.
	entered, again, thisPass, earlier, leaves int
	// distinct is the positions a search holds, its largest maxDistinct.
	distinct, maxDistinct int
	// deep is the positions searched before at least as deep; hits the ones
	// of those whose stored bound answers the window, so the search would
	// stop there; leafHits those at depth 0, which save an evaluation only;
	// saved the positions examined below the outermost inner hits.
	deep, hits, leafHits, saved int
	// ordered is the inner positions that cut off on a move the table had
	// as best but the search did not try first; both saved, those positions
	// examined below the hits and before such a move, counted once.
	ordered, both int
	// inner is the inner positions searched; failHigh those that cut off,
	// cutFirst on the first move; suggested those a table would have a best
	// move for, agree those whose first move already was it.
	inner, failHigh, cutFirst, suggested, agree int
	// timing, without the probe, every tenth search.
	timedNodes, keyed int
	timed, keyTime    time.Duration
}

func (s *tableStats) add(o tableStats) {
	s.games += o.games
	s.searches += o.searches
	s.visits += o.visits
	s.depth += o.depth
	s.entered += o.entered
	s.again += o.again
	s.thisPass += o.thisPass
	s.earlier += o.earlier
	s.leaves += o.leaves
	s.distinct += o.distinct
	s.maxDistinct = max(s.maxDistinct, o.maxDistinct)
	s.deep += o.deep
	s.hits += o.hits
	s.leafHits += o.leafHits
	s.saved += o.saved
	s.ordered += o.ordered
	s.both += o.both
	s.inner += o.inner
	s.failHigh += o.failHigh
	s.cutFirst += o.cutFirst
	s.suggested += o.suggested
	s.agree += o.agree
	s.timedNodes += o.timedNodes
	s.keyed += o.keyed
	s.timed += o.timed
	s.keyTime += o.keyTime
}

func (s *tableStats) addSearch(p *tableProbe, ev bots.Evaluation) {
	c := p.count
	c.searches, c.visits, c.depth = 1, ev.Visits, ev.Depth
	c.distinct = len(p.seen)
	c.maxDistinct = len(p.seen)
	s.add(c)
}

func (s tableStats) String() string {
	pct := func(a, b int) string {
		if b == 0 {
			return "-"
		}
		return strconv.FormatFloat(100*float64(a)/float64(b), 'f', 1, 64) + "%"
	}
	per := func(a int) string { return strconv.FormatFloat(float64(a)/float64(max(s.searches, 1)), 'f', 0, 64) }
	var b strings.Builder
	fmt.Fprintf(&b, "  %d games, %d searches; depth %.2f, positions examined %s a search\n", s.games, s.searches,
		float64(s.depth)/float64(max(s.searches, 1)), per(s.visits))
	fmt.Fprintf(&b, "  searched %s a search (leaves %s); searched before in the same search %s (this pass %s, only a pass before %s)\n",
		per(s.entered), pct(s.leaves, s.entered), pct(s.again, s.entered), pct(s.thisPass, s.entered), pct(s.earlier, s.entered))
	fmt.Fprintf(&b, "  distinct positions a search %s, at most %d\n", per(s.distinct), s.maxDistinct)
	fmt.Fprintf(&b, "  before at least as deep %s; its bound answers %s (inner %s, leaves %s); positions examined below the inner ones %s of all examined\n",
		pct(s.deep, s.entered), pct(s.hits, s.entered), pct(s.hits-s.leafHits, s.entered), pct(s.leafHits, s.entered), pct(s.saved, s.visits))
	fmt.Fprintf(&b, "  inner positions: cut off %s, on the first move %s of those; a table's move for %s, already tried first in %s of those\n",
		pct(s.failHigh, s.inner), pct(s.cutFirst, s.failHigh), pct(s.suggested, s.inner), pct(s.agree, s.suggested))
	fmt.Fprintf(&b, "  cut off on the table's move, tried later: %s of inner; with those moves first and the hits, %s of all examined saved at most\n",
		pct(s.ordered, s.inner), pct(s.both, s.visits))
	if s.timedNodes > 0 && s.keyed > 0 {
		fmt.Fprintf(&b, "  time a position examined %.1f µs; a key from scratch %.2f µs",
			float64(s.timed.Microseconds())/float64(s.timedNodes), float64(s.keyTime.Nanoseconds())/1000/float64(s.keyed))
	}
	return b.String()
}

// entry is what a table would keep of a position: the depth it was searched
// to, the bounds found on its value, and its best reply.
type entry struct {
	depth        int
	lower, upper int
	best         uint64
	hasBest      bool
}

type frame struct {
	key                      uint64
	seat, depth, alpha, beta int
	nodes, children          int
	first, best              uint64
	bestV                    int
	hit, suggest             bool
	suggestion               uint64
	// last is the child searched last, entered with lastNodes positions
	// examined and lastSaved saved; savedAt is saved when this one was entered.
	last                 uint64
	lastNodes, lastSaved int
	savedAt              int
}

// tableProbe watches one search, keeping every position it completes as a
// table of unlimited size would.
type tableProbe struct {
	g     *catalog.CompiledGame
	seen  map[uint64]int // the pass a position was last entered in
	table map[uint64]entry
	stack []frame
	inHit int // the frame of the outermost hit, -1 for none
	count tableStats
}

func newTableProbe(g *catalog.CompiledGame) *tableProbe {
	return &tableProbe{g: g, seen: map[uint64]int{}, table: map[uint64]entry{}, inHit: -1}
}

const inf = 1 << 30

func (p *tableProbe) Enter(st *state.BoardState, seat, depth, alpha, beta, ply, nodes int) {
	key := positionKey(p.g, st, seat)
	pass := depth + ply
	c := &p.count
	c.entered++
	if depth == 0 {
		c.leaves++
	} else {
		c.inner++
	}
	if n := len(p.stack); n > 0 {
		parent := &p.stack[n-1]
		parent.children++
		if parent.children == 1 {
			parent.first = key
		}
		parent.last, parent.lastNodes, parent.lastSaved = key, nodes, c.both
	}
	if last, ok := p.seen[key]; ok {
		c.again++
		if last == pass {
			c.thisPass++
		} else {
			c.earlier++
		}
	}
	p.seen[key] = pass
	f := frame{key: key, seat: seat, depth: depth, alpha: alpha, beta: beta, nodes: nodes, bestV: -inf, savedAt: c.both}
	if e, ok := p.table[key]; ok {
		if e.depth >= depth {
			c.deep++
			if e.lower == e.upper || e.lower >= beta || e.upper <= alpha {
				c.hits++
				if depth == 0 {
					c.leafHits++
				} else if p.inHit < 0 {
					f.hit = true
					p.inHit = len(p.stack)
				}
			}
		}
		if depth > 0 && e.hasBest {
			f.suggest, f.suggestion = true, e.best
			c.suggested++
		}
	}
	p.stack = append(p.stack, f)
}

func (p *tableProbe) Leave(v, nodes int, out bool) {
	f := p.stack[len(p.stack)-1]
	p.stack = p.stack[:len(p.stack)-1]
	c := &p.count
	if f.hit && p.inHit == len(p.stack) {
		c.saved += nodes - f.nodes
		// What was saved inside counts once, in the whole.
		c.both += (nodes - f.nodes) - (c.both - f.savedAt)
		p.inHit = -1
	}
	if n := len(p.stack); n > 0 {
		parent := &p.stack[n-1]
		pv := v
		if parent.seat != f.seat {
			pv = -v
		}
		if pv > parent.bestV {
			parent.bestV, parent.best = pv, f.key
		}
	}
	if out {
		return
	}
	if f.depth > 0 {
		if v >= f.beta {
			c.failHigh++
			if f.children == 1 {
				c.cutFirst++
			}
			// Cut off by the table's move, tried after others: the positions
			// examined before it (its own Apply aside) would have been saved,
			// those saved within them already counted.
			if f.suggest && f.children > 1 && f.last == f.suggestion && p.inHit < 0 {
				c.ordered++
				c.both += (f.lastNodes - 1 - f.nodes) - (f.lastSaved - f.savedAt)
			}
		}
		if f.suggest && f.children > 0 && f.first == f.suggestion {
			c.agree++
		}
	}
	e, ok := p.table[f.key]
	if ok && e.depth > f.depth {
		return
	}
	if !ok || e.depth < f.depth {
		e = entry{depth: f.depth, lower: -inf, upper: inf}
	}
	switch {
	case v <= f.alpha:
		e.upper = min(e.upper, v)
	case v >= f.beta:
		e.lower = max(e.lower, v)
	default:
		e.lower, e.upper = v, v
	}
	if f.children > 0 {
		e.best, e.hasBest = f.best, true
	}
	p.table[f.key] = e
}

// positionKey hashes what makes st the position it is for a search: see
// TestMinimaxTableReport.
func positionKey(g *catalog.CompiledGame, st *state.BoardState, seat int) uint64 {
	b := binary.AppendUvarint(nil, uint64(seat))
	for _, id := range g.Board.Positions() {
		for _, o := range st.Stack(id) {
			b = append(b, o.Color...)
			b = append(b, ':')
			b = append(b, o.Piece...)
			b = append(b, ',')
		}
		b = append(b, ';')
	}
	res := st.Reserves()
	for _, color := range slices.Sorted(maps.Keys(res)) {
		for _, piece := range slices.Sorted(maps.Keys(res[color])) {
			b = fmt.Appendf(b, "%s:%s=%d,", color, piece, res[color][piece])
		}
	}
	if tp := st.Turn(); tp != nil {
		b = fmt.Appendf(b, "|%d.%d.%v", tp.Part, tp.Made, tp.Pieces)
	}
	cs := st.Counters()
	for _, k := range slices.Sorted(maps.Keys(cs)) {
		b = fmt.Appendf(b, "|%s=%d", k, cs[k])
	}
	b = fmt.Appendf(b, "|%d", st.Passes())
	if x := st.Ext(); x != nil {
		raw, err := json.Marshal(x)
		if err == nil {
			var m map[string]json.RawMessage
			if json.Unmarshal(raw, &m) == nil && m["seen"] != nil {
				// Chess: its own key for repetition, last in seen.
				var seen []string
				_ = json.Unmarshal(m["seen"], &seen)
				if len(seen) > 0 {
					b = append(b, seen[len(seen)-1]...)
				}
				b = append(b, m["promoted"]...)
			} else {
				b = append(b, raw...)
			}
		}
	}
	h := fnv.New64a()
	_, _ = h.Write(b)
	return h.Sum64()
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
