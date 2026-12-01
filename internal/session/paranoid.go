package session

import (
	"context"
	"log/slog"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/logging"
	"github.com/noderunner/bingle/internal/repro"
	"github.com/noderunner/bingle/internal/store"
)

// Paranoid mode (BINGLE_PARANOID=1) checks the engine against itself after every
// move, to catch what a player would otherwise find. It is for development and
// CI, never production: it runs Legal again on every move. Each failure is one
// ERROR line and, with BINGLE_DEBUG_DIR set, a repro bundle, which
// `go run ./scripts/replay <bundle>` reproduces in process.

// checkParanoid runs the assertions after a move has been applied and
// recorded. before is the position the move was applied to.
// seq is the sequence number the move was recorded as, so the path a bundle
// records stops short of it.
func (m *Manager) checkParanoid(ctx context.Context, compiled *catalog.CompiledGame, game store.Game, before *state.BoardState, seat int, result *state.MoveResult, seq int) {
	lg := m.logger()
	// fail reports one failed check, and writes the bundle that reproduces it.
	// kind says which impossible thing it was, and pos is the position to
	// hand the replay — the one before the move for a check about the move,
	// the one after it for a check about the result.
	fail := func(what string, kind repro.Kind, pos *state.BoardState, mv *state.Selection, extra ...slog.Attr) {
		attrs := append([]slog.Attr{
			slog.String("check", what),
			slog.String("game", gameFamily(compiled)),
			logging.Room(game.RoomCode),
			slog.Int("seat", seat),
			slog.String("move", result.Notation),
		}, extra...)
		lg.LogAttrs(ctx, slog.LevelError, "paranoid mode found an inconsistency", attrs...)

		if !m.repro.On() {
			return
		}
		b := repro.Of(kind, compiled, game.GameDefID, pos, seat, mv, nil)
		b.Note = "paranoid mode: " + what
		m.addHistory(ctx, &b, game, seq)
		m.repro.Write(b)
	}

	// 1. Apply accepted a move Legal did not list. This is the one that makes
	//    a game unplayable in a way nobody can reproduce.
	listed := false
	want := result.Move.Key()
	for _, mv := range state.LegalSelections(compiled, before, seat) {
		if mv.Key() == want {
			listed = true
			break
		}
	}
	if !listed {
		fail("the applied move was not in Legal's list", repro.LegalDidNotListAnAppliedMove, before, &result.Move)
	}

	// 2. The position after the move still validates.
	if err := state.Validate(compiled, result.NewState); err != nil {
		fail("the position does not validate after the move", repro.ValidateFailed, before, &result.Move,
			slog.String("err", err.Error()))
	}

	// 3. The notation survives Format -> Parse -> Format, or a replay of this
	//    game will not reproduce it.
	if result.Notation != "" {
		parsed, err := state.ParseMove(compiled, result.Notation)
		switch {
		case err != nil:
			fail("the notation does not parse back", repro.NotationDidNotRoundTrip, before, &result.Move,
				slog.String("notation", result.Notation), slog.String("err", err.Error()))
		default:
			if again := state.FormatMove(compiled, parsed); again != result.Notation {
				fail("the notation does not round-trip", repro.NotationDidNotRoundTrip, before, &result.Move,
					slog.String("notation", result.Notation), slog.String("again", again))
			}
		}
	}

	// 4. The public view really is public. A ruleset that forgets to redact
	//    hands everyone the committed dice, the hidden hand or the RNG state,
	//    and nothing else in the server would notice.
	pub := state.Public(compiled, result.NewState, 0)
	if pub == result.NewState && state.Guarded(compiled) && hasSecrets(compiled, result.NewState) {
		fail("the ruleset returned the full position as its public view", repro.PublicViewLeaked, result.NewState, nil)
	}
}

// hasSecrets reports whether the position has anything a ruleset ought to be
// redacting. It is deliberately conservative: it asks the ruleset itself, and
// says yes only when seat 1's view differs from the public one, which means
// the ruleset redacts something.
func hasSecrets(compiled *catalog.CompiledGame, st *state.BoardState) bool {
	public, err := state.Public(compiled, st, 0).MarshalJSON()
	if err != nil {
		return false
	}
	seat, err := state.Public(compiled, st, 1).MarshalJSON()
	if err != nil {
		return false
	}
	return string(public) != string(seat)
}
