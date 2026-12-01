package session

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/session/roomcode"
	"github.com/noderunner/bingle/internal/store"
)

// CreateGame registers a new game of gameDefID, seating creatorName at seat
// 1, and returns its freshly-generated room code and the creator's assigned
// seat/color. Returns ErrGameDefNotFound if gameDefID isn't registered in
// m's catalog.
func (m *Manager) CreateGame(ctx context.Context, gameDefID, creatorName string) (CreateGameResult, error) {
	return m.CreateGameWithOptions(ctx, CreateOptions{GameDefID: gameDefID, CreatorName: creatorName})
}

// gameBeingMade is a game on its way through CreateGameWithOptions: each step
// reads what the steps before it filled in.
type gameBeingMade struct {
	// otherSeats
	also map[int]bool
	fill map[int]bots.Bot

	// keepSeats
	creatorSeat int
	reserved    map[int]store.Account
	scheduled   []store.Account
	seatDef     dsl.SeatDef

	// settleTime
	realTime string
	clock    *GameClock

	// chooseStart
	firstSeat   int
	customStart bool
	seed        string
	startChosen bool
	boardJSON   []byte

	// insertGame
	game   store.Game
	player store.Player

	// saveAccess
	seatCode string
}

// CreateGameWithOptions is CreateGame with a choice of seat and an optional
// built-in bot opponent.
func (m *Manager) CreateGameWithOptions(ctx context.Context, opts CreateOptions) (CreateGameResult, error) {
	if err := m.mayUseName(ctx, opts.CreatorName); err != nil {
		return CreateGameResult{}, err
	}
	compiled, err := m.chooseGame(&opts)
	if err != nil {
		return CreateGameResult{}, err
	}

	ng := &gameBeingMade{}
	if err := m.otherSeats(compiled, opts, ng); err != nil {
		return CreateGameResult{}, err
	}
	if err := m.keepSeats(ctx, compiled, &opts, ng); err != nil {
		return CreateGameResult{}, err
	}
	if err := checkSettings(ctx, compiled, opts); err != nil {
		return CreateGameResult{}, err
	}
	if err := settleTime(compiled, opts, ng); err != nil {
		return CreateGameResult{}, err
	}
	if err := chooseStart(compiled, opts, ng); err != nil {
		return CreateGameResult{}, err
	}

	if err := m.insertGame(ctx, opts, ng); err != nil {
		return CreateGameResult{}, err
	}
	if err := m.saveAccess(ctx, opts, ng); err != nil {
		return CreateGameResult{}, err
	}
	if err := m.saveStart(ctx, ng); err != nil {
		return CreateGameResult{}, err
	}
	if err := m.saveSettings(ctx, opts, ng); err != nil {
		return CreateGameResult{}, err
	}

	result := CreateGameResult{
		RoomCode: ng.game.RoomCode,
		Seat:     ng.player.Seat,
		Color:    ng.player.Color,
		Status:   ng.game.Status,
		SeatCode: ng.seatCode,
	}
	if len(compiled.Definition.Seats) == 1 {
		return m.startForOne(ctx, ng, result)
	}
	if len(ng.fill) == 0 && len(ng.also) == 0 {
		return result, nil
	}
	return m.fillSeats(ctx, compiled, opts, ng, result)
}

// chooseGame returns the game opts ask for, its id pinned to a version and
// derived from its setup options, and gives every seat the clock of ClockEach.
func (m *Manager) chooseGame(opts *CreateOptions) (*catalog.CompiledGame, error) {
	// The id is the only record of the rules: a prototype's name alone means
	// its newest version today, so the game is stored under that version.
	opts.GameDefID = m.catalog.Pin(opts.GameDefID)
	if len(opts.Options) > 0 {
		id, err := m.catalog.Derive(opts.GameDefID, opts.Options)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidOptions, err)
		}
		opts.GameDefID = id
	}
	compiled, ok := m.catalog.Get(opts.GameDefID)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrGameDefNotFound, opts.GameDefID)
	}
	if err := m.offered(opts.GameDefID); err != nil {
		return nil, err
	}
	if opts.ClockEach != 0 && len(opts.ClockSeconds) == 0 {
		for range compiled.Definition.Seats {
			opts.ClockSeconds = append(opts.ClockSeconds, opts.ClockEach)
		}
	}
	return compiled, nil
}

