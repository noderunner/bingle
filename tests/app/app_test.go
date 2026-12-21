// Tests of building the application: a real game is registered, and each call makes a fresh app that closes cleanly.

package app_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/internal/config"
	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/tests/testdata"
	"github.com/noderunner/bingle/tests/testdb"
)

// registerFixtures adds the games only the tests use (see tests/testdata) to
// the app's catalog: the server registers none of them.
func registerFixtures(t testing.TB, a *app.App) {
	t.Helper()
	for _, mod := range testdata.Fixtures() {
		if err := a.Catalog().RegisterModule(mod); err != nil {
			t.Fatalf("registering the %s fixture: %v", mod.ID, err)
		}
	}
}

// testCapsFile is the tests' capabilities: the defaults, with limits no test
// reaches (every test client shares one address).
var testCapsFile, _ = filepath.Abs("testdata/capabilities.yaml")

// newTestConfig returns a config.Config pointing at a fresh, unique SQLite
// file under a per-call temp directory, so each call to app.New in these
// tests gets its own isolated store.
//
// Nearly every test of the package starts here, so this is also where a test is
// skipped when it belongs to another shard, and lets the others run beside it.
func newTestConfig(t *testing.T) config.Config {
	t.Helper()
	skipOtherShards(t)
	sideBySide(t)
	return config.Config{
		DBPath:   testdb.Path(t),
		CapsFile: testCapsFile,
	}
}

// TestNew_RegistersGomokuInCatalog covers the backlog item's AC
// itself: a fresh app.New(cfg) succeeds, and a.Catalog().Get("gomoku")
// returns a registered, compiled game.
func TestNew_RegistersGomokuInCatalog(t *testing.T) {
	cfg := newTestConfig(t)

	a, err := app.New(cfg)
	if err != nil {
		t.Fatalf("app.New(cfg) returned error: %v, want nil", err)
	}
	if a == nil {
		t.Fatal("app.New(cfg) returned nil *App with nil error")
	}
	t.Cleanup(func() { _ = a.Close() })

	cat := a.Catalog()
	if cat == nil {
		t.Fatal("a.Catalog() returned nil, want a non-nil *catalog.Catalog")
	}

	cg, ok := cat.Get("gomoku")
	if !ok {
		t.Fatal(`a.Catalog().Get("gomoku") returned ok=false, want true`)
	}
	if cg == nil {
		t.Fatal(`a.Catalog().Get("gomoku") returned nil *CompiledGame with ok=true`)
	}
}

// TestNew_GomokuHasTwoSeats is a light structural check (mirroring,
// without duplicating, tests/freeplay/freeplay_test.go's checks) that the
// "gomoku" entry registered into the App's catalog really is the
// compiled Gomoku game and not some placeholder: it must have exactly two
// seats.
func TestNew_GomokuHasTwoSeats(t *testing.T) {
	cfg := newTestConfig(t)

	a, err := app.New(cfg)
	if err != nil {
		t.Fatalf("app.New(cfg) returned error: %v, want nil", err)
	}
	t.Cleanup(func() { _ = a.Close() })

	cg, ok := a.Catalog().Get("gomoku")
	if !ok {
		t.Fatal(`a.Catalog().Get("gomoku") returned ok=false, want true`)
	}
	if cg.Definition == nil {
		t.Fatal("cg.Definition is nil, want a parsed *dsl.GameDefinition")
	}

	seats := cg.Definition.Seats
	if len(seats) != 2 {
		t.Fatalf("len(cg.Definition.Seats) = %d, want exactly 2 (got %#v)", len(seats), seats)
	}
}

