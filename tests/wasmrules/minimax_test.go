package wasmrules_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/noderunner/bingle/internal/engine/wasmrules"
	"github.com/noderunner/bingle/internal/engine/wasmrules/guest"
	"github.com/noderunner/bingle/tests/testdata/draughts"
)

// A pack's minimax gives the same answer for the same seed and budget, with
// its alternatives best first, as the host's does (#478).
func TestThePacksMinimaxGivesTheSameAnswerForTheSameSeedAndBudget(t *testing.T) {
	var g *guest.Game
	captured := func(game *guest.Game) (guest.Rules, error) { g = game; return draughts.New(game) }
	if _, err := wasmrules.Native(captured).Start(nativeGames(t)[draughts.ID], 1); err != nil {
		t.Fatal(err)
	}
	rules, err := draughts.New(g)
	if err != nil {
		t.Fatal(err)
	}
	colors := map[int]string{1: "black", 2: "white"}
	for seed := uint64(1); seed <= 3; seed++ {
		steps := playOut(t, nativeGames(t)[draughts.ID], seed, int64(seed), 30)
		for _, at := range []int{0, 10, 20, 30} {
			if at >= len(steps) {
				continue
			}
			var pos *guest.Position
			if err := json.Unmarshal([]byte(steps[at].Position), &pos); err != nil {
				t.Fatal(err)
			}
			seat := rules.ImpulseSeat(pos)
			if seat == 0 {
				continue
			}
			req := guest.BotRequest{Level: guest.LevelMinimax, Nodes: 3000, Seed: seed}
			a, err := guest.Search(rules, colors, len(g.Board.Positions), pos, seat, req)
			if err != nil {
				t.Fatal(err)
			}
			b, err := guest.Search(rules, colors, len(g.Board.Positions), pos, seat, req)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(a, b) {
				t.Errorf("seed %d, selection %d: %+v, then %+v", seed, at, a, b)
			}
			if len(a.Alternatives) > 4 || !reflect.DeepEqual(a.Alternatives[0].Selection, a.Selection) {
				t.Errorf("seed %d, selection %d: alternatives %+v for %+v", seed, at, a.Alternatives, a.Selection)
			}
			for k := 1; k < len(a.Alternatives); k++ {
				if a.Alternatives[k].WinRate > a.Alternatives[k-1].WinRate {
					t.Errorf("seed %d, selection %d: alternatives out of order: %+v", seed, at, a.Alternatives)
				}
			}
		}
	}
}
