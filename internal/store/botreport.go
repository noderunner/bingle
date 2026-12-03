package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// BotReport is the newest finished bot report of a game (ADR 0184).
type BotReport struct {
	GameDefID string
	// GameVersion and Engine are the versions it was made with.
	GameVersion string
	Engine      string
	FinishedAt  time.Time
	Report      string // JSON
	// Text is the report's numbers for a person to read, as the server that made
	// it wrote them.
	Text string
}

// SaveBotReport keeps r in place of the game's last one.
func (s *Store) SaveBotReport(ctx context.Context, r BotReport) error {
	if _, err := s.exec(ctx, "SaveBotReport",
		`INSERT OR REPLACE INTO bot_reports (game_def_id, game_version, engine, report, text) VALUES (?, ?, ?, ?, ?)`,
		r.GameDefID, r.GameVersion, r.Engine, r.Report, r.Text); err != nil {
		return fmt.Errorf("keeping the bot report of %q: %w", r.GameDefID, err)
	}
	return nil
}

// BotReport is the kept report of a game, nil when it has none.
func (s *Store) BotReport(ctx context.Context, gameDefID string) (*BotReport, error) {
	var r BotReport
	err := s.queryRow(ctx, "BotReport",
		`SELECT game_def_id, game_version, engine, finished_at, report, text FROM bot_reports WHERE game_def_id = ?`, gameDefID).
		Scan(&r.GameDefID, &r.GameVersion, &r.Engine, &r.FinishedAt, &r.Report, &r.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the bot report of %q: %w", gameDefID, err)
	}
	return &r, nil
}

// ListBotReports are the kept reports without what they say, the newest first.
func (s *Store) ListBotReports(ctx context.Context) ([]BotReport, error) {
	rows, err := s.query(ctx, "ListBotReports",
		`SELECT game_def_id, game_version, engine, finished_at FROM bot_reports ORDER BY finished_at DESC, game_def_id`)
	if err != nil {
		return nil, fmt.Errorf("listing bot reports: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BotReport
	for rows.Next() {
		var r BotReport
		if err := rows.Scan(&r.GameDefID, &r.GameVersion, &r.Engine, &r.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
