package session

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/store"
)

// maxCreateGameAttempts bounds how many times CreateGame retries generating
// a fresh room code and inserting it, in the astronomically unlikely event
// of a collision (or a persistent non-collision DB error, which will simply
// fail all attempts and correctly surface).
const maxCreateGameAttempts = 5

// CreateGameResult is what CreateGame hands back to its caller: the new
// room's code, and the creator's own assigned seat/color — matching the REST
// table's POST /api/games response shape.
type CreateGameResult struct {
	RoomCode string
	Seat     int
	Color    string
	Status   string
	// BotMoves are moves bots already played because they move first.
	BotMoves []MoveOutcome
	// SeatCode is what a guest gives to take an open seat in an invite-only game (ADR 0173).
	SeatCode string
}

// SeatInfo describes one seat a game definition declares: its number, the
// color it plays, and the name of whoever occupies it ("" if open).
type SeatInfo struct {
	Seat  int
	Color string
	Label string
	Name  string // "" if this seat hasn't been filled yet
	Bot   string // bot ID when a built-in bot plays this seat
	// Replaced says who held the seat until a bot took it.
	Replaced *SeatReplaced `json:",omitempty"`
	// Handle is the account's handle when an account holds the seat, and
	// Guest says a guest does (neither: an anonymous client, or nobody).
	Handle string `json:",omitempty"`
	Guest  bool   `json:",omitempty"`
	// PrincipalID is who holds the seat: the server's own, never sent.
	PrincipalID string `json:"-"`
	// Rating is the player's rating, at the seat of a rated game.
	Rating *SeatRating `json:",omitempty"`
}

// ErrGameDefNotFound is returned by CreateGame when gameDefID isn't
// registered in the Manager's catalog.
var ErrGameDefNotFound = errors.New("session: game definition not found")

// ErrGameWithdrawn is returned for a new game of a game no longer offered
// (catalog.Withdraw). Its games already made play on.
var ErrGameWithdrawn = errors.New("session: this game is no longer offered for a new game")

// offered refuses a new game of a withdrawn game.
func (m *Manager) offered(id string) error {
	if m.catalog.Withdrawn(id) {
		return fmt.Errorf("%w: %q", ErrGameWithdrawn, id)
	}
	return nil
}

// ErrUnknownBot is returned by CreateGame when the requested opponent bot
// isn't registered.
var ErrUnknownBot = errors.New("session: unknown bot")

// ErrInvalidOptions is returned by CreateGame when the game's setup options
// are not accepted (an unknown option or choice, a faction chosen twice).
var ErrInvalidOptions = errors.New("session: invalid setup options")

// ErrInvalidSeat is returned by CreateGame when the requested seat doesn't
// exist in the game definition.
var ErrInvalidSeat = errors.New("session: invalid seat")

// CreateOptions configures CreateGameWithOptions.
type CreateOptions struct {
	GameDefID   string
	CreatorName string
	// Seat is the seat the creator takes; 0 means seat 1.
	Seat int
	// Opponent, when non-empty, is a built-in bot ID that fills every other
	// seat so the game starts immediately.
	Opponent string
	// SeatBots assigns a bot to individual seats (seat → bot ID); the other
	// seats are left open for people unless Opponent fills them.
	SeatBots map[int]string
	// Also lists seats, besides Seat, that the creator plays as well: a game
	// against oneself, to try a position or a cult out. Each such seat is a
	// player of its own, named after the creator and the seat ("Alice · Black
	// Goat"), so every seat still has someone to move for it.
	Also []int
	// MoveTimeSeconds, when positive, gives each player that many seconds
	// per move; a player who runs out loses on time. Zero means no limit.
	MoveTimeSeconds int
	// ClockSeconds, when set, plays the game with a game clock (a chess
	// clock): one time in seconds per seat, in seat order, so the two sides
	// may differ for handicap play. A player whose clock runs out forfeits.
	// It is for a game of two seats, and not together with MoveTimeSeconds.
	ClockSeconds []int
	// ClockEach gives every seat this many seconds, instead of ClockSeconds.
	ClockEach int
	// RealTime, when set, plays the game in real time (see realtime.go). It works
	// with a clock, a time per move or neither; the warnings are for neither.
	RealTime *RealTimeSettings
	// ClockIncrementSeconds is what a seat's clock gains each time it hands the
	// turn on (0 = nothing). It needs ClockSeconds.
	ClockIncrementSeconds int
	// Rated makes the game move its players' ratings when it ends (see
	// checkRatable for what that takes).
	Rated bool
	// CardSet is the themed set of cards the whole table plays with (see
	// catalog.CardSetIDs); empty for the game's own cards. It is settled here and
	// never changes, so that a suit means the same to everyone at the table.
	CardSet string
	// Reserved keeps open seats for friends of the creator (seat → handle). Such a game always
	// gathers in a lobby, so that its host can give up a seat if a friend does not come.
	Reserved map[int]string
	// Schedule sets the game up for later: it gathers in a lobby until a player starts it.
	Schedule *ScheduleRequest
	// InviteOnly keeps the game off every list: it is found by its link, or an invitation.
	InviteOnly bool
	// Lobby makes the game wait, with every seat filled, until its host
	// starts it: players gather through the invite link, choose their seats
	// and add bots first.
	Lobby bool
	// Options are the setup choices of a game that takes them (see
	// dsl.GameDefinition.Options): which cults sit at the table, an
	// expansion to include. The game that results has an id of its own.
	Options map[string]any

	// StartTPS starts the game from a TPS position (PTN games such as
	// Tak); the TPS names who moves first. StartState starts it from a
	// position document (the "state" of any game's observation) and
	// StartSeat says who moves first from it (0 = the definition's first
	// seat). At most one of the two; both are for puzzles, handicaps and
	// "play from this position".
	StartTPS   string
	StartState string
	StartSeat  int
	// Seed deals a game of patience from this seed, a decimal number: the
	// same seed deals the same cards (ADR 0136). Empty draws a new one.
	Seed string
	// Tutorial marks the room as playing a tutorial ("family/id"): it is set
	// by StartTutorial, never by a client.
	Tutorial string
}

