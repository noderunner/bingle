package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/batch"
	"github.com/noderunner/bingle/internal/cpu"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/metrics"
	"github.com/noderunner/bingle/internal/store"
)

// A player's statistics in a game family are added up from a small summary of
// each game they finished (ADR 0188). A finished game is read once, from its
// saved positions, by the family's study (batch.PlayerStudy), in the background
// and a game at a time: one that ended before there were statistics is simply
// one not read yet.

// summariesAtOnce is how many games RecordSummaries lists at a time.
const summariesAtOnce = 200

func (m *Manager) wakeSummaries() {
	select {
	case m.summariesDue <- struct{}{}:
	default: // a look is already asked for
	}
}

// RunSummaries reads the finished games nobody has read, whenever one ends and
// now and then in case a read failed, until ctx ends.
func (m *Manager) RunSummaries(ctx context.Context) {
	m.reopenSummaries(ctx)
	m.RecordSummaries(ctx)
	t := time.NewTicker(resultsRetry)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.summariesDue:
		case <-t.C:
		}
		m.RecordSummaries(ctx)
	}
}

// reopenSummaries has the games nothing could read looked at again where this
// server has a study for them: a server that lacked the game, or a fault in the
// study since put right.
func (m *Manager) reopenSummaries(ctx context.Context) {
	defs, err := m.store.UnreadGameDefs(ctx)
	if err != nil {
		m.summaryFailed(ctx, err)
		return
	}
	for _, id := range defs {
		if compiled, ok := m.catalog.Get(id); !ok || batch.PlayerStudyOf(compiled) == nil {
			continue
		}
		if err := m.store.ReopenSummaries(ctx, id); err != nil {
			m.summaryFailed(ctx, err)
		}
	}
}

// RecordSummaries reads every finished game not read yet, oldest first. It is
// exported so that a test can wait for it.
func (m *Manager) RecordSummaries(ctx context.Context) {
	m.summariesMu.Lock()
	defer m.summariesMu.Unlock()
	after := int64(0)
	for {
		ids, err := m.store.GamesToSummarize(ctx, after, summariesAtOnce)
		if err != nil {
			m.summaryFailed(ctx, err)
			return
		}
		for _, id := range ids {
			after = id
			if err := m.summarizeGame(ctx, id); err != nil {
				m.summaryFailed(ctx, fmt.Errorf("game %d: %w", id, err))
			}
			if ctx.Err() != nil {
				return
			}
		}
		if len(ids) < summariesAtOnce {
			return
		}
	}
}

func (m *Manager) summaryFailed(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return // the server is stopping, and the game is read when it starts
	}
	m.mx.GameSummary(metrics.SummaryFailed)
	m.logger().Error("reading a finished game for its players' statistics", "err", err)
}

// errUnreadable is a game its study cannot read, which asking again at once
// would not change.
var errUnreadable = errors.New("session: the game cannot be read")

func (m *Manager) summarizeGame(ctx context.Context, id int64) error {
	game, err := m.store.GameByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	compiled, _ := m.catalog.Get(game.GameDefID)
	study := batch.PlayerStudyOf(compiled)
	if study == nil {
		m.mx.GameSummary(metrics.SummarySkipped)
		return m.store.SetSummaryUnread(ctx, id)
	}
	accounts, opponents, err := m.summarizedSeats(ctx, game)
	if err != nil {
		return err
	}
	if len(accounts) == 0 {
		m.mx.GameSummary(metrics.SummarySkipped)
		return m.store.RecordSummaries(ctx, id, nil)
	}
	measured, err := m.observeGame(ctx, compiled, study, game)
	var list []store.GameSummary
	for seat, account := range accounts {
		if err != nil {
			break
		}
		var summary json.RawMessage
		if summary, err = study.Summary(compiled, measured, seat); err != nil {
			err = fmt.Errorf("%w: seat %d: %w", errUnreadable, seat, err)
			break
		}
		ended, _ := parseTimestamp(game.UpdatedAt)
		others := make([]store.SummaryOpponent, 0, len(opponents)-1)
		for _, o := range opponents {
			if o.Seat != seat {
				others = append(others, o)
			}
		}
		list = append(list, store.GameSummary{
			AccountID: account, Family: gameFamily(compiled), GameDefID: game.GameDefID,
			Seat: seat, Faction: state.SeatFaction(compiled, seat), Result: outcomeOf(game, seat), EndReason: game.EndReason,
			Opponents: others, Summary: summary, EndedAt: ended,
		})
	}
	if errors.Is(err, errUnreadable) {
		// Left as it is, it would be read, and fail, every minute, and keep
		// retention waiting for ever.
		return errors.Join(err, m.store.SetSummaryUnread(ctx, id))
	}
	if err != nil {
		return err
	}
	if err := m.store.RecordSummaries(ctx, id, list); err != nil {
		return err
	}
	m.mx.GameSummary(metrics.SummaryRead)
	return nil
}

