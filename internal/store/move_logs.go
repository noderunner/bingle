package store

import (
	"context"
	"fmt"
)

// MoveLog is the event log a position carried after one move (the raw JSON
// array at ext.log of its resulting state; empty for a game without one), and
// what that move alone narrated (the raw JSON array at ext.events; empty for a
// game without them).
type MoveLog struct {
	Seq int
	// Ply is the impulse the move was a selection of (ADR 0114).
	Ply int
	// Seat made the move.
	Seat   int
	Log    string
	Events string
}

// ListMoveLogs returns, for every move of the game, the event log and the
// events of the position after it, in ascending seq order. Only that part of each state is
// read, so a long game does not pull every full snapshot into memory.
func (s *Store) ListMoveLogs(ctx context.Context, gameID int64) ([]MoveLog, error) {
	rows, err := s.query(ctx, "ListMoveLogs",
		`SELECT seq, ply, seat, COALESCE(json_extract(resulting_state, '$.ext.log'), ''), COALESCE(json_extract(resulting_state, '$.ext.events'), '') FROM moves WHERE game_id = ? ORDER BY seq`,
		gameID)
	if err != nil {
		return nil, fmt.Errorf("listing move logs (game_id=%d): %w", gameID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []MoveLog
	for rows.Next() {
		var l MoveLog
		if err := rows.Scan(&l.Seq, &l.Ply, &l.Seat, &l.Log, &l.Events); err != nil {
			return nil, fmt.Errorf("scanning move log (game_id=%d): %w", gameID, err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
