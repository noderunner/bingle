// Package tune searches for tunings that make a bot win more often, in a game
// whose study has knobs (batch.Study): the guide of one of Cthulhu Wars' cults,
// or the numbers Chess's bots search by. It is a (1+λ) evolution strategy over
// the knobs: each generation plays the current tuning and a few mutated ones
// on the same games, keeps the best mutation if it beats the parent by a
// standard error on fresh confirmation games, and finishes by playing the
// result on games it has never seen.
//
// Every game is a bot-only game played in memory by internal/batch, with the
// seats rotated. In a game with picks, the tuned pick sits at a table of the
// others (played with their shipped tunings), and its fitness is its win rate
// plus a little of the study's measures (Cthulhu Wars' Doom), since a win is
// a noisy signal. In a game without, the tuned player plays the shipped one
// head to head, and its fitness is its score, where a game nobody won counts
// as a share of a win for every seat: half at a table of two.
package tune

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"sync"

	"github.com/noderunner/bingle/internal/batch"
	"github.com/noderunner/bingle/internal/engine/catalog"
)

// Config describes a tuning run.
type Config struct {
	// Base is the game; Lineup the picks at the table (one per seat, Pick
	// among them); Options the study's options for the table (Cthulhu Wars'
	// "hp").
	Base    string
	Lineup  []string
	Options []string
	// Pick is the one being tuned. A game without picks leaves Lineup and
	// Pick empty: the tuned player then plays the shipped one head to head.
	Pick string
	// Player is the bot every seat plays and its search settings (default
	// tactical: in a study that is not a batch.Tuner the tuning only reaches
	// the guide at the root, which the tactical bot plays straight), and
	// ValidatePlayer the one the final comparison plays (default Player).
	Player         batch.Player
	ValidatePlayer *batch.Player
	// Generations, Population (mutations per generation), GamesPerEval (games
	// each candidate plays), ConfirmGames (to accept a change) and
	// ValidateGames (the final comparison with the shipped tuning).
	Generations   int
	Population    int
	GamesPerEval  int
	ConfirmGames  int
	ValidateGames int
	// Sigma is the size of a mutation as a fraction of a knob's range; Knobs
	// names the knobs to search (default: all).
	Sigma float64
	Knobs []string
	// Weights sets how much of the fitness each of the study's measures
	// carries, by name, against a win's 1 (default: the study's own weights,
	// such as 0.25 for Cthulhu Wars' Doom). A pick that cannot win yet needs
	// one: nothing else tells a search which way to go.
	Weights map[string]float64
	Seed    int64
	Workers int
	// Init is where the search starts (default: the shipped tuning).
	Init batch.Tuning
	// MaxPlies caps a game (default batch.DefaultMaxPlies).
	MaxPlies int
}

// Eval is how a tuning played over a set of games.
type Eval struct {
	Games int `json:"games"`
	Wins  int `json:"wins"`
	// Draws are the games nobody won head to head, which each count as a
	// share of a win.
	Draws int     `json:"draws"`
	Rate  float64 `json:"rate"`
	// Means is each measure's average (Cthulhu Wars' final Doom and books).
	Means   map[string]float64 `json:"means,omitempty"`
	Fitness float64            `json:"fitness"`
	// SE is the standard error of Fitness, from how much it varies by game.
	SE float64 `json:"se"`
}

// Step is one generation.
type Step struct {
	Generation int          `json:"generation"`
	Parent     batch.Tuning `json:"parent"`
	ParentEval Eval         `json:"parent_eval"`
	Best       batch.Tuning `json:"best"`
	BestEval   Eval         `json:"best_eval"`
	// Confirmed evaluations of the best mutation and the parent on fresh games
	// (zero when the mutation did not beat the parent to begin with). A
	// change is accepted when the mutation's fitness is ahead of the parent's
	// by more than the standard error of the difference.
	ConfirmBest   Eval    `json:"confirm_best"`
	ConfirmParent Eval    `json:"confirm_parent"`
	Accepted      bool    `json:"accepted"`
	Sigma         float64 `json:"sigma"`
}

