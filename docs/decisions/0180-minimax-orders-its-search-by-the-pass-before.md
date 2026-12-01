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
  end: the moves it searched are ranked by their deeper scores, the rest keep the pass before's.
- **A pack's search does the same** (`internal/engine/wasmrules/guest/search.go`), so a game plays
  alike on either side. The ABI does not change.
- Nothing reads a clock: the same position, seed and budget give the same move.
- **`MinimaxOptions.Unordered` keeps the old search**, for comparisons: the numbers below settle
  three games clearly and leave Tak and Othello within noise, and the next issue (a table of
  positions) is measured the same way.

## Measurement

Each game played new against old, the seats alternating, at the default budget and depth cap (30,000
positions, 6 plies), a game still going at 300 plies drawn (`tests/bots/minimax_report_test.go`).
The score is the new search's, draws a half, with a 95% interval; the depth is the mean depth of the
last counted pass a move:

| Game | Games | New–old–drawn | Score | Depth new / old | Positions a move new / old |
|---|---|---|---|---|---|
| Tak 5×5 | 100 | 44–52–4 | 0.460 ± 0.096 | 4.12 / 2.51 | 29,094 / 29,383 |
| Othello | 100 | 53–44–3 | 0.545 ± 0.096 | 5.88 / 5.45 | 13,048 / 19,090 |
| Draughts | 100 | 17–4–79 | 0.565 ± 0.043 | 5.99 / 5.99 | 4,681 / 6,808 |
| Chess | 100 | 75–22–3 | 0.765 ± 0.081 | 4.69 / 3.33 | 28,860 / 29,589 |
| Hex 11×11 | 100 | 77–23–0 | 0.770 ± 0.082 | 3.94 / 2.11 | 28,697 / 29,761 |

Othello and draughts already reach the cap of 6 plies, so there the gain is fewer positions a move;
draughts still wins at the same depth, probably because ties are now broken by the shallower pass rather than
by the shuffle. Tak reaches more than a ply and a half deeper and is no stronger for it, probably because its
heuristic (flats on top and the largest road group) rewards whoever placed last, so a deeper even
depth says little more than a shallower odd one.

## Consequences

- The same seed no longer gives the games it gave before, and the bots' ladder ratings (ADR 0160)
  move over the next runs.
- The depth cap of 6 now binds in Othello and draughts: raising it is a separate question.
- `BINGLE_MINIMAX=1 go test ./tests/bots -run MinimaxOrderReport -v -timeout 0` runs the comparison.
