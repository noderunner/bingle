# 0180. Minimax orders its search by the pass before

Status: accepted (2026-12-01), for issue #478.

## Context

Minimax deepens one ply at a time inside a budget of positions (30,000 a move), so that the
shallow passes can order the deep one. Ours did not use them: the root's moves kept one shuffled
order on every pass, each searched with a full window, inner nodes were walked in the order `Legal`
lists them, and a pass the budget cut short was thrown away. Alpha-beta looks at about the square
root of the tree with a good order and far more with a random one, so the order decided how deep the
budget reached.

## Decision

- **The root is searched best first**, by the scores of the pass before; ties keep the shuffled
  order, so the seed still decides them.
- **The root prunes, and the best four keep exact scores.** A hint shows the best move and three
  alternatives (`Evaluation.Alternatives`), so the first four moves of a pass (the four best of the
  pass before) are searched with a full window, and each move after them with the window (the
  fourth-best exact score so far, +∞). Beta stays infinite, so a move that beats the bound comes back
  with its exact score and needs no second search; one that does not comes back as a bound, is never
  an alternative, and sorts by its bound for the next pass.
- **Inner nodes try first** the move of the last pass's principal variation, while the search is
  still on it, and then the two killer moves of their ply (the last moves that cut the search off
  there, kept across passes). No table of positions yet.
- **A pass cut short counts** when its first move, the best of the pass before, was searched to the
  end. The move played is the best of the moves that pass searched; the others keep the pass
  before's scores only for their order, and are neither compared with it nor shown as alternatives,
  since a score a pass shallower is not comparable (one depth flatters the side that moved last).
  That holds even where everything the cut pass searched is a proven loss: its first move is the
  best of the pass before, and a move not searched as deep has not been shown to escape, so falling
  back to one would trade a known answer for a hope. A first version took the best of the whole
  list, unsearched moves included, and lost most of the gain in Tak (see below).
- **A pack's search does the same** (`internal/engine/wasmrules/guest/search.go`), so a game plays
  alike on either side. The ABI does not change.
- Nothing reads a clock: the same position, seed and budget give the same move.
- **`MinimaxOptions.Unordered` keeps the old search**, for comparisons: the next issue (a table of
  positions) is measured the same way, and the report needs it.

## Measurement

Each game played new against old, the seats alternating, at the default budget and depth cap (30,000
positions, 6 plies), a game still going at 300 plies drawn (`tests/bots/minimax_report_test.go`).
The score is the new search's, draws a half, with a 95% interval; the depth is the mean depth of the
last counted pass a move:

| Game | Games | New–old–drawn | Score | Depth new / old | Positions a move new / old |
|---|---|---|---|---|---|
| Tak 5×5 | 100 | 90–9–1 | 0.905 ± 0.057 | 4.03 / 2.60 | 27,981 / 29,870 |
| Othello | 400 | 215–179–6 | 0.545 ± 0.048 | 5.87 / 5.47 | 12,665 / 18,695 |
| Draughts | 100 | 17–4–79 | 0.565 ± 0.043 | 5.99 / 5.99 | 4,681 / 6,808 |
| Chess | 100 | 91–6–3 | 0.925 ± 0.049 | 4.68 / 3.33 | 28,740 / 29,882 |
| Hex 11×11 | 400 | 257–143–0 | 0.643 ± 0.047 | 4.00 / 2.13 | 28,922 / 29,638 |

Othello and draughts already reach the cap of 6 plies, so there the gain is mostly fewer positions a
move, and the win probably comes from ties now being broken by the shallower pass rather than by the
shuffle. Chess, Tak and Hex reach between 1.4 and 1.9 plies deeper.

The first version, which after a cut pass took the best of the whole list, scored Tak 44–52–4
(0.460 ± 0.096), Chess 75–22–3 (0.765 ± 0.081) and Hex 77–23–0 (0.770 ± 0.082) over 100 games each;
Othello and draughts were within noise of the table. Whenever the deeper pass scored the
pass before's best move lower, which with a count of pieces happens every other depth, that version
played a move the deeper pass had not reached, on its shallower score. Hex did better that way, for a reason not yet looked into, perhaps that its cut pass at depth 4
often reaches only the four best moves of depth 3. The rule the issue asks for is kept, because it
is the sound one in general, and Hex still wins under it.

## Consequences

- The same seed no longer gives the games it gave before, and the bots' ladder ratings (ADR 0160)
  move over the next runs.
- The depth cap of 6 now binds in Othello and draughts: raising it is a separate question.
- `BINGLE_MINIMAX=1 go test ./tests/bots -run MinimaxOrderReport -v -timeout 0` runs the comparison.
