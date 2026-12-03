// Package runner makes bot reports on a server (ADR 0184): one at a time, on
// one CPU, in the batches' turn and behind live play. The newest finished
// report of each game is kept in the store. What is queued or running, and
// what failed, is in memory, and a restart forgets it.
package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/botreport"
	"github.com/noderunner/bingle/internal/cpu"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/internal/version"
)

// The statuses of a game's report.
const (
	Queued  = "queued"
	Running = "running"
	Done    = "done"
	Failed  = "failed"
)

// The limits (ADR 0184). An administrator's own session is held only to
// maxQueued and maxTime.
const (
	// maxQueued is how many wait on the server, and maxPerPlayer how many a
	// player has queued or running.
	maxQueued    = 8
	maxPerPlayer = 1
	// maxPerDay is how many a player may have begun in 24 hours.
	maxPerDay = 10
	// maxTime is how long one may take, with its waits for a slot and without
	// its wait for the turn.
	maxTime = 30 * time.Minute
	// seed is every report's, so that two of a game differ by what changed.
	seed = 1
)

// LimitTime is what Info.Limit says of a report that took too long.
const LimitTime = "time"

var (
	// ErrNoGame is a game the server does not list, one made with setup
	// options among them.
	ErrNoGame = errors.New("no such game to report on")
	// ErrWithdrawn is a game withdrawn from new games (ADR 0177).
	ErrWithdrawn = errors.New("this game is no longer offered, and gets no new report")
	// ErrNoReport is a game with no report, or with none to stop.
	ErrNoReport = errors.New("there is no such bot report")
	// ErrNotYours is stopping a report somebody else asked for.
	ErrNotYours = errors.New("only whoever asked for a bot report, or an administrator, may stop it")

	errTime = errors.New("the time limit")
)

// LimitError says which limit leaves no room for a report.
type LimitError struct {
	// Limit is queue, queued_per_player or reports_per_day, and Max its value.
	Limit string
	Max   int
}

func (e *LimitError) Error() string {
	switch e.Limit {
	case "queue":
		return fmt.Sprintf("the queue is full (%d bot reports wait: limit queue)", e.Max)
	case "queued_per_player":
		return fmt.Sprintf("you have a bot report queued or running, and may have %d (limit queued_per_player)", e.Max)
	}
	return fmt.Sprintf("you made %d bot reports in 24 hours, the most there may be (limit %s)", e.Max, e.Limit)
}

// Info is a game's bot report in a listing.
type Info struct {
	GameDefID string `json:"game_def_id"`
	// Status is queued, running, done or failed: of the report being made or
	// the last one that could not be, else of the one that is kept.
	Status string `json:"status"`
	// Error is why it failed, and Limit names the limit that ended it ("time").
	Error string `json:"error,omitempty"`
	Limit string `json:"limit,omitempty"`
	// CanStop says the asker may stop it.
	CanStop bool `json:"can_stop,omitempty"`
	// Kept is the finished report there is to read, also while another is made.
	Kept *Kept `json:"kept,omitempty"`
}

// Kept is a finished report of a game.
type Kept struct {
	// GameVersion and Engine are what it was made with, and OutOfDate says
	// either has changed since.
	GameVersion string    `json:"game_version"`
	Engine      string    `json:"engine"`
	OutOfDate   bool      `json:"out_of_date,omitempty"`
	FinishedAt  time.Time `json:"finished_at"`
}

// Report is a game's bot report with what it says.
type Report struct {
	Info Info
	// Made is the kept report, nil when there is none or when it is of a form
	// this server no longer reads. Text is its numbers for a person to read.
	Made *botreport.Report
	Text string
}

// job is a report queued, running or failed.
type job struct {
	game   *catalog.CompiledGame
	id     string
	owner  string
	status string
	err    string
	limit  string
	ctx    context.Context
	stop   context.CancelFunc
}

func (j *job) live() bool { return j.status == Queued || j.status == Running }

// Manager makes the reports of a server.
type Manager struct {
	st   *store.Store
	cat  *catalog.Catalog
	hold func(context.Context) (release func(), err error)

	mu    sync.Mutex
	jobs  map[string]*job // by game
	queue []*job
	// begun is when each player's reports of the last 24 hours began.
	begun map[string][]time.Time
	// wake tells the loop of a job, and ctx ends with Close, which waits for
	// done.
	wake chan struct{}
	ctx  context.Context
	end  context.CancelFunc
	done chan struct{}

	// What a test changes: how long a report may take, its searches' budgets,
	// and how it is made.
	atMost            time.Duration
	iterations, nodes int
	produce           func(context.Context, *catalog.CompiledGame, botreport.Options) (*botreport.Report, error)
}

