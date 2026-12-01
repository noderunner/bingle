package bots

import (
	"cmp"
	"context"
	"fmt"
	"math/rand"
	"slices"
	"sync"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/engine/state"
)

// MinimaxOptions tunes the alpha-beta bot.
type MinimaxOptions struct {
	// NodeBudget bounds the positions examined per move (default 30000);
	// the search deepens one ply at a time while the budget lasts, so play
	// is deterministic for a given seed.
	NodeBudget int
	// MaxDepth caps the search depth in plies (default 6).
	MaxDepth int
	// NoConnectivity turns off the connection term of the heuristic (see
	// NewMinimax); mostly for comparing the two.
	NoConnectivity bool
	// Seed makes tie-breaking reproducible when non-zero.
	Seed int64
	// Unordered searches as minimax did before #478, to compare against:
	// the root moves in one shuffled order on every pass, each with a full
	// window, inner nodes in the order the game lists them, and a pass the
	// budget cuts short thrown away.
	Unordered bool
}

type minimaxBot struct {
	opts MinimaxOptions
	mu   sync.Mutex
	rng  *rand.Rand
}

// NewMinimax returns an alpha-beta search bot with iterative deepening. It
// sees forced wins and losses a few plies deep and otherwise prefers
// positions with more of its pieces on top of the board than the opponent's
// — a material heuristic that suits stacking, flipping and capturing games
// (Tak's flat count, Othello discs, draughts) — and, in games with a
// connection goal (Tak's roads, Hex), a larger connected group of the pieces
// that count towards it.
func NewMinimax(opts MinimaxOptions) Bot {
	if opts.NodeBudget <= 0 {
		opts.NodeBudget = 30000
	}
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = 6
	}
	return &minimaxBot{opts: opts, rng: newRand(opts.Seed)}
}

func (b *minimaxBot) ID() string    { return "minimax" }
func (b *minimaxBot) Label() string { return "Minimax" }
func (b *minimaxBot) Description() string {
	return fmt.Sprintf("Alpha-beta search a few plies deep (about %d positions per move): sees short forced wins and losses, otherwise counts pieces on top and rewards the largest connected group where the game is about connection. Deterministic for a given seed.", b.opts.NodeBudget)
}

const (
	minimaxWin  = 1_000_000
	minimaxInf  = 1 << 30
	minimaxHalf = minimaxWin / 2
)

type minimaxSearch struct {
	game   *catalog.CompiledGame
	root   int // seat the search plays for
	colors map[int]string
	// connect holds the game's connection rules (tag/piece filters) so
	// the heuristic can reward the largest connected group.
	connect []dsl.WinRuleDef
	opp     string
	// useHeur makes the game's own valuation the leaf heuristic (games
	// whose rules are written in Go, where material and connection mean
	// little).
	useHeur bool
	nodes   int
	// botID is only for counting nodes (see nodes.go).
	botID  string
	budget int
	ctx    context.Context
	out    bool // budget or context exhausted
	// unordered searches as before #478 (MinimaxOptions.Unordered).
	unordered bool
	// pv is the principal variation of the pass before, the root's move
	// first; line[ply] is the best line found below ply in this one.
	pv   []state.Selection
	line [][]state.Selection
	// killers are the moves that last cut the search off at each ply.
	killers [][2]*state.Selection
	// probe watches the search node by node; nil but in a measurement.
	probe searchProbe
}

// searchProbe watches a minimax search node by node, for measuring it
// (#480): Enter as a position is searched, depth plies deep within the window
// (alpha, beta) for seat, with the positions examined so far; Leave with its
// value, and out set when the budget cut it short.
type searchProbe interface {
	Enter(st *state.BoardState, seat, depth, alpha, beta, ply, nodes int)
	Leave(v, nodes int, out bool)
}

// newSearchProbe, when set (only by a test), gives each search its probe.
var newSearchProbe func(ctx context.Context, game *catalog.CompiledGame) searchProbe