// otherSeats says who plays the seats besides the creator's: the creator
// again (Also), or a bot.
func (m *Manager) otherSeats(compiled *catalog.CompiledGame, opts CreateOptions, ng *gameBeingMade) error {
	// also names the seats the creator plays too.
	also := map[int]bool{}
	for _, n := range opts.Also {
		if _, ok := compiled.Seat(n); !ok {
			return fmt.Errorf("%w: game %q has no seat %d", ErrInvalidSeat, opts.GameDefID, n)
		}
		if n != max(opts.Seat, 1) {
			also[n] = true
		}
	}

	// fill maps the seats that get a bot to that bot: SeatBots chooses per
	// seat, Opponent fills every other seat.
	fill := map[int]bots.Bot{}
	for _, sd := range compiled.Definition.Seats {
		id := opts.SeatBots[sd.Seat]
		if id == "" {
			id = opts.Opponent
		}
		if id == "" || sd.Seat == max(opts.Seat, 1) || also[sd.Seat] {
			continue
		}
		b, found := m.bots.Get(id)
		if !found {
			return fmt.Errorf("%w: %q", ErrUnknownBot, id)
		}
		fill[sd.Seat] = b
	}
	ng.also, ng.fill = also, fill
	return nil
}

// keepSeats settles the creator's seat and the seats kept open: for friends
// (Reserved) and for those a schedule invites. Either makes the game gather in
// a lobby.
func (m *Manager) keepSeats(ctx context.Context, compiled *catalog.CompiledGame, opts *CreateOptions, ng *gameBeingMade) error {
	also, fill := ng.also, ng.fill
	creatorSeat := opts.Seat
	if creatorSeat == 0 {
		creatorSeat = 1
	}
	takenSeats := map[int]bool{creatorSeat: true}
	for n := range also {
		takenSeats[n] = true
	}
	for n := range fill {
		takenSeats[n] = true
	}
	for n := range opts.Reserved {
		if _, ok := compiled.Seat(n); !ok {
			return fmt.Errorf("%w: game %q has no seat %d", ErrInvalidSeat, opts.GameDefID, n)
		}
	}
	reserved, err := m.checkReservations(ctx, *opts, takenSeats)
	if err != nil {
		return err
	}
	if len(reserved) > 0 {
		opts.Lobby = true
	}
	var scheduled []store.Account
	if opts.Schedule != nil {
		scheduled, err = m.checkSchedule(ctx, opts, len(compiled.Definition.Seats)-len(takenSeats)-len(reserved), reserved)
		if err != nil {
			return err
		}
		opts.Lobby = true
	}
	seatDef, found := compiled.Seat(creatorSeat)
	if !found {
		if opts.Seat == 0 {
			return fmt.Errorf("session: game definition %q declares no seat 1", opts.GameDefID)
		}
		return fmt.Errorf("%w: game %q has no seat %d", ErrInvalidSeat, opts.GameDefID, opts.Seat)
	}
	ng.creatorSeat, ng.reserved, ng.scheduled, ng.seatDef = creatorSeat, reserved, scheduled, seatDef
	return nil
}

// checkSettings refuses settings the game cannot be played with: a time per
// move out of range, a set of cards it cannot wear, a rated game that breaks
// the rules for one, or a clock together with a time per move.
func checkSettings(ctx context.Context, compiled *catalog.CompiledGame, opts CreateOptions) error {
	if opts.MoveTimeSeconds < 0 || opts.MoveTimeSeconds > MaxMoveTimeSeconds {
		return fmt.Errorf("%w: %d seconds (use 0 for none, at most %d)", ErrInvalidTimeLimit, opts.MoveTimeSeconds, MaxMoveTimeSeconds)
	}

	if opts.CardSet != "" {
		if !catalog.IsCardSet(opts.CardSet) {
			return fmt.Errorf("%w: no set of cards is called %q", ErrInvalidCardSet, opts.CardSet)
		}
		if !compiled.Cards.Standard() {
			return fmt.Errorf("%w: game %q does not use a standard deck of suits and ranks", ErrInvalidCardSet, opts.GameDefID)
		}
	}

	if opts.Rated {
		if err := checkRatable(ctx, compiled, opts); err != nil {
			return err
		}
	}

	// A game is played with a clock or with a per-move allowance, not both:
	// two deadlines on one turn would be a riddle rather than a rule.
	if len(opts.ClockSeconds) > 0 && opts.MoveTimeSeconds > 0 {
		return fmt.Errorf("%w: a game clock and a time per move cannot both be set", ErrInvalidClock)
	}
	return nil
}

