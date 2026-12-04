// Tests of a knockout's bracket: its shape at every size, what decides a match, and
// what becomes of a place nobody reaches.

package tournament_test

import (
	"reflect"
	"testing"

	"github.com/noderunner/bingle/internal/tournament"
)

// playRound adds a round's results: byes, and each match for whoever of it wins says.
func playRound(seeded []int64, results []tournament.Result, round int, wins func(a, b int64) int64) []tournament.Result {
	bracket := tournament.Elimination(seeded, results, 1, round-1)
	for i, p := range tournament.EliminationPairs(bracket, seeded, round) {
		r := tournament.Result{Round: round, Board: i + 1, A: p.A, B: p.B, ScoreA: 1}
		switch {
		case p.A == 0:
			continue
		case p.B != 0 && wins(p.A, p.B) == p.B:
			r.ScoreA, r.ScoreB = 0, 1
		}
		results = append(results, r)
	}
	return results
}

func TestEliminationEverySizeHasOneWinner(t *testing.T) {
	for n := 2; n <= 128; n++ {
		seeded := ids(n)
		rounds := tournament.EliminationRounds(n)
		var results []tournament.Result
		seed := map[int64]int{}
		for i, id := range seeded {
			seed[id] = i + 1
		}
		better := func(a, b int64) int64 {
			if seed[a] < seed[b] {
				return a
			}
			return b
		}
		for round := 1; round <= rounds; round++ {
			before := len(results)
			results = playRound(seeded, results, round, better)
			for _, r := range results[before:] {
				if r.B == 0 && round > 1 {
					t.Fatalf("%d players: a bye in round %d", n, round)
				}
				if r.B == 0 && seed[r.A] > 1<<rounds-n {
					t.Fatalf("%d players: seed %d has a bye", n, seed[r.A])
				}
				if r.B != 0 && round < rounds && seed[r.A]+seed[r.B] == 3 {
					t.Fatalf("%d players: seeds 1 and 2 meet in round %d", n, round)
				}
				if r.B != 0 && seed[r.A] < seed[r.B] {
					t.Fatalf("%d players: the better seed has the first seat", n)
				}
			}
		}
		games := 0
		for _, r := range results {
			if r.B != 0 {
				games++
			}
		}
		if games != n-1 {
			t.Fatalf("%d players: %d matches", n, games)
		}
		bracket := tournament.Elimination(seeded, results, 1, rounds)
		final := bracket[rounds-1][0]
		if len(bracket[rounds-1]) != 1 || !final.Over || final.Winner != seeded[0] {
			t.Fatalf("%d players: the final is %+v", n, final)
		}
		places := tournament.EliminationPlaces(bracket)
		if len(places) != n-1 || places[seeded[1]] != 2 || places[seeded[0]] != 0 {
			t.Fatalf("%d players: places %v", n, places)
		}
		if n == 8 && (places[seeded[2]] != 3 || places[seeded[3]] != 3 || places[seeded[4]] != 5 || places[seeded[7]] != 5) {
			t.Errorf("places of eight: %v", places)
		}
		if again := tournament.Elimination(seeded, results, 1, rounds); !reflect.DeepEqual(again, bracket) {
			t.Fatalf("%d players: another bracket from the same results", n)
		}
	}
}