// summarizedSeats is the seats of a finished game that count for an account,
// and who played each seat. A seat counts where its account held no other and
// made a move of its own. A tutorial, a game that was called off and a table
// where one person held several seats count for nobody; a seat a bot took over
// is the bot's.
func (m *Manager) summarizedSeats(ctx context.Context, game store.Game) (map[int]int64, []store.SummaryOpponent, error) {
	switch game.EndReason {
	case store.EndReasonRetired, store.EndReasonAbandoned, store.EndReasonNoShows:
		return nil, nil, nil
	}
	if game.Tutorial != "" {
		return nil, nil, nil
	}
	players, err := m.store.ListPlayers(ctx, game.ID)
	if err != nil {
		return nil, nil, err
	}
	var principals []string
	var seats []store.SummaryOpponent
	held := map[string]bool{}
	for _, p := range players {
		seats = append(seats, store.SummaryOpponent{Seat: p.Seat, Bot: p.Bot})
		if p.Bot != "" || p.PrincipalID == "" {
			continue
		}
		if held[p.PrincipalID] {
			return nil, nil, nil
		}
		held[p.PrincipalID] = true
		principals = append(principals, p.PrincipalID)
	}
	byPrincipal, err := m.store.AccountsOfPrincipals(ctx, principals)
	if err != nil || len(byPrincipal) == 0 {
		return nil, nil, err
	}
	moved, err := m.store.SeatsWithMoves(ctx, game.ID)
	if err != nil {
		return nil, nil, err
	}
	own := map[int]bool{}
	for _, seat := range moved {
		own[seat] = true
	}
	accounts := map[int]int64{}
	for _, p := range players {
		account := byPrincipal[p.PrincipalID]
		if p.Bot != "" || account == 0 || !own[p.Seat] {
			continue
		}
		// A deleted account keeps no statistics.
		if _, err := m.store.AccountByID(ctx, account); errors.Is(err, store.ErrNotFound) {
			continue
		} else if err != nil {
			return nil, nil, err
		}
		accounts[p.Seat] = account
	}
	return accounts, seats, nil
}

// observeGame has the study's observer watch a finished game from its saved
// positions, in the background's share of the CPU (ADR 0162), and returns what
// it measured.
func (m *Manager) observeGame(ctx context.Context, compiled *catalog.CompiledGame, study batch.PlayerStudy, game store.Game) (json.RawMessage, error) {
	doc, err := startDoc(compiled, game)
	if err != nil {
		return nil, fmt.Errorf("%w: its start: %w", errUnreadable, err)
	}
	moves, err := m.store.ListMoves(ctx, game.ID, 0)
	if err != nil {
		return nil, err
	}
	slot, err := cpu.Shared().Background(ctx)
	if err != nil {
		return nil, err
	}
	defer slot.Release()
	before := state.NewBoardState()
	if err := before.UnmarshalJSON([]byte(doc)); err != nil {
		return nil, fmt.Errorf("%w: its start: %w", errUnreadable, err)
	}
	observer := study.Observer(compiled)
	for _, mv := range moves {
		if err := slot.GiveWay(ctx); err != nil {
			return nil, err
		}
		after := state.NewBoardState()
		if err := after.UnmarshalJSON([]byte(mv.ResultingState)); err != nil {
			return nil, fmt.Errorf("%w: after seq %d: %w", errUnreadable, mv.Seq, err)
		}
		// A row written before selections were kept whole has none, and is
		// observed by what it changed.
		var sel state.Selection
		if mv.MoveJSON != "" {
			if err := json.Unmarshal([]byte(mv.MoveJSON), &sel); err != nil {
				return nil, fmt.Errorf("%w: seq %d: %w", errUnreadable, mv.Seq, err)
			}
		}
		observer.Observe(before, after, mv.Seat, sel)
		before = after
	}
	winner := 0
	if game.WinnerSeat != nil {
		winner = *game.WinnerSeat
	}
	measured, _, _ := observer.Finish(before, winner, game.EndReason)
	if len(measured) == 0 {
		return nil, fmt.Errorf("%w: the study measured nothing", errUnreadable)
	}
	return measured, nil
}