// ErrInvalidStart is returned by CreateGame for a start position that does
// not parse, does not fit the game, or is already decided.
var ErrInvalidStart = errors.New("session: invalid start position")

// ErrInvalidSeed is returned by CreateGame for a seed that is not a number,
// or one given to a game that is not dealt from a seed.
var ErrInvalidSeed = errors.New("session: invalid seed")

// dealtStart is the position a game dealt by seed begins from, and the seed
// as it is recorded: the one given, or a new one.
func dealtStart(compiled *catalog.CompiledGame, given string) (*state.BoardState, string, error) {
	seed := state.NewDealSeed()
	if given != "" {
		var err error
		if seed, err = state.ParseDealSeed(given); err != nil {
			return nil, "", fmt.Errorf("%w: %v", ErrInvalidSeed, err)
		}
	}
	return state.DealtFrom(compiled, seed), strconv.FormatUint(seed, 10), nil
}

// resolveStart returns the position and first mover a new game begins from,
// and whether it is a custom one.
func resolveStart(compiled *catalog.CompiledGame, opts CreateOptions) (*state.BoardState, int, bool, error) {
	if opts.StartTPS != "" && opts.StartState != "" {
		return nil, 0, false, fmt.Errorf("%w: give start_tps or start_state, not both", ErrInvalidStart)
	}
	if opts.Seed != "" && (opts.StartTPS != "" || opts.StartState != "") {
		return nil, 0, false, fmt.Errorf("%w: give a seed or a start position, not both", ErrInvalidSeed)
	}
	var st *state.BoardState
	var seat int
	switch {
	case opts.StartTPS != "":
		var err error
		st, seat, err = state.ParseTPS(compiled, opts.StartTPS)
		if err != nil {
			return nil, 0, false, fmt.Errorf("%w: %v", ErrInvalidStart, err)
		}
	case opts.StartState != "":
		st = state.NewBoardState()
		if err := st.UnmarshalJSON([]byte(opts.StartState)); err != nil {
			return nil, 0, false, fmt.Errorf("%w: %v", ErrInvalidStart, err)
		}
		seat = opts.StartSeat
		if seat == 0 {
			seat = state.StartSeat(compiled, st)
		}
		if _, ok := compiled.Seat(seat); !ok {
			return nil, 0, false, fmt.Errorf("%w: start_seat %d does not exist", ErrInvalidStart, seat)
		}
	default:
		// A game whose start carries a secret seed must have it recorded so
		// that replays, undo and exports see the same position.
		st, err := state.Start(compiled)
		if err != nil {
			return nil, 0, false, fmt.Errorf("%w: %s: %v", ErrStartFailed, compiled.Definition.ID, err)
		}
		return st, state.StartSeat(compiled, st), state.NeedsStartRecord(compiled), nil
	}
	if err := state.Validate(compiled, st); err != nil {
		return nil, 0, false, fmt.Errorf("%w: %v", ErrInvalidStart, err)
	}
	// A position that is already won (for the side that just moved, or for
	// the side to move) is not a game.
	for _, mover := range compiled.Definition.Seats {
		if out, err := state.Evaluate(compiled, st, mover.Seat); err == nil && out.Ended {
			return nil, 0, false, fmt.Errorf("%w: the position is already decided (%s)", ErrInvalidStart, out.Reason)
		}
	}
	return st, seat, true, nil
}