// settleTime makes the game's real-time settings, as they are stored, and its
// game clock.
func settleTime(compiled *catalog.CompiledGame, opts CreateOptions, ng *gameBeingMade) error {
	var realTime string
	if opts.RealTime != nil && opts.Tutorial == "" { // a tutorial room is never real-time
		settings, err := opts.RealTime.resolved()
		if err != nil {
			return err
		}
		stored, err := json.Marshal(settings)
		if err != nil {
			return err
		}
		realTime = string(stored)
	}
	seatNumbers := make([]int, 0, len(compiled.Definition.Seats))
	for _, s := range compiled.Definition.Seats {
		seatNumbers = append(seatNumbers, s.Seat)
	}
	clock, err := newGameClock(seatNumbers, opts.ClockSeconds, opts.ClockIncrementSeconds)
	if err != nil {
		return err
	}
	ng.realTime, ng.clock = realTime, clock
	return nil
}

// chooseStart settles the position the game begins from, who moves first, and
// what of it is recorded: a custom start, or the seed of a deal.
func chooseStart(compiled *catalog.CompiledGame, opts CreateOptions, ng *gameBeingMade) error {
	if opts.Seed != "" && !state.DealtBySeed(compiled) {
		return fmt.Errorf("%w: game %q is not dealt from a seed", ErrInvalidSeed, opts.GameDefID)
	}
	startState, firstSeat, customStart, err := resolveStart(compiled, opts)
	if err != nil {
		return err
	}
	// A game of patience records its seed, so that its deal can be played again.
	var seed string
	if state.DealtBySeed(compiled) && opts.StartTPS == "" && opts.StartState == "" {
		if startState, seed, err = dealtStart(compiled, opts.Seed); err != nil {
			return err
		}
	}
	startChosen := opts.Seed != "" || opts.StartTPS != "" || opts.StartState != ""
	boardJSON, err := startState.MarshalJSON()
	if err != nil {
		return fmt.Errorf("session: marshal initial board state: %w", err)
	}
	ng.firstSeat, ng.customStart, ng.seed, ng.startChosen, ng.boardJSON = firstSeat, customStart, seed, startChosen, boardJSON
	return nil
}

// insertGame writes the game and its creator's seat under a new room code.
func (m *Manager) insertGame(ctx context.Context, opts CreateOptions, ng *gameBeingMade) error {
	creatorSeat, seatDef, boardJSON := ng.creatorSeat, ng.seatDef, ng.boardJSON
	var game store.Game
	var player store.Player
	var createErr error
	for attempt := 0; attempt < maxCreateGameAttempts; attempt++ {
		code := roomcode.New()
		game, player, createErr = m.store.CreateGameAt(ctx, code, opts.GameDefID, string(boardJSON), opts.CreatorName, seatDef.Color, creatorSeat)
		if createErr == nil {
			break
		}
	}
	if createErr != nil {
		return fmt.Errorf("session: create game after %d attempts: %w", maxCreateGameAttempts, createErr)
	}
	ng.game, ng.player = game, player
	return nil
}

// saveAccess records who the game is for: who may find it and the seats kept
// for friends, its schedule, a tutorial's mark, and the principal that owns it
// and the creator's seat.
func (m *Manager) saveAccess(ctx context.Context, opts CreateOptions, ng *gameBeingMade) error {
	reserved, scheduled, game, player := ng.reserved, ng.scheduled, ng.game, ng.player
	seatCode, err := m.saveGameAccess(ctx, game.ID, opts, reserved)
	if err != nil {
		return err
	}
	ng.seatCode = seatCode
	if opts.Schedule != nil {
		if err := m.saveSchedule(ctx, game, opts.Schedule, scheduled); err != nil {
			return err
		}
	}
	// A tutorial room is marked before anyone else is seated, so it never
	// shows in a list of games.
	if opts.Tutorial != "" {
		if err := m.store.SetTutorial(ctx, game.ID, opts.Tutorial); err != nil {
			return err
		}
	}
	// The game and the creator's seat are the creating principal's (none for
	// an anonymous client).
	if id := auth.IDFrom(ctx); id != "" {
		if err := m.store.SetGameOwner(ctx, game.ID, id); err != nil {
			return err
		}
		if err := m.mayActFor(ctx, &player); err != nil {
			return err
		}
	}
	ng.player = player
	return nil
}

