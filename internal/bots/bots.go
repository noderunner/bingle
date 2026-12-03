// Package bots provides built-in computer opponents that work for any game
// the engine can express: they only use the engine's generic LegalMoves /
// Apply API, never game-specific knowledge.
//
//   - "random":   uniformly random legal move.
//   - "tactical": plays a move that wins immediately if there is one, avoids
//     moves that hand the opponent an immediate win, otherwise random.
//   - "mcts":     Monte-Carlo tree search (UCT) with random playouts, over
//     the tactically safe moves, under a time budget. A game that weighs
//     its selections (state.Weigher) has its playouts drawn by weight and
//     its tree lean towards the heavy ones.
//
// They exist so a human (or a model under training) can play a game alone,
// and as baseline opponents for evaluating learned policies.
package bots

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/engine/state"
)

// Bot chooses a move for a seat.
type Bot interface {
	// ID is the stable identifier clients use to request this bot.
	ID() string
	// Label is a short human-readable name.
	Label() string
	// Description says how it plays.
	Description() string
	// Choose picks one of legal (which must be non-empty and is the full
	// set of legal moves for seat in st).
	Choose(ctx context.Context, game *catalog.CompiledGame, st *state.BoardState, seat int, legal []state.Selection) (state.Selection, error)
}

// Evaluation is a bot's assessment of a position: the move it would play and
// how good it thinks it is.
type Evaluation struct {
	Move state.Selection
	// Heuristic is true when WinRate is a squashed heuristic score rather
	// than a probability estimate (the minimax bot).
	Heuristic bool
	// WinRate is the chosen move's estimated chance of winning for the
	// side to move, in [0, 1] (draws count one half).
	WinRate float64
	// Visits is the number of simulations behind the estimate (0 when the
	// move was decided without search, e.g. an immediate win).
	Visits int
	// Depth is how many plies deep the minimax bot's last counted pass
	// searched (0 for the other bots).
	Depth int
	// Alternatives are the best few moves with their estimates, best first
	// (including the chosen move).
	Alternatives []Candidate
}

// Candidate is one move with its estimate.
type Candidate struct {
	Move    state.Selection
	WinRate float64
	Visits  int
}

// Evaluator is implemented by bots that can say how good a position is, not
// only what to play.
type Evaluator interface {
	Evaluate(ctx context.Context, game *catalog.CompiledGame, st *state.BoardState, seat int, legal []state.Selection) (Evaluation, error)
}

// ErrNoMoves is returned by Choose when legal is empty.
var ErrNoMoves = errors.New("bots: no legal moves")

// Info describes a registered bot for listings.
type Info struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Registry holds the available bots by ID.
type Registry struct {
	mu    sync.RWMutex
	bots  map[string]Bot
	order []string // registration order, roughly increasing strength
}

// NewRegistry returns a registry with the built-in bots registered.
func NewRegistry() *Registry {
	r := &Registry{bots: map[string]Bot{}}
	r.Register(NewRandom(0))
	r.Register(NewTactical(0))
	r.Register(NewMinimax(MinimaxOptions{}))
	r.Register(NewMCTS(MCTSOptions{}))
	return r
}

// Register adds (or replaces) a bot.
func (r *Registry) Register(b Bot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.bots[b.ID()]; !exists {
		r.order = append(r.order, b.ID())
	}
	r.bots[b.ID()] = b
}

// Make returns a fresh instance of the built-in bot id seeded with seed
// (0 = clock), for callers that need reproducible, independent bots such as
// training environments.
func Make(id string, seed int64) (Bot, bool) {
	return MakeConfigured(id, seed, Config{})
}