func (b *minimaxBot) Choose(ctx context.Context, game *catalog.CompiledGame, st *state.BoardState, seat int, legal []state.Selection) (state.Selection, error) {
	ev, err := b.Evaluate(ctx, game, st, seat, legal)
	if err != nil {
		return state.Selection{}, err
	}
	return ev.Move, nil
}

// Evaluate runs the search; WinRate is a squashed score in [0, 1].
func (b *minimaxBot) Evaluate(ctx context.Context, game *catalog.CompiledGame, st *state.BoardState, seat int, legal []state.Selection) (Evaluation, error) {
	if len(legal) == 0 {
		return Evaluation{}, ErrNoMoves
	}
	if len(legal) == 1 {
		return Evaluation{Move: legal[0], WinRate: 0.5, Alternatives: []Candidate{{Move: legal[0], WinRate: 0.5}}}, nil
	}
	b.mu.Lock()
	rng := rand.New(rand.NewSource(b.rng.Int63()))
	b.mu.Unlock()

	if !state.WorthSearching(game, st) {
		mv := legal[rng.Intn(len(legal))]
		return Evaluation{Move: mv, WinRate: 0.5, Alternatives: []Candidate{{Move: mv, WinRate: 0.5}}}, nil
	}
	// Search the world the seat can know (dice and hidden choices re-drawn).
	st = state.Determinize(game, st, seat, rng)

	if _, ok := state.SearcherOf(game); ok {
		ev, ok, err := inRules(ctx, game, st, seat, legal, b.ID(), state.SearchRequest{
			Level: b.ID(), Budget: searchSafety, Nodes: b.opts.NodeBudget, Depth: b.opts.MaxDepth, Seed: rng.Uint64(),
		})
		if ok || err != nil {
			return ev, err
		}
	}

	s := &minimaxSearch{game: game, root: seat, botID: b.ID(), budget: b.opts.NodeBudget, ctx: ctx, colors: map[int]string{},
		unordered: b.opts.Unordered, line: make([][]state.Selection, b.opts.MaxDepth+2)}
	if newSearchProbe != nil {
		s.probe = newSearchProbe(ctx, game)
	}
	_, s.useHeur = state.HeuristicValue(game, st, seat)
	for _, sd := range game.Definition.Seats {
		s.colors[sd.Seat] = sd.Color
	}
	if !b.opts.NoConnectivity && len(game.Definition.Seats) == 2 {
		for _, r := range game.Definition.WinCondition.Rules {
			if r.Type == "connect" && r.Result != "lose" {
				s.connect = append(s.connect, r)
			}
		}
		if o, ok := game.Opponent(seat); ok {
			s.opp = s.colors[o]
		}
	}

	// Order the root moves randomly once, so that ties break variedly but
	// reproducibly; each pass after the first walks them best first, by the
	// scores of the pass before, ties kept in this order.
	order := append([]state.Selection(nil), legal...)
	rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })

	var best []rootScore
	depth := 0
	for d := 1; d <= b.opts.MaxDepth; d++ {
		cur, complete := s.rootPass(st, seat, order, d, b.opts.Unordered)
		if !complete {
			// A pass cut short counts when its first move, the best of the
			// pass before, was searched to the end: the moves it searched are
			// then scored deeper, and the rest are no better than they were.
			if !b.opts.Unordered && d > 1 && len(cur) > 0 && sameSelection(cur[0].mv, order[0]) {
				best = cutPass(cur, best)
				depth = d
			}
			break
		}
		best, depth = cur, d
		if !b.opts.Unordered {
			best = sortRoot(best)
			order = order[:0]
			for _, c := range best {
				order = append(order, c.mv)
			}
			s.pv = s.line[0]
		}
		// A forced win needs no deeper search.
		if len(best) > 0 && topOf(best).score >= minimaxHalf {
			break
		}
	}
	if len(best) == 0 {
		mv := order[0]
		return Evaluation{Move: mv, WinRate: 0.5, Alternatives: []Candidate{{Move: mv, WinRate: 0.5}}}, nil
	}
	// An ordered search keeps best sorted, the move to play first; the
	// unordered one keeps the shuffle, and plays the first of its best.
	top := best[0]
	if b.opts.Unordered {
		top = topOf(best)
	}
	// One atomic add per search; see nodes.go.
	addNodes(s.botID, s.nodes)
	ev := Evaluation{Move: top.mv, WinRate: squash(top.score), Visits: s.nodes, Heuristic: true, Depth: depth}
	ev.Alternatives = append(ev.Alternatives, Candidate{Move: top.mv, WinRate: squash(top.score)})
	for _, c := range best {
		if len(ev.Alternatives) >= rootExact {
			break
		}
		if c.exact && !sameSelection(c.mv, top.mv) {
			ev.Alternatives = append(ev.Alternatives, Candidate{Move: c.mv, WinRate: squash(c.score)})
		}
	}
	return ev, nil
}

