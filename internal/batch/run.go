// Package batch plays many bot-versus-bot games in memory and records what
// happened in each, so that bots can be compared and tuned, and a game itself
// studied — how often the first player wins, how long a game runs, how often it
// is drawn. It touches neither the database nor the rooms: the caller decides
// where records go.
//
// Every game can be batched. A game whose family registered a Study (see
// study.go) may also pick something per seat and is watched by its observer,
// which measures far more than who won (Cthulhu Wars' Doom, Gates, spellbooks
// and battles); any other game is played the same way without that, and its
// report holds what any game has: the outcome per seat, the bots that played,
// the length and how the games ended.
package batch

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/cpu"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/metrics"
	"github.com/noderunner/bingle/internal/repro"
)

// Player is one seat of the table and the bot that plays it.
type Player struct {
	// Pick is what the seat plays as, in a game whose study picks per seat
	// (a Cthulhu Wars cult: gc, cc, bg, ys, ww or sl). Any other game leaves
	// it empty: its seats are the game's own.
	Pick string `json:"faction,omitempty"`
	// Bot is a built-in bot id: random, tactical, minimax or mcts.
	Bot string `json:"bot"`
	// MCTSIterations bounds the mcts bot per move (it is reproducible and
	// much faster than wall-clock time); MinimaxNodes bounds minimax. These
	// and the options below are each for the bot named: a zero keeps the
	// bot's default, and a bot takes no notice of another's options.
	MCTSIterations int `json:"mcts_iterations,omitempty"`
	MinimaxNodes   int `json:"minimax_nodes,omitempty"`
	// MCTSPlayoutPlies bounds one random playout of mcts and MCTSExploration
	// is its UCT exploration constant (default: the game's, or 120 and 1.4).
	MCTSPlayoutPlies int     `json:"mcts_playout_plies,omitempty"`
	MCTSExploration  float64 `json:"mcts_exploration,omitempty"`
	// MinimaxDepth caps how deep minimax searches, in plies (default: the
	// game's, or 6), and MinimaxNoConnectivity turns off the connection term
	// of its heuristic.
	MinimaxDepth          int  `json:"minimax_depth,omitempty"`
	MinimaxNoConnectivity bool `json:"minimax_no_connectivity,omitempty"`
	// Tuning sets the study's knobs for this seat by name (see Study.Knobs):
	// a guide's numbers, or the numbers a Tuner's game is searched by, such as
	// Chess's; nil plays with the shipped ones.
	Tuning Tuning `json:"tuning,omitempty"`
}

// Config is the player's search options, as its bot is built with them.
func (p Player) Config() bots.Config {
	return bots.Config{
		MCTSIterations: p.MCTSIterations, MCTSPlayoutPlies: p.MCTSPlayoutPlies, MCTSExploration: p.MCTSExploration,
		MinimaxNodes: p.MinimaxNodes, MinimaxDepth: p.MinimaxDepth, MinimaxNoConnectivity: p.MinimaxNoConnectivity,
	}
}

// Spec describes a batch.
type Spec struct {
	// Base is the game, e.g. "cthulhu-wars-5p" or "hex-11"; the number of
	// Players must equal its number of seats.
	Base string `json:"base"`
	// Options are the study's options for the table (Cthulhu Wars' "hp", the
	// High Priests). A spec saved before options were general says
	// high_priests instead, which reads as "hp".
	Options []string `json:"options,omitempty"`
	Players []Player `json:"players"`
	Games   int      `json:"games"`
	Seed    int64    `json:"seed"`
	// Rotate seats the players differently in every game (a cyclic shift), so
	// that the order of play does not favour a cult.
	Rotate bool `json:"rotate"`
	// MaxPlies ends a game that runs too long as unfinished (default 3000).
	MaxPlies int `json:"max_plies,omitempty"`
	// EventGames is how many games (the first ones) keep every decision.
	EventGames int `json:"event_games,omitempty"`
	// Workers is how many games are played at once (default: the CPUs
	// background work may use, three quarters of them unless the operator
	// keeps more for live play; ADR 0162). More than that take turns.
	Workers int `json:"workers,omitempty"`
	// Limits are the ceilings this one batch may use in place of the
	// server's, each field that is set. Only an administrator's request may
	// send them (ADR 0161).
	Limits *Ceilings `json:"limits,omitempty"`
	// GameBots is what the game said of how the bots search it when the batch
	// was queued (dsl.BotsDef), what a player that sets nothing plays with:
	// Validate sets it, in place of anything a request sent, so that a
	// report says it after the game has changed it (ADR 0181).
	GameBots *dsl.BotsDef `json:"game_bots,omitempty"`
}

