# 0185. Single elimination

Status: accepted (2026-12-03).

## Context

Elimination brackets were left for later by the tournaments plan (`docs/history/tournaments-and-rankings-plan.md`). The
rounds, games, clocks and no-shows of [ADR 0082](0082-correspondence-tournaments.md) and
[ADR 0090](0090-real-time-tournaments.md) serve a bracket as they are. What is new is that each pairing must send
somebody through, where a draw or a game nobody scored in was only points before (#237).

## Decision

- **Single elimination only.** A second bracket doubles the rules, and Swiss serves whoever wants more games.
- **Seeds by listed rating, with no setting.** Players whose rating anybody may see (5 games against 3 opponents, ADR
  0080) come first, best first; the rest follow in the stored random order. A bracket shows its seeds, so seeding by a
  hidden rating would reveal it, and one lucky win could make a top seed.
- **Byes in round 1 only, to the top seeds**, in the standard bracket, where seeds 1 and 2 can meet only in the final.
  A player whose opponent's place comes up empty later has a bye too.
- **A match is the tournament's 1 or 2 games.** Two and a decider at 1–1 is best of three.
- **A level match has a deciding game, at most two, one at a time, and then the better seed goes through.** Deciders
  without end could hold the whole round up. The first seat alternates, and the worse seed has it in the odd games,
  since the better one has the tie.
- **A match in which nobody scored puts both out**, and so does a deciding game in which nobody scored: neither player
  came, or both withdrew.
- **A game whose row has gone is a draw here**, not a zero for both: nobody is put out by a fault of the server.
- **No third-place game.** Both losing semi-finalists are third, the losing quarter-finalists fifth.
- **The bracket is worked out on reading** from the record, like standings, by one pure function that pairing, places
  and the page share. A decider is a line of the record with no game yet, which is already how a real-time pairing's
  second game waits, so a restart loses nothing and no table changed.

## Consequences

- The better seed can be content with draws, and two players who agree every game drawn send the better seed through.
- A drawn correspondence match takes up to two more games' clocks, and the next round waits for it, as a round waits
  for its last game in every format.
- Somebody who is out has nothing left to withdraw from, and is refused.