// rootExact is how many root moves keep an exact score, the best and the
// alternatives a hint shows beside it: the others are searched only to show
// they are no better than the last of these.
const rootExact = 4

// rootScore is a root move's score. exact is false for a move searched
// against the best few and found no better: its score is then only a bound
// above the true one.
type rootScore struct {
	mv    state.Selection
	score int
	exact bool
}

// topOf is the first of the best-scored moves of list.
func topOf(list []rootScore) rootScore {
	top := list[0]
	for _, c := range list[1:] {
		if c.score > top.score {
			top = c
		}
	}
	return top
}

// sortRoot puts list best first, ties in the order they were searched.
func sortRoot(list []rootScore) []rootScore {
	slices.SortStableFunc(list, func(a, b rootScore) int { return cmp.Compare(b.score, a.score) })
	return list
}

// cutPass is the moves a pass cut short searched, best first, then the pass
// before's others in its order. The move played is the first: the others
// are scored a pass shallower, so they are neither compared with it nor
// shown as alternatives (not exact). Even where everything the cut pass
// searched is a proven loss, one of those is played: the first is the best
// of the pass before, and a move not searched as deep has not been shown to
// escape.
func cutPass(cur, before []rootScore) []rootScore {
	out := sortRoot(cur)
	for _, c := range before {
		if !slices.ContainsFunc(cur, func(x rootScore) bool { return sameSelection(x.mv, c.mv) }) {
			c.exact = false
			out = append(out, c)
		}
	}
	return out
}

// rootPass searches every root move depth plies deep, in order. Unless
// unordered, the first rootExact moves are searched with a full window, and
// each after them only against the rootExact-th best score so far, which is
// all a move needs to be shown no better. complete is false when the budget
// ran out first; the moves searched to the end are returned all the same.
func (s *minimaxSearch) rootPass(st *state.BoardState, seat int, order []state.Selection, depth int, unordered bool) (cur []rootScore, complete bool) {
	// The rootExact best exact scores so far, best first.
	var tops []int
	s.line[0] = nil
	for _, mv := range order {
		res, err := state.Apply(s.game, st, seat, mv)
		s.nodes++
		if err != nil {
			continue
		}
		floor := -minimaxInf
		if !unordered && len(tops) == rootExact {
			floor = tops[rootExact-1]
		}
		s.line[1] = nil
		onPV := !unordered && len(s.pv) > 0 && sameSelection(mv, s.pv[0])
		var score int
		switch {
		case res.GameEnded:
			score = s.terminal(res, 0)
		case depth == 1:
			score = s.leaf(res.NewState)
		case res.NextImpulseSeat == seat:
			score = s.search(res.NewState, res.NextImpulseSeat, depth-1, floor, minimaxInf, 1, onPV)
		default:
			// Negamax from the opponent's side, scores relative to the next
			// mover; flip back for the root.
			score = -s.search(res.NewState, res.NextImpulseSeat, depth-1, -minimaxInf, -floor, 1, onPV)
		}
		if s.out {
			return cur, false
		}
		exact := score > floor
		cur = append(cur, rootScore{mv, score, exact})
		if !exact {
			continue
		}
		if len(tops) == 0 || score > tops[0] {
			s.line[0] = append([]state.Selection{mv}, s.line[1]...)
		}
		i, _ := slices.BinarySearchFunc(tops, score, func(a, b int) int { return cmp.Compare(b, a) })
		tops = slices.Insert(tops, i, score)
		if len(tops) > rootExact {
			tops = tops[:rootExact]
		}
	}
	return cur, true
}