// New starts a manager. hold is the batches' turn (batch.Manager.Hold), which a
// report takes before it runs.
func New(st *store.Store, cat *catalog.Catalog, hold func(context.Context) (func(), error)) *Manager {
	m := &Manager{
		st: st, cat: cat, hold: hold, jobs: map[string]*job{}, begun: map[string][]time.Time{},
		wake: make(chan struct{}, 1), done: make(chan struct{}), atMost: maxTime, produce: botreport.Make,
	}
	m.ctx, m.end = context.WithCancel(context.Background())
	go m.loop()
	return m
}

// SetSearch bounds the searches of the reports made from now on: the playouts
// of an MCTS decision in place of its second, and minimax's positions. For
// tests, where a report should take a moment.
func (m *Manager) SetSearch(iterations, nodes int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.iterations, m.nodes = iterations, nodes
}

// Close stops what is running and waits for it. What was queued is dropped.
func (m *Manager) Close() {
	m.end()
	<-m.done
}

// asker is the player behind a request and whether it is an administrator's
// own session.
func asker(ctx context.Context) (owner string, admin bool) {
	who, _ := auth.From(ctx)
	if who.ID == "" {
		return store.BatchAnonymous, false
	}
	return who.ID, who.IsAdmin()
}

// Start queues a report of game id for the request's player, and answers with
// its state. One already queued or running is answered with as it is. A request
// with no room is refused with a *LimitError.
func (m *Manager) Start(ctx context.Context, id string) (Info, error) {
	game, ok := m.cat.Get(id)
	if !ok || strings.Contains(game.Definition.ID, catalog.DerivedSep) {
		return Info{}, ErrNoGame
	}
	id = game.Definition.ID
	if m.cat.Withdrawn(id) {
		return Info{}, ErrWithdrawn
	}
	owner, admin := asker(ctx)
	if err := m.add(game, id, owner, admin); err != nil {
		return Info{}, err
	}
	return m.info(ctx, id)
}

func (m *Manager) add(game *catalog.CompiledGame, id, owner string, admin bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j := m.jobs[id]; j != nil && j.live() {
		return nil
	}
	if len(m.queue) >= maxQueued {
		return &LimitError{Limit: "queue", Max: maxQueued}
	}
	if !admin {
		mine := 0
		for _, j := range m.jobs {
			if j.live() && j.owner == owner {
				mine++
			}
		}
		if mine >= maxPerPlayer {
			return &LimitError{Limit: "queued_per_player", Max: maxPerPlayer}
		}
		m.forget()
		if len(m.begun[owner]) >= maxPerDay {
			return &LimitError{Limit: "reports_per_day", Max: maxPerDay}
		}
	}
	j := &job{game: game, id: id, owner: owner, status: Queued}
	j.ctx, j.stop = context.WithCancel(m.ctx)
	m.jobs[id] = j
	m.queue = append(m.queue, j)
	select {
	case m.wake <- struct{}{}:
	default:
	}
	return nil
}

// forget drops what players began more than a day ago. The caller holds the
// lock.
func (m *Manager) forget() {
	since := time.Now().Add(-24 * time.Hour)
	for owner, at := range m.begun {
		at = slices.DeleteFunc(at, func(t time.Time) bool { return t.Before(since) })
		if len(at) == 0 {
			delete(m.begun, owner)
			continue
		}
		m.begun[owner] = at
	}
}

// Stop ends game id's report, queued or running, for whoever asked for it or an
// administrator.
func (m *Manager) Stop(ctx context.Context, id string) error {
	owner, admin := asker(ctx)
	id = m.key(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	if j == nil || !j.live() {
		return ErrNoReport
	}
	if j.owner != owner && !admin {
		return ErrNotYours
	}
	j.stop()
	m.queue = slices.DeleteFunc(m.queue, func(q *job) bool { return q == j })
	delete(m.jobs, j.id)
	return nil
}

func (m *Manager) loop() {
	defer close(m.done)
	for {
		m.mu.Lock()
		var j *job
		if len(m.queue) > 0 {
			j = m.queue[0]
		}
		m.mu.Unlock()
		if j == nil {
			select {
			case <-m.wake:
				continue
			case <-m.ctx.Done():
				return
			}
		}
		m.run(j)
		if m.ctx.Err() != nil {
			return
		}
	}
}

// run makes j's report. It stays at the front of the queue while it waits for
// the turn.
func (m *Manager) run(j *job) {
	release, err := m.hold(j.ctx)
	if err != nil {
		m.finish(j, "", "")
		return
	}
	defer release()
	m.mu.Lock()
	m.queue = slices.DeleteFunc(m.queue, func(q *job) bool { return q == j })
	if j.ctx.Err() != nil {
		m.mu.Unlock()
		m.finish(j, "", "")
		return
	}
	j.status = Running
	m.forget()
	m.begun[j.owner] = append(m.begun[j.owner], time.Now())
	o := botreport.Options{Seed: seed, Iterations: m.iterations, Nodes: m.nodes}
	limit := m.atMost
	m.mu.Unlock()

	ctx, cancel := context.WithTimeoutCause(j.ctx, limit, errTime)
	defer cancel()
	err = m.report(ctx, j, o)
	switch {
	case err == nil || j.ctx.Err() != nil:
		m.finish(j, "", "")
	case context.Cause(ctx) == errTime:
		m.finish(j, errTime.Error(), LimitTime)
	default:
		m.finish(j, err.Error(), "")
	}
}

// report makes j's report on a background slot and keeps it. The game's rules
// are run here, so a panic in them is the report's failure.
func (m *Manager) report(ctx context.Context, j *job, o botreport.Options) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("the game's rules panicked: %v", v)
		}
	}()
	budget := cpu.Shared()
	slot, err := budget.Background(ctx)
	if err != nil {
		return err
	}
	defer slot.Release()
	o.Shared = &botreport.Shared{
		GiveWay: slot.GiveWay,
		Beside: func() int {
			s := budget.Stats()
			return s.Live + max(s.Background-1, 0)
		},
	}
	r, err := m.produce(ctx, j.game, o)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	var text bytes.Buffer
	if err := r.Numbers(&text); err != nil {
		return err
	}
	return m.st.SaveBotReport(m.ctx, store.BotReport{
		GameDefID: j.id, GameVersion: r.Version, Engine: r.Engine, Report: string(raw), Text: text.String(),
	})
}

