package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/cpu"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/metrics"
	"github.com/noderunner/bingle/internal/session/roomcode"
	"github.com/noderunner/bingle/internal/store"
)

// ErrTooManyBotMatches is returned when too many bot-versus-bot rooms are
// already being played.
var ErrTooManyBotMatches = errors.New("session: too many bot matches are running")

const (
	maxBotMatches     = 12
	minBotMatchDelay  = 150 * time.Millisecond
	maxBotMatchDelay  = 10 * time.Second
	botMatchIdleLimit = 2 * time.Minute
)

var runningBotMatches atomic.Int32

// BotMatchOptions describes a bot-versus-bot room to watch.
type BotMatchOptions struct {
	GameDefID string
	// BotA plays seat 1 and BotB seat 2 (two-seat games only), when Bots is empty.
	BotA, BotB string
	// Bots names the bot of every seat, in seat order.
	Bots []string
	// Options are the game's setup choices, as CreateOptions.Options.
	Options map[string]any
	// Delay is the pause between moves (default 700 ms).
	Delay time.Duration
}

// StartBotMatch creates a room in which built-in bots hold every seat and play at
// a watchable pace. Spectators follow it like any game; the match stops when
// it ends, after a long idle spell with nobody watching, or at the move cap.
func (m *Manager) StartBotMatch(ctx context.Context, opts BotMatchOptions) (CreateGameResult, error) {
	create := CreateOptions{GameDefID: opts.GameDefID, Options: opts.Options}
	compiled, err := m.chooseGame(&create)
	if err != nil {
		return CreateGameResult{}, err
	}
	seated, err := m.matchBots(compiled, opts)
	if err != nil {
		return CreateGameResult{}, err
	}
	delay := opts.Delay
	if delay == 0 {
		delay = 700 * time.Millisecond
	}
	if delay < minBotMatchDelay {
		delay = minBotMatchDelay
	}
	if delay > maxBotMatchDelay {
		delay = maxBotMatchDelay
	}
	if runningBotMatches.Add(1) > maxBotMatches {
		runningBotMatches.Add(-1)
		return CreateGameResult{}, ErrTooManyBotMatches
	}
	started := false
	defer func() {
		if !started {
			runningBotMatches.Add(-1)
		}
	}()

	startState, firstSeat, customStart, err := resolveStart(compiled, CreateOptions{})
	if err != nil {
		return CreateGameResult{}, err
	}
	boardJSON, err := startState.MarshalJSON()
	if err != nil {
		return CreateGameResult{}, err
	}
	seats := compiled.Definition.Seats
	names := matchNames(seated, seats)

	var game store.Game
	var createErr error
	for attempt := 0; attempt < maxCreateGameAttempts; attempt++ {
		game, _, createErr = m.store.CreateGameAt(ctx, roomcode.New(), create.GameDefID, string(boardJSON), names[0], seats[0].Color, seats[0].Seat)
		if createErr == nil {
			break
		}
	}
	if createErr != nil {
		return CreateGameResult{}, createErr
	}
	if err := m.store.SetPlayerBot(ctx, game.ID, seats[0].Seat, seated[0].ID()); err != nil {
		return CreateGameResult{}, err
	}
	// The start is recorded before the last seat is filled, which starts the game.
	if customStart {
		if err := m.store.SetInitialPosition(ctx, game.ID, string(boardJSON), firstSeat); err != nil {
			return CreateGameResult{}, err
		}
	}

	for i := 1; i < len(seats); i++ {
		status, turn := game.Status, (*int)(nil)
		if i == len(seats)-1 {
			status, turn = "active", &firstSeat
		}
		if _, err := m.store.AddBotPlayer(ctx, game.ID, seats[i].Seat, names[i], seats[i].Color, seated[i].ID(), status, turn); err != nil {
			return CreateGameResult{}, err
		}
	}

	started = true
	if !m.detach(func(ctx context.Context) {
		defer runningBotMatches.Add(-1)
		m.autoplay(ctx, game.RoomCode, delay, len(seats)*maxBotPlies)
	}) {
		runningBotMatches.Add(-1)
	}
	return CreateGameResult{RoomCode: game.RoomCode, Seat: 0, Status: "active"}, nil
}