// Validation compares the final tuning with the shipped one on fresh games.
// Head to head, the tuned player's score against the shipped one is the
// comparison, and Shipped is absent: the shipped player against itself
// scores an even share.
type Validation struct {
	Tuned   Eval  `json:"tuned"`
	Shipped *Eval `json:"shipped,omitempty"`
	// Z is the z-score of the difference of the win rates, or of the tuned
	// player's rate from an even share; positive favours the tuned.
	Z float64 `json:"z"`
}

// Result is what a run found.
type Result struct {
	Pick       string       `json:"faction"`
	Lineup     []string     `json:"lineup"`
	Best       batch.Tuning `json:"best"`
	Steps      []Step       `json:"steps"`
	Validation *Validation  `json:"validation,omitempty"`
}

func (c *Config) defaults() error {
	if c.Player.Bot == "" {
		c.Player.Bot = "tactical"
	}
	if c.ValidatePlayer == nil {
		p := c.Player
		c.ValidatePlayer = &p
	} else if c.ValidatePlayer.Bot == "" {
		c.ValidatePlayer.Bot = c.Player.Bot
	}
	if c.Generations <= 0 {
		c.Generations = 10
	}
	if c.Population <= 0 {
		c.Population = 6
	}
	if c.GamesPerEval <= 0 {
		c.GamesPerEval = 120
	}
	if c.ConfirmGames <= 0 {
		c.ConfirmGames = 2 * c.GamesPerEval
	}
	if c.ValidateGames <= 0 {
		c.ValidateGames = 400
	}
	if c.Sigma <= 0 {
		c.Sigma = 0.15
	}
	if len(c.Lineup) == 0 {
		if c.Pick != "" {
			return fmt.Errorf("tune: a pick (%q) needs a line-up", c.Pick)
		}
		return nil
	}
	found := false
	for _, f := range c.Lineup {
		found = found || f == c.Pick
	}
	if !found {
		return fmt.Errorf("tune: the line-up %v does not include %q", c.Lineup, c.Pick)
	}
	return nil
}

// headToHead reports whether the tuned player plays the shipped one, in a
// game without picks.
func (c *Config) headToHead() bool { return len(c.Lineup) == 0 }

// studyOf is the study of c's game, which must have knobs to tune.
func (c *Config) studyOf(cat *catalog.Catalog) (batch.Study, error) {
	game, ok := cat.Get(c.Base)
	if !ok {
		return nil, fmt.Errorf("tune: unknown game %q", c.Base)
	}
	study := batch.StudyOf(game)
	if study == nil || len(study.Knobs()) == 0 {
		return nil, fmt.Errorf("tune: %s has no knobs to tune", c.Base)
	}
	return study, nil
}

// evaluate plays games games with the tuned player (or pick) using t (nil:
// the shipped tuning), each seat played by p, and scores it. The same seed
// replays the same games for another tuning, which makes two tunings
// comparable with less noise.
func evaluate(ctx context.Context, cat *catalog.Catalog, study batch.Study, c Config, p batch.Player, t batch.Tuning, games int, seed int64) (Eval, error) {
	spec := batch.Spec{Base: c.Base, Options: c.Options, Games: games, Seed: seed, Rotate: true, MaxPlies: c.MaxPlies, Workers: c.Workers}
	if c.headToHead() {
		for range game(cat, c.Base).Definition.Seats {
			spec.Players = append(spec.Players, p)
		}
		spec.Players[0].Tuning = t
	} else {
		for _, f := range c.Lineup {
			q := p
			q.Pick = f
			if f == c.Pick {
				q.Tuning = t
			}
			spec.Players = append(spec.Players, q)
		}
	}
	// Head to head, a game nobody won scores each seat a share of a win. In
	// a game with picks the study says who won (Cthulhu Wars' shared loss
	// is a loss for everyone, ADR 0133), as before.
	draw := 0.0
	if c.headToHead() {
		draw = 1 / float64(len(spec.Players))
	}
	ev := Eval{}
	sums := map[string]float64{}
	var sum, sumSq float64
	var mu sync.Mutex
	err := batch.Run(ctx, cat, spec, func(r batch.Record) {
		var won bool
		var values map[string]float64
		if c.headToHead() {
			won = r.Winner == spec.SeatOf(r.Index, 0)
		} else {
			var ok bool
			if won, values, ok = study.Score(r, c.Pick); !ok {
				return
			}
		}
		f := 0.0
		switch {
		case won:
			f = 1
		case r.Winner == 0 && draw > 0:
			f = draw
		}
		for _, m := range study.Measures() {
			if m.Scale > 0 {
				f += c.weight(m) * values[m.Name] / m.Scale
			}
		}
		mu.Lock()
		defer mu.Unlock()
		ev.Games++
		switch {
		case won:
			ev.Wins++
		case r.Winner == 0 && draw > 0:
			ev.Draws++
		}
		for k, v := range values {
			sums[k] += v
		}
		sum += f
		sumSq += f * f
	}, nil)
	if err != nil {
		return ev, err
	}
	if n := float64(ev.Games); n > 0 {
		ev.Rate = (float64(ev.Wins) + draw*float64(ev.Draws)) / n
		ev.Fitness = sum / n
		ev.Means = map[string]float64{}
		for k, v := range sums {
			ev.Means[k] = v / n
		}
		if n > 1 {
			variance := math.Max(0, (sumSq-sum*sum/n)/(n-1))
			ev.SE = math.Sqrt(variance / n)
		}
	}
	return ev, nil
}

