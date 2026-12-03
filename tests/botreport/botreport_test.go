// Tests of the bot report (internal/botreport, ADR 0183): its shape, that a
// seed repeats it, and that it finds what is out of line.
package botreport_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/botreport"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/engine/wasmrules"
	"github.com/noderunner/bingle/internal/games/meridians"
	"github.com/noderunner/bingle/tests/testdata"
	"github.com/noderunner/bingle/tests/testdata/draughts"
)

func game(t *testing.T, m catalog.Module, id string) *catalog.CompiledGame {
	t.Helper()
	cat := catalog.NewCatalog()
	if err := cat.RegisterModule(m); err != nil {
		t.Fatal(err)
	}
	g, ok := cat.Get(id)
	if !ok {
		t.Fatalf("no game %q", id)
	}
	return g
}

// small is a report at a budget small enough for a test.
func small(t *testing.T, g *catalog.CompiledGame, seed int64, workers int) *botreport.Report {
	t.Helper()
	r, err := botreport.Make(context.Background(), g, botreport.Options{Seed: seed, Workers: workers, Iterations: 12, Nodes: 300})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func codes(r *botreport.Report) []string {
	var out []string
	for _, f := range r.Findings {
		out = append(out, f.Code)
	}
	return out
}

// timeless is a report as JSON without what depends on the machine.
func timeless(t *testing.T, r *botreport.Report) string {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var strip func(v any) any
	strip = func(v any) any {
		switch v := v.(type) {
		case map[string]any:
			for _, k := range []string{"host", "ms", "filter_ms", "micros", "allocs", "seconds"} {
				delete(v, k)
			}
			for k := range v {
				v[k] = strip(v[k])
			}
		case []any:
			for i := range v {
				v[i] = strip(v[i])
			}
			// A finding about time.
			return slices.DeleteFunc(v, func(x any) bool {
				f, ok := x.(map[string]any)
				return ok && f["code"] == "slow-tactical"
			})
		}
		return v
	}
	out, err := json.MarshalIndent(strip(doc), "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestAReportHasItsShapeAndASeedRepeatsIt(t *testing.T) {
	g := game(t, meridians.Module(), "meridians-5")
	r := small(t, g, 3, 1)
	if !slices.Equal(r.Hooks, []string{"Heuristic", "HiddenInfo"}) || len(r.LeftOut) != 0 {
		t.Errorf("hooks %v, left out %v", r.Hooks, r.LeftOut)
	}
	if rg := r.Random; rg.Games != 20 || rg.Shortest < 1 || rg.Median < rg.Shortest || rg.Longest < rg.Median || len(rg.Endings) == 0 {
		t.Errorf("random games %+v", rg)
	}
	if len(r.Phases) != 4 || r.Phases[0].Positions != 20 || r.Phases[0].Legal.Min < 2 || r.Phases[0].Guided != nil {
		t.Errorf("phases %+v", r.Phases)
	}
	var calls []string
	for _, c := range r.Calls {
		calls = append(calls, c.Name)
		if c.Calls == 0 || c.Micros <= 0 {
			t.Errorf("call %+v", c)
		}
	}
	if !slices.Equal(calls, []string{"LegalSelections", "Apply", "Heuristic"}) {
		t.Errorf("calls %v", calls)
	}
	if len(r.Positions) != 8 || len(r.Tactical) != 8 || len(r.MCTS) != 8 || len(r.Minimax) != 8 {
		t.Fatalf("%d positions, and %d, %d and %d decisions", len(r.Positions), len(r.Tactical), len(r.MCTS), len(r.Minimax))
	}
	for i := range r.Positions {
		if f := r.Tactical[i].Filter; f == nil || f.Wins+f.Safe+f.Unsafe != r.Positions[i].Guided {
			t.Errorf("position %d: tactical sorted %+v of %d", i, f, r.Positions[i].Guided)
		}
		if d := r.MCTS[i]; d.Decided == "searched" && (d.Playouts != 12 || d.Candidates < 2 || len(d.Visits) == 0 || d.Never >= d.Candidates || d.Cap != 30 || !d.ByHeuristic || d.MeanPlies <= 0) {
			t.Errorf("position %d: MCTS %+v", i, d)
		}
		if d := r.Minimax[i]; d.Decided == "searched" && (d.Positions == 0 || d.Whole < 1 || d.MaxDepth != 6 || d.Moves == 0 || d.Tied < 1 || d.TiedAtMost < d.Tied || d.ThrownAway > d.CutShort || d.Leaf == "") {
			t.Errorf("position %d: minimax %+v", i, d)
		}
	}
	if len(r.Steadiness) == 0 {
		t.Error("no steadiness")
	}
	for _, s := range r.Steadiness {
		want := []int{1, 4}
		if s.Bot == "minimax" {
			want = []int{1}
		}
		var times []int
		for _, x := range s.Runs {
			times = append(times, x.Times)
			if x.Same < 1 || x.Same > x.Seeds || x.Choices < 1 || x.Choices > x.Seeds {
				t.Errorf("%s at %d: %+v", s.Bot, s.Position, x)
			}
		}
		if !slices.Equal(times, want) {
			t.Errorf("%s ran at %v times its budget", s.Bot, times)
		}
	}
	if h := r.Heuristic; h == nil || h.Values != 20*8*2 || h.Outside != 0 || h.Pairs != 160 || h.Finished+r.Random.NoWinner+r.Random.Capped != 20 {
		t.Errorf("heuristic %+v", h)
	}
	if h := r.Hidden; h == nil || h.Positions != 80 || h.ViewChanged != 0 || h.LegalChanged != 0 {
		t.Errorf("hidden information %+v", h)
	}
	if len(r.Repetition) != 3 {
		t.Errorf("repetition %+v", r.Repetition)
	}
	for _, c := range r.Repeats {
		if c.Positions == 0 || c.Same != c.Positions {
			t.Errorf("a seed does not repeat: %+v", c)
		}
	}
	if !slices.Contains(codes(r), "few-playouts") {
		t.Errorf("12 playouts a move are not few: %+v", r.Findings)
	}
	var text bytes.Buffer
	if err := r.Text(&text); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"(meridians-5 ", "Random games: 20", "Out of line\n  - MCTS has "} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("the text does not say %q:\n%s", want, text.String())
		}
	}

	// The same seed gives the same report but for times, however many workers
	// make it.
	if a, b := timeless(t, r), timeless(t, small(t, g, 3, 4)); a != b {
		t.Errorf("a seed does not repeat the report:\n%s\n%s", a, b)
	}
}