// finish ends j: it is forgotten, or kept as failed when there is a reason.
func (m *Manager) finish(j *job, why, limit string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j.stop()
	m.queue = slices.DeleteFunc(m.queue, func(q *job) bool { return q == j })
	if m.jobs[j.id] != j {
		return // stopped, and asked for again
	}
	if why == "" {
		delete(m.jobs, j.id)
		return
	}
	j.status, j.err, j.limit = Failed, why, limit
}

// key is the id a game's report is under, "" for a game there is not.
func (m *Manager) key(id string) string {
	game, ok := m.cat.Get(id)
	if !ok {
		return ""
	}
	return game.Definition.ID
}

// describe is a game's report as the request sees it: kept (nil for none) and
// its job's state. ok is false when there is neither.
func (m *Manager) describe(ctx context.Context, id string, kept *store.BotReport) (in Info, ok bool) {
	in = Info{GameDefID: id, Status: Done}
	if kept != nil {
		in.Kept = &Kept{GameVersion: kept.GameVersion, Engine: kept.Engine, FinishedAt: kept.FinishedAt}
		game, listed := m.cat.Get(id)
		in.Kept.OutOfDate = kept.Engine != version.Engine || !listed || game.Definition.Version != kept.GameVersion
	}
	owner, admin := asker(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	if j != nil {
		in.Status, in.Error, in.Limit = j.status, j.err, j.limit
		in.CanStop = j.live() && (admin || j.owner == owner)
	}
	return in, j != nil || kept != nil
}

func (m *Manager) info(ctx context.Context, id string) (Info, error) {
	r, err := m.Get(ctx, id)
	return r.Info, err
}

// Get is game id's report with what it says.
func (m *Manager) Get(ctx context.Context, id string) (Report, error) {
	id = m.key(id)
	if id == "" {
		return Report{}, ErrNoReport
	}
	kept, err := m.st.BotReport(ctx, id)
	if err != nil {
		return Report{}, err
	}
	in, ok := m.describe(ctx, id, kept)
	if !ok {
		return Report{}, ErrNoReport
	}
	out := Report{Info: in}
	if kept != nil {
		out.Text = kept.Text
		var made botreport.Report
		if json.Unmarshal([]byte(kept.Report), &made) == nil {
			out.Made = &made
		}
	}
	return out, nil
}

// List is every game's report without what it says: those queued and running
// first, then the newest. A game the server no longer has is left out.
func (m *Manager) List(ctx context.Context) ([]Info, error) {
	stored, err := m.st.ListBotReports(ctx)
	if err != nil {
		return nil, err
	}
	kept := map[string]*store.BotReport{}
	var ids []string
	for i := range stored {
		kept[stored[i].GameDefID] = &stored[i]
		ids = append(ids, stored[i].GameDefID)
	}
	m.mu.Lock()
	for id := range m.jobs {
		if kept[id] == nil {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	out := []Info{}
	for _, id := range ids {
		if m.key(id) != id {
			continue
		}
		if in, ok := m.describe(ctx, id, kept[id]); ok {
			out = append(out, in)
		}
	}
	at := func(in Info) time.Time {
		if in.Kept == nil {
			return time.Time{}
		}
		return in.Kept.FinishedAt
	}
	order := []string{Running, Queued, Failed, Done}
	slices.SortStableFunc(out, func(a, b Info) int {
		if c := slices.Index(order, a.Status) - slices.Index(order, b.Status); c != 0 {
			return c
		}
		if c := at(b).Compare(at(a)); c != 0 {
			return c
		}
		return strings.Compare(a.GameDefID, b.GameDefID)
	})
	return out, nil
}
