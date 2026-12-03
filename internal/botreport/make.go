package botreport

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/version"
)

// Options are how a report is made.
type Options struct {
	Seed int64
	// Workers is how many searches run at once (default 1).
	Workers int
	// Deep adds steadiness at 16 times the playouts.
	Deep bool
	// Iterations bounds MCTS by playouts rather than by its second, so that the
	// report repeats to the number; Nodes is minimax's budget (default the
	// bot's).
	Iterations, Nodes int
	// Progress, when set, is told what is being measured.
	Progress func(stage string)
	// Shared, when set, says the report shares the machine with other work, as
	// on a server. It is then made on the caller's goroutine alone (one worker),
	// and leaves out what would be said of the whole process: allocations, the
	// processor and the Go it was built with.
	Shared *Shared
}

// Shared is how a report gets on with a server's other work.
type Shared struct {
	// GiveWay is called before each search and each ply, never while something
	// is timed. An error ends the report.
	GiveWay func(context.Context) error
	// Beside is how many other searches are running.
	Beside func() int
}

const (
	// randomGames are played through the guide, to at most randomCap plies.
	randomGames = 20
	randomCap   = 1000
	// sampledGames of them give the positions the bots are run on.
	sampledGames = 2
	// eighths of a game are where positions are taken for the heuristic; every
	// second one is a phase.
	eighths = 8
	// callCount is how many times each call of the rules is timed.
	callCount = 300
	// minimaxNodes is the minimax bot's budget.
	minimaxNodes = 30000
	// rescoring is how many times that budget may be spent on scoring every root
	// selection exactly (MinimaxDecision.ScoredDepth).
	rescoring = 8
	// mctsSeeds and minimaxSeeds search a position for steadiness.
	mctsSeeds, minimaxSeeds = 6, 4
	// selfPlies is the longest game of a bot against itself, at a tenth of its
	// budget, and repeatWindow the plies a piece may come back within. A game
	// whose decisions are slow is stopped after selfTime, unless the report is
	// to repeat (Options.Iterations).
	selfPlies, repeatWindow = 100, 12
	selfTime                = 20 * time.Second
)