// A game searched inside its own rules, as a pack's is (ADR 0147), is
// reported from the replies alone.
func TestAPacksGameIsReportedFromItsReplies(t *testing.T) {
	g := game(t, testdata.DraughtsWith(wasmrules.Encoded(draughts.New)), draughts.ID)
	r := small(t, g, 1, 2)
	if !slices.Equal(r.Hooks, []string{"Searcher"}) || len(r.LeftOut) == 0 || r.Heuristic != nil || r.Hidden != nil {
		t.Errorf("hooks %v, left out %v, heuristic %v, hidden %v", r.Hooks, r.LeftOut, r.Heuristic, r.Hidden)
	}
	searched := 0
	for i, d := range r.MCTS {
		if d.Decided != "searched in the rules" {
			continue
		}
		if d.Playouts == 0 {
			continue // A win found at once, or the only safe move.
		}
		searched++
		if d.Candidates != r.Positions[i].Legal || len(d.Visits) == 0 || d.Cap != 0 {
			t.Errorf("position %d: MCTS %+v", i, d)
		}
	}
	if searched == 0 {
		t.Error("no position was searched in the rules")
	}
	for i, d := range r.Minimax {
		if d.Decided == "searched" || d.Whole != 0 {
			t.Errorf("position %d: minimax %+v", i, d)
		}
	}
	if r.Tactical[0].Filter != nil {
		t.Errorf("tactical counted %+v", r.Tactical[0].Filter)
	}
	for _, c := range r.Repeats {
		if c.Same != c.Positions {
			t.Errorf("a seed does not repeat: %+v", c)
		}
	}
	if reflect.DeepEqual(r.Random, small(t, g, 2, 2).Random) {
		t.Error("another seed played the same random games")
	}
	var text bytes.Buffer
	if err := r.Text(&text); err != nil || !strings.Contains(text.String(), "Not measured") {
		t.Errorf("%v:\n%s", err, text.String())
	}
}

// faulty are Meridians with a heuristic past 1 and a Determinize that plays a
// stone.
type faulty struct{ *meridians.Ruleset }

func (f faulty) Heuristic(game *catalog.CompiledGame, st *state.BoardState, seat int) float64 {
	return 20 * f.Ruleset.Heuristic(game, st, seat)
}