// weight is the weight of measure m in the fitness.
func (c *Config) weight(m batch.Measure) float64 {
	if w, set := c.Weights[m.Name]; set {
		return w
	}
	return m.Weight
}

// beats reports whether a is ahead of b by more than the standard error of
// the difference: the best of several mutations is flattered by luck, and a
// mutation no better than its parent would otherwise pass about half the time.
func beats(a, b Eval) bool {
	return a.Fitness-b.Fitness > math.Sqrt(a.SE*a.SE+b.SE*b.SE)
}

// mutate returns a copy of t with a few knobs moved by a Gaussian step of
// sigma times their range, rounded to the knob's step and clipped to its
// range. A knob at 0 stays in the tuning: 0 is a number like any other.
func mutate(t batch.Tuning, knobs []batch.Knob, sigma float64, rng *rand.Rand) batch.Tuning {
	out := batch.Tuning{}
	for k, v := range t {
		out[k] = v
	}
	changed := false
	for !changed {
		for _, k := range knobs {
			// About three knobs per mutation: a noisy fitness cannot tell
			// which of fourteen changes helped.
			if rng.Float64() > 3/float64(len(knobs)) {
				continue
			}
			v := out[k.Name] + rng.NormFloat64()*sigma*(k.Max-k.Min)
			out[k.Name] = onStep(math.Max(k.Min, math.Min(k.Max, v)), k)
			changed = changed || out[k.Name] != t[k.Name]
		}
	}
	return out
}

// onStep rounds v to k's step (a half when it has none) within its range,
// and to the step's decimals, so that 0.1 steps read 3.3 and not
// 3.3000000000000003.
func onStep(v float64, k batch.Knob) float64 {
	step := k.Step
	if step <= 0 {
		step = 0.5
	}
	v = math.Round(v/step) * step
	if v > k.Max {
		v -= step
	}
	if v < k.Min {
		v += step
	}
	decimals := 0
	for decimals < 9 && math.Abs(step*math.Pow10(decimals)-math.Round(step*math.Pow10(decimals))) > 1e-9 {
		decimals++
	}
	v, _ = strconv.ParseFloat(strconv.FormatFloat(v, 'f', decimals, 64), 64)
	return v
}

