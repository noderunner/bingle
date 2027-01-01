package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// A player's statistics are added up from one small summary of each finished
// game they played (ADR 0188). A game is read once, in the background, and
// marked; its summaries outlive it, so retention waits for the mark.
const (
	// SummaryDone marks a finished game that was read, whoever it counted for.
	SummaryDone = "done"
	// SummaryUnread marks one that nothing could read: its family has no study
	// that reports on players, or the study failed. It is looked at again when
	// the server starts with one (ReopenSummaries).
	SummaryUnread = "unread"
)

// GameSummary is what one account did in one finished game.
type GameSummary struct {
	AccountID int64
	GameID    int64
	Family    string
	GameDefID string
	Seat      int
	Faction   string
	Result    string // "won", "drawn" or "lost"
	EndReason string
	Opponents []SummaryOpponent
	// Summary is the study's own, as JSON.
	Summary json.RawMessage
	EndedAt time.Time
	// RoomCode is the game's room while the game is kept, and is read, never
	// written: "" once retention has deleted it.
	RoomCode string
}

// SummaryOpponent is another seat of the game: the bot that played it, or ""
// for a person, whose name is not kept.
type SummaryOpponent struct {
	Seat int    `json:"seat"`
	Bot  string `json:"bot,omitempty"`
}