// Config tunes bots built by MakeConfigured: the search options a batch and a
// match may set, each for the one bot that has it. A zero (or false) keeps the
// bot's default, which is the game's own setting where it has one (dsl.BotsDef)
// and the built-in default otherwise; a bot takes no notice of another's
// options.
type Config struct {
	// MCTSIterations, when positive, bounds the MCTS bot by search
	// iterations instead of wall-clock time. An iteration-limited bot with a
	// fixed seed plays reproducibly, which timed search cannot.
	MCTSIterations int `json:"mcts_iterations,omitempty"`
	// MCTSPlayoutPlies bounds one random playout of the MCTS bot (default:
	// the game's, or 120).
	MCTSPlayoutPlies int `json:"mcts_playout_plies,omitempty"`
	// MCTSExploration is the MCTS bot's UCT exploration constant (default:
	// the game's, or 1.4).
	MCTSExploration float64 `json:"mcts_exploration,omitempty"`
	// MinimaxNodes bounds the minimax bot's search per move (default 30000).
	MinimaxNodes int `json:"minimax_nodes,omitempty"`
	// MinimaxDepth caps how deep the minimax bot searches, in plies (default:
	// the game's, or 6).
	MinimaxDepth int `json:"minimax_depth,omitempty"`
	// MinimaxNoConnectivity turns off the connection term of the minimax
	// bot's heuristic; a game that turns it off has it off whatever this says.
	MinimaxNoConnectivity bool `json:"minimax_no_connectivity,omitempty"`
}