// squash maps a score to (0, 1): wins/losses saturate, material is gentle.
func squash(score int) float64 {
	switch {
	case score >= minimaxHalf:
		return 1
	case score <= -minimaxHalf:
		return 0
	}
	return 0.5 + float64(score)/(2*float64(abs(score)+8))
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// terminal scores a finished game for the root seat; sooner wins are better.
func (s *minimaxSearch) terminal(res *state.MoveResult, ply int) int {
	if res.WinnerSeat == nil {
		return 0
	}
	if *res.WinnerSeat == s.root {
		return minimaxWin - ply
	}
	return -(minimaxWin - ply)
}

// leaf is the heuristic for the root seat: its top pieces minus the others',
// plus — in games with connection goals (Tak's roads, Hex, Havannah) — twice
// the difference of the largest connected groups of qualifying pieces.
func (s *minimaxSearch) leaf(st *state.BoardState) int {
	if s.useHeur {
		v, _ := state.HeuristicValue(s.game, st, s.root)
		return int(v * 1000)
	}
	mine := s.colors[s.root]
	score := 0
	for _, id := range st.Occupied() {
		top, ok := st.Get(id)
		if !ok {
			continue
		}
		if top.Color == mine {
			score++
		} else {
			score--
		}
	}
	if len(s.connect) > 0 && s.opp != "" {
		best := 0
		for _, r := range s.connect {
			d := s.largestGroup(st, mine, r) - s.largestGroup(st, s.opp, r)
			if d > best || best == 0 {
				best = d
			}
		}
		score += 2 * best
	}
	return score
}

// largestGroup is the size of the biggest connected group of color's top
// pieces that satisfy the rule's tag/piece filter.
func (s *minimaxSearch) largestGroup(st *state.BoardState, color string, r dsl.WinRuleDef) int {
	g := s.game.Board
	in := make([]bool, g.Len())
	any := false
	for _, id := range st.Occupied() {
		top, ok := st.Get(id)
		if !ok || top.Color != color {
			continue
		}
		if r.Piece != "" && top.Piece != r.Piece {
			continue
		}
		if r.Tag != "" && !s.game.Pieces[top.Piece].HasTag(r.Tag) {
			continue
		}
		if i, ok := g.Index(id); ok {
			in[i] = true
			any = true
		}
	}
	if !any {
		return 0
	}
	seen := make([]bool, len(in))
	var stack []int
	best := 0
	for start := range in {
		if !in[start] || seen[start] {
			continue
		}
		size := 0
		seen[start] = true
		stack = append(stack[:0], start)
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			size++
			for _, nb := range g.NeighborIndices(cur) {
				if in[nb] && !seen[nb] {
					seen[nb] = true
					stack = append(stack, nb)
				}
			}
		}
		if size > best {
			best = size
		}
	}
	return best
}

// search returns the value (for the seat to move, negamax style) of st.
// onPV is set while the search follows the principal variation of the pass
// before, whose move at each ply it tries first.
func (s *minimaxSearch) search(st *state.BoardState, seat, depth, alpha, beta, ply int, onPV bool) int {
	if s.probe == nil || s.out || s.nodes >= s.budget {
		return s.node(st, seat, depth, alpha, beta, ply, onPV)
	}
	s.probe.Enter(st, seat, depth, alpha, beta, ply, s.nodes)
	v := s.node(st, seat, depth, alpha, beta, ply, onPV)
	s.probe.Leave(v, s.nodes, s.out)
	return v
}

