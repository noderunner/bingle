package chess

import (
	"encoding/json"
	"fmt"
	"math"

	"github.com/noderunner/bingle/internal/batch"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// Study is Chess's practice study (batch.Study, ADR 0126): knobs and nothing
// else. Its knobs are the numbers its bots search standard chess and Chess960
// by, and a seat's tuning reaches its bot's whole search (batch.Tuner): the
// heuristic, minimax's and MCTS's, and MCTS's weights. A pawn is the unit
// the pieces are worth.
type Study struct{}

var (
	_ batch.Study = Study{}
	_ batch.Tuner = Study{}
)

// knobs are the study's knobs, each with where it lives in weights.
var knobs = []struct {
	batch.Knob
	at func(*weights) *float64
}{
	{batch.Knob{Name: "knight", Min: 2, Max: 4.5, Step: 0.1}, func(w *weights) *float64 { return &w.value[kKnight] }},
	{batch.Knob{Name: "bishop", Min: 2, Max: 4.5, Step: 0.1}, func(w *weights) *float64 { return &w.value[kBishop] }},
	{batch.Knob{Name: "rook", Min: 3.5, Max: 7, Step: 0.1}, func(w *weights) *float64 { return &w.value[kRook] }},
	{batch.Knob{Name: "queen", Min: 6, Max: 12, Step: 0.1}, func(w *weights) *float64 { return &w.value[kQueen] }},
	{batch.Knob{Name: "pawn_advance", Min: 0, Max: 0.2, Step: 0.01}, func(w *weights) *float64 { return &w.pawnAdvance }},
	// Only MCTS weighs its moves: a minimax run leaves these two out.
	{batch.Knob{Name: "capture_weight", Min: 0, Max: 10, Step: 0.5}, func(w *weights) *float64 { return &w.capture }},
	{batch.Knob{Name: "promote_weight", Min: 0, Max: 20, Step: 1}, func(w *weights) *float64 { return &w.promote }},
}

// Table is the game itself: chess has nothing to pick per seat and no
// options.
func (Study) Table(base string, picks []string, options []string) (string, error) {
	for _, p := range picks {
		if p != "" {
			return "", fmt.Errorf("chess has nothing to pick per seat")
		}
	}
	if len(options) > 0 {
		return "", fmt.Errorf("chess has no options")
	}
	return base, nil
}

// Observer is none: a game is watched by its outcome.
func (Study) Observer(*catalog.CompiledGame) batch.Observer { return nil }

// Report adds nothing to the common report.
func (Study) Report(*catalog.CompiledGame, []batch.Record) (map[string]json.RawMessage, error) {
	return nil, nil
}

// Knobs are the numbers a tuning may set.
func (Study) Knobs() []batch.Knob {
	out := make([]batch.Knob, len(knobs))
	for i, k := range knobs {
		out[i] = k.Knob
	}
	return out
}

// Shipped is the numbers standard chess and Chess960 ship with.
func (Study) Shipped(string) batch.Tuning {
	w := shipped
	t := batch.Tuning{}
	for _, k := range knobs {
		t[k.Name] = *k.at(&w)
	}
	return t
}

// Guide is the moves the game's guide leaves under tuning t. A batch hands a
// tuned seat its own game instead (Tuned), so this is only for a caller that
// asks the study.
func (s Study) Guide(game *catalog.CompiledGame, st *state.BoardState, seat int, legal []state.Selection, t batch.Tuning) []state.Selection {
	if g, err := s.Tuned(game, t); err == nil {
		game = g
	}
	return state.GuidedMoves(game, st, seat, legal)
}

// Measures are none: a tuning is fitted to the games won.
func (Study) Measures() []batch.Measure { return nil }

// Score is not for chess, which has no picks: a tuning search plays it head
// to head.
func (Study) Score(batch.Record, string) (bool, map[string]float64, bool) { return false, nil, false }

// Tuned is game with its bots searching by t, the shipped numbers for the
// knobs t leaves out. Only standard chess and Chess960 take a tuning: the
// other variants keep their own numbers.
func (Study) Tuned(game *catalog.CompiledGame, t batch.Tuning) (*catalog.CompiledGame, error) {
	if v := variantOf(game); v != vStandard && v != v960 {
		return nil, fmt.Errorf("%s keeps its own numbers: only chess and Chess960 take a tuning", game.Definition.ID)
	}
	w := shipped
	for name, x := range t {
		found := false
		for _, k := range knobs {
			if k.Name == name {
				*k.at(&w) = x
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("chess has no knob %q", name)
		}
		if math.IsNaN(x) || math.IsInf(x, 0) || x < 0 {
			return nil, fmt.Errorf("chess's knob %s cannot be %v", name, x)
		}
	}
	out := *game
	out.Rules = &Ruleset{w: &w}
	return &out, nil
}
