# 0179. A game weighs its selections for MCTS

Status: accepted (2026-12-01), for issue #482.

## Context

MCTS knew two things about a game's selections: which are legal and, where the game has a guide
(`state.BotGuide`), which of them are worth considering. Among those left it had no preference: a
playout drew uniformly, and a new node's selections were tried in a random order and then weighed by
UCT alone. A guide can only leave a selection out. Nothing let a game say "a capture is three
times as likely as a quiet move", which is the cheapest way to make a playout mean more.

## Decision

The plan agreed on the issue:

- **A game may weigh its selections**: `state.Weigher`, an optional interface on a ruleset beside
  `BotGuide` and `Heuristic`, gives a weight above 0 to each selection of a list, in one call for
  the whole list. One call lets the game read the position once, and a playout draws with one random
  number over the running sum. It is called on the list the guide leaves, so the guide still cuts and
  the weights only prefer. `Weigh` is pure, as `Legal` is, and draws come from the search's own seed,
  so a seeded batch replays. A list that is not one finite weight above 0 for each selection counts
  as no preference, so a faulty game plays as it would without weights rather than failing.
- **The guide's order is not a preference.** `GuideMoves` may return its moves best first, but most
  guides return them in the order `Legal` gave, and an order says nothing to a playout.
- **Playouts draw by weight.**
- **The tree tries the heaviest selection first and leans towards it by progressive bias**: a child's
  UCT value gains `bias × w / (visits + 1)`, w its weight over its heaviest sibling's, so the game's
  opinion counts while a selection has few visits and fades as the search learns its own. The bias is
  1 (`MCTSOptions.Bias`). Progressive bias was chosen before PUCT, because PUCT needs a value for a
  child not yet played and lets a node revisit before it has tried every selection, which would change
  the search for every game.
- **A game without weights is searched as before, choice for choice**: the code draws the same random
  numbers where there are no weights. Tests hold seeded games of six games, and a pack's answers, to
  what they were before.
- **A pack's search does the same** through `guest.Weigher` on its `Rules`, or `guest.StateWeigher` on
  its `State`. A State is asked for the weights of a list it is given, not of its whole `Legal`,
  because the search weighs the root's tactically safe selections, which are fewer. Nothing crosses
  the boundary, and the ABI does not change.
- **Chess weighs captures and promotions** as the proof: a capture by the piece taken over the piece
  taking it (most valuable victim, least valuable attacker), a pawn's move to queen highly, any other
  move 1. Antichess, Atomic and The Final Harvest have no weights.
- **Not here.** Minimax does not order its inner nodes by the weights: #478 orders them by what the
  search found, which is better evidence than the game's opinion, and changes the same lines. The
  weights could break ties where the search knows nothing yet, once #478 is in. Chess's weights are
  named constants that #481 can open as knobs once it settles how a seat's numbers reach pure code.

## Measurement

Chess, MCTS with its weights against MCTS without, 400 seeded games a row with the seats
alternating, 100 iterations or 100 ms a move, playouts of 40 plies scored by the heuristic where they
stop, and a game still going at 300 plies won by a lead of three pawns and drawn otherwise
(`tests/bots/weights_report_test.go`). The score is the weighted side's, draws a half, with a 95%
interval:

| Weights in | Equal iterations | Equal time |
|---|---|---|
| the playouts only | 39–71–290, 0.460 ± 0.025 | 106–122–172, 0.480 ± 0.037 |
| the tree only | 328–0–72, 0.910 ± 0.019 | 311–2–87, 0.886 ± 0.021 |
| both | 325–0–75, 0.906 ± 0.019 | 304–2–94, 0.877 ± 0.022 |

Weights cost little: a weighted playout was as fast as an unweighted one, or faster, since its games
lose pieces sooner. The whole gain is in the tree. Weighted playouts alone are a little worse at
equal iterations and no different at equal time: playouts that trade pieces eagerly, a queen taking a
defended pawn among them, say no more about a position than random ones. Gentler playout weights
for Chess (captures that win material only) are left for a tuning to find (#481).

## Consequences

- A game with a `Weigher` plays differently under MCTS, so a seeded batch of it does not replay one
  played before. Chess's definition version goes up for that.
- `MCTSOptions.Unweighed` leaves the weights out of the playouts, the tree or both, for a comparison;
  `BINGLE_WEIGHTS=1 go test ./tests/bots -run WeightsReport -v` runs one.