func TestEliminationWhatDecidesAMatch(t *testing.T) {
	// Player 1 is the better seed. Each score is player 1's and player 2's.
	const open, level, nobody = -1, -2, 0
	for _, c := range []struct {
		name   string
		games  int
		scores [][2]float64
		want   int64
	}{
		{"nothing played", 1, nil, open},
		{"one game", 1, [][2]float64{{0, 1}}, 2},
		{"one of two", 2, [][2]float64{{1, 0}}, open},
		{"two of two", 2, [][2]float64{{1, 0}, {0.5, 0.5}}, 1},
		{"one each", 2, [][2]float64{{1, 0}, {0, 1}}, level},
		{"best of three", 2, [][2]float64{{1, 0}, {0, 1}, {0, 1}}, 2},
		{"a draw", 1, [][2]float64{{0.5, 0.5}}, level},
		{"a drawn decider", 1, [][2]float64{{0.5, 0.5}, {0.5, 0.5}}, level},
		{"the better seed after two", 1, [][2]float64{{0.5, 0.5}, {0.5, 0.5}, {0.5, 0.5}}, 1},
		{"and after two games", 2, [][2]float64{{0, 1}, {1, 0}, {0.5, 0.5}, {0.5, 0.5}}, 1},
		{"nobody scored", 1, [][2]float64{{0, 0}}, nobody},
		{"nobody scored twice", 2, [][2]float64{{0, 0}, {0, 0}}, nobody},
		{"one of two nobody came to", 2, [][2]float64{{0, 0}, {0, 1}}, 2},
		{"a decider nobody came to", 1, [][2]float64{{0.5, 0.5}, {0, 0}}, nobody},
	} {
		var results []tournament.Result
		for i, s := range c.scores {
			r := tournament.Result{Round: 1, Board: 1, A: 2, B: 1, ScoreA: s[1], ScoreB: s[0]}
			if i%2 == 1 {
				r = tournament.Result{Round: 1, Board: 1, A: 1, B: 2, ScoreA: s[0], ScoreB: s[1]}
			}
			results = append(results, r)
		}
		m := tournament.Elimination([]int64{1, 2}, results, c.games, 1)[0][0]
		got := m.Winner
		switch {
		case m.Level:
			got = level
		case !m.Over:
			got = open
		}
		if got != c.want {
			t.Errorf("%s: %d, want %d: %+v", c.name, got, c.want, m)
		}
	}
}

func TestEliminationAPlaceNobodyReaches(t *testing.T) {
	seeded := ids(8)
	none := func(round, board int, p tournament.Pair) tournament.Result {
		return tournament.Result{Round: round, Board: board, A: p.A, B: p.B}
	}
	// The lower half of the first round sends nobody on.
	var results []tournament.Result
	for i, p := range tournament.EliminationPairs(tournament.Elimination(seeded, nil, 1, 0), seeded, 1) {
		r := none(1, i+1, p)
		if i < 2 {
			r.ScoreA = 1
		}
		results = append(results, r)
	}
	bracket := tournament.Elimination(seeded, results, 1, 1)
	pairs := tournament.EliminationPairs(bracket, seeded, 2)
	if len(pairs) != 2 || pairs[0].B == 0 || pairs[1] != (tournament.Pair{}) {
		t.Fatalf("round 2: %+v", pairs)
	}
	results = append(results, tournament.Result{Round: 2, Board: 1, A: pairs[0].A, B: pairs[0].B, ScoreA: 1})
	bracket = tournament.Elimination(seeded, results, 1, 2)
	pairs = tournament.EliminationPairs(bracket, seeded, 3)
	if len(pairs) != 1 || pairs[0].A == 0 || pairs[0].B != 0 {
		t.Fatalf("the final: %+v, want a bye", pairs)
	}
	// With the bye they win; having withdrawn, with no line, nobody does.
	if m := tournament.Elimination(seeded, append(results, tournament.Result{Round: 3, Board: 1, A: pairs[0].A, ScoreA: 1}), 1, 3)[2][0]; m.Winner != pairs[0].A || !m.Bye {
		t.Errorf("a bye in the final: %+v", m)
	}
	bracket = tournament.Elimination(seeded, results, 1, 3)
	if m := bracket[2][0]; m.Winner != 0 || !m.Over || tournament.EliminationPlaces(bracket)[pairs[0].A] != 2 {
		t.Errorf("a final nobody came to: %+v", m)
	}
}

func TestEliminationSeeding(t *testing.T) {
	got := tournament.Seeded([]int64{1, 2, 3, 4, 5}, map[int64]float64{4: 1400, 2: 1600, 5: 1600})
	if want := []int64{2, 5, 4, 1, 3}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if tournament.Elimination(ids(1), nil, 1, 0) != nil || tournament.EliminationPairs(nil, nil, 1) != nil {
		t.Error("a bracket of one")
	}
}
