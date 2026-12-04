package tune

import (
	"math"
	"math/rand"
	"testing"

	"github.com/noderunner/bingle/internal/batch"
)

// A mutation moves a knob by its step, so a small number is searched in small
// steps, and keeps a knob that reaches 0 rather than dropping it to the
// shipped number (#481).
func TestAMutationKeepsToEachKnobsStep(t *testing.T) {
	knobs := []batch.Knob{
		{Name: "pawn_advance", Min: 0, Max: 0.2, Step: 0.01},
		{Name: "queen", Min: 6, Max: 12, Step: 0.1},
		{Name: "half", Min: -1, Max: 1},
	}
	rng := rand.New(rand.NewSource(1))
	parent := batch.Tuning{"pawn_advance": 0.05, "queen": 9, "half": 0}
	sawSmall, sawZero := false, false
	for range 500 {
		m := mutate(parent, knobs, 0.15, rng)
		for _, k := range knobs {
			v, ok := m[k.Name]
			if !ok {
				t.Fatalf("%s was dropped: %v", k.Name, m)
			}
			step := k.Step
			if step == 0 {
				step = 0.5
			}
			if r := v / step; math.Abs(r-math.Round(r)) > 1e-9 || v < k.Min || v > k.Max {
				t.Fatalf("%s = %v is off its step of %v or out of its range", k.Name, v, step)
			}
		}
		pa := m["pawn_advance"]
		sawSmall = sawSmall || (pa != 0 && pa != 0.05 && pa < 0.1)
		sawZero = sawZero || pa == 0
	}
	if !sawSmall || !sawZero {
		t.Errorf("pawn_advance never moved by a small step (%v) or never reached 0 (%v)", sawSmall, sawZero)
	}
}

// A confirmation accepts a mutation only when it is ahead of its parent by
// more than the standard error of the difference.
func TestAChangeMustBeatItsParentByAStandardError(t *testing.T) {
	parent := Eval{Fitness: 0.50, SE: 0.03}
	for _, c := range []struct {
		fitness float64
		want    bool
	}{{0.50, false}, {0.52, false}, {0.55, true}} {
		if got := beats(Eval{Fitness: c.fitness, SE: 0.03}, parent); got != c.want {
			t.Errorf("%.2f against %.2f: beats = %v, want %v", c.fitness, parent.Fitness, got, c.want)
		}
	}
}