// Make makes the report of game.
func Make(ctx context.Context, game *catalog.CompiledGame, o Options) (*Report, error) {
	began := time.Now()
	if o.Workers < 1 || o.Shared != nil {
		o.Workers = 1
	}
	if o.Nodes < 1 {
		o.Nodes = minimaxNodes
	}
	m := &maker{game: game, o: o, r: &Report{
		Game: game.Definition.ID, Title: game.Definition.Title(), Version: game.Definition.Version, Engine: version.Engine,
		Seed: o.Seed, Settings: game.Definition.Bots, Findings: []Finding{},
		Host: Host{CPU: cpuName(), Go: runtime.Version() + " " + runtime.GOOS + "/" + runtime.GOARCH, CPUs: runtime.GOMAXPROCS(0), Workers: o.Workers},
	}}
	if o.Shared != nil {
		m.r.Host.CPU, m.r.Host.Go = "", ""
	}
	m.hooks()
	for _, stage := range []struct {
		name string
		run  func(context.Context) error
	}{
		{"random games", m.random},
		{"the rules' calls", m.calls},
		{"hidden information", m.hidden},
		{"the bots at each position", m.decisions},
		{"steadiness", m.steadiness},
		{"games of each bot against itself", m.repetition},
	} {
		if o.Progress != nil {
			o.Progress(stage.name)
		}
		if err := stage.run(ctx); err != nil {
			return nil, err
		}
		// A search whose context ends answers with its best so far, and no error.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	m.r.Findings = findings(m.r)
	m.r.finite()
	m.r.Seconds = time.Since(began).Seconds()
	return m.r, nil
}

// maker is a report being made.
type maker struct {
	game *catalog.CompiledGame
	o    Options
	r    *Report
	// rules is the game's ruleset (nil for a declared game), and packed says it
	// searches for itself.
	rules  state.Ruleset
	packed bool
	// phases are the random games' positions at each phase, and at the ones the
	// bots are run on (r.Positions has the same order).
	phases [][]sample
	at     []sample
}

// giveWay lets a server's other work go first, and is an error once ctx ends.
func (m *maker) giveWay(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s := m.o.Shared; s != nil && s.GiveWay != nil {
		return s.GiveWay(ctx)
	}
	return nil
}

// sample is a position of a random game.
type sample struct {
	st            *state.BoardState
	seat          int
	legal, guided []state.Selection
}

// seed is a seed of the report's own for the thing the numbers name, never 0,
// which the bots take for the clock.
func (m *maker) seed(of ...int) int64 {
	h := uint64(m.o.Seed)*0x9E3779B97F4A7C15 + 0x484
	for _, n := range of {
		h ^= uint64(n) + 0x9E3779B97F4A7C15 + h<<6 + h>>2
		h *= 0xBF58476D1CE4E5B9
		h ^= h >> 29
	}
	return int64(h>>2) + 1
}

// What each kind of seed is for (the first number of seed).
const (
	seedStart = iota
	seedRandom
	seedCalls
	seedHidden
	seedTactical
	seedMCTS
	seedMinimax
	seedSelf
)

// hooks finds what the game has for a search.
func (m *maker) hooks() {
	r := m.r
	r.Hooks = []string{}
	add := func(name string, ok bool) {
		if ok {
			r.Hooks = append(r.Hooks, name)
		}
	}
	m.rules, _ = state.RulesetOf(m.game)
	_, m.packed = state.SearcherOf(m.game)
	// A game of patience has three of them from the engine (ADR 0122).
	patience := m.rules == nil && m.game.Patience != nil
	_, ok := m.rules.(state.Heuristic)
	add("Heuristic", ok || patience)
	_, ok = m.rules.(state.BotGuide)
	add("BotGuide", ok || patience)
	_, ok = m.rules.(state.Weigher)
	add("Weigher", ok)
	_, ok = m.rules.(state.Searchable)
	add("Searchable", ok || patience)
	add("HiddenInfo", state.HasSecrets(m.game))
	_, ok = m.rules.(state.RepetitionGuard)
	add("RepetitionGuard", ok)
	add("Searcher", m.packed)
	if m.packed {
		r.LeftOut = []string{
			"the hooks, the guide and WorthSearching", "the heuristic", "Determinize",
			"the tactical filter's counts", "MCTS's tree depth, playout lengths and cut-offs",
			"minimax's depth, its passes and the spread of its scores",
		}
	}
}

// random plays the random games, keeps the positions to be measured, and
// values them as the games end.
func (m *maker) random(ctx context.Context) error {
	r := m.r
	r.Random = RandomGames{Games: randomGames, Cap: randomCap, Endings: map[string]int{}}
	m.phases = make([][]sample, len(phaseNames))
	if r.has("Heuristic") {
		r.Heuristic = &Heuristic{Min: math.Inf(1), Max: math.Inf(-1)}
	}
	var lengths []int
	for g := range randomGames {
		states, seats, end, err := m.randomGame(ctx, g)
		if err != nil {
			return err
		}
		n := len(states)
		if n == 0 {
			return fmt.Errorf("botreport: %s offers nothing to play at its start", r.Game)
		}
		lengths = append(lengths, n)
		reason := end.reason
		switch {
		case end.capped:
			r.Random.Capped++
			reason = "still going"
		case end.winner == 0:
			r.Random.NoWinner++
		}
		r.Random.Endings[reason]++
		for k := range eighths {
			i := n * k / eighths
			if k%2 == 0 {
				m.phases[k/2] = append(m.phases[k/2], m.sample(states[i], seats[i]))
				if g < sampledGames {
					m.choose(g, k/2, states, seats, i)
				}
			}
			if r.Heuristic != nil {
				m.value(states[i], end.winner, k >= eighths/2)
			}
		}
		if r.Heuristic != nil && end.winner != 0 {
			r.Heuristic.Finished++
			if m.valuedForWinner(end.st, end.winner) {
				r.Heuristic.ForWinner++
			}
		}
	}
	slices.Sort(lengths)
	r.Random.Shortest, r.Random.Median, r.Random.Longest = lengths[0], lengths[len(lengths)/2], lengths[len(lengths)-1]
	m.describePhases()
	return nil
}

// ending is how a random game ended.
type ending struct {
	st     *state.BoardState
	winner int
	reason string
	capped bool
}

// randomGame plays random game g and returns the position and the seat before
// every ply.
func (m *maker) randomGame(ctx context.Context, g int) (states []*state.BoardState, seats []int, end ending, err error) {
	st, err := state.InitialStateSeeded(m.game, uint64(m.seed(seedStart, g)))
	if err != nil {
		return nil, nil, ending{}, err
	}
	rng := rand.New(rand.NewSource(m.seed(seedRandom, g)))
	seat := state.StartSeat(m.game, st)
	for len(states) < randomCap {
		if err := m.giveWay(ctx); err != nil {
			return nil, nil, ending{}, err
		}
		legal := state.LegalSelections(m.game, st, seat)
		if len(legal) == 0 {
			return states, seats, ending{st: st, reason: "no legal moves"}, nil
		}
		states, seats = append(states, st), append(seats, seat)
		guided := state.GuidedMoves(m.game, st, seat, legal)
		res, err := state.Apply(m.game, st, seat, guided[rng.Intn(len(guided))])
		if err != nil {
			return nil, nil, ending{}, fmt.Errorf("botreport: a legal selection of %s was refused: %w", m.r.Game, err)
		}
		st, seat = res.NewState, res.NextImpulseSeat
		if res.GameEnded {
			end := ending{st: st, reason: res.EndReason}
			if res.WinnerSeat != nil {
				end.winner = *res.WinnerSeat
			}
			return states, seats, end, nil
		}
	}
	return states, seats, ending{st: st, capped: true}, nil
}

func (m *maker) sample(st *state.BoardState, seat int) sample {
	legal := state.LegalSelections(m.game, st, seat)
	return sample{st: st, seat: seat, legal: legal, guided: state.GuidedMoves(m.game, st, seat, legal)}
}

// choose takes the position at i, or the first after it where a bot has
// something to search, for the bots to be run on.
func (m *maker) choose(g, phase int, states []*state.BoardState, seats []int, i int) {
	s, at := m.sample(states[i], seats[i]), i
	for k := i; k < len(states); k++ {
		c := m.sample(states[k], seats[k])
		if len(c.guided) > 1 && state.WorthSearching(m.game, c.st) {
			s, at = c, k
			break
		}
	}
	m.at = append(m.at, s)
	m.r.Positions = append(m.r.Positions, Position{Game: g + 1, Phase: phaseNames[phase], Ply: at, Seat: s.seat, Legal: len(s.legal), Guided: len(s.guided)})
}

// value values a position of a game that winner went on to win (0 for nobody);
// late says it is from halfway on.
func (m *maker) value(st *state.BoardState, winner int, late bool) {
	h := m.r.Heuristic
	vals := map[int]float64{}
	sum := 0.0
	for _, sd := range m.game.Definition.Seats {
		v, _ := state.HeuristicValue(m.game, st, sd.Seat)
		vals[sd.Seat] = v
		sum += v
		h.Values++
		if !(v >= -1 && v <= 1) {
			h.Outside++
		}
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			h.Min, h.Max = min(h.Min, v), max(h.Max, v)
		}
	}
	if len(vals) == 2 {
		h.Pairs++
		if math.Abs(sum) < 1e-6 {
			h.Opposite++
		}
	}
	if winner == 0 || !late {
		return
	}
	for seat, v := range vals {
		if seat != winner {
			h.Asked++
			if vals[winner] > v {
				h.Foretold++
			}
		}
	}
}

