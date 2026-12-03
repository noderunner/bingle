package runner

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/botreport"
	"github.com/noderunner/bingle/internal/cpu"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/games/classics"
	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/internal/version"
	"github.com/noderunner/bingle/tests/testdata"
)

const wait = 30 * time.Second

// fixture is a manager whose reports are made by produce, and the turn it takes.
type fixture struct {
	*Manager
	st   *store.Store
	cat  *catalog.Catalog
	turn chan struct{}
}

type produce func(context.Context, *catalog.CompiledGame, botreport.Options) (*botreport.Report, error)

func newFixture(t *testing.T, p produce) *fixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "bingle.db"))
	if err != nil {
		t.Fatal(err)
	}
	cat := catalog.NewCatalog()
	for _, m := range append(classics.Modules(), testdata.TicTacToe()) {
		if err := cat.RegisterModule(m); err != nil {
			t.Fatal(err)
		}
	}
	f := &fixture{st: st, cat: cat, turn: make(chan struct{}, 1)}
	f.Manager = New(st, cat, func(ctx context.Context) (func(), error) {
		select {
		case f.turn <- struct{}{}:
			return func() { <-f.turn }, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	if p != nil {
		f.mu.Lock()
		f.produce = p
		f.mu.Unlock()
	}
	t.Cleanup(func() {
		f.Close()
		_ = st.Close()
	})
	return f
}

// as is a request of the player named, admin of an administrator's own session.
func as(name string) context.Context {
	return auth.WithPrincipal(context.Background(), auth.Principal{ID: "p_" + name})
}

func admin() context.Context {
	return auth.WithPrincipal(context.Background(), auth.Principal{ID: "p_admin", Account: &store.Account{Admin: true}})
}

func made(_ context.Context, g *catalog.CompiledGame, _ botreport.Options) (*botreport.Report, error) {
	return &botreport.Report{Game: g.Definition.ID, Version: g.Definition.Version, Engine: version.Engine, Findings: []botreport.Finding{}}, nil
}

// blocked makes a report once its game is sent on the channel, or ends with
// its context.
func blocked() (produce, chan struct{}) {
	ch := make(chan struct{})
	return func(ctx context.Context, g *catalog.CompiledGame, o botreport.Options) (*botreport.Report, error) {
		select {
		case <-ch:
			return made(ctx, g, o)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}, ch
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(wait); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited for %s", what)
		}
	}
}

func (f *fixture) is(t *testing.T, game, status string) {
	t.Helper()
	until(t, game+" to be "+status, func() bool {
		r, err := f.Get(context.Background(), game)
		return err == nil && r.Info.Status == status
	})
}

func (f *fixture) start(t *testing.T, ctx context.Context, game string) {
	t.Helper()
	if _, err := f.Start(ctx, game); err != nil {
		t.Fatalf("starting %s: %v", game, err)
	}
}

func (f *fixture) refused(t *testing.T, ctx context.Context, game, limit string, most int) {
	t.Helper()
	var over *LimitError
	if _, err := f.Start(ctx, game); !errors.As(err, &over) || over.Limit != limit || over.Max != most || !strings.Contains(err.Error(), limit) {
		t.Errorf("%s: %v, want the limit %s of %d", game, err, limit, most)
	}
}

// A report is made in the batches' turn and not before it, gives its slot
// and the turn back, and is kept.
func TestAReportWaitsForTheTurnAndIsKept(t *testing.T) {
	f := newFixture(t, made)
	before := cpu.Shared().Stats().Background
	f.turn <- struct{}{} // a batch is playing
	f.start(t, as("ana"), "tic-tac-toe")
	f.start(t, as("ben"), "hex-9")
	time.Sleep(20 * time.Millisecond)
	list, err := f.List(as("ana"))
	if err != nil || len(list) != 2 || list[0].Status != Queued || list[1].Status != Queued {
		t.Fatalf("while a batch plays: %+v, %v", list, err)
	}
	// Whoever asked may stop it.
	for _, in := range list {
		if in.CanStop != (in.GameDefID == "tic-tac-toe") {
			t.Errorf("ana sees %+v", in)
		}
	}
	<-f.turn
	f.is(t, "tic-tac-toe", Done)
	f.is(t, "hex-9", Done)
	until(t, "the turn", func() bool { return len(f.turn) == 0 })
	if now := cpu.Shared().Stats().Background; now != before {
		t.Errorf("%d background slots are held, %d were", now, before)
	}
	r, err := f.Get(context.Background(), "tic-tac-toe")
	if err != nil || r.Made == nil || r.Made.Game != "tic-tac-toe" || r.Text == "" || r.Info.Kept == nil || r.Info.Kept.OutOfDate || r.Info.Kept.Engine != version.Engine {
		t.Errorf("the kept report: %+v, %v", r, err)
	}
}

// What was asked for twice is made once.
func TestAReportAlreadyAskedForIsTheOneAnsweredWith(t *testing.T) {
	p, ch := blocked()
	f := newFixture(t, p)
	f.start(t, as("ana"), "tic-tac-toe")
	f.is(t, "tic-tac-toe", Running)
	in, err := f.Start(as("ben"), "tic-tac-toe")
	if err != nil || in.Status != Running || in.CanStop {
		t.Errorf("the second asker got %+v, %v", in, err)
	}
	ch <- struct{}{}
	f.is(t, "tic-tac-toe", Done)
	f.start(t, as("ben"), "tic-tac-toe")
	f.is(t, "tic-tac-toe", Running)
	// The old one is served while a new one is made.
	if r, err := f.Get(as("ben"), "tic-tac-toe"); err != nil || r.Made == nil || r.Info.Kept == nil || !r.Info.CanStop {
		t.Errorf("while it is made again: %+v, %v", r, err)
	}
	ch <- struct{}{}
	f.is(t, "tic-tac-toe", Done)
	if list, _ := f.st.ListBotReports(context.Background()); len(list) != 1 {
		t.Errorf("%d reports are kept for one game", len(list))
	}
}

func TestLimits(t *testing.T) {
	p, ch := blocked()
	f := newFixture(t, p)
	var ids []string
	for _, g := range f.cat.List() {
		if !f.cat.Withdrawn(g.Definition.ID) {
			ids = append(ids, g.Definition.ID)
		}
	}
	f.start(t, as("ana"), ids[0])
	f.is(t, ids[0], Running)
	f.refused(t, as("ana"), ids[1], "queued_per_player", 1)
	// An administrator's own session is held to the queue alone.
	for i := range maxQueued {
		f.start(t, admin(), ids[1+i])
	}
	f.refused(t, as("ben"), ids[maxQueued+1], "queue", maxQueued)
	f.refused(t, admin(), ids[maxQueued+1], "queue", maxQueued)
	for i := range maxQueued {
		if err := f.Stop(admin(), ids[1+i]); err != nil {
			t.Fatal(err)
		}
	}
	ch <- struct{}{}
	f.is(t, ids[0], Done)

	// Ana began one of her ten.
	for range maxPerDay - 1 {
		f.start(t, as("ana"), ids[0])
		f.is(t, ids[0], Running)
		ch <- struct{}{}
		f.is(t, ids[0], Done)
	}
	f.refused(t, as("ana"), ids[0], "reports_per_day", maxPerDay)
	// A day later there is room again.
	f.mu.Lock()
	for i := range f.begun["p_ana"] {
		f.begun["p_ana"][i] = time.Now().Add(-25 * time.Hour)
	}
	f.mu.Unlock()
	f.start(t, as("ana"), ids[0])
	f.is(t, ids[0], Running)
	ch <- struct{}{}
}

// Only whoever asked, or an administrator, stops a report; nothing of it is
// kept, and it makes way for the next.
func TestStop(t *testing.T) {
	p, ch := blocked()
	f := newFixture(t, p)
	f.start(t, as("ana"), "tic-tac-toe")
	f.start(t, as("ben"), "hex-9")
	f.is(t, "tic-tac-toe", Running)
	if err := f.Stop(as("ben"), "tic-tac-toe"); !errors.Is(err, ErrNotYours) {
		t.Errorf("ben stops ana's: %v", err)
	}
	if err := f.Stop(context.Background(), "tic-tac-toe"); !errors.Is(err, ErrNotYours) {
		t.Errorf("nobody stops ana's: %v", err)
	}
	if err := f.Stop(as("ana"), "tic-tac-toe"); err != nil {
		t.Fatal(err)
	}
	f.is(t, "hex-9", Running)
	if _, err := f.Get(as("ana"), "tic-tac-toe"); !errors.Is(err, ErrNoReport) {
		t.Errorf("a stopped report is still there: %v", err)
	}
	if err := f.Stop(admin(), "hex-9"); err != nil {
		t.Fatal(err)
	}
	if err := f.Stop(admin(), "hex-9"); !errors.Is(err, ErrNoReport) {
		t.Errorf("stopping it again: %v", err)
	}
	// One that waits for the turn lets go of it.
	f.turn <- struct{}{}
	f.start(t, as("ana"), "tic-tac-toe")
	if err := f.Stop(as("ana"), "tic-tac-toe"); err != nil {
		t.Fatal(err)
	}
	<-f.turn
	f.start(t, as("ana"), "tic-tac-toe")
	f.is(t, "tic-tac-toe", Running)
	ch <- struct{}{}
	f.is(t, "tic-tac-toe", Done)
}

// A report that takes too long, cannot be made or panics is failed, the last
// one stays, and the next is made.
func TestAReportThatFails(t *testing.T) {
	var fault func(context.Context) error
	f := newFixture(t, func(ctx context.Context, g *catalog.CompiledGame, o botreport.Options) (*botreport.Report, error) {
		if fault != nil {
			if err := fault(ctx); err != nil {
				return nil, err
			}
		}
		return made(ctx, g, o)
	})
	before := cpu.Shared().Stats().Background
	f.start(t, admin(), "tic-tac-toe")
	f.is(t, "tic-tac-toe", Done)
	for _, c := range []struct {
		name, says, limit string
		fault             func(context.Context) error
	}{
		{"an error", "no moves", "", func(context.Context) error { return errors.New("no moves") }},
		{"a panic", "panicked: a hole", "", func(context.Context) error { panic("a hole") }},
		{"too long", "time limit", LimitTime, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }},
	} {
		f.mu.Lock()
		fault, f.atMost = c.fault, 50*time.Millisecond
		f.mu.Unlock()
		f.start(t, admin(), "tic-tac-toe")
		f.is(t, "tic-tac-toe", Failed)
		r, err := f.Get(admin(), "tic-tac-toe")
		if err != nil || !strings.Contains(r.Info.Error, c.says) || r.Info.Limit != c.limit || r.Made == nil || r.Info.CanStop {
			t.Errorf("%s: %+v, %v", c.name, r.Info, err)
		}
		if now := cpu.Shared().Stats().Background; now != before {
			t.Errorf("%s: %d background slots are held, %d were", c.name, now, before)
		}
	}
	f.mu.Lock()
	fault, f.atMost = nil, maxTime
	f.mu.Unlock()
	f.start(t, admin(), "tic-tac-toe")
	f.is(t, "tic-tac-toe", Done)
}