// node is search, without the probe.
func (s *minimaxSearch) node(st *state.BoardState, seat, depth, alpha, beta, ply int, onPV bool) int {
	if s.out {
		return 0
	}
	if s.nodes >= s.budget || s.ctx.Err() != nil {
		s.out = true
		return 0
	}
	s.line[ply] = nil
	if depth == 0 {
		v := s.leaf(st)
		if seat != s.root {
			v = -v
		}
		return v
	}
	// Inner nodes follow the game's strategy guide where it has one, so the
	// node budget goes into plausible lines.
	moves := state.GuidedMoves(s.game, st, seat, state.LegalSelections(s.game, st, seat))
	if len(moves) == 0 {
		return 0
	}
	var pv *state.Selection
	if onPV && ply < len(s.pv) {
		pv = &s.pv[ply]
	}
	if !s.unordered {
		moves = s.orderMoves(moves, pv, ply)
	}
	best := -minimaxInf
	for _, mv := range moves {
		res, err := state.Apply(s.game, st, seat, mv)
		s.nodes++
		if err != nil {
			continue
		}
		s.line[ply+1] = nil
		var v int
		if res.GameEnded {
			v = s.terminal(res, ply)
			if seat != s.root {
				v = -v
			}
		} else {
			follow := pv != nil && sameSelection(mv, *pv)
			if res.NextImpulseSeat == seat {
				// The same seat moves again (the opponent had to pass): no
				// sign change, so the window is kept as it is.
				v = s.search(res.NewState, res.NextImpulseSeat, depth-1, alpha, beta, ply+1, follow)
			} else {
				v = -s.search(res.NewState, res.NextImpulseSeat, depth-1, -beta, -alpha, ply+1, follow)
			}
		}
		if s.out {
			return 0
		}
		if v > best {
			best = v
		}
		if best > alpha {
			alpha = best
			s.line[ply] = append(append(s.line[ply][:0:0], mv), s.line[ply+1]...)
		}
		if alpha >= beta {
			s.killer(ply, mv)
			break
		}
	}
	return best
}

// orderMoves puts first the move of the principal variation, if any, and
// then the killers at ply that are among moves; the rest keep their order.
func (s *minimaxSearch) orderMoves(moves []state.Selection, pv *state.Selection, ply int) []state.Selection {
	var first []state.Selection
	if pv != nil {
		first = append(first, *pv)
	}
	if ply < len(s.killers) {
		for _, k := range s.killers[ply] {
			if k != nil && (pv == nil || !sameSelection(*k, *pv)) {
				first = append(first, *k)
			}
		}
	}
	if len(first) == 0 {
		return moves
	}
	var at []int
	for _, f := range first {
		if i := slices.IndexFunc(moves, func(m state.Selection) bool { return sameSelection(m, f) }); i >= 0 && !slices.Contains(at, i) {
			at = append(at, i)
		}
	}
	if len(at) == 0 {
		return moves
	}
	out := make([]state.Selection, 0, len(moves))
	for _, i := range at {
		out = append(out, moves[i])
	}
	for i, m := range moves {
		if !slices.Contains(at, i) {
			out = append(out, m)
		}
	}
	return out
}

// killer remembers mv as a move that cut the search off at ply, for the
// positions at that ply searched after it: two a ply, the newest first.
func (s *minimaxSearch) killer(ply int, mv state.Selection) {
	for len(s.killers) <= ply {
		s.killers = append(s.killers, [2]*state.Selection{})
	}
	k := &s.killers[ply]
	if k[0] != nil && sameSelection(*k[0], mv) {
		return
	}
	k[1], k[0] = k[0], &mv
}

// sameSelection reports whether a and b are the same selection.
func sameSelection(a, b state.Selection) bool {
	return a.Action == b.Action && a.Piece == b.Piece && a.From == b.From && a.To == b.To &&
		a.Count == b.Count && slices.Equal(a.Path, b.Path) && slices.Equal(a.Drops, b.Drops) &&
		a.Aim == b.Aim && a.Card == b.Card
}