// The opponents a player's report may be narrowed to.
const (
	OpponentsPeople = "people" // a person at another seat, whoever else was
	OpponentsBots   = "bots"   // bots at every other seat
)

// ErrNoPlayerStats answers a request for a player's statistics in a game that
// keeps none.
var ErrNoPlayerStats = errors.New("session: this game keeps no player statistics")

// ErrStatsFilter answers a report narrowed to opponents there are none of.
var ErrStatsFilter = errors.New("session: opponents is people, bots or left out")

// PlayerStatsGame is a game family a player has statistics in.
type PlayerStatsGame struct {
	Family string `json:"family"`
	// GameDefID is the family's own game, to ask for its report by.
	GameDefID string `json:"game_def_id"`
	Name      string `json:"name"`
	// Games is how many finished games they count.
	Games int `json:"games"`
}

// StatsTally counts the games of one kind: played as a faction, against a bot,
// with so many at the table, ended one way.
type StatsTally struct {
	// Key is the faction's, the bot's name ("" for people), the number of
	// players or the end_reason.
	Key   string `json:"key"`
	Games int    `json:"games"`
	Won   int    `json:"won"`
}

// PlayerResults is what a report says of any game: how often its player won,
// and as and against whom. Each list has the most played first.
type PlayerResults struct {
	Games int `json:"games"`
	Won   int `json:"won"`
	// Favorites is every faction played, whatever faction the report is
	// narrowed to; Factions only those it is narrowed to.
	Favorites []StatsTally `json:"favorites,omitempty"`
	Factions  []StatsTally `json:"factions,omitempty"`
	Players   []StatsTally `json:"players"`
	// Opponents counts a game once for each kind of opponent at its table.
	Opponents []StatsTally `json:"opponents"`
	Endings   []StatsTally `json:"endings"`
	// Streak is the games won in a row up to the last one, and LongestStreak
	// the most there have been.
	Streak        int `json:"streak"`
	LongestStreak int `json:"longest_streak"`
}

// PlayerReport is a player's statistics in one family.
type PlayerReport struct {
	Family string `json:"family"`
	// Factions are those played in any of the player's games, whatever the
	// filters: what the report may be narrowed to.
	Factions []string      `json:"factions,omitempty"`
	Results  PlayerResults `json:"results"`
	// Stats is the game's own part of the report, whose fields its page script
	// draws; left out where the filters leave no game.
	Stats json.RawMessage `json:"stats,omitempty"`
}

// PlayerStats is what there is of a player's statistics: the games they have
// some in, the most played first, and the report of the one asked for.
type PlayerStats struct {
	Games  []PlayerStatsGame `json:"games"`
	Report *PlayerReport     `json:"report,omitempty"`
}

// PlayerStatsQuery says which report to add up, and of which games. An empty
// GameDefID asks for the list of games alone.
type PlayerStatsQuery struct {
	GameDefID string
	Faction   string
	Opponents string
}

// PlayerStats is the statistics of the account handle, which anybody may read
// (ADR 0188). Only the account itself is told its games' rooms.
func (m *Manager) PlayerStats(ctx context.Context, handle string, q PlayerStatsQuery) (PlayerStats, error) {
	out := PlayerStats{Games: []PlayerStatsGame{}}
	if q.Opponents != "" && q.Opponents != OpponentsPeople && q.Opponents != OpponentsBots {
		return out, ErrStatsFilter
	}
	acc, err := m.activeAccount(ctx, handle)
	if err != nil {
		return out, err
	}
	families, err := m.store.SummaryFamilies(ctx, acc.ID)
	if err != nil {
		return out, err
	}
	for _, f := range families {
		// A game this server no longer has is not listed.
		if base, ok := m.catalog.Get(f.Family); ok && batch.PlayerStudyOf(base) != nil {
			out.Games = append(out.Games, PlayerStatsGame{Family: f.Family, GameDefID: base.Definition.ID, Name: m.familyName(base), Games: f.Games})
		}
	}
	if q.GameDefID == "" {
		return out, nil
	}
	compiled, ok := m.catalog.Get(q.GameDefID)
	if !ok {
		return out, ErrGameDefNotFound
	}
	study := batch.PlayerStudyOf(compiled)
	if study == nil {
		return out, ErrNoPlayerStats
	}
	p, _ := auth.From(ctx)
	out.Report, err = m.playerReport(ctx, study, acc.ID, gameFamily(compiled), q, p.Account != nil && p.Account.ID == acc.ID)
	return out, err
}