func (m *maker) valuedForWinner(st *state.BoardState, winner int) bool {
	w, _ := state.HeuristicValue(m.game, st, winner)
	for _, sd := range m.game.Definition.Seats {
		if v, _ := state.HeuristicValue(m.game, st, sd.Seat); sd.Seat != winner && v >= w {
			return false
		}
	}
	return true
}

func (m *maker) describePhases() {
	guide, guided := m.rules.(state.BotGuide)
	for i, samples := range m.phases {
		p := Phase{Phase: phaseNames[i], Positions: len(samples)}
		var legal, kept []int
		for _, s := range samples {
			legal, kept = append(legal, len(s.legal)), append(kept, len(s.guided))
			if !state.WorthSearching(m.game, s.st) {
				p.NotWorth++
			}
			if len(s.legal) < 2 || !m.r.has("BotGuide") {
				continue
			}
			p.Asked++
			n := len(s.guided)
			if guided {
				n = len(guide.GuideMoves(m.game, s.st, s.seat, s.legal))
			}
			switch n {
			case 0:
				p.GuideNone++
			case len(s.legal):
				p.GuideAll++
			}
		}
		p.Legal = rangeOf(legal)
		if m.r.has("BotGuide") {
			k := rangeOf(kept)
			p.Guided = &k
		}
		m.r.Phases = append(m.r.Phases, p)
	}
}