func TestWhichGamesGetAReport(t *testing.T) {
	f := newFixture(t, made)
	f.cat.Withdraw("hex-9")
	for id, want := range map[string]error{"hex-9": ErrWithdrawn, "hex-11~nopie": ErrNoGame, "no-such-game": ErrNoGame} {
		if _, err := f.Start(as("ana"), id); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", id, err, want)
		}
	}
	if _, err := f.Get(as("ana"), "tic-tac-toe"); !errors.Is(err, ErrNoReport) {
		t.Errorf("a game with none: %v", err)
	}
}

// A report made with another version of the game or of the engine is out of
// date, and one of a game this server does not have is not listed.
func TestOutOfDate(t *testing.T) {
	f := newFixture(t, made)
	ctx := context.Background()
	game, _ := f.cat.Get("tic-tac-toe")
	for id, r := range map[string]store.BotReport{
		"tic-tac-toe": {GameVersion: game.Definition.Version, Engine: "0.1.0"},
		"hex-9":       {GameVersion: "0.0.1", Engine: version.Engine},
		"gone":        {GameVersion: "1.0.0", Engine: version.Engine},
	} {
		// A form this server does not read leaves the text.
		r.GameDefID, r.Report, r.Text = id, `{"findings": 3}`, "the numbers"
		if err := f.st.SaveBotReport(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	list, err := f.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v, %v", list, err)
	}
	for _, in := range list {
		if in.Status != Done || in.Kept == nil || !in.Kept.OutOfDate {
			t.Errorf("%+v is not out of date", in)
		}
	}
	if r, err := f.Get(ctx, "hex-9"); err != nil || r.Made != nil || r.Text != "the numbers" {
		t.Errorf("%+v, %v", r, err)
	}
	if _, err := f.Get(ctx, "gone"); !errors.Is(err, ErrNoReport) {
		t.Errorf("a game that is gone: %v", err)
	}
}

// Closing ends what runs and waits for it, and drops what is queued.
func TestClose(t *testing.T) {
	p, _ := blocked()
	f := newFixture(t, p)
	f.start(t, as("ana"), "tic-tac-toe")
	f.start(t, as("ben"), "hex-9")
	f.is(t, "tic-tac-toe", Running)
	closed := make(chan struct{})
	go func() { f.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(wait):
		t.Fatal("Close did not return")
	}
	if len(f.turn) != 0 {
		t.Error("the turn is still held")
	}
}

// A real report, made as a server makes it.
func TestAServersReport(t *testing.T) {
	f := newFixture(t, nil)
	f.SetSearch(8, 100)
	f.start(t, as("ana"), "tic-tac-toe")
	f.is(t, "tic-tac-toe", Done)
	r, err := f.Get(as("ana"), "tic-tac-toe")
	if err != nil || r.Made == nil {
		t.Fatalf("%+v, %v", r, err)
	}
	h := r.Made.Host
	if h.CPU != "" || h.Go != "" || h.CPUs == 0 || h.Workers != 1 || h.Searches == 0 || h.Beside > h.Searches {
		t.Errorf("it ran on %+v", h)
	}
	for _, c := range r.Made.Calls {
		if c.Allocs != nil {
			t.Errorf("%s says %v allocations, of the whole server", c.Name, *c.Allocs)
		}
	}
	for _, want := range []string{"Something else was searching at ", "Random games: 20"} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("the text does not say %q:\n%s", want, r.Text)
		}
	}
	if strings.Contains(r.Text, "Out of line") {
		t.Error("the text has the findings, which the report has")
	}
}

// Live play goes first: with every CPU searching for people, a report waits.
func TestAReportGivesWayToLivePlay(t *testing.T) {
	f := newFixture(t, nil)
	f.SetSearch(8, 100)
	var live []func()
	for range cpu.Shared().Size() {
		live = append(live, cpu.Shared().Live())
	}
	f.start(t, as("ana"), "tic-tac-toe")
	f.is(t, "tic-tac-toe", Running)
	time.Sleep(50 * time.Millisecond)
	if s := cpu.Shared().Stats(); s.Background != 0 || s.Waiting == 0 {
		t.Errorf("beside live play: %+v", s)
	}
	for _, done := range live {
		done()
	}
	f.is(t, "tic-tac-toe", Done)
}