// TestNew_RegistersFreshlyOnEachCall guards against an accidental
// package-level global catalog or sync.Once: calling app.New a second time,
// against a different fresh temp DB path, must produce an App whose own
// catalog ALSO has "gomoku" registered — i.e. registration is a
// per-App-instance side effect of New, not a one-time global side effect.
func TestNew_RegistersFreshlyOnEachCall(t *testing.T) {
	firstCfg := newTestConfig(t)
	first, err := app.New(firstCfg)
	if err != nil {
		t.Fatalf("app.New(firstCfg) returned error: %v, want nil", err)
	}
	t.Cleanup(func() { _ = first.Close() })

	if _, ok := first.Catalog().Get("gomoku"); !ok {
		t.Fatal(`first.Catalog().Get("gomoku") returned ok=false, want true`)
	}

	secondCfg := newTestConfig(t)
	if secondCfg.DBPath == firstCfg.DBPath {
		t.Fatalf("secondCfg.DBPath = %q, want a different path from firstCfg.DBPath (%q)", secondCfg.DBPath, firstCfg.DBPath)
	}

	second, err := app.New(secondCfg)
	if err != nil {
		t.Fatalf("app.New(secondCfg) returned error: %v, want nil", err)
	}
	t.Cleanup(func() { _ = second.Close() })

	secondCg, ok := second.Catalog().Get("gomoku")
	if !ok {
		t.Fatal(`second.Catalog().Get("gomoku") returned ok=false, want true — registration must happen freshly on every New call`)
	}
	if secondCg == nil {
		t.Fatal(`second.Catalog().Get("gomoku") returned nil *CompiledGame with ok=true`)
	}
}

// TestNew_CloseStillWorks is a light sanity check that adding catalog
// wiring to New hasn't broken App's existing Close lifecycle — not a full
// re-test of Close's behavior (see internal/app/app_test.go for that).
func TestNew_CloseStillWorks(t *testing.T) {
	cfg := newTestConfig(t)

	a, err := app.New(cfg)
	if err != nil {
		t.Fatalf("app.New(cfg) returned error: %v, want nil", err)
	}

	if err := a.Close(); err != nil {
		t.Errorf("a.Close() returned error: %v, want nil", err)
	}
}

func TestConfig_RetentionDaysFromEnvironment(t *testing.T) {
	t.Setenv("BINGLE_RETENTION_DAYS", "30")
	cfg, err := config.Load()
	if err != nil || cfg.RetentionDays != 30 {
		t.Fatalf("Load() = %+v, %v", cfg, err)
	}
	t.Setenv("BINGLE_RETENTION_DAYS", "-1")
	if _, err := config.Load(); err == nil {
		t.Error("a negative retention should be rejected")
	}
	t.Setenv("BINGLE_RETENTION_DAYS", "soon")
	if _, err := config.Load(); err == nil {
		t.Error("a non-numeric retention should be rejected")
	}
}

func TestPurgeInactiveKeepsFreshGames(t *testing.T) {
	cfg := config.Config{Addr: ":0", DBPath: filepath.Join(t.TempDir(), "purge.db")}
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	ctx := t.Context()
	if _, err := a.Manager().CreateGame(ctx, "gomoku", "Alice"); err != nil {
		t.Fatal(err)
	}
	if n, err := a.PurgeInactive(ctx, 0); err != nil || n != 0 {
		t.Errorf("PurgeInactive(0) = %d, %v; retention off must delete nothing", n, err)
	}
	if n, err := a.PurgeInactive(ctx, 30); err != nil || n != 0 {
		t.Errorf("PurgeInactive(30) = %d, %v; a fresh game must stay", n, err)
	}
}

// A Blooms game stored by the Go ruleset Blooms had until 0.6.0 is converted
// when the server starts, and plays on from where it stood.
func TestStartUpConvertsStoredBlooms(t *testing.T) {
	cfg := newTestConfig(t)
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	old := `{"v":2,"cells":{"e5":[{"Piece":"red","Color":"red"}]},"ply":1,"ext":{"turn":2,"turns":1,"captured":[0,0]}}`
	if _, _, err := st.CreateGame(t.Context(), "BLOOMS", "blooms", old, "Alice", "red"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = store.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	got, err := st.GetGame(t.Context(), "BLOOMS")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.BoardState, `"ext"`) || !strings.Contains(got.BoardState, `"captured":0`) {
		t.Fatalf("the position was not converted: %s", got.BoardState)
	}
}