// calls times the rules' calls over the phases' positions.
func (m *maker) calls(ctx context.Context) error {
	all := slices.Concat(m.phases...)
	rng := rand.New(rand.NewSource(m.seed(seedCalls)))
	for _, c := range []struct {
		name string
		ok   bool
		call func(s sample)
	}{
		{"LegalSelections", true, func(s sample) { state.LegalSelections(m.game, s.st, s.seat) }},
		{"Apply", true, func(s sample) { _, _ = state.Apply(m.game, s.st, s.seat, s.guided[rng.Intn(len(s.guided))]) }},
		{"GuideMoves", m.r.has("BotGuide"), func(s sample) { state.GuidedMoves(m.game, s.st, s.seat, s.legal) }},
		{"Weigh", m.r.has("Weigher"), func(s sample) { m.rules.(state.Weigher).Weigh(m.game, s.st, s.seat, s.guided) }},
		{"Heuristic", m.r.has("Heuristic"), func(s sample) { state.HeuristicValue(m.game, s.st, s.seat) }},
	} {
		if err := m.giveWay(ctx); err != nil {
			return err
		}
		if !c.ok {
			continue
		}
		var before, after runtime.MemStats
		if m.o.Shared == nil {
			runtime.ReadMemStats(&before)
		}
		start := time.Now()
		for i := range callCount {
			c.call(all[i%len(all)])
		}
		call := Call{Name: c.name, Calls: callCount, Micros: float64(time.Since(start).Nanoseconds()) / 1000 / callCount}
		if m.o.Shared == nil {
			runtime.ReadMemStats(&after)
			allocs := float64(after.Mallocs-before.Mallocs) / callCount
			call.Allocs = &allocs
		}
		m.r.Calls = append(m.r.Calls, call)
	}
	return nil
}

// hidden checks Determinize on the phases' positions.
func (m *maker) hidden(ctx context.Context) error {
	if !m.r.has("HiddenInfo") {
		return nil
	}
	h := &Hidden{}
	m.r.Hidden = h
	for i, s := range slices.Concat(m.phases...) {
		if err := m.giveWay(ctx); err != nil {
			return err
		}
		h.Positions++
		view, legal := doc(state.Public(m.game, s.st, s.seat)), keys(s.legal)
		viewOK, legalOK, worlds := true, true, map[string]bool{}
		for k := range 3 {
			d := state.Determinize(m.game, s.st, s.seat, rand.New(rand.NewSource(m.seed(seedHidden, i, k))))
			worlds[doc(d)] = true
			viewOK = viewOK && doc(state.Public(m.game, d, s.seat)) == view
			legalOK = legalOK && slices.Equal(keys(state.LegalSelections(m.game, d, s.seat)), legal)
		}
		if !viewOK {
			h.ViewChanged++
		}
		if !legalOK {
			h.LegalChanged++
		}
		if len(worlds) > 1 {
			h.Differ++
		}
	}
	return nil
}

