# 0183. A bot report says what the searches did

Status: accepted (2026-12-03), for issue #484.

## Context

A batch says which bot wins a game. It does not say what a bot's search is doing there, which is where
the plain faults are: two playouts for each move it chooses between, a heuristic that says the same of
every move, a filter that runs out of budget before it has looked. A throwaway program that read
`Evaluation.Visits` at four positions of Meridians found in a minute what no batch had said.

## Decision

The plan agreed on the issue:

- **`internal/botreport` makes the report** for a game and a seed and names no game; `scripts/botreport`
  prints it as text or JSON. It plays no match and compares no bots: it is the look before a batch. It is a
  script only. A route, an MCP tool and a place in the Analysis tab would be background work on the server,
  under ADR 0161's limits and after live play (ADR 0162), and are another issue.
- **It costs about two minutes of one CPU**: 20 random games through the guide, 8 positions of two of them
  (the opening, a quarter, a half and three quarters through; each moved on to the next position where a bot
  has something to search), one decision of each bot at each, MCTS again with 6 seeds at 1 and 4 times its
  playouts and minimax with 4 at the two positions halfway, and one game of at most 100 plies of each bot
  against itself at a tenth of its budget. A game whose decisions are slow takes longer; its games against
  itself stop after 20 seconds. `-deep` adds 16 times the playouts. Whether a bot beats random is a batch's business.
- **A search says what it did in a record passed in the context** (`bots.WithStats`, `bots.SearchStats`).
  It reads the context once, at its start, and with no record does exactly what it did. Nothing is added
  inside minimax's `search` or MCTS's descent: minimax records once a pass at the root, MCTS sums two
  integers a playout (its plies, and 1 if it was cut off) and reads the rest off the finished tree, and
  the tactical filter counts the moves it kept unlooked at, once a root move. A bot stays a stateless
  singleton shared by every room, which is why the record is the caller's, and not the `Bot` interface's.
- **A pack's game is reported from its replies.** The ABI does not change, so its hooks, its guide, tree
  depth, playout lengths, minimax's depth and the filter's counts are left out, and the report says so. Its
  playouts are divided by the legal moves, since the filter runs in the module.
- **The report repeats for a seed but for times**, and for what a second of MCTS reaches; `-iterations`
  gives MCTS a count in place of its second. Every time has a count beside it, and the report starts with what
  it ran on.
- **A sentence for each number out of line**, at these lines. They are drawn between Othello, whose bots
  behave, and the rest, and where UCT needs them: under about ten visits a selection, its mean is noise.

| The report says | when |
|---|---|
| MCTS has N playouts for each candidate move | median under 10 |
| more playouts do not settle MCTS | under half the seeds choose the same move, and not 0.2 more of them at 4 times the playouts |
| N in 10 playouts are cut off (valued by the heuristic, or counted as draws) | over 5 in 10 |
| N in 10 random games reach the cap | over 1 in 10 |
| minimax completes N plies | median of 2 or less, its depth setting aside |
| minimax scores moves alike | more than half tie for best at a position past the opening, with no forced end |
| tactical takes N ms a move | median over 100 ms |
| tactical's reply budget ran out | at any position |
| the heuristic does not foretell the winner | from halfway on, under 6 times in 10, of at least 20, the winner is valued above another seat |
| pieces come back | over 1 ply in 10 of a game against itself repeats the mover's arrangement of the last 12 plies |
| the heuristic leaves [-1, 1]; a win rate leaves [0, 1]; a seed does not repeat; Determinize changes what the seat sees | ever |

**The root's ties.** Since ADR 0180 a root move past the best four is only shown to be no better than
them, so it has a bound for a score. Where those bounds leave open whether more than half of the moves tie, past
the opening, the report searches again without the new ordering (`MinimaxOptions.Unordered`), which
scores every root move exactly, at the same depth and for up to 8 times the budget.

## Measurement

One report each, seed 1, on a shared 8-core machine, so the times and MCTS's playouts in a second are
rough. Meridians was made twice, once without the setting it has shipped since ADR 0181.

| | Meridians, playouts of 120 | Meridians 0.2.0 (30) | Hex 11 | Chess | Courtfall | Othello |
|---|---|---|---|---|---|---|
| MCTS playouts in 1 s | 164–524 | 288–992 | 288–1,440 | 100–188 | 344–420 | 332–3,080 |
| playouts a candidate (median) | 3.4 | 6.4 | 6.6 | 5.3 | 61 | 83 |
| seeds that agree, of 6, 1× → 4× | 1.5 → 1.5 | 1 → 2 | 1 → 2.5 | 3.5 → 1.5 | 1.5 → 1.5 | 3.5 → 5.5 |
| playouts cut off | 3% | 8 in 10 | 0 | 8 in 10 | all | 0 |
| minimax's whole depth | 3–4 | 3–4 | 3–5 | 3–5 | 5–6 | 5–6 |
| winner foretold from halfway | 41 of 80 | 41 of 80 | no heuristic | 6 of 16 | no game ends | no heuristic |
| pieces come back, plies in 100 | 0 | 0 | 0 | 0–6 | 0–4 | 0 |
| out of line | few playouts, unsteady, tactical slow, heuristic blind | the same, and cut off | few playouts | few playouts, cut off | unsteady, cut off, random games capped, minimax alike at 2 of 6 | nothing |

The two lines the plan left to the build: from halfway on, the heuristic puts the winner above the other
seat 0.65 of the time in Fist, 0.70 in Grand Dice Chess, 0.79 in Mycelium and Tumbleweed, and 0.51 in
Meridians. Pieces come back after 0.11 to 0.29 of the plies in Mycelium, and after 0.16 in Draughts for
tactical, which is random there; after 0.07 at the most for the searches in Draughts and in the other games.

## Consequences

- Since ADR 0180 minimax's median is past 2 plies in every game measured (Tumbleweed and Grand Dice Chess
  complete 2 at some positions), so the line for depth says nothing of them now.
- Minimax ties for best are common where it counts pieces: Draughts' moves tie at all 6 positions past the
  opening. The sentence is true there, and says what a search of 6 plies can tell apart, not that it plays badly.
- A line near a game's number is said or not by the machine's speed (Meridians' playouts a candidate were
  6 with four searches at once and about 10 with one): read the number, not only the sentence.
- Six seeds at two positions are few, and an agreement moves by a seed or two from one report to another.
- A batch's report may carry the mean playouts a move and depth completed from the same record: another issue.
