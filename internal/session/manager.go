// Package session is the layer between the transports (REST, WebSocket, MCP)
// and the engine: it creates, joins, plays, undoes and ends games, backed by
// internal/store for persistence and internal/engine/catalog for compiled game
// definitions. The Manager in this file holds the shared state; its methods are
// grouped by what they do:
//
//	create.go, gamedefs.go   starting a game; the list of game definitions
//	join.go, connection.go   taking a seat or watching; whose sockets are open
//	state.go, history.go     reading a game: snapshots, moves, legal moves, simulation
//	moves.go, botturns.go    playing a move and everything that follows it (bots, clocks)
//	realtime.go              warnings, and a bot on offer, in a game played in real time
//	undo.go                  taking back a step of the turn being played
//	resign.go                resigning and draws
//	lobby.go, reactions.go,
//	autoplay.go, chat.go,
//	notify.go                the features around a game
//	dm.go, presence.go       direct messages; who is here, calls and voice (package presence)
//	hub.go                   the live events sent to the room's sockets
//
// See docs/history/plan.md section 6.4b for the original contract of CreateGame and GetState.
package session

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/metrics"
	"github.com/noderunner/bingle/internal/repro"
	"github.com/noderunner/bingle/internal/session/presence"
	"github.com/noderunner/bingle/internal/session/roomcode"
	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/internal/trace"
)

// Manager orchestrates game lifecycle operations against a Store and a
// Catalog of compiled game definitions.
type Manager struct {
	store     *store.Store
	catalog   *catalog.Catalog
	hub       *hub
	bots      *bots.Registry
	log       *slog.Logger     // the server's logger; tests may replace it via SetLogger
	mx        *metrics.Metrics // the registry; nil records nothing
	debug     DebugOptions     // which games and rooms get the firehose
	repro     *repro.Writer    // where repro bundles go; nil writes none
	brand     string           // what this instance calls itself; empty for the default
	now       func() time.Time // clock; tests may replace it via SetClock
	resultsMu sync.Mutex       // one writer of rated results at a time
	// badgesMu: one check of the badges earned during play at a time, which
	// badgesDue wakes (see RunBadges).
	badgesMu  sync.Mutex
	badgesDue chan struct{}
	// tournamentsMu: one thing at a time moves tournaments on. It is taken before any room lock.
	tournamentsMu sync.Mutex
	// mayEnterTournament is the capability check for entering (nil: anybody with
	// an account).
	mayEnterTournament func(context.Context) bool
	// mayModerate is the check for the moderate capability (nil: the admin
	// group only; ADR 0157).
	mayModerate func(context.Context) bool
	upSince     time.Time              // when this server came up, by that clock (see turnStart)
	mu          sync.Mutex             // guards roomLocks itself, not room state
	roomLocks   map[string]*sync.Mutex // lazily created, one per room code ever touched
	tutorials   tutorialCache          // each family's tutorials, read once
	shuffles    shuffleTracker         // recent piece arrangements of bots (see avoidShuffles)
	chat        chatLimiter            // how often each name has spoken (see SendChat)
	conns       connTracker            // the seats with a socket open (see connection.go)
	connTimes   ConnectionTimes        // how those sockets are watched
	rtWarned    realTimeWarned         // the real-time warnings already given (see realtime.go)
	kicks       kickVotes              // the votes to replace a player (see takeover.go)
	seatCodes   seatCodeTries          // the wrong seat codes given for each game (see seatcode.go)
	presence    *presence.Presence     // who is here, their calls and each game's voice chat
	notify      *notifier              // email notifications (nil when not set up; see EnableNotify)
	translation *chatTranslation       // chat in each reader's language (nil when not set up; see EnableTranslate)
	botsBusy    map[string]bool        // rooms with a background bot run, guarded by mu
	// autoPlayFrom is when the Auto-Play watcher started (zero when it is not
	// running, as in tests): a wait that ran while the server was down does
	// not count, see autoPlaySince. Guarded by mu.
	autoPlayFrom time.Time
	// The work the manager starts on its own (see background.go): stopCtx
	// ends, and stop ends it, at Close; stopped says Close has begun, and bg
	// is the work Close waits for.
	stopCtx context.Context
	stop    context.CancelFunc
	bgMu    sync.Mutex
	stopped bool
	bg      sync.WaitGroup
}

// NewManager returns a *Manager backed by st and cat. Closing st closes the
// manager first (see Close).
func NewManager(st *store.Store, cat *catalog.Catalog) *Manager {
	m := &Manager{
		store:     st,
		catalog:   cat,
		hub:       newHub(),
		bots:      bots.NewRegistry(),
		now:       time.Now,
		upSince:   time.Now(),
		roomLocks: make(map[string]*sync.Mutex),
		badgesDue: make(chan struct{}, 1),
	}
	m.presence = presence.New(presenceHost{m})
	m.stopCtx, m.stop = context.WithCancel(context.Background())
	if st != nil {
		st.OnClose(m.Close)
	}
	return m
}

// SetBrand sets what this instance calls itself.
func (m *Manager) SetBrand(name string) { m.brand = name }

// branded puts the name of this instance in text written with the platform's name in it.
func (m *Manager) branded(text string) string {
	if m.brand == "" || m.brand == "Bingle" {
		return text
	}
	return strings.ReplaceAll(text, "Bingle", m.brand)
}