// Name is the bot id and what c sets of that bot's options, such as "minimax
// depth=4": what tells two settings of one bot apart. With nothing set it is
// the id alone.
func (c Config) Name(id string) string {
	name := id
	num := func(key string, v float64) {
		if v > 0 {
			name += " " + key + "=" + strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
	switch id {
	case "mcts":
		num("iterations", float64(c.MCTSIterations))
		num("playout_plies", float64(c.MCTSPlayoutPlies))
		num("exploration", c.MCTSExploration)
	case "minimax":
		num("nodes", float64(c.MinimaxNodes))
		num("depth", float64(c.MinimaxDepth))
		if c.MinimaxNoConnectivity {
			name += " no_connectivity"
		}
	}
	return name
}

// MakeConfigured is Make with tuning options.
func MakeConfigured(id string, seed int64, cfg Config) (Bot, bool) {
	switch id {
	case "random":
		return NewRandom(seed), true
	case "tactical":
		return NewTactical(seed), true
	case "minimax":
		return NewMinimax(MinimaxOptions{
			Seed: seed, NodeBudget: cfg.MinimaxNodes, MaxDepth: cfg.MinimaxDepth, NoConnectivity: cfg.MinimaxNoConnectivity,
		}), true
	case "mcts":
		return NewMCTS(MCTSOptions{
			Seed: seed, MaxIterations: cfg.MCTSIterations, MaxPlayoutPlies: cfg.MCTSPlayoutPlies, Exploration: cfg.MCTSExploration,
		}), true
	}
	return nil, false
}

// Get returns the bot registered under id.
func (r *Registry) Get(id string) (Bot, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	b, ok := r.bots[id]
	return b, ok
}

// List describes every registered bot in registration order (the built-ins
// are registered weakest first).
func (r *Registry) List() []Info {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Info, 0, len(r.order))
	for _, id := range r.order {
		b := r.bots[id]
		out = append(out, Info{ID: b.ID(), Label: b.Label(), Description: b.Description()})
	}
	return out
}

// --- shared helpers ---------------------------------------------------------

// newRand returns a rand.Rand seeded with seed, or the clock when seed is 0.
func newRand(seed int64) *rand.Rand {
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	return rand.New(rand.NewSource(seed))
}

// hasWon reports whether res ended the game with seat as the winner.
func hasWon(res *state.MoveResult, seat int) bool {
	return res.GameEnded && res.WinnerSeat != nil && *res.WinnerSeat == seat
}

// hasLost reports whether res ended the game with a different winner.
func hasLost(res *state.MoveResult, seat int) bool {
	return res.GameEnded && res.WinnerSeat != nil && *res.WinnerSeat != seat
}

// classify applies every legal move once and splits them into immediate
// wins, safe moves (no immediate loss and no opponent winning reply) and the
// rest. It also returns the resulting positions for reuse.
type classified struct {
	wins   []state.Selection
	safe   []state.Selection
	unsafe []state.Selection
	// unlooked is how many of safe were kept without looking at the replies,
	// and applied how many selections and replies were applied (SearchStats).
	unlooked, applied int
}

// replyBudget bounds the opponent-reply checks of one classify call, in
// "square visits": each reply application is charged the board's size, since
// win evaluation scans the board. Checking every reply of every move is
// O(moves²); on big boards (Go 19×19, Havannah) that would take seconds per
// move, so once the budget is spent the remaining moves are kept as safe
// without the check. The cut-off is deterministic (move order, not time), so
// seeded bots stay reproducible.
const replyBudget = 2_000_000

func classify(ctx context.Context, game *catalog.CompiledGame, st *state.BoardState, seat int, legal []state.Selection) (classified, error) {
	var out classified
	budget := replyBudget
	cost := game.Board.Len()
	if cost < 1 {
		cost = 1
	}
	for _, mv := range legal {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		res, err := state.Apply(game, st, seat, mv)
		if err != nil {
			// Should not happen for a legal move; treat as unsafe.
			out.unsafe = append(out.unsafe, mv)
			continue
		}
		switch {
		case hasWon(res, seat):
			out.wins = append(out.wins, mv)
			continue
		case hasLost(res, seat):
			out.unsafe = append(out.unsafe, mv)
			continue
		case res.GameEnded:
			out.safe = append(out.safe, mv) // a draw: acceptable
			continue
		}
		// Does the opponent have an immediate winning reply?
		if budget <= 0 {
			out.unlooked++
			out.safe = append(out.safe, mv)
			continue
		}
		oppSeat := res.NextImpulseSeat
		losing := false
		for _, reply := range state.LegalSelections(game, res.NewState, oppSeat) {
			budget -= cost
			r2, err := state.Apply(game, res.NewState, oppSeat, reply)
			if err == nil && hasLost(r2, seat) {
				losing = true
				break
			}
		}
		if losing {
			out.unsafe = append(out.unsafe, mv)
		} else {
			out.safe = append(out.safe, mv)
		}
	}
	out.applied = len(legal) + (replyBudget-budget)/cost
	return out, nil
}

// --- random -----------------------------------------------------------------

type randomBot struct {
	mu  sync.Mutex
	rng *rand.Rand
}

// NewRandom returns the uniformly random bot (seed 0 = clock seed).
func NewRandom(seed int64) Bot { return &randomBot{rng: newRand(seed)} }

func (b *randomBot) ID() string    { return "random" }
func (b *randomBot) Label() string { return "Random" }
func (b *randomBot) Description() string {
	return "Plays a uniformly random legal move. Useful as a floor when measuring a policy."
}

func (b *randomBot) Choose(_ context.Context, _ *catalog.CompiledGame, _ *state.BoardState, _ int, legal []state.Selection) (state.Selection, error) {
	if len(legal) == 0 {
		return state.Selection{}, ErrNoMoves
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return legal[b.rng.Intn(len(legal))], nil
}

// --- tactical ---------------------------------------------------------------

type tacticalBot struct {
	mu  sync.Mutex
	rng *rand.Rand
}

// NewTactical returns the one-move-lookahead bot (seed 0 = clock seed).
func NewTactical(seed int64) Bot { return &tacticalBot{rng: newRand(seed)} }

func (b *tacticalBot) ID() string    { return "tactical" }
func (b *tacticalBot) Label() string { return "Tactical" }
func (b *tacticalBot) Description() string {
	return "Takes an immediate win when it sees one, avoids moves that let the opponent win next turn, and otherwise plays randomly."
}

func (b *tacticalBot) Choose(ctx context.Context, game *catalog.CompiledGame, st *state.BoardState, seat int, legal []state.Selection) (state.Selection, error) {
	if len(legal) == 0 {
		return state.Selection{}, ErrNoMoves
	}
	stats := startStats(ctx)
	if _, ok := state.SearcherOf(game); ok {
		b.mu.Lock()
		seed := b.rng.Uint64()
		b.mu.Unlock()
		ev, ok, err := inRules(ctx, game, st, seat, legal, b.ID(), state.SearchRequest{Level: b.ID(), Budget: searchSafety, Seed: seed})
		if err != nil {
			return state.Selection{}, err
		}
		if ok {
			stats.done(SearchedInRules)
			return ev.Move, nil
		}
	}
	b.mu.Lock()
	st = state.Determinize(game, st, seat, b.rng)
	b.mu.Unlock()
	start := time.Now()
	c, err := classify(ctx, game, st, seat, legal)
	if err != nil {
		return state.Selection{}, err
	}
	stats.filter(&c, start)
	stats.done(Searched)
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case len(c.wins) > 0:
		return c.wins[b.rng.Intn(len(c.wins))], nil
	case len(c.safe) > 0:
		return c.safe[b.rng.Intn(len(c.safe))], nil
	default:
		return legal[b.rng.Intn(len(legal))], nil
	}
}

// --- mcts -------------------------------------------------------------------

// MCTSOptions tunes the Monte-Carlo tree search bot.
type MCTSOptions struct {
	// Budget is the wall-clock search time per move (default 1s).
	Budget time.Duration
	// MaxIterations caps search iterations when > 0.
	MaxIterations int
	// MaxPlayoutPlies bounds one random playout; an unfinished playout is
	// scored by the game's heuristic, or as a draw. Zero plays with the
	// game's setting (dsl.BotsDef), or DefaultPlayoutPlies.
	MaxPlayoutPlies int
	// Exploration is the UCT constant. Zero plays with the game's setting,
	// or DefaultExploration.
	Exploration float64
	// Bias is how far the tree leans towards a game's heavier selections
	// (state.Weigher) while they have few visits: progressive bias, added to
	// a child's UCT value as Bias × its weight over its heaviest sibling's ÷
	// (visits + 1). Default 1.
	Bias float64
	// Unweighed leaves a game's weights out of the playouts, the tree or
	// both: a search to compare against.
	Unweighed Weighing
	// Seed makes the search reproducible when non-zero.
	Seed int64
}

// Weighing is where MCTS uses a game's weights.
type Weighing uint8

const (
	// WeighPlayouts draws a playout's selections by weight.
	WeighPlayouts Weighing = 1 << iota
	// WeighTree tries the heaviest selections of a node first and biases its
	// choice of child towards them.
	WeighTree
)

type mctsBot struct {
	opts MCTSOptions
	mu   sync.Mutex
	rng  *rand.Rand
}

// The built-in defaults of what a game may set of how the bots search it
// (dsl.BotsDef).
const (
	DefaultPlayoutPlies = 120
	DefaultExploration  = 1.4
	DefaultMinimaxDepth = 6
)

// gameBots is what game says of how the bots search it: the zero value when
// it says nothing.
func gameBots(game *catalog.CompiledGame) dsl.BotsDef {
	if game == nil || game.Definition == nil || game.Definition.Bots == nil {
		return dsl.BotsDef{}
	}
	return *game.Definition.Bots
}

// forGame is o as it searches game: each setting the bot's own where it has
// one, else the game's, else the default. The bot is never changed by it, so
// one registered bot plays every game with that game's settings.
func (o MCTSOptions) forGame(game *catalog.CompiledGame) MCTSOptions {
	g := gameBots(game)
	if o.MaxPlayoutPlies <= 0 {
		o.MaxPlayoutPlies = cmp.Or(g.MCTSPlayoutPlies, DefaultPlayoutPlies)
	}
	if o.Exploration <= 0 {
		o.Exploration = cmp.Or(g.MCTSExploration, DefaultExploration)
	}
	return o
}

// NewMCTS returns a UCT Monte-Carlo tree search bot.
func NewMCTS(opts MCTSOptions) Bot {
	if opts.Budget <= 0 {
		opts.Budget = time.Second
		if opts.MaxIterations > 0 {
			// Iteration-limited: the clock is only a safety net.
			opts.Budget = 10 * time.Minute
		}
	}
	if opts.Bias <= 0 {
		opts.Bias = 1
	}
	return &mctsBot{opts: opts, rng: newRand(opts.Seed)}
}

func (b *mctsBot) ID() string    { return "mcts" }
func (b *mctsBot) Label() string { return "MCTS" }
func (b *mctsBot) Description() string {
	if b.opts.MaxIterations > 0 {
		return fmt.Sprintf("Monte-Carlo tree search with random playouts (%d iterations per move), restricted to tactically safe moves.", b.opts.MaxIterations)
	}
	return fmt.Sprintf("Monte-Carlo tree search with random playouts (about %s per move), restricted to tactically safe moves. Plays stronger than 'tactical' but is not a strong engine.", b.opts.Budget)
}

type mctsNode struct {
	st       *state.BoardState
	seat     int // seat to move at this node
	move     state.Selection
	parent   *mctsNode
	children []*mctsNode
	untried  []state.Selection
	// weighed is set when untried is in order of weight, the heaviest last,
	// with weights its weights over the heaviest's. prior is this node's
	// weight over its heaviest sibling's (0 when the tree is not weighed).
	weighed  bool
	weights  []float64
	prior    float64
	visits   int
	score    float64 // from the perspective of the seat that moved INTO this node
	mover    int     // the seat that made `move`
	terminal bool
	winner   *int
}

func (b *mctsBot) Choose(ctx context.Context, game *catalog.CompiledGame, st *state.BoardState, seat int, legal []state.Selection) (state.Selection, error) {
	ev, err := b.Evaluate(ctx, game, st, seat, legal)
	if err != nil {
		return state.Selection{}, err
	}
	return ev.Move, nil
}

// Evaluate searches and reports the chosen move with its estimated win rate
// and the best alternatives.
func (b *mctsBot) Evaluate(ctx context.Context, game *catalog.CompiledGame, st *state.BoardState, seat int, legal []state.Selection) (Evaluation, error) {
	if len(legal) == 0 {
		return Evaluation{}, ErrNoMoves
	}
	stats := startStats(ctx)
	if len(legal) == 1 {
		stats.done(OnlyMove)
		return Evaluation{Move: legal[0], WinRate: 0.5, Alternatives: []Candidate{{Move: legal[0], WinRate: 0.5}}}, nil
	}

	b.mu.Lock()
	rng := rand.New(rand.NewSource(b.rng.Int63()))
	b.mu.Unlock()
	if !state.WorthSearching(game, st) {
		mv := legal[rng.Intn(len(legal))]
		stats.done(NotWorth)
		return Evaluation{Move: mv, WinRate: 0.5, Alternatives: []Candidate{{Move: mv, WinRate: 0.5}}}, nil
	}
	// Search a sample of the world the seat can actually know: dice and the
	// opponent's committed choices are re-drawn.
	st = state.Determinize(game, st, seat, rng)
	o := b.opts.forGame(game)

	if _, ok := state.SearcherOf(game); ok {
		ev, ok, err := inRules(ctx, game, st, seat, legal, b.ID(), state.SearchRequest{
			Level: b.ID(), Budget: o.Budget, Iterations: o.MaxIterations,
			Plies: o.MaxPlayoutPlies, Exploration: o.Exploration, Seed: rng.Uint64(),
		})
		if ok || err != nil {
			stats.done(SearchedInRules)
			return ev, err
		}
	}

	start := time.Now()
	c, err := classify(ctx, game, st, seat, legal)
	if err != nil {
		return Evaluation{}, err
	}
	stats.filter(&c, start)
	if len(c.wins) > 0 {
		mv := c.wins[rng.Intn(len(c.wins))]
		stats.done(WinFound)
		return Evaluation{Move: mv, WinRate: 1, Alternatives: []Candidate{{Move: mv, WinRate: 1}}}, nil
	}
	candidates := c.safe
	if len(candidates) == 0 {
		candidates = legal
	}
	if len(candidates) == 1 {
		stats.done(OnlyMove)
		return Evaluation{Move: candidates[0], WinRate: 0.5, Alternatives: []Candidate{{Move: candidates[0], WinRate: 0.5}}}, nil
	}

	w := b.weighers(game)
	root := &mctsNode{st: st, seat: seat, untried: append([]state.Selection(nil), candidates...), mover: -1}
	w.order(game, root, rng)
	deadline := time.Now().Add(o.Budget)

	// Every playout's plies and those cut off, for a record (SearchStats).
	plies, cutOff := 0, 0
	for it := 0; ; it++ {
		if o.MaxIterations > 0 && it >= o.MaxIterations {
			break
		}
		if it%4 == 0 && (time.Now().After(deadline) || ctx.Err() != nil) {
			break
		}
		n, cut := iterate(game, root, rng, w, &o)
		plies += n
		cutOff += cut
	}

	// One atomic add per search; see nodes.go.
	addNodes(b.ID(), root.visits)

	// Most-visited child is the move; the next few by visits are the
	// alternatives.
	children := append([]*mctsNode(nil), root.children...)
	sort.SliceStable(children, func(i, j int) bool { return children[i].visits > children[j].visits })
	if stats != nil {
		_, byHeuristic := state.HeuristicValue(game, st, seat)
		stats.mcts(root, children, len(candidates), plies, cutOff, byHeuristic, &o)
		stats.done(Searched)
	}
	if len(children) == 0 {
		mv := candidates[rng.Intn(len(candidates))]
		return Evaluation{Move: mv, WinRate: 0.5, Alternatives: []Candidate{{Move: mv, WinRate: 0.5}}}, nil
	}
	ev := Evaluation{Move: children[0].move, Visits: root.visits}
	for i, ch := range children {
		if i >= 4 {
			break
		}
		wr := ch.score / float64(ch.visits)
		ev.Alternatives = append(ev.Alternatives, Candidate{Move: ch.move, WinRate: wr, Visits: ch.visits})
	}
	ev.WinRate = ev.Alternatives[0].WinRate
	return ev, nil
}

// weighers are the game's weights where the search uses them: nil where it
// does not, or where the game has none.
type weighers struct {
	tree, playouts state.Weigher
}

func (b *mctsBot) weighers(game *catalog.CompiledGame) weighers {
	w, ok := state.WeigherOf(game)
	if !ok {
		return weighers{}
	}
	var out weighers
	if b.opts.Unweighed&WeighTree == 0 {
		out.tree = w
	}
	if b.opts.Unweighed&WeighPlayouts == 0 {
		out.playouts = w
	}
	return out
}

// order puts n's untried selections in order of weight for the tree, the
// heaviest last and ties in an order rng draws, when the game weighs them.
func (w weighers) order(game *catalog.CompiledGame, n *mctsNode, rng *rand.Rand) {
	ws := state.Weights(w.tree, game, n.st, n.seat, n.untried)
	if ws == nil {
		return
	}
	idx := rng.Perm(len(ws))
	sort.SliceStable(idx, func(i, j int) bool { return ws[idx[i]] < ws[idx[j]] })
	sels := make([]state.Selection, len(idx))
	for i, k := range idx {
		sels[i] = n.untried[k]
	}
	n.untried, n.weighed = sels, true
	n.weights = make([]float64, len(idx))
	top := ws[idx[len(idx)-1]]
	for i, k := range idx {
		n.weights[i] = ws[k] / top
	}
}

// pick draws one of moves for a playout: by weight where the game weighs
// them, and otherwise uniformly.
func (w weighers) pick(game *catalog.CompiledGame, st *state.BoardState, seat int, moves []state.Selection, rng *rand.Rand) state.Selection {
	ws := state.Weights(w.playouts, game, st, seat, moves)
	if ws == nil {
		return moves[rng.Intn(len(moves))]
	}
	return moves[drawWeighted(ws, rng)]
}

// drawWeighted draws an index of ws with a chance in proportion to its weight.
func drawWeighted(ws []float64, rng *rand.Rand) int {
	var total float64
	for _, x := range ws {
		total += x
	}
	r := rng.Float64() * total
	for i, x := range ws {
		if r -= x; r < 0 {
			return i
		}
	}
	return len(ws) - 1
}

// iterate runs one playout, and returns how many plies it played and 1 if it was
// cut off.
func iterate(game *catalog.CompiledGame, root *mctsNode, rng *rand.Rand, w weighers, o *MCTSOptions) (plies, cut int) {
	node := root

	// Descent.
	for len(node.untried) == 0 && len(node.children) > 0 && !node.terminal {
		node = selectChild(node, o)
	}

	// Expansion.
	if !node.terminal && len(node.untried) > 0 {
		var mv state.Selection
		prior := 0.0
		if last := len(node.untried) - 1; node.weighed {
			// The heaviest selection not yet tried.
			mv, prior = node.untried[last], node.weights[last]
			node.untried, node.weights = node.untried[:last], node.weights[:last]
		} else {
			i := rng.Intn(len(node.untried))
			mv = node.untried[i]
			node.untried[i] = node.untried[last]
			node.untried = node.untried[:last]
		}

		res, err := state.Apply(game, node.st, node.seat, mv)
		if err != nil {
			return 0, 0
		}
		child := &mctsNode{
			st:       res.NewState,
			seat:     res.NextImpulseSeat,
			move:     mv,
			parent:   node,
			mover:    node.seat,
			terminal: res.GameEnded,
			winner:   res.WinnerSeat,
			prior:    prior,
		}
		if !child.terminal {
			child.untried = state.GuidedMoves(game, child.st, child.seat, state.LegalSelections(game, child.st, child.seat))
			if len(child.untried) == 0 {
				child.terminal = true // stalemate: scored as a draw
			}
			w.order(game, child, rng)
		}
		node.children = append(node.children, child)
		node = child
	}

	// Simulation.
	p := playout(game, node, rng, w, o)

	// Backpropagation: score from the perspective of each node's mover.
	for n := node; n != nil; n = n.parent {
		n.visits++
		if n.mover < 0 {
			continue
		}
		switch {
		case !p.decided && p.haveHV:
			// An unfinished playout of a long game: the game's own
			// valuation of the final position stands in for the result.
			// Held to [-1, 1], so that no game's heuristic makes a playout
			// worth more than a win or less than a loss.
			v := max(-1, min(1, p.hv))
			if n.mover != p.hvSeat {
				v = -v
			}
			n.score += 0.5 + 0.5*v
		case !p.decided:
			n.score += 0.5
		case p.winner == n.mover:
			n.score += 1
		case p.winner < 0:
			n.score += 0.5
		}
	}
	return p.plies, p.cut
}

func selectChild(n *mctsNode, o *MCTSOptions) *mctsNode {
	var best *mctsNode
	bestVal := -1.0
	logN := logf(float64(n.visits))
	for _, ch := range n.children {
		val := ch.score/float64(ch.visits) + o.Exploration*sqrtf(logN/float64(ch.visits))
		if ch.prior > 0 {
			// Progressive bias: the game's preference, fading with visits.
			val += o.Bias * ch.prior / float64(ch.visits+1)
		}
		if best == nil || val > bestVal {
			best, bestVal = ch, val
		}
	}
	return best
}

// played is how a playout ended.
type played struct {
	// winner is the winning seat, or -1 for a draw; decided is false when the
	// playout stopped before the end.
	winner  int
	decided bool
	// hv is the heuristic's value of where it stopped for hvSeat, if haveHV.
	hv     float64
	hvSeat int
	haveHV bool
	// plies is how many it played, and cut is 1 when it stopped at the cap.
	plies, cut int
}

// playout plays random moves from node to the end of the game (or the ply
// cap), drawn by weight where the game weighs them.
func playout(game *catalog.CompiledGame, node *mctsNode, rng *rand.Rand, w weighers, o *MCTSOptions) played {
	if node.terminal {
		if node.winner != nil {
			return played{winner: *node.winner, decided: true}
		}
		return played{winner: -1, decided: true}
	}
	st, seat := node.st, node.seat
	for ply := 0; ply < o.MaxPlayoutPlies; ply++ {
		// Playouts follow the game's strategy guide where it has one: a
		// playout of random moves tells nothing about a game where most
		// moves are plain silly.
		moves := state.GuidedMoves(game, st, seat, state.LegalSelections(game, st, seat))
		if len(moves) == 0 {
			return played{winner: -1, decided: true, plies: ply}
		}
		res, err := state.Apply(game, st, seat, w.pick(game, st, seat, moves, rng))
		if err != nil {
			return played{winner: -1, plies: ply}
		}
		if res.GameEnded {
			if res.WinnerSeat != nil {
				return played{winner: *res.WinnerSeat, decided: true, plies: ply + 1}
			}
			return played{winner: -1, decided: true, plies: ply + 1}
		}
		st, seat = res.NewState, res.NextImpulseSeat
	}
	out := played{winner: -1, plies: o.MaxPlayoutPlies, cut: 1}
	if v, ok := state.HeuristicValue(game, st, seat); ok {
		out.hv, out.hvSeat, out.haveHV = v, seat, true
	}
	return out
}
