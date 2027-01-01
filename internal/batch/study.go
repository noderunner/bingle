package batch

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
)

// A Study is what a game family adds to the practice batches of its games,
// and to the tuning searches built on them: a pick for each seat (Cthulhu
// Wars' cults), a closer look at every game than who won, a report of its
// own, and knobs on its bots' guide. A game without one is batched all the
// same, and its report holds what every game has: the outcome per seat and per
// bot, the length, and how the games ended. The package names no game: a
// family registers its study with RegisterStudy, from the same file of
// internal/games/all that registers the game, so a build that leaves the game
// out leaves its study out too.
type Study interface {
	// Table is the game a table is played as: base with picks, one per seat
	// in seat order, and the options asked for (Cthulhu Wars' "hp"). picks is
	// all empty for a table that picks nothing, which plays base as it is
	// unless an option says otherwise. A pick or an option the game does not
	// know is an error.
	Table(base string, picks []string, options []string) (string, error)
	// Observer watches one game of a batch.
	Observer(game *catalog.CompiledGame) Observer
	// Report is the game's own part of a batch's report, as top-level fields
	// beside the common ones (Cthulhu Wars' "factions" and "area_names").
	Report(game *catalog.CompiledGame, recs []Record) (map[string]json.RawMessage, error)

	// Knobs are the guide's numbers a tuning may set.
	Knobs() []Knob
	// Shipped is the tuning a pick's bots play with when nothing says
	// otherwise.
	Shipped(pick string) Tuning
	// Guide is the moves of legal the guide would have seat consider, under
	// tuning t: the bot then chooses among them.
	Guide(game *catalog.CompiledGame, st *state.BoardState, seat int, legal []state.Selection, t Tuning) []state.Selection
	// Measures are what a tuning search may count besides wins, with the
	// weight each has unless the search says otherwise.
	Measures() []Measure
	// Score is how the seat that played pick fared in one game: whether it
	// won and each measure's value. ok is false when pick did not play.
	Score(rec Record, pick string) (won bool, values map[string]float64, ok bool)
}

// A PlayerStudy is a Study that also reports what one player did over all the
// games of the family they have finished (ADR 0188). A finished game is read
// once, by the study's Observer from its saved positions, and Summary keeps what
// one seat did in it; a report adds up the summaries and reads no game again.
type PlayerStudy interface {
	Study
	// Summary is what a report needs of seat in a finished game: numbers and
	// ids, and nothing that names a player. metrics is what the game's
	// Observer returned from Finish.
	Summary(game *catalog.CompiledGame, metrics json.RawMessage, seat int) (json.RawMessage, error)
	// PlayerReport adds up a player's games, given oldest first and already
	// narrowed by what the reader asked for. What any game has (games won, by
	// faction and opponent) the platform adds up itself.
	PlayerReport(games []PlayerGame) (json.RawMessage, error)
}

// PlayerGame is one finished game of a player's report.
type PlayerGame struct {
	// GameID is the game it was played as.
	GameID  string
	Seat    int
	Faction string
	// Result is "won", "drawn" or "lost", and EndReason how the game ended.
	Result    string
	EndReason string
	EndedAt   time.Time
	Opponents []Opponent
	// Room is the game's room, to link to it: only in the report its own
	// player reads, and only while the game is kept. A report shows it to
	// whoever reads it, so it is "" for anybody else.
	Room string
	// Summary is what Summary kept of it.
	Summary json.RawMessage
}

// Opponent is another seat of a player's game: the label of the bot that
// played it, or "" for a person, whom no report names.
type Opponent struct {
	Seat int
	Bot  string
}

// Observer watches one game: every applied selection, then the end. Finish
// returns the measurements to keep with the game's record, and the plies and
// rounds as the game counts them (0 rounds for a game without rounds).
type Observer interface {
	Observe(before, after *state.BoardState, seat int, mv state.Selection)
	Finish(final *state.BoardState, winner int, reason string) (metrics json.RawMessage, plies, rounds int)
}

// Tuning sets some of a game's knobs, by name; a knob it leaves out keeps the
// guide's own number.
type Tuning map[string]float64

// Knob is one number of a game's guide a tuning may set, and the range worth
// searching.
type Knob struct {
	Name     string
	Min, Max float64
}

// Measure is something a tuning search may count besides wins: its Weight in
// the fitness, against a win's 1, and the Scale its value is divided by first
// (Cthulhu Wars' Doom out of 30).
type Measure struct {
	Name   string
	Scale  float64
	Weight float64
}

var (
	studiesMu sync.Mutex
	studies   = map[string]Study{}
)

// RegisterStudy gives family's games their study. Registering twice is a
// build mistake, and panics.
func RegisterStudy(family string, s Study) {
	studiesMu.Lock()
	defer studiesMu.Unlock()
	if _, dup := studies[family]; dup {
		panic(fmt.Sprintf("batch: study of %q registered twice", family))
	}
	studies[family] = s
}

// StudyOf is the study of game's family, or nil.
func StudyOf(game *catalog.CompiledGame) Study {
	if game == nil {
		return nil
	}
	fam := game.Definition.Family
	if fam == "" {
		fam = game.Definition.ID
	}
	studiesMu.Lock()
	defer studiesMu.Unlock()
	return studies[fam]
}

// PlayerStudyOf is the study of game's family if it reports on players, or nil.
func PlayerStudyOf(game *catalog.CompiledGame) PlayerStudy {
	s, _ := StudyOf(game).(PlayerStudy)
	return s
}