// doc is a position as it is stored.
func doc(st *state.BoardState) string {
	raw, err := json.Marshal(st)
	if err != nil {
		return err.Error()
	}
	return string(raw)
}

// keys name sels, in order of name: the order of a list is nothing a seat sees.
func keys(sels []state.Selection) []string {
	out := make([]string, len(sels))
	for i, s := range sels {
		out[i] = s.Key()
	}
	slices.Sort(out)
	return out
}

// decisions runs each bot at each position.
func (m *maker) decisions(ctx context.Context) error {
	r := m.r
	n := len(m.at)
	r.Tactical, r.MCTS, r.Minimax = make([]TacticalDecision, n), make([]MCTSDecision, n), make([]MinimaxDecision, n)
	return m.each(ctx, 3*n, func(i int) (err error) {
		p := i / 3
		switch i % 3 {
		case 0:
			r.Tactical[p], err = m.tactical(ctx, p)
		case 1:
			r.MCTS[p], err = m.mcts(ctx, p)
		case 2:
			r.Minimax[p], err = m.minimax(ctx, p)
		}
		return err
	})
}

// each runs do for 0 to n-1 on the report's workers: on the caller's own
// goroutine when there is one.
func (m *maker) each(ctx context.Context, n int, do func(i int) error) error {
	if m.o.Workers == 1 {
		for i := range n {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := do(i); err != nil {
				return err
			}
		}
		return nil
	}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		next  int
		first error
	)
	for range min(m.o.Workers, n) {
		wg.Go(func() {
			for {
				mu.Lock()
				i := next
				next++
				stop := i >= n || first != nil
				mu.Unlock()
				if stop {
					return
				}
				err := ctx.Err()
				if err == nil {
					err = do(i)
				}
				if err != nil {
					mu.Lock()
					first = err
					mu.Unlock()
					return
				}
			}
		})
	}
	wg.Wait()
	return first
}

// search runs bot at position p, and says what it did.
func (m *maker) search(ctx context.Context, p int, bot bots.Bot) (bots.Evaluation, bots.SearchStats, error) {
	var stats bots.SearchStats
	if err := m.giveWay(ctx); err != nil {
		return bots.Evaluation{}, stats, err
	}
	if sh := m.o.Shared; sh != nil && sh.Beside != nil {
		before := sh.Beside()
		defer func() {
			m.r.Host.Searches++
			if before+sh.Beside() > 0 {
				m.r.Host.Beside++
			}
		}()
	}
	ctx = bots.WithStats(ctx, &stats)
	s := m.at[p]
	if e, ok := bot.(bots.Evaluator); ok {
		ev, err := e.Evaluate(ctx, m.game, s.st, s.seat, s.guided)
		return ev, stats, err
	}
	mv, err := bot.Choose(ctx, m.game, s.st, s.seat, s.guided)
	return bots.Evaluation{Move: mv}, stats, err
}

func (m *maker) tactical(ctx context.Context, p int) (TacticalDecision, error) {
	_, stats, err := m.search(ctx, p, bots.NewTactical(m.seed(seedTactical, p)))
	return TacticalDecision{Position: p, Millis: millis(stats.Elapsed), Decided: stats.Decided, Filter: stats.Filter}, err
}

// mctsBot is the MCTS bot of a player, or bounded by playouts when there are any.
func (m *maker) mctsBot(playouts int, seed int64) bots.Bot {
	return bots.NewMCTS(bots.MCTSOptions{MaxIterations: playouts, Seed: seed})
}

func (m *maker) minimaxBot(nodes int, seed int64) bots.Bot {
	return bots.NewMinimax(bots.MinimaxOptions{NodeBudget: nodes, Seed: seed})
}