// matchBots returns the bot of each seat, in seat order.
func (m *Manager) matchBots(compiled *catalog.CompiledGame, opts BotMatchOptions) ([]bots.Bot, error) {
	seats := compiled.Definition.Seats
	ids := opts.Bots
	if len(ids) == 0 {
		if len(seats) != 2 {
			return nil, fmt.Errorf("session: bot_a and bot_b are for a two-player game: name a bot for each of the %d seats in bots", len(seats))
		}
		ids = []string{opts.BotA, opts.BotB}
	}
	if len(seats) < 2 {
		return nil, fmt.Errorf("session: a bot match needs a game of two seats or more")
	}
	if len(ids) != len(seats) {
		return nil, fmt.Errorf("session: this game has %d seats: name a bot for each (got %d)", len(seats), len(ids))
	}
	out := make([]bots.Bot, len(ids))
	for i, id := range ids {
		b, ok := m.bots.Get(strings.TrimSpace(id))
		if !ok {
			return nil, fmt.Errorf("%w: %q", ErrUnknownBot, id)
		}
		out[i] = b
	}
	return out, nil
}

// matchNames names the players of a bot match: by bot at a table of two, numbered
// when both are the same, and by seat and bot at a larger one.
func matchNames(seated []bots.Bot, seats []dsl.SeatDef) []string {
	names := make([]string, len(seated))
	for i, b := range seated {
		if len(seats) > 2 {
			names[i] = botName(b, seats[i], len(seats))
			continue
		}
		names[i] = b.Label()
		if seated[0].Label() == seated[1].Label() {
			names[i] = fmt.Sprintf("%s %d", b.Label(), i+1)
		}
	}
	return names
}

func (m *Manager) autoplay(ctx context.Context, roomCode string, delay time.Duration, maxPlies int) {
	var unwatchedSince time.Time
	for i := 0; i < maxPlies; i++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}

		if m.hub.count(roomCode) == 0 {
			if unwatchedSince.IsZero() {
				unwatchedSince = time.Now()
			} else if time.Since(unwatchedSince) > botMatchIdleLimit {
				return
			}
		} else {
			unwatchedSince = time.Time{}
		}

		unlock := m.lockRoom(ctx, roomCode)
		done := m.autoplayOne(ctx, roomCode)
		unlock()
		if done {
			return
		}
	}
}

// autoplayOne plays the bot move that is due in roomCode; it reports true
// when the match is over (or cannot continue).
func (m *Manager) autoplayOne(ctx context.Context, roomCode string) bool {
	ctx, cancel := context.WithTimeout(ctx, botMoveTimeout)
	defer cancel()

	game, err := m.store.GetGame(ctx, roomCode)
	if err != nil || game.Status != "active" || game.ImpulseSeat == nil {
		return true
	}
	players, err := m.store.ListPlayers(ctx, game.ID)
	if err != nil {
		return true
	}
	var mover *store.Player
	for i := range players {
		if players[i].Seat == *game.ImpulseSeat {
			mover = &players[i]
		}
	}
	if mover == nil || mover.Bot == "" {
		return true
	}
	bot, ok := m.bots.Get(mover.Bot)
	if !ok {
		return true
	}
	compiled, ok := m.catalog.Get(game.GameDefID)
	if !ok {
		return true
	}
	bs := state.NewBoardState()
	if err := bs.UnmarshalJSON([]byte(game.BoardState)); err != nil {
		return true
	}
	legal := state.LegalSelections(compiled, bs, mover.Seat)
	if len(legal) == 0 {
		return true
	}
	legal = m.botChoices(roomCode, compiled, bs, mover.Seat, legal)
	var mv state.Selection
	queued := time.Now()
	select {
	case botSlots <- struct{}{}:
		m.mx.SlotWait(metrics.SlotMatch, time.Since(queued))
		m.mx.SlotEnter(metrics.SlotMatch)
		// A room people watch is live play (ADR 0162).
		live := cpu.Shared().Live()
		searched := time.Now()
		mv, err = bot.Choose(ctx, compiled, bs, mover.Seat, legal)
		m.mx.BotSearch(bot.ID(), gameFamily(compiled), time.Since(searched))
		live()
		m.mx.SlotLeave(metrics.SlotMatch)
		<-botSlots
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err != nil {
		mv = legal[len(legal)-1]
	}
	outcome, err := m.applyAndRecord(ctx, compiled, game, *mover, mv)
	if err != nil {
		return true
	}
	return outcome.GameEnded
}