// GamesToSummarize lists the finished games not read yet whose id is above
// after, oldest first, at most limit of them.
func (s *Store) GamesToSummarize(ctx context.Context, after int64, limit int) ([]int64, error) {
	rows, err := s.query(ctx, "GamesToSummarize",
		`SELECT id FROM games WHERE status = 'finished' AND summary_status = '' AND id > ? ORDER BY id LIMIT ?`, after, limit)
	if err != nil {
		return nil, fmt.Errorf("listing games to summarize: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning a game to summarize: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// RecordSummaries writes a finished game's summaries, in place of any it had,
// and marks it read, in one transaction. A game deleted meanwhile keeps none.
func (s *Store) RecordSummaries(ctx context.Context, gameID int64, list []GameSummary) error {
	tx, err := s.begin(ctx, "RecordSummaries")
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.exec(ctx, "RecordSummaries.status", `UPDATE games SET summary_status = ? WHERE id = ?`, SummaryDone, gameID)
	if err != nil {
		return fmt.Errorf("marking game_id=%d read: %w", gameID, err)
	}
	if affected(res) == 0 {
		return nil
	}
	if _, err := tx.exec(ctx, "RecordSummaries.clear", `DELETE FROM game_summaries WHERE game_id = ?`, gameID); err != nil {
		return fmt.Errorf("clearing the summaries of game_id=%d: %w", gameID, err)
	}
	for _, g := range list {
		opponents, err := json.Marshal(g.Opponents)
		if err != nil {
			return fmt.Errorf("writing a summary's opponents: %w", err)
		}
		if _, err := tx.exec(ctx, "RecordSummaries.summary",
			`INSERT INTO game_summaries (account_id, game_id, family, game_def_id, seat, faction, result, end_reason, opponents, summary, ended_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			g.AccountID, gameID, g.Family, g.GameDefID, g.Seat, g.Faction, g.Result, g.EndReason, string(opponents), string(g.Summary), stamp(g.EndedAt)); err != nil {
			return fmt.Errorf("writing a summary of game_id=%d: %w", gameID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// SetSummaryUnread marks a finished game as one nothing could read.
func (s *Store) SetSummaryUnread(ctx context.Context, gameID int64) error {
	if _, err := s.exec(ctx, "SetSummaryUnread", `UPDATE games SET summary_status = ? WHERE id = ?`, SummaryUnread, gameID); err != nil {
		return fmt.Errorf("marking game_id=%d unread: %w", gameID, err)
	}
	return nil
}

// UnreadGameDefs lists the game definitions with finished games nothing could
// read.
func (s *Store) UnreadGameDefs(ctx context.Context) ([]string, error) {
	rows, err := s.query(ctx, "UnreadGameDefs", `SELECT DISTINCT game_def_id FROM games WHERE summary_status = ?`, SummaryUnread)
	if err != nil {
		return nil, fmt.Errorf("listing the games nothing could read: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning a game nothing could read: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ReopenSummaries has the games of a definition that nothing could read looked
// at again.
func (s *Store) ReopenSummaries(ctx context.Context, gameDefID string) error {
	if _, err := s.exec(ctx, "ReopenSummaries", `UPDATE games SET summary_status = '' WHERE summary_status = ? AND game_def_id = ?`, SummaryUnread, gameDefID); err != nil {
		return fmt.Errorf("reopening the summaries of %s: %w", gameDefID, err)
	}
	return nil
}

// reopenSummariesOf has the finished games a guest holds a seat in read again:
// they were read while the seat was nobody's, and are an account's from now on.
func reopenSummariesOf(ctx context.Context, tx *Tx, principalID string) error {
	if _, err := tx.exec(ctx, "reopenSummariesOf",
		`UPDATE games SET summary_status = '' WHERE summary_status = ? AND id IN (SELECT game_id FROM players WHERE principal_id = ?)`, SummaryDone, principalID); err != nil {
		return fmt.Errorf("reopening the summaries of a guest's games: %w", err)
	}
	return nil
}

// FamilySummaries is an account's summaries in a family, oldest game first. It
// reads no position: only the summaries, and the room of each game still kept.
func (s *Store) FamilySummaries(ctx context.Context, accountID int64, family string) ([]GameSummary, error) {
	rows, err := s.query(ctx, "FamilySummaries",
		`SELECT s.game_id, s.game_def_id, s.seat, s.faction, s.result, s.end_reason, s.opponents, s.summary, s.ended_at, COALESCE(g.room_code, '')
		 FROM game_summaries s LEFT JOIN games g ON g.id = s.game_id
		 WHERE s.account_id = ? AND s.family = ? ORDER BY s.ended_at, s.game_id`, accountID, family)
	if err != nil {
		return nil, fmt.Errorf("listing the summaries of account_id=%d: %w", accountID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []GameSummary
	for rows.Next() {
		g := GameSummary{AccountID: accountID, Family: family}
		var opponents, summary, at string
		if err := rows.Scan(&g.GameID, &g.GameDefID, &g.Seat, &g.Faction, &g.Result, &g.EndReason, &opponents, &summary, &at, &g.RoomCode); err != nil {
			return nil, fmt.Errorf("scanning a summary: %w", err)
		}
		if err := json.Unmarshal([]byte(opponents), &g.Opponents); err != nil {
			return nil, fmt.Errorf("reading the opponents of game_id=%d: %w", g.GameID, err)
		}
		g.Summary = json.RawMessage(summary)
		if g.EndedAt, err = time.Parse(sqlTime, at); err != nil {
			return nil, fmt.Errorf("reading when game_id=%d ended: %w", g.GameID, err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// SummaryFamily is a family an account has summaries in, and how many.
type SummaryFamily struct {
	Family string
	Games  int
}

// SummaryFamilies lists the families an account has summaries in, the most
// played first.
func (s *Store) SummaryFamilies(ctx context.Context, accountID int64) ([]SummaryFamily, error) {
	rows, err := s.query(ctx, "SummaryFamilies",
		`SELECT family, COUNT(*) AS n FROM game_summaries WHERE account_id = ? GROUP BY family ORDER BY n DESC, family`, accountID)
	if err != nil {
		return nil, fmt.Errorf("listing the families of account_id=%d: %w", accountID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []SummaryFamily
	for rows.Next() {
		var f SummaryFamily
		if err := rows.Scan(&f.Family, &f.Games); err != nil {
			return nil, fmt.Errorf("scanning a family: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// DeleteSummariesOf deletes every summary of an account.
func (s *Store) DeleteSummariesOf(ctx context.Context, accountID int64) error {
	if _, err := s.exec(ctx, "DeleteSummariesOf", `DELETE FROM game_summaries WHERE account_id = ?`, accountID); err != nil {
		return fmt.Errorf("deleting the summaries of account_id=%d: %w", accountID, err)
	}
	return nil
}
