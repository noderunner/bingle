package tournament

// Deciders is how many deciding games a level match of a knockout may have. After
// them the better seed goes through.
const Deciders = 2

// Match is a place in a bracket, with its players (0: not known yet, or nobody) and
// what they have scored in it. A is the player from the upper half of the match.
type Match struct {
	Round, Board   int
	A, B           int64
	ScoreA, ScoreB float64
	// Games is how many games of the match have a result.
	Games int
	// Bye says one of the players had nobody to play.
	Bye bool
	// Over says the match is settled, by Winner or with nobody going through.
	Over   bool
	Winner int64
	// Level says that the games played so far decided nothing, and a deciding
	// game is due.
	Level bool
}

// EliminationRounds is how many rounds a knockout of n players takes.
func EliminationRounds(n int) int { return DefaultSwissRounds(n) }

// bracketSeeds is the seeds of a bracket of the given number of rounds, from its top
// to its bottom: the better of two seeds can always go on to meet the one it should,
// so 1 and 2 meet in the final at the earliest.
func bracketSeeds(rounds int) []int {
	seeds := []int{1}
	for range rounds {
		size := 2 * len(seeds)
		next := make([]int, 0, size)
		for _, s := range seeds {
			next = append(next, s, size+1-s)
		}
		seeds = next
	}
	return seeds
}

// Elimination is the bracket of a knockout as it stands, round by round: of players
// in the order of their seeds, after these results, with the given number of games to
// a match, in which the rounds up to round have been started.
func Elimination(seeded []int64, results []Result, games, round int) [][]Match {
	rounds := EliminationRounds(len(seeded))
	if rounds == 0 {
		return nil
	}
	seedOf := make(map[int64]int, len(seeded))
	for i, id := range seeded {
		seedOf[id] = i + 1
	}
	type place struct{ round, board int }
	played := map[place][]Result{}
	for _, r := range results {
		at := place{r.Round, r.Board}
		played[at] = append(played[at], r)
	}
	slots := make([]int64, 0, 1<<rounds)
	for _, s := range bracketSeeds(rounds) {
		var id int64
		if s <= len(seeded) {
			id = seeded[s-1]
		}
		slots = append(slots, id)
	}
	out := make([][]Match, 0, rounds)
	for r := 1; r <= rounds; r++ {
		matches := make([]Match, 0, len(slots)/2)
		next := make([]int64, 0, len(slots)/2)
		for i := 0; i < len(slots); i += 2 {
			m := Match{Round: r, Board: i/2 + 1, A: slots[i], B: slots[i+1]}
			m.settle(played[place{r, m.Board}], games, seedOf, r <= round)
			matches = append(matches, m)
			next = append(next, m.Winner)
		}
		out = append(out, matches)
		slots = next
	}
	return out
}

// settle works out what a match's results come to.
func (m *Match) settle(results []Result, games int, seedOf map[int64]int, started bool) {
	empty := false // a deciding game in which nobody scored
	for i, r := range results {
		a, b := r.ScoreA, r.ScoreB
		if r.A == m.B {
			a, b = b, a
		}
		m.ScoreA += a
		m.ScoreB += b
		m.Bye = m.Bye || r.B == 0
		empty = empty || (i >= games && a == 0 && b == 0)
	}
	if m.Bye {
		m.Over, m.Winner = true, m.A+m.B // the other is 0
		return
	}
	m.Games = len(results)
	switch {
	case m.Games == 0:
		// A started match with no line of the record had nobody left to play it.
		m.Over = started && (m.A == 0 || m.B == 0)
	case m.Games < games:
	case m.ScoreA > m.ScoreB:
		m.Over, m.Winner = true, m.A
	case m.ScoreB > m.ScoreA:
		m.Over, m.Winner = true, m.B
	case m.ScoreA == 0, empty:
		m.Over = true
	case m.Games < games+Deciders:
		m.Level = true
	default:
		m.Over, m.Winner = true, m.A
		if seedOf[m.B] < seedOf[m.A] {
			m.Winner = m.B
		}
	}
}

// EliminationPairs is who plays whom in a round of a bracket, by board: the worse seed
// has the first seat of the odd games, because the better one has the tie. A pair of
// nobody is a board with no game.
func EliminationPairs(bracket [][]Match, seeded []int64, round int) []Pair {
	if round < 1 || round > len(bracket) {
		return nil
	}
	seedOf := make(map[int64]int, len(seeded))
	for i, id := range seeded {
		seedOf[id] = i + 1
	}
	out := make([]Pair, 0, len(bracket[round-1]))
	for _, m := range bracket[round-1] {
		p := Pair{A: m.A, B: m.B}
		if p.A == 0 || (p.B != 0 && seedOf[p.B] > seedOf[p.A]) {
			p.A, p.B = p.B, p.A
		}
		out = append(out, p)
	}
	return out
}

// EliminationPlaces is the place of each player who is out of a bracket: second for
// the final's loser, third for both who lost a semi-final, fifth for a quarter-final.
func EliminationPlaces(bracket [][]Match) map[int64]int {
	out := map[int64]int{}
	for r, matches := range bracket {
		place := 1<<(len(bracket)-1-r) + 1
		for _, m := range matches {
			for _, id := range []int64{m.A, m.B} {
				if m.Over && id != 0 && id != m.Winner {
					out[id] = place
				}
			}
		}
	}
	return out
}