func selectKnobs(all []batch.Knob, names []string) ([]batch.Knob, error) {
	if len(names) == 0 {
		return all, nil
	}
	var out []batch.Knob
	for _, n := range names {
		found := false
		for _, k := range all {
			if k.Name == n {
				out = append(out, k)
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("tune: unknown knob %q", n)
		}
	}
	return out, nil
}

// Run searches. onStep, if set, is called after every generation with the
// result so far (to print or save it). It returns the result so far with ctx's
// error when ctx ends.
func Run(ctx context.Context, cat *catalog.Catalog, c Config, onStep func(Step, Result)) (Result, error) {
	if err := c.defaults(); err != nil {
		return Result{}, err
	}
	study, err := c.studyOf(cat)
	if err != nil {
		return Result{}, err
	}
	knobs, err := selectKnobs(study.Knobs(), c.Knobs)
	if err != nil {
		return Result{}, err
	}
	parent := study.Shipped(c.Pick)
	if c.Init != nil {
		parent = c.Init
	}
	res := Result{Pick: c.Pick, Lineup: c.Lineup, Best: parent}
	rng := rand.New(rand.NewSource(c.Seed + 7))
	sigma := c.Sigma
	seedFor := func(gen, slot int) int64 { return c.Seed + int64(gen)*1_000_003 + int64(slot)*97_001 + 1 }

	for gen := 1; gen <= c.Generations; gen++ {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		seed := seedFor(gen, 0)
		pe, err := evaluate(ctx, cat, study, c, c.Player, parent, c.GamesPerEval, seed)
		if err != nil {
			return res, err
		}
		step := Step{Generation: gen, Parent: parent, ParentEval: pe, Sigma: sigma}
		type cand struct {
			t batch.Tuning
			e Eval
		}
		var cands []cand
		for i := 0; i < c.Population; i++ {
			t := mutate(parent, knobs, sigma, rng)
			e, err := evaluate(ctx, cat, study, c, c.Player, t, c.GamesPerEval, seed)
			if err != nil {
				return res, err
			}
			cands = append(cands, cand{t, e})
		}
		sort.SliceStable(cands, func(i, j int) bool { return cands[i].e.Fitness > cands[j].e.Fitness })
		best := cands[0]
		step.Best, step.BestEval = best.t, best.e
		if best.e.Fitness > pe.Fitness {
			// The best of several noisy tries is flattered by luck: it must beat
			// the parent again on games neither has played.
			cseed := seedFor(gen, 1)
			ce, err := evaluate(ctx, cat, study, c, c.Player, best.t, c.ConfirmGames, cseed)
			if err != nil {
				return res, err
			}
			cp, err := evaluate(ctx, cat, study, c, c.Player, parent, c.ConfirmGames, cseed)
			if err != nil {
				return res, err
			}
			step.ConfirmBest, step.ConfirmParent = ce, cp
			if beats(ce, cp) {
				step.Accepted = true
				parent = best.t
				res.Best = parent
			}
		}
		if step.Accepted {
			sigma = math.Min(0.4, sigma*1.15)
		} else {
			sigma = math.Max(0.04, sigma*0.9)
		}
		res.Steps = append(res.Steps, step)
		if onStep != nil {
			onStep(step, res)
		}
	}

	// A last comparison on games nothing was fitted to.
	vseed := seedFor(c.Generations+1, 2)
	te, err := evaluate(ctx, cat, study, c, *c.ValidatePlayer, res.Best, c.ValidateGames, vseed)
	if err != nil {
		return res, err
	}
	if c.headToHead() {
		even := 1 / float64(len(game(cat, c.Base).Definition.Seats))
		res.Validation = &Validation{Tuned: te}
		if te.SE > 0 {
			res.Validation.Z = (te.Rate - even) / te.SE
		}
		return res, nil
	}
	se, err := evaluate(ctx, cat, study, c, *c.ValidatePlayer, nil, c.ValidateGames, vseed)
	if err != nil {
		return res, err
	}
	res.Validation = &Validation{Tuned: te, Shipped: &se, Z: zDiff(te, se)}
	return res, nil
}

func game(cat *catalog.Catalog, id string) *catalog.CompiledGame {
	g, _ := cat.Get(id)
	return g
}

// zDiff is the z-score of the difference of two win rates.
func zDiff(a, b Eval) float64 {
	if a.Games == 0 || b.Games == 0 {
		return 0
	}
	p := (a.Rate*float64(a.Games) + b.Rate*float64(b.Games)) / float64(a.Games+b.Games)
	se := math.Sqrt(p * (1 - p) * (1/float64(a.Games) + 1/float64(b.Games)))
	if se == 0 {
		return 0
	}
	return (a.Rate - b.Rate) / se
}