// SetClock replaces the manager's time source (used by tests to exercise
// move time limits without sleeping).
func (m *Manager) SetClock(now func() time.Time) {
	m.now = now
	m.upSince = now()
}

// SetMetrics hands the manager the registry to record into. Without it
// nothing is recorded, which is what a server with BINGLE_METRICS_ADDR empty
// does and what most tests want.
func (m *Manager) SetMetrics(mx *metrics.Metrics) {
	m.mx = mx
	mx.SetSlotSizes(map[metrics.Slot]int{
		metrics.SlotHint: cap(hintSlots),
		metrics.SlotBot:  cap(botSlots),
	})
}

// DebugOptions narrow the debug firehose. `debug` across two dozen games is
// unreadable, so these say which of it to keep.
type DebugOptions struct {
	// Games limits the per-move lines to these game families; empty means
	// every game.
	Games []string
	// Room logs everything about one room whatever the level, for chasing a
	// single report. It is a room code, matched case-insensitively.
	Room string
	// Secrets allows a full position in a debug line instead of the public
	// view. Development only: a position carries committed dice, hidden
	// hands and RNG state (ADR 0063, and the plan's section 6g).
	Secrets bool
	// Paranoid makes the move funnel check the engine against itself after
	// every move. Development and CI only: it doubles Legal on every move.
	Paranoid bool
}

// SetDebug narrows the debug firehose; see DebugOptions.
func (m *Manager) SetDebug(o DebugOptions) { m.debug = o }

// SetRepro gives the manager somewhere to write repro bundles when something
// impossible happens. Nil writes none, which is what a server without
// BINGLE_DEBUG_DIR does.
func (m *Manager) SetRepro(w *repro.Writer) { m.repro = w }

// debugGame reports whether per-move debug lines are wanted for this family.
func (m *Manager) debugGame(family string) bool {
	if len(m.debug.Games) == 0 {
		return true
	}
	for _, g := range m.debug.Games {
		if strings.EqualFold(g, family) {
			return true
		}
	}
	return false
}

// watchedRoom reports whether this is the one room BINGLE_DEBUG_ROOM names, in
// which case its lines are logged whatever the level.
func (m *Manager) watchedRoom(roomCode string) bool {
	return m.debug.Room != "" && strings.EqualFold(m.debug.Room, roomCode)
}

// SetLogger replaces the manager's logger. Without one it logs through slog's
// default logger, which is what the tests want.
func (m *Manager) SetLogger(lg *slog.Logger) {
	if lg != nil {
		m.log = lg
	}
}

// logger is the logger to use: the one the server handed over, or slog's
// default for a manager built straight by a test.
func (m *Manager) logger() *slog.Logger {
	if m.log == nil {
		return slog.Default()
	}
	return m.log
}

// Bots returns the registry of built-in bots.
func (m *Manager) Bots() *bots.Registry { return m.bots }

// Catalog returns the manager's game catalog.
func (m *Manager) Catalog() *catalog.Catalog { return m.catalog }

// Subscribe registers the caller as a live listener for roomCode's events
// (e.g. moves made by other players). It returns a receive-only channel and
// an unsubscribe function the caller must call (typically via defer) once
// done listening, to release the channel.
func (m *Manager) Subscribe(roomCode string) (<-chan Event, func()) {
	roomCode = canonRoom(roomCode)
	return m.hub.subscribe(roomCode)
}

// gameFamily is the family of a compiled game ("courtfall" for
// "courtfall~arena"), which is what a metric label or a span attribute may
// carry: the family is a closed set of about twenty-five, while a definition
// id with all its variants is not (ADR 0064).
func gameFamily(compiled *catalog.CompiledGame) string {
	if compiled == nil {
		return ""
	}
	return familyOf(compiled.Definition.Family, compiled.Definition.ID)
}

// familyOfGame is gameFamily by game definition id, for the few places that
// have the id but not the compiled game.
func (m *Manager) familyOfGame(defID string) string {
	compiled, ok := m.catalog.Get(defID)
	if !ok {
		return ""
	}
	return gameFamily(compiled)
}

// lockRoom returns an unlock function for roomCode's mutex, creating that
// mutex on first use. It never removes entries (room codes are cheap and
// bounded by how many games actually get created in a process's lifetime;
// not worth the complexity of eviction for v1).
//
// ctx is only for the span: waiting here is one of the few things in bingle
// that can take a long time while nothing appears to be happening, which is
// why docs/history/observability-plan.md names it as a boundary to time. The
// span covers the wait, not the time the lock is held.
func (m *Manager) lockRoom(ctx context.Context, roomCode string) (unlock func()) {
	_, span := trace.Start(ctx, "room.lock")
	defer span.End()

	m.mu.Lock()
	roomMu, ok := m.roomLocks[roomCode]
	if !ok {
		roomMu = &sync.Mutex{}
		m.roomLocks[roomCode] = roomMu
	}
	m.mu.Unlock()

	roomMu.Lock()
	return roomMu.Unlock
}

// canonRoom normalizes a user-typed room code (see roomcode.Canon).
func canonRoom(code string) string {
	return roomcode.Canon(code)
}