func (m *maker) mcts(ctx context.Context, p int) (MCTSDecision, error) {
	ev, stats, err := m.search(ctx, p, m.mctsBot(m.o.Iterations, m.seed(seedMCTS, p)))
	d := MCTSDecision{
		Position: p, Decided: stats.Decided, Millis: millis(stats.Elapsed), FilterMillis: millis(stats.FilterTime),
		Win: ev.WinRate, Visits: []int{},
	}
	switch {
	case stats.MCTS != nil:
		s := stats.MCTS
		d.Candidates, d.Playouts, d.Never, d.BestLine = s.Candidates, s.Playouts, s.Untried, s.BestLine
		d.CutOff, d.Cap, d.ByHeuristic = s.CutOff, s.PlayoutCap, s.ByHeuristic
		d.MeanPlies = share(s.PlayoutPlies, s.Playouts)
		d.Visits = append(d.Visits, s.Visits[:min(4, len(s.Visits))]...)
		for _, v := range s.Visits {
			if v == 1 {
				d.Once++
			}
		}
	case stats.Decided == bots.SearchedInRules:
		d.Candidates, d.Playouts = len(m.at[p].guided), ev.Visits
		for _, a := range ev.Alternatives {
			d.Visits = append(d.Visits, a.Visits)
		}
	}
	d.PerCandidate = share(d.Playouts, d.Candidates)
	return d, err
}

func (m *maker) minimax(ctx context.Context, p int) (MinimaxDecision, error) {
	seed := m.seed(seedMinimax, p)
	ev, stats, err := m.search(ctx, p, m.minimaxBot(m.o.Nodes, seed))
	d := MinimaxDecision{Position: p, Decided: stats.Decided, Millis: millis(stats.Elapsed), Win: ev.WinRate, Positions: ev.Visits}
	s := stats.Minimax
	if err != nil || s == nil {
		return d, err
	}
	d.Whole, d.MaxDepth, d.Forced, d.Positions, d.Leaf = s.Whole, s.MaxDepth, s.Forced, s.Positions, s.Leaf
	for _, pass := range s.Passes {
		if !pass.Whole {
			d.CutShort += pass.Positions
			if !pass.Kept {
				d.ThrownAway += pass.Positions
			}
		}
	}
	d.spread(s.Scores)
	if 2*d.TiedAtMost > d.Moves && 2*d.Tied <= d.Moves && m.r.Positions[p].Phase != phaseNames[0] {
		// A selection past the best few is only shown to be no better than
		// them, so it may tie or not: score them all, as deep as the budget for
		// that allows.
		_, again, err := m.search(ctx, p, bots.NewMinimax(bots.MinimaxOptions{
			NodeBudget: rescoring * m.o.Nodes, MaxDepth: s.Whole, Seed: seed, Unordered: true,
		}))
		if err != nil {
			return d, err
		}
		if again.Minimax != nil && len(again.Minimax.Scores) > 0 {
			d.spread(again.Minimax.Scores)
			d.Scored, d.ScoredDepth = true, again.Minimax.Whole
		}
	}
	return d, nil
}

// spread fills in how scores spread.
func (d *MinimaxDecision) spread(scores []bots.RootStat) {
	d.Moves, d.Tied, d.TiedAtMost, d.Won, d.Lost = len(scores), 0, 0, false, len(scores) > 0
	levels := map[int]bool{}
	best := math.MinInt
	for _, s := range scores {
		best = max(best, s.Score)
		levels[s.Score] = true
		d.Won = d.Won || s.Won
		d.Lost = d.Lost && s.Lost
	}
	for _, s := range scores {
		if s.Score == best {
			d.TiedAtMost++
			if s.Exact {
				d.Tied++
			}
		}
	}
	d.Levels = len(levels)
}

// seeded is a search of position p with a seed of its own.
type seeded struct {
	p   int
	bot func() bots.Bot
	ev  bots.Evaluation
}