// firstSeatOf is the seat that moves first in game: the one a custom start
// position names, else the definition's first seat.
func firstSeatOf(compiled *catalog.CompiledGame, game store.Game) int {
	if game.InitialImpulseSeat > 0 {
		return game.InitialImpulseSeat
	}
	return state.FirstSeat(compiled)
}

// startDoc returns the position document game began from.
func startDoc(compiled *catalog.CompiledGame, game store.Game) (string, error) {
	if game.InitialState != "" {
		return game.InitialState, nil
	}
	data, err := state.InitialState(compiled).MarshalJSON()
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// MaxMoveTimeSeconds bounds a per-move time limit (90 days).
const MaxMoveTimeSeconds = 90 * 24 * 3600

// ErrInvalidCardSet is returned by CreateGame for a set of cards that does not
// exist, or a game whose deck cannot wear one.
var ErrInvalidCardSet = errors.New("session: invalid card set")

// ErrInvalidTimeLimit is returned by CreateGame for an out-of-range limit.
var ErrInvalidTimeLimit = errors.New("session: invalid move time limit")

// shortNames are the names bots take at tables of three or more seats.
var shortNames = []string{"Ash", "Bex", "Cato", "Dara", "Eli", "Fay", "Gus", "Hana"}

// botName names a bot: "Bot (Random)" in two-seat games; at bigger tables the
// seat's faction with the bot's kind ("Black Goat (MCTS)"), so the list of
// players says at a glance who plays what and by which kind of bot. The name
// is given once, when the bot takes its seat, and never changes.
// AliasSeparator joins a player's name to the seat of an alias: "Alice · Black
// Goat". Clients treat every seat named that way after a player as theirs.
const AliasSeparator = " · "

// ownerOf is the person a seat's name belongs to: the name before the alias
// separator ("Alice" for "Alice · Black Goat"), or the whole name.
func ownerOf(name string) string {
	if i := strings.Index(name, AliasSeparator); i > 0 {
		return strings.TrimSpace(name[:i])
	}
	return strings.TrimSpace(name)
}

// sameOwner says two seat names are one person's: a player and the aliases
// they took for the other seats of a game against themselves.
func sameOwner(a, b string) bool {
	return strings.EqualFold(ownerOf(a), ownerOf(b))
}

// aliasName is the name of the seat a creator plays besides their own: their
// name and the seat's faction (or color), at most 40 characters.
func aliasName(creator string, sd dsl.SeatDef) string {
	who := sd.Label
	if who == "" {
		who = sd.Color
	}
	if who == "" {
		who = fmt.Sprintf("seat %d", sd.Seat)
	}
	suffix := AliasSeparator + who
	room := 40 - len([]rune(suffix))
	runes := []rune(strings.TrimSpace(creator))
	if room < 1 {
		room = 1
	}
	if len(runes) > room {
		runes = runes[:room]
	}
	return string(runes) + suffix
}

func botName(bot bots.Bot, sd dsl.SeatDef, total int) string {
	if total <= 2 {
		return "Bot (" + bot.Label() + ")"
	}
	who := sd.Label
	if who == "" {
		who = shortNames[(sd.Seat-1)%len(shortNames)]
	}
	return who + " (" + bot.Label() + ")"
}

// ErrStartFailed is returned for a game whose rules could not start it. It
// is the server's failure and not the request's: rules run from a module can
// fail where rules linked in cannot (ADR 0147), and the game is not made.
var ErrStartFailed = errors.New("session: the game's rules could not start it")

// ErrGameRetired is returned for a game whose kind this server no longer
// offers (catalog.Retire): what was played stays readable through
// RetiredGame, but nothing more can be done in it.
var ErrGameRetired = errors.New("session: this game has been retired from this server")

// compiledFor returns the compiled definition a stored game is played under:
// ErrGameRetired when its kind was retired, ErrGameDefNotFound when it is
// simply unknown.
func (m *Manager) compiledFor(game store.Game) (*catalog.CompiledGame, error) {
	if compiled, ok := m.catalog.Get(game.GameDefID); ok {
		return compiled, nil
	}
	if name, ok := m.catalog.Retired(game.GameDefID); ok {
		return nil, fmt.Errorf("%w: %s is no longer played here (room %s)", ErrGameRetired, name, game.RoomCode)
	}
	return nil, fmt.Errorf("%w: %q for room %q", ErrGameDefNotFound, game.GameDefID, game.RoomCode)
}
