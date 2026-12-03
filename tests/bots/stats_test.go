package bots_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/state"
)

// A search decides the same with a record as without one, and the record adds
// up (#484).
func TestASearchSaysWhatItDid(t *testing.T) {
	cat := weighCatalog(t)
	g, _ := cat.Get("othello")
	st, seat := benchPosition(t, g, 20)
	legal := state.LegalSelections(g, st, seat)
	plain := context.Background()
	evaluate := func(mk func() bots.Bot) bots.SearchStats {
		t.Helper()
		var s bots.SearchStats
		a, err := mk().(bots.Evaluator).Evaluate(plain, g, st, seat, legal)
		if err != nil {
			t.Fatal(err)
		}
		b, err := mk().(bots.Evaluator).Evaluate(bots.WithStats(plain, &s), g, st, seat, legal)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) {
			t.Errorf("without a record %+v, with one %+v", a, b)
		}
		if s.Decided != bots.Searched || s.Elapsed <= 0 {
			t.Errorf("decided %q in %v", s.Decided, s.Elapsed)
		}
		return s
	}

	s := evaluate(func() bots.Bot { return bots.NewMCTS(bots.MCTSOptions{Seed: 3, MaxIterations: 50}) })
	m := s.MCTS
	sum := 0
	for _, v := range m.Visits {
		sum += v
	}
	if m.Playouts != 50 || sum != 50 || m.Candidates != len(m.Visits)+m.Untried || m.BestLine < 1 || m.CutOff != 0 || m.PlayoutCap != bots.DefaultPlayoutPlies {
		t.Errorf("MCTS %+v", m)
	}
	// About 40 plies are left of a game of 60.
	if mean := float64(m.PlayoutPlies) / 50; mean < 30 || mean > 42 {
		t.Errorf("a playout ran %.1f plies", mean)
	}
	if f := s.Filter; f.Wins+f.Safe+f.Unsafe != len(legal) || f.Unlooked != 0 || f.Applied <= len(legal) || s.FilterTime > s.Elapsed {
		t.Errorf("the filter: %+v in %v of %v", f, s.FilterTime, s.Elapsed)
	}
	if m := evaluate(func() bots.Bot {
		return bots.NewMCTS(bots.MCTSOptions{Seed: 3, MaxIterations: 50, MaxPlayoutPlies: 10})
	}).MCTS; m.CutOff != 50 || m.PlayoutPlies != 500 || m.ByHeuristic {
		t.Errorf("MCTS cut off at 10 plies: %+v", m)
	}

	// A budget that runs out in a pass: the passes' positions are all there are.
	d := evaluate(func() bots.Bot { return bots.NewMinimax(bots.MinimaxOptions{Seed: 3, NodeBudget: 3000}) }).Minimax
	nodes := 0
	for i, p := range d.Passes {
		nodes += p.Positions
		if p.Depth != i+1 || p.Whole != (p.Depth <= d.Whole) {
			t.Errorf("pass %d: %+v, whole to %d", i, p, d.Whole)
		}
	}
	if nodes != d.Positions || d.Positions > 3000 || len(d.Scores) != len(legal) || d.Leaf != bots.LeafMaterial || d.MaxDepth != bots.DefaultMinimaxDepth || d.Forced {
		t.Errorf("minimax %+v", d)
	}

	// Tactical, and a record used again: nothing is left of the search before.
	if _, err := bots.NewTactical(1).Choose(bots.WithStats(plain, &s), g, st, seat, legal); err != nil {
		t.Fatal(err)
	}
	if s.MCTS != nil || s.Filter == nil || s.Decided != bots.Searched {
		t.Errorf("tactical %+v", s)
	}
	if _, err := bots.NewMinimax(bots.MinimaxOptions{Seed: 1}).Choose(bots.WithStats(plain, &s), g, st, seat, legal[:1]); err != nil {
		t.Fatal(err)
	}
	if s.Decided != bots.OnlyMove || s.Minimax != nil || s.Filter != nil {
		t.Errorf("the only move %+v", s)
	}
}

// The tactical filter counts the moves it kept without looking at the replies.
func TestTheFilterSaysWhereItsBudgetRanOut(t *testing.T) {
	g, _ := weighCatalog(t).Get("go-19x19")
	st, seat := benchPosition(t, g, 10)
	legal := state.LegalSelections(g, st, seat)
	var s bots.SearchStats
	if _, err := bots.NewTactical(1).Choose(bots.WithStats(context.Background(), &s), g, st, seat, legal); err != nil {
		t.Fatal(err)
	}
	if f := s.Filter; f.Unlooked == 0 || f.Unlooked >= len(legal) || f.Wins+f.Safe+f.Unsafe != len(legal) {
		t.Errorf("of %d moves: %+v", len(legal), f)
	}
}
