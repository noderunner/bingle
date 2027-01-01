package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Game mirrors one row of the games table (see schema.sql and docs/history/plan.md
// section 6.6a).
type Game struct {
	ID          int64
	RoomCode    string
	GameDefID   string
	Status      string
	BoardState  string
	ImpulseSeat *int // nil ⇒ SQL NULL (game is waiting/finished)
	MoveSeq     int
	// Ply is the number of impulses the game has ended (ADR 0114). Each
	// impulse is one or more of the MoveSeq rows.
	Ply        int
	WinnerSeat *int // nil ⇒ SQL NULL
	// SharedResult refines a finished game with no WinnerSeat (column
	// shared_result): see DrawnSeats and AllLost.
	SharedResult string
	// EndReason says why a finished game ended ("road", "resignation", ...);
	// empty while the game is unfinished.
	EndReason string
	// EndDetail adds specifics to EndReason, such as a final score.
	EndDetail string
	// MoveTimeLimit is the per-move time allowance in seconds (0 = none).
	// The current turn started at UpdatedAt.
	MoveTimeLimit int
	// Clock is the game clock (a chess clock) as JSON, empty when the game
	// is played without one: what each seat started with and what it has
	// left (see session.GameClock). The clock of the seat to move has been
	// running since UpdatedAt.
	Clock string
	// DrawOfferSeat is the seat currently offering a draw, or nil. Any move
	// (or undo) withdraws the offer.
	DrawOfferSeat *int
	// InitialState is the starting position document when the game began
	// from a custom position (a puzzle, a position from analysis); empty
	// means the game definition's standard start. InitialImpulseSeat is who
	// moves first from it (0 = the definition's first seat).
	InitialState       string
	InitialImpulseSeat int
	// Lobby says the game waits for its host to start it: it does not begin
	// by itself when the last seat fills.
	Lobby     bool
	CreatedAt string
	UpdatedAt string
	// Rated says the game moves its players' ratings when it ends, and
	// RatingStatus what became of that (see RatingPending).
	Rated        bool
	RatingStatus string
	// TournamentID is the tournament the game is part of (0 for none).
	TournamentID int64
	// CardSet is the themed set of cards the table plays with (empty for the
	// game's own cards).
	CardSet string
	// RealTime is the real-time settings as JSON, empty for a game not played
	// in real time (see session.RealTimeSettings). It never changes after setup.
	RealTime string
	// Tutorial is "family/id" of the tutorial the room plays (SetTutorial),
	// empty for an ordinary game.
	Tutorial string
	// Seed is what a game of patience was dealt from, as a decimal number
	// ("" for every other game), and StartChosen says the player chose where
	// the game starts: a seed or a position (ADR 0136).
	Seed        string
	StartChosen bool
}

// gameColumns is the column list every games SELECT uses, matching
// scanGameRow.
const gameColumns = `id, room_code, game_def_id, status, board_state, impulse_seat, move_seq, winner_seat, end_reason, end_detail, move_time_limit, draw_offer_seat, initial_state, initial_impulse_seat, created_at, updated_at, lobby, clock, tutorial, rated, rating_status, tournament_id, card_set, real_time, ply, shared_result, seed, start_chosen`

type rowScanner interface{ Scan(dest ...any) error }

func scanGameRow(row rowScanner) (Game, error) {
	var g Game
	var impulseSeat, winnerSeat, drawOffer sql.NullInt64
	var lobby, rated, chosen int
	err := row.Scan(&g.ID, &g.RoomCode, &g.GameDefID, &g.Status, &g.BoardState, &impulseSeat, &g.MoveSeq, &winnerSeat,
		&g.EndReason, &g.EndDetail, &g.MoveTimeLimit, &drawOffer, &g.InitialState, &g.InitialImpulseSeat,
		&g.CreatedAt, &g.UpdatedAt, &lobby, &g.Clock, &g.Tutorial, &rated, &g.RatingStatus, &g.TournamentID, &g.CardSet, &g.RealTime, &g.Ply, &g.SharedResult, &g.Seed, &chosen)
	if err != nil {
		return Game{}, err
	}
	g.Lobby = lobby != 0
	g.Rated = rated != 0
	g.StartChosen = chosen != 0
	g.ImpulseSeat = nullInt64ToIntPtr(impulseSeat)
	g.WinnerSeat = nullInt64ToIntPtr(winnerSeat)
	g.DrawOfferSeat = nullInt64ToIntPtr(drawOffer)
	return g, nil
}

// Player mirrors one row of the players table (see schema.sql).
type Player struct {
	ID     int64
	GameID int64
	Seat   int
	Name   string
	Color  string
	// Bot names the built-in bot playing this seat ("" for a human).
	Bot        string
	JoinedAt   string
	LastSeenAt string
	// PrincipalID is who owns the seat (ADR 0067): only they may act for it.
	// Empty for a seat taken by an anonymous client, or before principals
	// existed, which the first principal to act for it by name binds.
	PrincipalID string
}

// ErrNotFound is returned by lookups (e.g. GetGame) when no matching row
// exists. Callers should check for it via errors.Is.
var ErrNotFound = errors.New("store: not found")

// CreateGame inserts one games row (status "waiting", the given
// initialBoardState, move_seq 0, impulse_seat and winner_seat left NULL) and one
// players row for the creator at seat 1, in a single transaction — both rows
// exist or neither does. Returns the freshly-inserted Game and Player
// (re-read after commit, so DEFAULT-populated columns like timestamps are
// accurate).
func (s *Store) CreateGame(ctx context.Context, roomCode, gameDefID, initialBoardState, creatorName, creatorColor string) (Game, Player, error) {
	return s.CreateGameAt(ctx, roomCode, gameDefID, initialBoardState, creatorName, creatorColor, 1)
}

// CreateGameAt is CreateGame with the creator seated at creatorSeat rather
// than seat 1.
func (s *Store) CreateGameAt(ctx context.Context, roomCode, gameDefID, initialBoardState, creatorName, creatorColor string, creatorSeat int) (Game, Player, error) {
	tx, err := s.begin(ctx, "CreateGameAt")
	if err != nil {
		return Game{}, Player{}, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.exec(ctx, "CreateGameAt.insertGame",
		`INSERT INTO games (room_code, game_def_id, board_state) VALUES (?, ?, ?)`,
		roomCode, gameDefID, initialBoardState,
	)
	if err != nil {
		return Game{}, Player{}, fmt.Errorf("insert games row: %w", err)
	}
	gameID, err := res.LastInsertId()
	if err != nil {
		return Game{}, Player{}, fmt.Errorf("games insert LastInsertId: %w", err)
	}

	playerRes, err := tx.exec(ctx, "CreateGameAt.insertPlayer",
		`INSERT INTO players (game_id, seat, name, color) VALUES (?, ?, ?, ?)`,
		gameID, creatorSeat, creatorName, creatorColor,
	)
	if err != nil {
		return Game{}, Player{}, fmt.Errorf("insert players row: %w", err)
	}
	playerID, err := playerRes.LastInsertId()
	if err != nil {
		return Game{}, Player{}, fmt.Errorf("players insert LastInsertId: %w", err)
	}

	game, err := scanGameByID(ctx, tx, "CreateGameAt.readGame", gameID)
	if err != nil {
		return Game{}, Player{}, fmt.Errorf("reading back inserted game: %w", err)
	}
	player, err := scanPlayerByID(ctx, tx, "CreateGameAt.readPlayer", playerID)
	if err != nil {
		return Game{}, Player{}, fmt.Errorf("reading back inserted player: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Game{}, Player{}, fmt.Errorf("commit transaction: %w", err)
	}

	return game, player, nil
}

// GetGame looks up a game by room code. Returns ErrNotFound (checkable via
// errors.Is) if no game has that room code.
func (s *Store) GetGame(ctx context.Context, roomCode string) (Game, error) {
	g, err := scanGameRow(s.queryRow(ctx, "GetGame", `SELECT `+gameColumns+` FROM games WHERE room_code = ?`, roomCode))
	if errors.Is(err, sql.ErrNoRows) {
		return Game{}, ErrNotFound
	}
	if err != nil {
		return Game{}, fmt.Errorf("scanning games row (room_code=%q): %w", roomCode, err)
	}
	return g, nil
}

// GameByID is GetGame by the game's id.
func (s *Store) GameByID(ctx context.Context, id int64) (Game, error) {
	g, err := scanGameByID(ctx, s, "GameByID", id)
	if errors.Is(err, sql.ErrNoRows) {
		return Game{}, ErrNotFound
	}
	if err != nil {
		return Game{}, fmt.Errorf("scanning games row (id=%d): %w", id, err)
	}
	return g, nil
}

// SetInitialPosition records that a game began from a custom position: the
// position document and the seat that moves first from it. It does not
// touch board_state; callers create the game with the same document.
func (s *Store) SetInitialPosition(ctx context.Context, gameID int64, doc string, impulseSeat int) error {
	res, err := s.exec(ctx, "SetInitialPosition", `UPDATE games SET initial_state = ?, initial_impulse_seat = ? WHERE id = ?`, doc, impulseSeat, gameID)
	if err != nil {
		return fmt.Errorf("setting initial position for game_id=%d: %w", gameID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetSeed records what a game was dealt from, and whether the player chose
// where it starts (ADR 0136).
func (s *Store) SetSeed(ctx context.Context, gameID int64, seed string, chosen bool) error {
	res, err := s.exec(ctx, "SetSeed", `UPDATE games SET seed = ?, start_chosen = ? WHERE id = ?`, seed, boolToInt(chosen), gameID)
	if err != nil {
		return fmt.Errorf("setting the seed of game_id=%d: %w", gameID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetDrawOffer records (or, with nil, clears) a draw offer on a game.
func (s *Store) SetDrawOffer(ctx context.Context, gameID int64, seat *int) error {
	var v sql.NullInt64
	if seat != nil {
		v = sql.NullInt64{Int64: int64(*seat), Valid: true}
	}
	res, err := s.exec(ctx, "SetDrawOffer", `UPDATE games SET draw_offer_seat = ? WHERE id = ?`, v, gameID)
	if err != nil {
		return fmt.Errorf("setting draw_offer_seat for game_id=%d: %w", gameID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetRealTime stores a game's real-time settings. It is set once, at creation.
func (s *Store) SetRealTime(ctx context.Context, gameID int64, settings string) error {
	if _, err := s.exec(ctx, "SetRealTime", `UPDATE games SET real_time = ? WHERE id = ?`, settings, gameID); err != nil {
		return fmt.Errorf("setting real_time for game_id=%d: %w", gameID, err)
	}
	return nil
}

// RealTimeGames lists the active games played in real time.
func (s *Store) RealTimeGames(ctx context.Context) ([]Game, error) {
	rows, err := s.query(ctx, "RealTimeGames", `SELECT `+gameColumns+` FROM games WHERE status = 'active' AND real_time != ''`)
	if err != nil {
		return nil, fmt.Errorf("listing real-time games: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Game
	for rows.Next() {
		g, err := scanGameRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning real-time game: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// SetGameClock stores a game's clock (JSON; empty for no clock). It is set
// when the game is created and then only by RecordMove, which charges the
// mover in the same transaction as their move.
func (s *Store) SetGameClock(ctx context.Context, gameID int64, clock string) error {
	res, err := s.exec(ctx, "SetGameClock", `UPDATE games SET clock = ? WHERE id = ?`, clock, gameID)
	if err != nil {
		return fmt.Errorf("setting clock for game_id=%d: %w", gameID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetMoveTimeLimit sets a game's per-move time allowance in seconds (0
// removes it). Returns ErrNotFound if gameID doesn't exist.
func (s *Store) SetMoveTimeLimit(ctx context.Context, gameID int64, seconds int) error {
	res, err := s.exec(ctx, "SetMoveTimeLimit", `UPDATE games SET move_time_limit = ? WHERE id = ?`, seconds, gameID)
	if err != nil {
		return fmt.Errorf("setting move_time_limit for game_id=%d: %w", gameID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// rowQuerier is the subset of *Store and *Tx that scanGameByID and friends
// use, so they run inside a transaction or outside one. Both measure the
// statement, which is why these helpers take its name from their caller
// rather than inventing one: the name says which operation the read belongs
// to, and the same read belongs to several.
type rowQuerier interface {
	queryRow(ctx context.Context, name, query string, args ...any) *Row
}

// swapSeats exchanges the occupants of seats 1 and 2 of gameID: the players
// (names, bots and owning principals) trade rows — a seat keeps its color — and the per-seat
// choices that are a person's (Auto-Play Timeout, reaction asks) move with
// them. It is the store half of the pie rule (ADR 0056): a swap changes who
// sits where and nothing on the board. Call it inside the transaction that
// records the move.
func swapSeats(ctx context.Context, tx *Tx, gameID int64) error {
	var ids [3]int64
	var names, bots, owners [3]string
	for seat := 1; seat <= 2; seat++ {
		row := tx.queryRow(ctx, "swapSeats.readPlayer",
			`SELECT id, name, bot, principal_id FROM players WHERE game_id = ? AND seat = ?`, gameID, seat)
		if err := row.Scan(&ids[seat], &names[seat], &bots[seat], &owners[seat]); err != nil {
			return fmt.Errorf("reading seat %d: %w", seat, err)
		}
	}
	// A name is unique per game, so one side is parked under a name nobody
	// can have while the other crosses over.
	if _, err := tx.exec(ctx, "swapSeats.park", `UPDATE players SET name = char(31) || name, bot = '' WHERE id = ?`, ids[1]); err != nil {
		return err
	}
	if _, err := tx.exec(ctx, "swapSeats.oneAcross", `UPDATE players SET name = ?, bot = ?, principal_id = ? WHERE id = ?`, names[1], bots[1], owners[1], ids[2]); err != nil {
		return err
	}
	if _, err := tx.exec(ctx, "swapSeats.twoAcross", `UPDATE players SET name = ?, bot = ?, principal_id = ? WHERE id = ?`, names[2], bots[2], owners[2], ids[1]); err != nil {
		return err
	}
	for _, table := range []string{"autoplay_prefs", "reaction_prefs"} {
		if _, err := tx.exec(ctx, "swapSeats.parkPrefs", `UPDATE `+table+` SET seat = -1 WHERE game_id = ? AND seat = 1`, gameID); err != nil {
			return err
		}
		if _, err := tx.exec(ctx, "swapSeats.twoToOne", `UPDATE `+table+` SET seat = 1 WHERE game_id = ? AND seat = 2`, gameID); err != nil {
			return err
		}
		if _, err := tx.exec(ctx, "swapSeats.parkedToTwo", `UPDATE `+table+` SET seat = 2 WHERE game_id = ? AND seat = -1`, gameID); err != nil {
			return err
		}
	}
	return nil
}

func scanGameByID(ctx context.Context, q rowQuerier, name string, id int64) (Game, error) {
	return scanGameRow(q.queryRow(ctx, name, `SELECT `+gameColumns+` FROM games WHERE id = ?`, id))
}

func scanPlayerByID(ctx context.Context, q rowQuerier, name string, id int64) (Player, error) {
	var p Player

	row := q.queryRow(ctx, name,
		`SELECT id, game_id, seat, name, color, bot, joined_at, last_seen_at, principal_id
		 FROM players WHERE id = ?`,
		id,
	)
	if err := row.Scan(&p.ID, &p.GameID, &p.Seat, &p.Name, &p.Color, &p.Bot, &p.JoinedAt, &p.LastSeenAt, &p.PrincipalID); err != nil {
		return Player{}, err
	}

	return p, nil
}

// ListPlayers returns every players row for gameID, in seat order.
func (s *Store) ListPlayers(ctx context.Context, gameID int64) ([]Player, error) {
	rows, err := s.query(ctx, "ListPlayers",
		`SELECT id, game_id, seat, name, color, bot, joined_at, last_seen_at, principal_id
		 FROM players WHERE game_id = ? ORDER BY seat`,
		gameID,
	)
	if err != nil {
		return nil, fmt.Errorf("querying players row (game_id=%d): %w", gameID, err)
	}
	defer func() { _ = rows.Close() }()

	var players []Player
	for rows.Next() {
		var p Player
		if err := rows.Scan(&p.ID, &p.GameID, &p.Seat, &p.Name, &p.Color, &p.Bot, &p.JoinedAt, &p.LastSeenAt, &p.PrincipalID); err != nil {
			return nil, fmt.Errorf("scanning players row (game_id=%d): %w", gameID, err)
		}
		players = append(players, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating players rows (game_id=%d): %w", gameID, err)
	}

	return players, nil
}

// AddPlayer inserts one players row (gameID, seat, name, color) and updates
// the game's status (and, only when newImpulseSeat is non-nil, its impulse_seat
// too) in one transaction — both happen or neither does. Used when a new
// (non-reconnecting) player joins; newStatus is whatever the caller
// (Manager) has already decided the game's status should become (e.g.
// "active" once the last seat fills, or unchanged otherwise). newImpulseSeat is
// non-nil only when this join is the one that activates the game, in which
// case it's the first seat in the game definition's turn order; when nil,
// impulse_seat is left untouched. Returns the freshly-inserted Player (re-read
// after commit, so DEFAULT-populated columns like timestamps are accurate).
func (s *Store) AddPlayer(ctx context.Context, gameID int64, seat int, name, color, newStatus string, newImpulseSeat *int) (Player, error) {
	return s.AddBotPlayer(ctx, gameID, seat, name, color, "", newStatus, newImpulseSeat)
}

// AddBotPlayer is AddPlayer for a seat that may be played by a built-in bot
// (bot != "" names which one; "" is an ordinary human player).
func (s *Store) AddBotPlayer(ctx context.Context, gameID int64, seat int, name, color, bot, newStatus string, newImpulseSeat *int) (Player, error) {
	tx, err := s.begin(ctx, "AddBotPlayer")
	if err != nil {
		return Player{}, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.exec(ctx, "AddBotPlayer.insertPlayer",
		`INSERT INTO players (game_id, seat, name, color, bot) VALUES (?, ?, ?, ?, ?)`,
		gameID, seat, name, color, bot,
	)
	if err != nil {
		return Player{}, fmt.Errorf("insert players row: %w", err)
	}
	playerID, err := res.LastInsertId()
	if err != nil {
		return Player{}, fmt.Errorf("players insert LastInsertId: %w", err)
	}

	if newImpulseSeat != nil {
		if _, err := tx.exec(ctx, "AddBotPlayer.updateGame",
			`UPDATE games SET status = ?, impulse_seat = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
			newStatus, *newImpulseSeat, gameID,
		); err != nil {
			return Player{}, fmt.Errorf("updating games row for game_id=%d: %w", gameID, err)
		}
	} else {
		if _, err := tx.exec(ctx, "AddBotPlayer.updateGame",
			`UPDATE games SET status = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
			newStatus, gameID,
		); err != nil {
			return Player{}, fmt.Errorf("updating games row for game_id=%d: %w", gameID, err)
		}
	}

	player, err := scanPlayerByID(ctx, tx, "AddBotPlayer.readPlayer", playerID)
	if err != nil {
		return Player{}, fmt.Errorf("reading back inserted player: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Player{}, fmt.Errorf("commit transaction: %w", err)
	}

	return player, nil
}

// nullInt64ToIntPtr converts a nullable SQL integer column into *int, per
// the Game struct's documented NULL-as-nil convention.
func nullInt64ToIntPtr(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

// DeleteInactiveGames removes every game whose last activity is before
// cutoff, with its players and moves (ON DELETE CASCADE), and returns how
// many games went. A finished game stays until it has been read for its
// players' statistics, which outlive it (ADR 0188).
func (s *Store) DeleteInactiveGames(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := s.exec(ctx, "DeleteInactiveGames", `DELETE FROM games WHERE updated_at < ?
		AND tournament_id NOT IN (SELECT id FROM tournaments WHERE status = 'running')
		AND NOT (status = 'finished' AND summary_status = '')`, cutoff.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return 0, fmt.Errorf("deleting inactive games: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// SetTutorial marks a game as the room of a tutorial, "family/id": it is
// left out of every list of games.
func (s *Store) SetTutorial(ctx context.Context, gameID int64, ref string) error {
	res, err := s.exec(ctx, "SetTutorial", `UPDATE games SET tutorial = ? WHERE id = ?`, ref, gameID)
	if err != nil {
		return fmt.Errorf("marking game_id=%d as a tutorial: %w", gameID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// EndReasonRetired is the end reason of a game whose kind was retired while
// it was still being played.
const EndReasonRetired = "retired"

// EndRetiredGames ends every unfinished game (waiting, in a lobby or in play)
// of the given game ids, and of games derived from them (id~suffix), with no
// winner and EndReasonRetired, and returns how many it ended. The time of the
// last activity is left as it was.
func (s *Store) EndRetiredGames(ctx context.Context, ids []string) (int64, error) {
	var total int64
	for _, id := range ids {
		res, err := s.exec(ctx, "EndRetiredGames",
			`UPDATE games SET status = 'finished', impulse_seat = NULL, winner_seat = NULL, end_reason = ?, end_detail = '',
				draw_offer_seat = NULL
			 WHERE status IN ('waiting', 'active') AND (game_def_id = ? OR substr(game_def_id, 1, ?) = ?)`,
			EndReasonRetired, id, len(id)+1, id+"~")
		if err != nil {
			return total, fmt.Errorf("ending the games of retired %q: %w", id, err)
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}

// SetPlayerBot marks the player at seat in gameID as played by the named
// built-in bot (used for bot-versus-bot rooms).
func (s *Store) SetPlayerBot(ctx context.Context, gameID int64, seat int, bot string) error {
	res, err := s.exec(ctx, "SetPlayerBot", `UPDATE players SET bot = ? WHERE game_id = ? AND seat = ?`, bot, gameID, seat)
	if err != nil {
		return fmt.Errorf("setting bot for game_id=%d seat=%d: %w", gameID, seat, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UnfinishedGame is one game that has not ended, for the list of games
// anybody can look in on. It carries what such a list shows without reading
// each game's position: who is seated, and when it last moved on.
type UnfinishedGame struct {
	GameID      int64
	RoomCode    string
	GameDefID   string
	Status      string
	Lobby       bool
	ImpulseSeat *int
	// MoveSeq is the moves played: the game's ply (ADR 0114).
	MoveSeq int
	// Seated is how many of the game's seats hold a player or a bot.
	Seated    int
	UpdatedAt string
	Rated     bool
}

// ListUnfinishedGames returns the games that are still going — waiting for
// players, in a lobby, or being played — newest change first, at most limit of
// them.
func (s *Store) ListUnfinishedGames(ctx context.Context, limit int) ([]UnfinishedGame, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.query(ctx, "ListUnfinishedGames",
		`SELECT g.id, g.room_code, g.game_def_id, g.status, g.lobby, g.rated, g.impulse_seat, g.ply, g.updated_at,
		        (SELECT COUNT(*) FROM players p WHERE p.game_id = g.id)
		 FROM games g WHERE g.status != 'finished' AND g.tutorial = ''
		 ORDER BY g.updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("listing unfinished games: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []UnfinishedGame
	for rows.Next() {
		var g UnfinishedGame
		var lobby, rated int
		var impulseSeat sql.NullInt64
		if err := rows.Scan(&g.GameID, &g.RoomCode, &g.GameDefID, &g.Status, &lobby, &rated, &impulseSeat, &g.MoveSeq, &g.UpdatedAt, &g.Seated); err != nil {
			return nil, fmt.Errorf("scanning unfinished game: %w", err)
		}
		g.Lobby = lobby != 0
		g.Rated = rated != 0
		g.ImpulseSeat = nullInt64ToIntPtr(impulseSeat)
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing unfinished games: %w", err)
	}
	return out, nil
}

// Competitive says the game's result must stand: it is rated, or part of a
// tournament, so nothing may take a move back or play for a player.
func (g Game) Competitive() bool { return g.Rated || g.TournamentID != 0 }

// sharedResult is the shared_result column for a game with no winner:
// "lost" when every seat lost, "drew:1,3" when those seats shared a draw.
func sharedResult(drawn []int, allLost bool) string {
	if allLost {
		return "lost"
	}
	if len(drawn) == 0 {
		return ""
	}
	parts := make([]string, len(drawn))
	for i, s := range drawn {
		parts[i] = strconv.Itoa(s)
	}
	return "drew:" + strings.Join(parts, ",")
}

// DrawnSeats lists, for a finished game with no winner, the seats that shared
// a draw while the others lost; nil when every seat drew or lost.
func (g Game) DrawnSeats() []int {
	list, ok := strings.CutPrefix(g.SharedResult, "drew:")
	if !ok {
		return nil
	}
	var drawn []int
	for _, f := range strings.Split(list, ",") {
		if n, err := strconv.Atoi(f); err == nil {
			drawn = append(drawn, n)
		}
	}
	return drawn
}

// AllLost says a finished game with no winner was lost by every seat.
func (g Game) AllLost() bool { return g.SharedResult == "lost" }
