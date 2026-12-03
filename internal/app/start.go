package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/noderunner/bingle/internal/api"
	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/batch"
	"github.com/noderunner/bingle/internal/botreport/runner"
	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/clientbuilds"
	"github.com/noderunner/bingle/internal/config"
	"github.com/noderunner/bingle/internal/cpu"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/envs"
	"github.com/noderunner/bingle/internal/metrics"
	"github.com/noderunner/bingle/internal/repro"
	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/internal/version"
)

// The steps of New, in the order it runs them. A step that returns an error
// leaves the closing of the store to New.

// openStore opens the database.
func (a *App) openStore(cfg config.Config) (*store.Store, error) {
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return nil, err
	}
	// Every statement in internal/store is recorded, and the registry asks
	// the store about the file, its pages and its tables when it is gathered.
	st.SetMetrics(a.metrics)
	a.metrics.SetDBSource(func() metrics.DBSnapshot { return st.Snapshot(context.Background()) })
	return st, nil
}

// loadGames builds the catalog from the built-in modules and the packs.
func (a *App) loadGames(cfg config.Config) (*catalog.Catalog, error) {
	cat := catalog.NewCatalog()
	for _, mod := range BuiltinModules() {
		if err := cat.RegisterModule(mod); err != nil {
			return nil, fmt.Errorf("app: registering %q: %w", mod.ID, err)
		}
	}
	if err := a.loadPacks(cfg.Packs, cat); err != nil {
		return nil, err
	}
	return cat, nil
}

// loadClientBuilds reads the builds of the client the server offers.
func (a *App) loadClientBuilds(cfg config.Config) (err error) {
	if cfg.ClientBuilds == "" {
		return nil
	}
	if a.clientBuilds, err = clientbuilds.Load(cfg.ClientBuilds, version.API, a.log); err != nil {
		return fmt.Errorf("app: BINGLE_CLIENT_BUILDS: %w", err)
	}
	for _, b := range a.clientBuilds.Builds() {
		a.log.Info("client build on offer", "platform", b.Platform, "version", b.Version, "file", b.File)
	}
	// A copy of a tar with a player's setup file in it starts from its
	// prefix, made once in the background (issue #475).
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	a.clientBuilds.Prepare(filepath.Join(cache, "bingle", "client-builds"))
	return nil
}

// prepareStore brings what the store holds up to the catalog: renamed games,
// recorded versions, converted positions and retired games.
func prepareStore(st *store.Store, cat *catalog.Catalog, log *slog.Logger) error {
	// What was stored under a game's former id moves to its id now, before
	// anything reads it (catalog.Module.Formerly).
	if err := renameGames(st, cat, log); err != nil {
		return err
	}

	if err := recordGameVersions(st, cat); err != nil {
		return err
	}

	if err := upgradeStates(st, cat, log); err != nil {
		return err
	}

	for _, id := range WithdrawnGames {
		cat.Withdraw(id)
	}

	// Retired games stay readable; any still being played end now, with no
	// result (docs/history/game-plugins-plan.md, ADR 0076).
	for _, r := range RetiredGames {
		cat.Retire(r.ID, r.Name)
	}
	if n, err := st.EndRetiredGames(context.Background(), cat.RetiredIDs()); err != nil {
		return err
	} else if n > 0 {
		log.Info("ended the unfinished games of retired games", "games", n, "retired", cat.RetiredIDs())
	}
	return nil
}