func (m *Manager) playerReport(ctx context.Context, study batch.PlayerStudy, account int64, family string, q PlayerStatsQuery, mine bool) (*PlayerReport, error) {
	summaries, err := m.store.FamilySummaries(ctx, account, family)
	if err != nil {
		return nil, err
	}
	labels := map[string]string{}
	for _, b := range m.bots.List() {
		labels[b.ID] = b.Label
	}
	report := &PlayerReport{Family: family}
	r := &report.Results
	r.Players, r.Opponents, r.Endings = []StatsTally{}, []StatsTally{}, []StatsTally{}
	var games []batch.PlayerGame
	for _, s := range summaries {
		if s.Faction != "" && !slices.Contains(report.Factions, s.Faction) {
			report.Factions = append(report.Factions, s.Faction)
		}
		g := batch.PlayerGame{
			GameID: s.GameDefID, Seat: s.Seat, Faction: s.Faction, Result: s.Result, EndReason: s.EndReason,
			EndedAt: s.EndedAt, Summary: s.Summary,
		}
		if mine {
			g.Room = s.RoomCode
		}
		people := false
		var kinds []string
		for _, o := range s.Opponents {
			bot := o.Bot
			if l := labels[bot]; l != "" {
				bot = l
			}
			people = people || bot == ""
			if !slices.Contains(kinds, bot) {
				kinds = append(kinds, bot)
			}
			g.Opponents = append(g.Opponents, batch.Opponent{Seat: o.Seat, Bot: bot})
		}
		if q.Opponents != "" && people != (q.Opponents == OpponentsPeople) {
			continue
		}
		won := g.Result == "won"
		if g.Faction != "" {
			r.Favorites = countIn(r.Favorites, g.Faction, won)
		}
		if q.Faction != "" && q.Faction != g.Faction {
			continue
		}
		r.Games++
		r.Streak++
		if won {
			r.Won++
		} else {
			r.Streak = 0
		}
		r.LongestStreak = max(r.LongestStreak, r.Streak)
		if g.Faction != "" {
			r.Factions = countIn(r.Factions, g.Faction, won)
		}
		r.Players = countIn(r.Players, strconv.Itoa(len(g.Opponents)+1), won)
		for _, kind := range kinds {
			r.Opponents = countIn(r.Opponents, kind, won)
		}
		r.Endings = countIn(r.Endings, g.EndReason, won)
		games = append(games, g)
	}
	for _, list := range [][]StatsTally{r.Favorites, r.Factions, r.Players, r.Opponents, r.Endings} {
		slices.SortStableFunc(list, func(a, b StatsTally) int { return b.Games - a.Games })
	}
	if len(games) > 0 {
		if report.Stats, err = study.PlayerReport(games); err != nil {
			return nil, fmt.Errorf("adding up a player's statistics: %w", err)
		}
	}
	return report, nil
}

// countIn counts a game under key.
func countIn(list []StatsTally, key string, won bool) []StatsTally {
	i := slices.IndexFunc(list, func(t StatsTally) bool { return t.Key == key })
	if i < 0 {
		i = len(list)
		list = append(list, StatsTally{Key: key})
	}
	list[i].Games++
	if won {
		list[i].Won++
	}
	return list
}

// DeletePlayerStatsOf deletes every summary of an account's games, and with
// them its statistics. Whatever deletes an account calls it (ADR 0188).
func (m *Manager) DeletePlayerStatsOf(ctx context.Context, accountID int64) error {
	return m.store.DeleteSummariesOf(ctx, accountID)
}
