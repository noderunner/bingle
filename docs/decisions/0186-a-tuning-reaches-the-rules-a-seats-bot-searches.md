# 0186. A tuning reaches the rules a seat's bot searches

Status: accepted (2026-12-04), for issue #481. It extends [ADR 0126](0126-a-game-describes-its-own-practice.md).

## Context

`scripts/tune` searches a study's knobs for numbers that win more (ADR 0126). Its knobs were a guide's
alone, and a batch gave a seat's tuning only to the guide at the root: the list of moves the bot
chooses from. A game's heuristic, which minimax scores a leaf by and MCTS a playout that is cut off,
and its weights (ADR 0179) are its ruleset's numbers, which no tuning reached. Inside a search,
minimax and MCTS call the shipped guide. So only the tactical bot played a tuning straight, and no
public game had a study with knobs to show how it is done.

The rules take the game, the position and the seat, and `Legal` and `Apply` stay pure. A tuning could
have reached them in the position (a field every `Apply` clones, which anything storing, sending or
redacting a position must leave out, and which belongs to both seats while the numbers belong to the
one searching), in a variant whose `params` hold the numbers (a compile and a game id per tuning, and
still a game per seat to put two tunings at one table), or through a second method beside
`Heuristic`, `GuideMoves` and `Weigh` that takes the tuning (threaded through every call site of
minimax, MCTS and the tactical filter, at a map lookup per knob per call).

## Decision

The plan agreed on the issue, all seven of its questions as recommended:

- **A study may be a `batch.Tuner`**: `Tuned(game, t)` is a shallow copy of the game whose `Rules` is
  a ruleset of its own, valuing positions and moves by `t` and the shipped numbers for the knobs `t`
  leaves out. A batch makes it once a game for each seat with a tuning and hands it to that seat's
  bot, for the guide at the root and the whole search: heuristic, guide and weights, at every node,
  the opponent's turns included, since one search has one evaluation. Moves are applied with the
  catalog's game, and a seat without a tuning searches the catalog's game. A study that is not a
  Tuner keeps the old path (`Study.Guide`, at the root only), so the private overlay needs no change.
  Nothing changes in `internal/bots` or in `state`'s interfaces, and the numbers are fixed for the
  life of the value, so the rules stay pure and a seed replays. The heuristic reads a field where it
  read a table: its benchmark is the same before and after.
- **A study's knobs may be a heuristic's and a weight's numbers as well as a guide's**, in one list:
  `tune` does not care which. A `Knob` has a `Step`, the size a search moves it by (a half when it
  has none, as before), and a knob that reaches 0 stays at 0.
- **Chess has knobs and a study with nothing else**: `knight`, `bishop`, `rook`, `queen` (a pawn is
  the unit), `pawn_advance`, and the weights `capture_weight` and `promote_weight`, which only MCTS
  reads. Standard chess and Chess960 take them. Crazyhouse, Antichess, Atomic and Alice keep their
  numbers, The Final Harvest its own heuristic, and a tuning of any of them is refused. Chess's
  numbers ship as its ruleset's Go defaults, edited from `tune`'s result, with no `tuned.json`.
- **`tune` plays a game without picks head to head**: the tuned player against the shipped one, the
  seats rotated, a game nobody won scoring a share of a win (half at a table of two; before, a draw
  counted as a loss; a game with picks keeps its study's verdict, since Cthulhu Wars' shared loss is a loss for everyone, ADR 0133). The final validation is that match alone: the shipped player against itself
  scores an even share, so playing it would double the cost and tell nothing. A mutation is accepted
  when its confirmation is ahead of its parent's by more than the standard error of the difference;
  before, a mutation no better than its parent passed about half the time. The bot's settings while
  tuning and while validating are flags in a batch player's names (`-player minimax_nodes=5000`,
  `-validate-player minimax_nodes=30000`).
- **Fitness and budget.** A game scores 0, a half or 1, so N games have a standard error of at most
  0.5/√N: 0.025 at 400. The search may play a smaller budget than the one shipped (5,000 nodes for
  minimax, where rooms give it 30,000) to find a direction, which is no evidence: weights can fit a
  shallow search. Only the validation at the shipped budget decides what ships. When it does not
  clear z ≥ 2, the mechanism and the knobs ship with today's numbers, and the run is reported.
- **Left out**: a pack's game, which cannot register a study and whose search runs inside its module
  (it would need a way to declare knobs and a field in `guest.BotRequest`), and the search settings of
  ADR 0181, which a batch compares more plainly and the game's `bots:` block ships. Each can be added
  to the same list later.

## Consequences

- Minimax and MCTS can be tuned, not only the tactical bot.
- A seat's tuning never reaches the catalog's game: rooms, hints, the ladder and `match_bots` play the
  shipped numbers.
- A batch may give a Chess or Chess960 seat a `tuning` (the API's field was there; Chess refused it
  for want of a study).
- A game whose shipped numbers change raises its minor version, as for ADR 0181's settings: its rules
  are the same, but its bots play differently and a seeded batch no longer replays.