func (f faulty) Determinize(game *catalog.CompiledGame, st *state.BoardState, viewer int, rng *rand.Rand) *state.BoardState {
	legal := f.Legal(game, st, viewer)
	if len(legal) == 0 {
		return st
	}
	res, err := f.Apply(game, st, viewer, legal[rng.Intn(len(legal))])
	if err != nil || res.GameEnded {
		return st
	}
	return res.NewState
}

func TestAReportFindsFaultyHooks(t *testing.T) {
	m := meridians.Module()
	m.Rules = faulty{meridians.New()}
	found := codes(small(t, game(t, m, "meridians-5"), 1, 2))
	for _, want := range []string{"heuristic-range", "determinize"} {
		if !slices.Contains(found, want) {
			t.Errorf("the report does not say %s: %v", want, found)
		}
	}
}

// blind is Meridians with a heuristic that is no number at all.
type blind struct{ faulty }

func (blind) Heuristic(*catalog.CompiledGame, *state.BoardState, int) float64 { return math.NaN() }

// A number JSON has no form for does not lose the report that says so.
func TestAReportOfNumbersWithNoJSON(t *testing.T) {
	m := meridians.Module()
	m.Rules = blind{faulty{meridians.New()}}
	r := small(t, game(t, m, "meridians-5"), 1, 1)
	if !slices.Contains(codes(r), "heuristic-range") {
		t.Errorf("the report does not say the heuristic's range: %v", codes(r))
	}
	if _, err := json.Marshal(r); err != nil {
		t.Error(err)
	}
}

// A report that shares its machine gives way often, is made on its caller's
// goroutine, says how many of its searches had company, and leaves out what is
// the whole process's.
func TestASharedReport(t *testing.T) {
	g := game(t, testdata.Draughts(), draughts.ID)
	gave, beside := 0, 0
	o := botreport.Options{Seed: 3, Iterations: 12, Nodes: 300, Workers: 4}
	o.Shared = &botreport.Shared{
		GiveWay: func(context.Context) error { gave++; return nil },
		Beside:  func() int { beside++; return beside % 4 / 3 }, // after every other search
	}
	r, err := botreport.Make(context.Background(), g, o)
	if err != nil {
		t.Fatal(err)
	}
	plies := 0
	for _, x := range r.Repetition {
		plies += x.Plies
	}
	if h := r.Host; h.Workers != 1 || h.CPU != "" || h.Go != "" || 2*h.Searches != beside || h.Beside != h.Searches/2 {
		t.Errorf("%+v, asked %d times", h, beside)
	}
	if gave < r.Host.Searches+plies+r.Random.Shortest*r.Random.Games {
		t.Errorf("it gave way %d times in %d searches", gave, r.Host.Searches)
	}
	for _, c := range r.Calls {
		if c.Allocs != nil {
			t.Errorf("%s has allocations", c.Name)
		}
	}
	// Otherwise it is the report it would be alone.
	if a, b := timeless(t, r), timeless(t, small(t, g, 3, 1)); a != b {
		t.Errorf("sharing changes the report:\n%s\n%s", a, b)
	}

	// Losing its turn ends it, and a panic is its caller's.
	lost := errors.New("lost")
	o.Shared.GiveWay = func(context.Context) error { return lost }
	if _, err := botreport.Make(context.Background(), g, o); !errors.Is(err, lost) {
		t.Errorf("it lost its turn and answered %v", err)
	}
	searching := false
	o.Progress = func(stage string) { searching = strings.Contains(stage, "each position") }
	o.Shared.GiveWay = func(context.Context) error {
		if searching {
			panic("at the first search")
		}
		return nil
	}
	defer func() {
		if recover() == nil {
			t.Error("the panic was not the caller's")
		}
	}()
	_, _ = botreport.Make(context.Background(), g, o)
}

// A report stopped in the middle of a search is no report, though the search
// answers with its best so far.
func TestAStoppedReportIsNone(t *testing.T) {
	g := game(t, meridians.Module(), "meridians-5")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o := botreport.Options{Seed: 1, Iterations: 1 << 30, Nodes: 300}
	o.Progress = func(stage string) {
		if strings.Contains(stage, "each position") {
			time.AfterFunc(50*time.Millisecond, cancel)
		}
	}
	if r, err := botreport.Make(ctx, g, o); r != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("%v, %v", r, err)
	}
}
