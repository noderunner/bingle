# 0167. The Final Harvest is a chess variant, and a variant by someone else names them

Status: accepted (2026-11-29). It builds on [ADR 0145](0145-chess-variants.md) (chess's variants share one ruleset)
and [ADR 0056](0056-the-pie-rule-as-a-setup-choice.md) (the pie rule).

## Context

The maintainer asked for *The Final Harvest*, by Vadrya Pokshtya (2026), in the public repository, with the designer's
permission: an 8×8 board with 32 gravestones on squares drawn at random, and one Reaper each, which moves as a queen and
a knight together and only by capturing. It was to be listed among chess's variants, to offer the pie rule unticked,
and to credit its designer on the setup when it is chosen. Chess has no designer, and the setup showed none for any
game.

## Decision

- **A variant of chess, `chess-harvest`, with its own seats and pieces.** Its patch of `chess.yaml` sets the param
  `variant: harvest`, replaces the seats with Black (first) and Blue, removes chess's pieces (`null` in the merge
  patch) for `reaper` and `gravestone` (whose color, `grey`, is nobody's), and declares `designers` and
  `pie_rule: optional`. The chess ruleset hands every call for it to `harvest.go`, which shares nothing with chess's
  move generation and keeps a position document of its own (`turn`, `swapped`, the result).
- **The graveyard is drawn from the start's seed**, as a Chess960 table is: a splitmix64 shuffle of the 64 squares
  (`cards.RNG`), the first 32 taken. The ruleset already records every start.
- **Readings of the rules.** A knight's jump goes over anything: the rulebook's example game turns on it (the Reaper on
  f8 takes h7 over g7 and g8). A Reaper on the board with nothing to capture loses when its turn comes, even the turn
  right after the other player places, which is how the example ends. There are no draws, and no move limit is
  needed: a game has at most 36 plies, the swap included.
- **The pie rule** lets Blue, instead of placing their Reaper, swap and take Black with its Reaper where it stands;
  the other player then places the Blue Reaper.
- **Placing is `R@e4` and a capture `Rc4xd5`**, the first as the rulebook writes it. A capture is clicked as chess's
  moves are, the Reaper and then what it takes; a placement is one click.
- **The setup names the designers of a variant whose designers are not its family's**, under the list of variants,
  with the words the list of games uses ("Designer:"). A game without variants, or a variant by its family's
  designers, shows nothing new.

## Consequences

- Chess's tutorials, which belong to the family, are offered with The Final Harvest too, as they are with every chess
  variant; `variant_only` on them would take them from Chess960 and the rest as well.
- bingle-3d draws the Reapers as queens and the gravestones as Go stones until it has models of its own.