// saveStart records a custom starting position, and the seed of a deal or that
// the start was chosen.
func (m *Manager) saveStart(ctx context.Context, ng *gameBeingMade) error {
	firstSeat, customStart, seed, startChosen, boardJSON, game := ng.firstSeat, ng.customStart, ng.seed, ng.startChosen, ng.boardJSON, ng.game
	if customStart {
		if err := m.store.SetInitialPosition(ctx, game.ID, string(boardJSON), firstSeat); err != nil {
			return fmt.Errorf("session: recording start position: %w", err)
		}
	}

	if seed != "" || startChosen {
		if err := m.store.SetSeed(ctx, game.ID, seed, startChosen); err != nil {
			return err
		}
	}
	return nil
}

// saveSettings records how the game is played: its time per move, clock and
// real-time settings, whether it is rated, its set of cards, and its lobby.
func (m *Manager) saveSettings(ctx context.Context, opts CreateOptions, ng *gameBeingMade) error {
	realTime, clock, game := ng.realTime, ng.clock, ng.game
	if opts.MoveTimeSeconds > 0 {
		if err := m.store.SetMoveTimeLimit(ctx, game.ID, opts.MoveTimeSeconds); err != nil {
			return fmt.Errorf("session: setting move time limit: %w", err)
		}
	}
	if clock != nil {
		stored, err := clock.marshal()
		if err != nil {
			return err
		}
		if err := m.store.SetGameClock(ctx, game.ID, stored); err != nil {
			return fmt.Errorf("session: setting the game clock: %w", err)
		}
		game.Clock = stored
	}
	if realTime != "" {
		if err := m.store.SetRealTime(ctx, game.ID, realTime); err != nil {
			return err
		}
		game.RealTime = realTime
	}
	if opts.Rated {
		if err := m.store.SetRated(ctx, game.ID); err != nil {
			return err
		}
	}
	if opts.CardSet != "" {
		if err := m.store.SetCardSet(ctx, game.ID, opts.CardSet); err != nil {
			return err
		}
	}
	if opts.Lobby {
		if err := m.store.SetLobby(ctx, game.ID, true); err != nil {
			return fmt.Errorf("session: setting lobby: %w", err)
		}
	}
	ng.game = game
	return nil
}

// startForOne starts a game for one player at once: it has nobody to wait for
// (ADR 0086).
func (m *Manager) startForOne(ctx context.Context, ng *gameBeingMade, result CreateGameResult) (CreateGameResult, error) {
	if err := m.store.StartGame(ctx, ng.game.ID, ng.firstSeat); err != nil {
		return CreateGameResult{}, fmt.Errorf("session: starting a game for one: %w", err)
	}
	result.Status = "active"
	return result, nil
}

// fillSeats fills every remaining seat — with the bot, or with the creator
// again — and starts the game when the table is full; then the bots that move
// first play.
func (m *Manager) fillSeats(ctx context.Context, compiled *catalog.CompiledGame, opts CreateOptions, ng *gameBeingMade, result CreateGameResult) (CreateGameResult, error) {
	also, fill, firstSeat, game := ng.also, ng.fill, ng.firstSeat, ng.game
	unlock := m.lockRoom(ctx, game.RoomCode)
	defer unlock()

	total := len(compiled.Definition.Seats)
	filled := 1
	for _, sd := range compiled.Definition.Seats {
		bot, isBot := fill[sd.Seat]
		if !isBot && !also[sd.Seat] {
			continue
		}
		filled++
		status := game.Status
		var turn *int
		if filled >= total && !opts.Lobby {
			status = "active"
			first := firstSeat
			turn = &first
		}
		botID, name := "", ""
		if isBot {
			botID, name = bot.ID(), botName(bot, sd, total)
		} else {
			name = aliasName(opts.CreatorName, sd)
		}
		p, err := m.store.AddBotPlayer(ctx, game.ID, sd.Seat, name, sd.Color, botID, status, turn)
		if err != nil {
			return CreateGameResult{}, fmt.Errorf("session: seating %q: %w", name, err)
		}
		// The creator's other seats are the creator's, like the first.
		if !isBot {
			if err := m.mayActFor(ctx, &p); err != nil {
				return CreateGameResult{}, err
			}
		}
		result.Status = status
	}

	result.BotMoves = m.runBots(ctx, game.RoomCode)
	return result, nil
}
