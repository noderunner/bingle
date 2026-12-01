package session

import (
	"context"
	"log/slog"
	"time"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/logging"
	"github.com/noderunner/bingle/internal/store"
)

// The move funnel's log. Every move, whoever made it and in any game, goes
// through applyAndRecordAs, so it is logged there once and no game's code logs
// (ADR 0025; docs/history/observability-plan.md, 6a). What a line may carry is
// ADR 0063's: a reference to the room, not its code, no player name, and the
// public position unless BINGLE_DEBUG_SECRETS says otherwise, because a
// position carries committed dice, hidden hands and RNG state.

type moveLine struct {
	seq       int
	notation  string
	dur       time.Duration
	locked    bool
	ended     bool
	endReason string
	// state is the position after the move, logged only when a debug room or
	// BINGLE_DEBUG_SECRETS asks for it.
	state *state.BoardState
	err   error
}

// logMove writes the one line per move: at debug, so an ordinary server says
// nothing per move, but at info for a refused move, worth seeing without the
// firehose, and for the room BINGLE_DEBUG_ROOM names.
func (m *Manager) logMove(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, player store.Player, mv state.Selection, line moveLine) {
	family := gameFamily(compiled)
	watched := m.watchedRoom(game.RoomCode)
	if !watched && !m.debugGame(family) {
		return
	}

	level := slog.LevelDebug
	msg := "move applied"
	if line.err != nil {
		level = slog.LevelInfo
		msg = "move refused by the rules"
	} else if watched {
		level = slog.LevelInfo
	}

	lg := m.logger()
	if !watched && !lg.Enabled(ctx, level) {
		// Skip the formatting: with debug off a move must cost no more than this.
		return
	}

	attrs := []slog.Attr{
		slog.String("game", family),
		logging.Room(game.RoomCode),
		slog.Int("seq", line.seq),
		slog.Int("seat", player.Seat),
		slog.String("move", line.notation),
		slog.Duration("dur", line.dur),
	}
	if line.notation == "" {
		// A refused move has no canonical notation, so say what was offered
		// in the structured form instead.
		attrs[4] = slog.String("move", mv.Action+" "+string(mv.From)+">"+string(mv.To))
	}
	if mv.Action != "" {
		attrs = append(attrs, slog.String("action", mv.Action))
	}
	if line.locked {
		attrs = append(attrs, slog.Bool("locked", true))
	}
	if line.ended {
		attrs = append(attrs, slog.Bool("ended", true), slog.String("end_reason", line.endReason))
	}
	if line.err != nil {
		attrs = append(attrs, slog.String("err", line.err.Error()))
	}
	if pos := m.positionFor(compiled, line.state, watched); pos != "" {
		attrs = append(attrs, slog.String("position", pos))
	}
	lg.LogAttrs(ctx, level, msg, attrs...)
}

// positionFor returns "" when the position is not wanted. It renders the public
// view (ADR 0063; the plan's section 6g): a position carries secrets and RNG
// state, and the full one is for development only, behind BINGLE_DEBUG_SECRETS.
func (m *Manager) positionFor(compiled *catalog.CompiledGame, st *state.BoardState, watched bool) string {
	if st == nil || (!watched && !m.debug.Secrets) {
		return ""
	}
	if m.debug.Secrets {
		return state.RenderText(compiled, st)
	}
	return state.RenderText(compiled, state.Public(compiled, st, 0))
}