// Event is one decision of a game.
type Event struct {
	Ply   int    `json:"ply"`
	Seat  int    `json:"seat"`
	Round int    `json:"round"`
	Move  string `json:"move"`
}

// Record is one finished game.
type Record struct {
	Index int   `json:"index"`
	Seed  int64 `json:"seed"`
	// GameID is the game the table was played as (a derived one for a table of
	// cults); Seating lists the cult key in each seat, empty for a game whose
	// seats are its own, and Bots the bot that played each seat.
	GameID  string   `json:"game_id"`
	Seating []string `json:"seating"`
	Bots    []string `json:"bots,omitempty"`
	// BotNames is each seat's bot with what the spec set of its search
	// (bots.Config.Name): what a report counts apart.
	BotNames []string `json:"bot_names,omitempty"`
	// The outcome every game has: who won (0 for a draw or an unfinished
	// game), why it ended, and how long it ran.
	Winner    int    `json:"winner"`
	EndReason string `json:"end_reason"`
	Plies     int    `json:"plies"`
	Rounds    int    `json:"rounds"`
	// Metrics is what the game's study measured (see Observer); it is empty
	// for a game without one.
	Metrics json.RawMessage `json:"metrics,omitempty"`
	Events  []Event         `json:"events,omitempty"`
}