// steadiness searches the positions halfway with several seeds, at a budget
// counted in playouts or positions, and one seed of each bot twice.
func (m *maker) steadiness(ctx context.Context) error {
	r := m.r
	times := []int{1, 4}
	if m.o.Deep {
		times = append(times, 16)
	}
	var runs []*seeded
	run := func(p int, bot func() bots.Bot) *seeded {
		s := &seeded{p: p, bot: bot}
		runs = append(runs, s)
		return s
	}
	// The runs of each SteadyRun, and the two of each ReproducibleCheck.
	sets := map[*SteadyRun][]*seeded{}
	twice := map[string][][2]*seeded{}
	add := func(bot string, p, budget int, times []int, seeds, kind int, build func(budget int, seed int64) bots.Bot) {
		st := Steadiness{Bot: bot, Position: p, Runs: make([]SteadyRun, len(times))}
		for i, t := range times {
			sr := &st.Runs[i]
			*sr = SteadyRun{Times: t, Budget: t * budget, Seeds: seeds}
			for k := range seeds {
				mk := func() bots.Bot { return build(t*budget, m.seed(kind, p, k+1)) }
				first := run(p, mk)
				sets[sr] = append(sets[sr], first)
				if i == 0 && k == 0 {
					twice[bot] = append(twice[bot], [2]*seeded{first, run(p, mk)})
				}
			}
		}
		r.Steadiness = append(r.Steadiness, st)
	}
	for p, pos := range r.Positions {
		if pos.Phase != "1/2" {
			continue
		}
		mk := func() bots.Bot { return bots.NewTactical(m.seed(seedTactical, p)) }
		twice["tactical"] = append(twice["tactical"], [2]*seeded{run(p, mk), run(p, mk)})
		if d := r.MCTS[p]; d.Playouts > 0 {
			add("mcts", p, d.Playouts, times, mctsSeeds, seedMCTS, m.mctsBot)
		}
		if d := r.Minimax[p]; d.Positions > 0 {
			add("minimax", p, m.o.Nodes, times[:1], minimaxSeeds, seedMinimax, m.minimaxBot)
		}
	}
	err := m.each(ctx, len(runs), func(i int) (err error) {
		runs[i].ev, _, err = m.search(ctx, runs[i].p, runs[i].bot())
		return err
	})
	if err != nil {
		return err
	}
	for i := range r.Steadiness {
		for k := range r.Steadiness[i].Runs {
			sr := &r.Steadiness[i].Runs[k]
			chosen := map[string]int{}
			for _, s := range sets[sr] {
				key := s.ev.Move.Key()
				chosen[key]++
				sr.Same = max(sr.Same, chosen[key])
			}
			sr.Choices = len(chosen)
		}
	}
	for _, bot := range []string{"tactical", "minimax", "mcts"} {
		c := ReproducibleCheck{Bot: bot, Positions: len(twice[bot])}
		for _, pair := range twice[bot] {
			a, b := pair[0].ev, pair[1].ev
			if a.Move.Key() == b.Move.Key() && a.WinRate == b.WinRate && a.Visits == b.Visits {
				c.Same++
			}
		}
		if c.Positions > 0 {
			r.Repeats = append(r.Repeats, c)
		}
	}
	return nil
}

// repetition plays a short game of each bot against itself at a tenth of its
// budget, without the guard against repetition, as a batch does.
func (m *maker) repetition(ctx context.Context) error {
	r := m.r
	var playouts []int
	for _, d := range r.MCTS {
		if d.Playouts > 0 {
			playouts = append(playouts, d.Playouts)
		}
	}
	r.Repetition = []Repetition{{Bot: "tactical"}, {Bot: "minimax", Budget: max(1, m.o.Nodes/10)}}
	if len(playouts) > 0 {
		r.Repetition = append(r.Repetition, Repetition{Bot: "mcts", Budget: max(1, rangeOf(playouts).Median/10)})
	}
	return m.each(ctx, len(r.Repetition), func(i int) error { return m.selfPlay(ctx, &r.Repetition[i], i) })
}

