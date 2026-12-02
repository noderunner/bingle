# 0181. A game says how the bots search it

Status: accepted (2026-12-01), for issue #479.

## Context

Every game was searched with the same numbers: minimax six plies deep with the connection term of
its heuristic on, MCTS playouts of 120 plies with an exploration constant of 1.4. They suit some
games and not others. A playout of 120 plies does not finish a game of Go; a game with few
selections a turn can afford more depth. Since #477 a batch can try other numbers for a player, but
when it finds better ones for a game there was nowhere to keep them.

## Decision

The plan agreed on the issue:

- **A `bots:` block in the definition**, with the four names a batch player uses for what is a fit
  and not a cost: `minimax_depth`, `minimax_no_connectivity`, `mcts_playout_plies` and
  `mcts_exploration` (`dsl.BotsDef`). A line of a winning spec can be copied into it. A variant
  changes it by merge patch (Go 9×9 and 19×19 want different playouts), a derived game inherits it,
  and a pack's `game.yaml` carries it with no change to the ABI. An optional interface on a ruleset,
  beside `state.Heuristic` and `state.BotGuide`, would have left out every game that is a definition
  alone, needed a switch on the variant in Go, and needed a field in the ABI for packs.
- **What a search costs is not the game's.** `mcts_iterations`, `minimax_nodes` and time stay the
  server's and a batch's: the loader decodes strictly, so naming one in the block is refused with the
  usual unknown-field error.
- **It is checked once, when the game loads**: depth 1 to 64, playouts 1 to 1,000 plies, exploration
  above 0 and up to 100. These are a batch's default ceilings, and a test holds the two together. A
  pack outside them is left out like any bad definition. An operator's ceilings
  (`BINGLE_BATCH_MAX_*`) bound what a spec asks for, not the game's own setting, any more than they
  bounded 6, 120 and 1.4 before. Where a search is bounded by time or positions (rooms, hints) a
  game's setting costs no more CPU; where MCTS is bounded by iterations (batches, `match_bots`,
  environments) a longer playout costs more, and the bound of 1,000 caps that.
- **Every built-in bot reads it from the game at each search**, and keeps its own options as it was
  built, zeros and all. Each setting is the bot's own where it has one (a batch player's, a
  `match_bots` bot's), else the game's, else the built-in default. The connection term stays a
  bool: off when either the bot or the game turns it off, so a game that ships it off cannot be
  compared with it on in a batch. Because the shared bots of the registry are never changed, one bot
  serves every game with that game's settings, safely across goroutines, and no call site changed: a
  room's bot seat, a hint, a bot match, a batch and so the bot ladder, `match_bots`, a training
  environment's opponent, `scripts/tune` and `scripts/genpuzzles` all go through `Choose` or
  `Evaluate` with the game. A pack's search gets the settings in `state.SearchRequest`, as it got
  the defaults; it has no connection term, so `minimax_no_connectivity` does nothing there.
- **A batch records the game's settings once.** A report's rows stay named by what the spec set, so
  a player that sets nothing is `minimax` or `mcts`, now meaning the game's settings, and a report
  made before reads as it did. The spec records the game's block when the batch is queued
  (`game_bots`, set by the server whatever a request sends) and the report repeats it, so a report
  still says what its games were played with after the game changes its settings. That is an
  addition to the API (1.44.0).
- **A game that ships a setting raises its minor version**, as Chess did for its weights (ADR 0179):
  its rules are the same, but its bots play differently and a seeded batch no longer replays. A
  prototype's version stays as it is (`docs/dsl.md`). The engine's version goes up a minor for the
  mechanism.

**Whether it is the definition's business at all.** [ADR 0124](0124-the-server-says-what-things-are-clients-decide-how-they-look.md)
keeps out of the definition what one *client* draws, because each client decides its own look. This
is how the *server* plays the game: no client reads it, and it says nothing of how anything looks. It
belongs with `params`, numbers a ruleset reads, and `badges`, which are also the server's facts about
the game. So a game may say how the server's bots search it, never what that costs, and never how a
client shows it.

## Measurement

Meridians was the first game to try, playout length first: it has a heuristic to score a playout
that is cut off (#483), its random games run about 100 to 125 plies, and #484 found MCTS choosing
on very few playouts per candidate.

MCTS against MCTS, the seats alternating, seeded, every game played to its end (none reached the
1,200-ply limit). The score is the shorter playout's, with a 95% interval:

| Playouts | Iterations a move | Games | Score | z |
|---|---|---|---|---|
| 30 against 120 plies | 200 each (equal iterations) | 200 | 106–94, 0.530 ± 0.069 | +0.85 |
| 30 against 120 plies | 620 against 200 (equal time) | 100 | 72–28, 0.720 ± 0.088 | +4.40 |

Playouts a second, MCTS on one core of a shared machine, over nine positions 10 to 70 plies into
random games: 594 at 30 plies, 275 at 60, 190 at 120. Equal time is iterations in that proportion,
so that it replays for a seed. At equal iterations a playout of 30 plies, scored by the game's
heuristic where it stops, is as good as one of 120; at a third of the cost
it wins clearly in the time a room gives a bot. Rooms and hints are bounded by time, so they gain;
batches, `match_bots` and training opponents are bounded by iterations, so they play as well as
before for a third of the CPU.

The plan's 400 games at equal iterations with 60 plies as well would have taken about four and a
half hours on the shared machine. The run was cut to 200 games for 30 against 120, and the equal-time
row, which decides the matter, was stopped at its first 100 games (all games 0 to 99, so no game was
chosen by when it ended) once it stood far beyond z = 2. Neither 60 plies nor a larger sample was
played: 60 would place the best length between 30 and 120 more finely, and 400 games would narrow
the equal-iteration interval to about ±0.05, which could show a small edge either way.

Then the exploration constant at 30 plies, 200 iterations a move each, 100 games a row, the score
the other constant's against 1.4: 0.7 scored 47–53 (0.470 ± 0.098, z −0.60) and 1.0 scored 55–45
(0.550 ± 0.098, z +1.00). Neither wins at z ≥ 2, so Meridians keeps 1.4 and ships
`bots: {mcts_playout_plies: 30}` alone, as version 0.2.0. A larger sample might show 1.0 a little
better; 400 games a row would tell an edge of about 0.05.

## Consequences

- A game that sets nothing plays exactly as before.
- A game's version moves when its settings do, so a seeded batch of one version replays.
- `scripts/tune` (#481) may search these settings later; what it finds ships here.
- A report of a batch queued before this has no `game_bots`: its games were played with the
  defaults.