// UnmarshalJSON reads a spec, including one saved when the High Priests were
// a field of their own.
func (s *Spec) UnmarshalJSON(data []byte) error {
	type plain Spec
	var v struct {
		plain
		HighPriests bool `json:"high_priests"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*s = Spec(v.plain)
	if v.HighPriests && !slices.Contains(s.Options, "hp") {
		s.Options = append(s.Options, "hp")
	}
	return nil
}

// SpecSchema is the JSON Schema of a spec as the server reads and sends it:
// what UnmarshalJSON accepts, written out because the generator cannot reflect
// a type with a decoder of its own (ADR 0134). It lives beside Spec so that
// the two change together, and a test holds them to each other. ref gives the
// schema (a $ref) of a nested type.
//
// A request's spec (request true) requires only what Validate refuses to go
// without, and its limits may name only some of the ceilings; a spec the server
// sends carries every field but the optional ones.
func SpecSchema(ref func(reflect.Type) map[string]any, request bool) map[string]any {
	players := map[string]any{"type": "array", "items": ref(reflect.TypeFor[Player]())}
	var limits map[string]any
	if request {
		props := map[string]any{}
		ct := reflect.TypeFor[Ceilings]()
		for i := range ct.NumField() {
			props[strings.Split(ct.Field(i).Tag.Get("json"), ",")[0]] = map[string]any{"type": "integer"}
		}
		limits = map[string]any{"type": "object", "properties": props}
	} else {
		limits = ref(reflect.TypeFor[Ceilings]())
	}
	limits["description"] = "The ceilings this one batch may use in place of the server's, each one that is set. Only an administrator's own session may send them (ADR 0161)."
	required := []any{"base", "players", "games", "seed", "rotate"}
	description := "What a batch plays: the game, the bot in each seat, how many games and from what seed."
	if request {
		required = []any{"base", "players", "games"}
		description = "A batch to start: its spec and a name."
	}
	props := map[string]any{
		"base":        map[string]any{"type": "string", "description": "The game, e.g. cthulhu-wars-5p or hex-11. The number of players must equal its number of seats."},
		"options":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The study's options for the table (Cthulhu Wars' hp, the High Priests)."},
		"players":     players,
		"games":       map[string]any{"type": "integer", "description": "How many games to play, at least 1 and at most the server's ceiling."},
		"seed":        map[string]any{"type": "integer", "description": "The seed the games' seeds follow from."},
		"rotate":      map[string]any{"type": "boolean", "description": "Seat the players differently in every game (a cyclic shift), so that the order of play does not favour a cult."},
		"max_plies":   map[string]any{"type": "integer", "description": "Ends a game that runs too long as unfinished (default 3000)."},
		"event_games": map[string]any{"type": "integer", "description": "How many games (the first ones) keep every decision."},
		"workers":     map[string]any{"type": "integer", "description": "How many games are played at once, within the server's ceiling."},
		"limits":      limits,
		"high_priests": map[string]any{"type": "boolean", "deprecated": true,
			"description": "Read for a spec saved before options were general: true reads as the option hp. The server never sends it."},
	}
	if !request {
		// The server's own record, which a request does not send.
		props["game_bots"] = map[string]any{"allOf": []any{ref(reflect.TypeFor[dsl.BotsDef]())},
			"description": "How the game's bots searched it when the batch was queued, where it differs from the defaults: what a player that sets nothing plays with (ADR 0181). Absent when the game sets nothing."}
	}
	return map[string]any{
		"type":        "object",
		"description": description,
		"properties":  props,
		"required":    required,
	}
}

// DefaultWorkers is how many games run at once when a spec does not say: the
// CPUs background work may use (cpu.Budget.BackgroundShare), which is three
// quarters of them unless the operator keeps more for live play (ADR 0162).
func DefaultWorkers() int {
	return cpu.Shared().BackgroundShare()
}

// DefaultMaxPlies is the ply cap of a game when a spec sets none.
const DefaultMaxPlies = 3000

// Validate checks a spec against the catalog and fills in its defaults.
func (s *Spec) Validate(cat *catalog.Catalog) error {
	base, ok := cat.Get(s.Base)
	if !ok {
		return fmt.Errorf("batch: unknown game %q", s.Base)
	}
	if cat.Withdrawn(s.Base) {
		return fmt.Errorf("batch: %q is no longer offered for a new game", s.Base)
	}
	if n := len(base.Definition.Seats); len(s.Players) != n {
		return fmt.Errorf("batch: %s seats %d players, the spec has %d", s.Base, n, len(s.Players))
	}
	picks := 0
	for _, p := range s.Players {
		if p.Pick != "" {
			picks++
		}
		if _, ok := bots.Make(p.Bot, 1); !ok {
			return fmt.Errorf("batch: unknown bot %q", p.Bot)
		}
	}
	// A table either picks for every seat (a game whose seats are a choice)
	// or for none (a game whose seats are its own).
	if picks != 0 && picks != len(s.Players) {
		return fmt.Errorf("batch: %d of %d seats pick: pick for all of them or for none", picks, len(s.Players))
	}
	study := StudyOf(base)
	if study == nil {
		if picks != 0 || len(s.Options) != 0 {
			return fmt.Errorf("batch: %s has nothing to pick per seat and no options", s.Base)
		}
		for _, p := range s.Players {
			if p.Tuning != nil {
				return fmt.Errorf("batch: %s has no knobs to tune", s.Base)
			}
		}
	}
	if tuner, ok := study.(Tuner); ok {
		for _, p := range s.Players {
			if p.Tuning == nil {
				continue
			}
			if _, err := tuner.Tuned(base, p.Tuning); err != nil {
				return fmt.Errorf("batch: %w", err)
			}
		}
	}
	if s.Games < 1 {
		return fmt.Errorf("batch: games must be at least 1")
	}
	s.GameBots = nil
	if b := base.Definition.Bots; b != nil && *b != (dsl.BotsDef{}) {
		gb := *b
		s.GameBots = &gb
	}
	if s.MaxPlies <= 0 {
		s.MaxPlies = DefaultMaxPlies
	}
	if s.Workers <= 0 {
		s.Workers = DefaultWorkers()
	}
	for i := range s.Players {
		id, _, err := s.layout(cat, i)
		if err != nil {
			return err
		}
		if _, ok := cat.Get(id); !ok {
			return fmt.Errorf("batch: cannot build the table %q", id)
		}
		if !s.Rotate {
			break
		}
	}
	return nil
}

// layout is the game id and the players in seat order for game i: the
// players moved round the seats when the spec rotates them, and the table the
// game's study makes of their picks.
func (s *Spec) layout(cat *catalog.Catalog, i int) (string, []Player, error) {
	n := len(s.Players)
	shift := 0
	if s.Rotate {
		shift = i % n
	}
	seated := make([]Player, n)
	picks := make([]string, n)
	for j := range seated {
		seated[j] = s.Players[(j+shift)%n]
		picks[j] = seated[j].Pick
	}
	base, _ := cat.Get(s.Base)
	study := StudyOf(base)
	if study == nil {
		return s.Base, seated, nil
	}
	id, err := study.Table(s.Base, picks, s.Options)
	if err != nil {
		return "", nil, fmt.Errorf("batch: %w", err)
	}
	return id, seated, nil
}

// SeatOf is the seat Players[player] takes in game i (from 1).
func (s *Spec) SeatOf(i, player int) int {
	n := len(s.Players)
	shift := 0
	if s.Rotate {
		shift = i % n
	}
	return (player-shift+n)%n + 1
}

// batchRepro is where a batch writes repro bundles, set alongside the
// registry. A nil writer writes none.
var batchRepro *repro.Writer

// SetRepro gives this package somewhere to write repro bundles.
func SetRepro(w *repro.Writer) { batchRepro = w }

// writeBatchRepro records one impossible thing a batch ran into. A batch plays
// hundreds of games unattended, which makes it the likeliest place for a rules
// hole to turn up and the least likely place for anybody to be watching — so
// it files its own.
func writeBatchRepro(kind repro.Kind, game *catalog.CompiledGame, spec Spec, rec Record, st *state.BoardState, seat int, mv *state.Selection, cause error) {
	if !batchRepro.On() {
		return
	}
	b := repro.Of(kind, game, rec.GameID, st, seat, mv, cause)
	b.Seed = uint64(rec.Seed)
	b.Note = fmt.Sprintf("game %d of a %q batch, at ply %d", rec.Index, spec.Base, rec.Plies+1)
	for _, ev := range rec.Events {
		if ev.Move == "" {
			b.Moves = nil
			break
		}
		b.Moves = append(b.Moves, ev.Move)
	}
	batchRepro.Write(b)
}

// batchMetrics is the registry the worker count is reported to. It is a
// package-level handle, like the bots' node counters, so that Run's signature
// stays what every caller and test already passes; a nil one records nothing.
var batchMetrics *metrics.Metrics

// SetMetrics hands this package the registry to record into.
func SetMetrics(m *metrics.Metrics) { batchMetrics = m }

// Run plays the batch, calling sink with every finished game (from several
// goroutines, in no particular order) and progress with the number of games
// finished so far. It returns when all are played or ctx ends.
func Run(ctx context.Context, cat *catalog.Catalog, spec Spec, sink func(Record), progress func(done int)) error {
	if err := spec.Validate(cat); err != nil {
		return err
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	// How many games a batch plays at once, so a server that feels slow
	// while a batch runs says why.
	batchMetrics.SetBatchWorkers(spec.Workers)
	defer batchMetrics.SetBatchWorkers(0)
	for w := 0; w < spec.Workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				rec, err := PlayGame(ctx, cat, spec, i)
				if err != nil {
					continue
				}
				sink(rec)
				mu.Lock()
				done++
				d := done
				mu.Unlock()
				if progress != nil {
					progress(d)
				}
			}
		}()
	}
	for i := 0; i < spec.Games && ctx.Err() == nil; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return ctx.Err()
}

// PlayGame plays game number i of the batch. It is background work (ADR
// 0162): it waits for a slot of the server's CPU budget before it plays, and
// gives way between plies to live play and, in turn, to other background work.
func PlayGame(ctx context.Context, cat *catalog.Catalog, spec Spec, i int) (Record, error) {
	id, seated, err := spec.layout(cat, i)
	if err != nil {
		return Record{}, err
	}
	game, ok := cat.Get(id)
	if !ok {
		return Record{}, fmt.Errorf("batch: unknown game %q", id)
	}
	seed := spec.Seed + int64(i)
	rec := Record{Index: i, Seed: seed, GameID: id}
	botFor := map[int]bots.Bot{}
	tuning := map[int]Tuning{}
	study := StudyOf(game)
	tuner, _ := study.(Tuner)
	// searched is the game each seat's bot searches: its own, with its
	// tuning's numbers, for a seat with a tuning of a Tuner's game.
	searched := map[int]*catalog.CompiledGame{}
	for j, p := range seated {
		seat := j + 1
		b, ok := bots.MakeConfigured(p.Bot, seed*1000+int64(seat), p.Config())
		if !ok {
			return rec, fmt.Errorf("batch: unknown bot %q", p.Bot)
		}
		botFor[seat] = b
		searched[seat] = game
		if tuner != nil && p.Tuning != nil {
			g, err := tuner.Tuned(game, p.Tuning)
			if err != nil {
				return rec, fmt.Errorf("batch: %w", err)
			}
			searched[seat] = g
		} else {
			tuning[seat] = p.Tuning
		}
		rec.Seating = append(rec.Seating, p.Pick)
		rec.Bots = append(rec.Bots, p.Bot)
		rec.BotNames = append(rec.BotNames, p.Config().Name(p.Bot))
	}
	st, err := state.InitialStateSeeded(game, uint64(seed)*1000003+1)
	if err != nil {
		return rec, err
	}
	// The observer measures more than the outcome (Cthulhu Wars' Doom, Gates
	// and battles): it is the study's, and a game without one is watched only
	// by its outcome.
	var obs Observer
	if study != nil {
		obs = study.Observer(game)
	}
	keep := i < spec.EventGames
	seat := state.StartSeat(game, st)
	winner, reason := 0, "unfinished"
	slot, err := cpu.Shared().Background(ctx)
	if err != nil {
		return rec, err
	}
	defer slot.Release()
	for ply := 0; ply < spec.MaxPlies; ply++ {
		if ctx.Err() != nil {
			return rec, ctx.Err()
		}
		if err := slot.GiveWay(ctx); err != nil {
			return rec, err
		}
		legal := state.LegalSelections(game, st, seat)
		if len(legal) == 0 {
			reason = "no-legal-moves"
			// A position with no moves and no win rule to end the game is a
			// hole in the rules, and a batch is where it shows up first.
			writeBatchRepro(repro.BatchNoLegalMoves, game, spec, rec, st, seat, nil, nil)
			break
		}
		guided := legal
		switch {
		case study != nil && tuning[seat] != nil && len(legal) > 1:
			if g := study.Guide(game, st, seat, legal, tuning[seat]); len(g) > 0 {
				guided = g
			}
		default:
			guided = state.GuidedMoves(searched[seat], st, seat, legal)
		}
		mv, err := botFor[seat].Choose(ctx, searched[seat], st, seat, guided)
		if err != nil {
			mv = legal[0]
		}
		r, err := state.Apply(game, st, seat, mv)
		if err != nil {
			reason = "illegal-move"
			// mv came from Legal's own list, so this is Apply contradicting
			// Legal: always impossible, never the bot's fault.
			writeBatchRepro(repro.BatchIllegalMove, game, spec, rec, st, seat, &mv, err)
			break
		}
		if obs != nil {
			obs.Observe(st, r.NewState, seat, mv)
		}
		rec.Plies = ply + 1
		if keep {
			rec.Events = append(rec.Events, Event{Ply: ply + 1, Seat: seat, Move: r.Notation})
		}
		if r.GameEnded {
			reason = r.EndReason
			if r.WinnerSeat != nil {
				winner = *r.WinnerSeat
			}
			st = r.NewState
			break
		}
		st, seat = r.NewState, r.NextImpulseSeat
	}
	rec.Winner, rec.EndReason = winner, reason
	if obs != nil {
		rec.Metrics, rec.Plies, rec.Rounds = obs.Finish(st, winner, reason)
	}
	return rec, nil
}