func (m *maker) selfPlay(ctx context.Context, rep *Repetition, n int) error {
	seed := m.seed(seedSelf, n)
	var bot bots.Bot
	switch rep.Bot {
	case "tactical":
		bot = bots.NewTactical(seed)
	case "minimax":
		bot = m.minimaxBot(rep.Budget, seed)
	case "mcts":
		bot = m.mctsBot(rep.Budget, seed)
	}
	st, err := state.InitialStateSeeded(m.game, uint64(m.seed(seedStart, 0)))
	if err != nil {
		return err
	}
	guard, guarded := state.RepetitionGuardOf(m.game)
	rep.Guard = guarded
	// stood is how each seat's pieces stood before each ply, and had the
	// arrangements a room would remember of it (session.avoidShuffles).
	stood, had := map[int][]string{}, map[int][]string{}
	key := func(st *state.BoardState, seat int) string {
		if guarded {
			return guard.RepeatKey(m.game, st, seat)
		}
		return m.arrangement(st, seat)
	}
	seat := state.StartSeat(m.game, st)
	began := time.Now()
	for rep.Plies < selfPlies && (m.o.Iterations > 0 || time.Since(began) < selfTime) {
		// Waiting for others is not the game's time.
		asked := time.Now()
		if err := m.giveWay(ctx); err != nil {
			return err
		}
		began = began.Add(time.Since(asked))
		legal := state.LegalSelections(m.game, st, seat)
		if len(legal) == 0 {
			break
		}
		for _, sd := range m.game.Definition.Seats {
			stood[sd.Seat] = append(stood[sd.Seat], key(st, sd.Seat))
		}
		guided := state.GuidedMoves(m.game, st, seat, legal)
		mv, err := bot.Choose(ctx, m.game, st, seat, guided)
		if err != nil {
			return err
		}
		if guarded {
			now := key(st, seat)
			if k := had[seat]; len(k) == 0 || k[len(k)-1] != now {
				had[seat] = append(k, now)
				if over := len(had[seat]) - repeatWindow; over > 0 {
					had[seat] = had[seat][over:]
				}
			}
			for _, s := range legal {
				rep.Listed++
				if !guard.Repositions(s) {
					continue
				}
				if res, err := state.Apply(m.game, st, seat, s); err == nil && slices.Contains(had[seat], key(res.NewState, seat)) {
					rep.CutListed++
					if s.Key() == mv.Key() {
						rep.CutChosen++
					}
				}
			}
		}
		res, err := state.Apply(m.game, st, seat, mv)
		if err != nil {
			return fmt.Errorf("botreport: a legal selection of %s was refused: %w", m.r.Game, err)
		}
		rep.Plies++
		if back := stood[seat]; key(res.NewState, seat) != back[len(back)-1] &&
			slices.Contains(back[max(0, len(back)-repeatWindow):], key(res.NewState, seat)) {
			rep.Back++
		}
		st, seat = res.NewState, res.NextImpulseSeat
		if res.GameEnded {
			break
		}
	}
	return nil
}

// arrangement is where seat's pieces stand on the board.
func (m *maker) arrangement(st *state.BoardState, seat int) string {
	sd, _ := m.game.Seat(seat)
	var lines []string
	for _, id := range st.Occupied() {
		for i, o := range st.Stack(id) {
			if o.Color == sd.Color || slices.Contains(sd.Colors, o.Color) {
				lines = append(lines, fmt.Sprintf("%s %d %s %s", id, i, o.Piece, o.Color))
			}
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

// rangeOf is the range of vals.
func rangeOf(vals []int) Range {
	if len(vals) == 0 {
		return Range{}
	}
	v := slices.Sorted(slices.Values(vals))
	return Range{Min: v[0], Median: v[len(v)/2], Max: v[len(v)-1]}
}

// medianOf is the median of vals.
func medianOf(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	v := slices.Sorted(slices.Values(vals))
	if n := len(v); n%2 == 0 {
		return (v[n/2-1] + v[n/2]) / 2
	}
	return v[len(v)/2]
}

func millis(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// cpuName is what the system calls its processor, or its architecture.
func cpuName() string {
	if raw, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "model name" {
				return strings.TrimSpace(v)
			}
		}
	}
	return runtime.GOARCH
}