// upgradeStates converts the stored positions of a game whose rules changed
// form, once.
func upgradeStates(st *store.Store, cat *catalog.Catalog, log *slog.Logger) error {
	ups := cat.Upgrades()
	if len(ups) == 0 {
		return nil
	}
	ids := make([]string, 0, len(ups))
	for id := range ups {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	n, err := st.UpgradeStates(context.Background(), ids, func(def string, doc []byte) ([]byte, bool) {
		base, _, _ := strings.Cut(def, catalog.DerivedSep)
		if up, ok := ups[base]; ok {
			return up(doc)
		}
		return doc, false
	})
	if err != nil {
		return err
	}
	if n > 0 {
		log.Info("converted stored positions to their games' current rules", "positions", n)
	}
	return nil
}

// newManager makes the session manager and sets it up from cfg.
func (a *App) newManager(cfg config.Config, st *store.Store, cat *catalog.Catalog) (*session.Manager, error) {
	manager := session.NewManager(st, cat)
	manager.SetBrand(cfg.Brand.DisplayName())
	manager.SetLogger(a.log)
	manager.SetMetrics(a.metrics)
	manager.SetConnectionTimes(session.ConnectionTimes(cfg.Connection))
	if w := repro.NewWriter(cfg.Debug.Dir, version.Engine, a.log); w != nil {
		// A bundle carries the full position, so it goes to a directory of
		// its own and never to the log stream (ADR 0063). The move funnel
		// writes them, and so does a batch, which plays hundreds of games
		// with nobody watching.
		manager.SetRepro(w)
		batch.SetRepro(w)
		a.log.Info("repro bundles are on", "dir", w.Dir())
	}
	manager.SetDebug(session.DebugOptions{
		Games:    cfg.Debug.Games,
		Room:     cfg.Debug.Room,
		Secrets:  cfg.Debug.Secrets,
		Paranoid: cfg.Debug.Paranoid,
	})
	// Moves stored before impulses were counted get their plies (ADR 0114).
	if err := manager.RegroupMoves(context.Background()); err != nil {
		return nil, err
	}
	return manager, nil
}

// setUpBackgroundWork points the bots, the batches and the shared CPU pool
// at the metrics, and says what the pool keeps for live play.
func (a *App) setUpBackgroundWork(cfg config.Config) {
	a.metrics.SetBotNodeSource(bots.NodeCounts)
	batch.SetMetrics(a.metrics)
	// What background work leaves for live play (ADR 0162), set before the
	// batches and the ladder take their default workers from it.
	live := cfg.LiveCPUs
	if live <= 0 {
		live = cpu.DefaultReserve(cpu.Shared().Size())
	}
	cpu.Shared().SetReserve(live)
	cpu.Shared().SetMetrics(a.metrics)
}

// setUpServices keeps the store, the catalog and the managers of the App.
func (a *App) setUpServices(cfg config.Config, st *store.Store, cat *catalog.Catalog, manager *session.Manager) {
	a.store = st
	a.catalog = cat
	a.manager = manager
	a.envs = envs.NewManager(cat)
	a.batches = batch.NewManager(st, cat, batch.WithLimits(batch.Limits{
		Ceilings: batch.Ceilings{
			Workers: cfg.Batch.Workers, MCTSIterations: cfg.Batch.MCTSIterations, MinimaxNodes: cfg.Batch.MinimaxNodes,
			MCTSPlayoutPlies: cfg.Batch.MCTSPlayoutPlies,
			MaxPlies:         cfg.Batch.MaxPlies, Games: cfg.Batch.Games, EventGames: cfg.Batch.EventGames, Minutes: int(cfg.Batch.Time / time.Minute),
		},
		Queue: cfg.Batch.Queue, QueuedPerPlayer: cfg.Batch.QueuedPerPlayer, StoredPerPlayer: cfg.Batch.StoredPerPlayer, GamesPerDay: cfg.Batch.GamesPerDay,
	}))
	a.botReports = runner.New(st, cat, a.batches.Hold)
}

// setUpPresentation keeps what the pages and the API docs are served from.
func (a *App) setUpPresentation(cfg config.Config) {
	a.publicURL = cfg.PublicURL
	a.brand = cfg.Brand
	a.changelog = cfg.Changelog
	a.apiDocs = cfg.APIDocs
	a.apiSchema = cfg.APISchema
	a.changelogs = map[string]string{}
	for code, text := range cfg.Changelogs {
		a.changelogs[code] = text
	}
	if name := cfg.Brand.DisplayName(); name != config.DefaultBrandName {
		a.changelog = strings.ReplaceAll(a.changelog, config.DefaultBrandName, name)
		for code, text := range a.changelogs {
			a.changelogs[code] = strings.ReplaceAll(text, config.DefaultBrandName, name)
		}
	}
	a.rtc = api.RTCConfig{Stun: cfg.RTCStun, TurnURLs: cfg.RTCTurnURLs, TurnSecret: cfg.RTCTurnSecret}
}

// setUpAccounts makes the capabilities and the accounts.
func (a *App) setUpAccounts(cfg config.Config, st *store.Store, manager *session.Manager) error {
	caps, err := auth.NewCaps(context.Background(), st, cfg.AuthMode, cfg.CapsFile)
	if err != nil {
		return err
	}
	a.caps = caps
	manager.SetMayEnterTournament(caps.MayEnterTournament)
	manager.SetMayModerate(caps.MayModerate)
	a.accounts = auth.NewAccounts(st, auth.AccountOptions{Brand: cfg.Brand.DisplayName(), Mailer: manager, Log: a.log, Signup: cfg.Signup, SessionIdle: cfg.SessionIdle, SessionMax: cfg.SessionMax,
		LoginsPerMinute: caps.Limit(auth.ClassGuest, auth.LimitLogin)})
	return nil
}

// setUpTranslation makes the chat's translation service, if one is set up.
func (a *App) setUpTranslation(cfg config.Config, manager *session.Manager) (err error) {
	if a.translator, err = enableTranslate(cfg.Translate, a.metrics, a.log); err != nil {
		return err
	}
	if a.translator != nil {
		manager.EnableTranslate(a.translator, a.caps.MayTranslate, a.caps.AllowTranslation)
	}
	return nil
}

// setUpGuests makes the resolver of who is calling.
func (a *App) setUpGuests(cfg config.Config, st *store.Store) {
	a.guests = auth.NewResolver(st, auth.Options{Transport: a.transport, Idle: cfg.GuestIdle, Log: a.log, Accounts: a.accounts,
		OIDC: auth.NewOIDC(cfg.PublicURL, cfg.OIDC), Caps: a.caps, Translation: a.translator != nil, Certificate: a.certificate})
}

// seedAdmin gives an empty server its first administrator (ADR 0068), and
// under BINGLE_DEV a known API token.
func (a *App) seedAdmin(cfg config.Config) error {
	seeded, err := a.accounts.SeedAdmin(context.Background(), auth.SeedOptions{
		Handle: cfg.AdminHandle, Email: cfg.SeedAdminEmail(), Password: cfg.AdminPassword.Reveal(), Deterministic: cfg.SeedPasswordDeterministic()})
	if err != nil {
		return err
	}
	a.seeded = seeded
	// BINGLE_DEV (loopback only) gives the first administrator a known API
	// token, so CI can drive a closed server.
	if cfg.Dev {
		handle := cfg.AdminHandle
		if handle == "" {
			handle = "admin"
		}
		if err := a.accounts.SeedDevToken(context.Background(), handle); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return nil
}
