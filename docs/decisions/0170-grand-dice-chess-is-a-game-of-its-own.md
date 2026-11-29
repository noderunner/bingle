# 0170. Grand Dice Chess is a game of its own, and a turn of four dice is one impulse

Status: accepted (2026-11-29). It applies [ADR 0114](0114-impulses-selections-moves-and-gestures.md) (impulses) and
[ADR 0142](0142-what-a-selection-captures.md) (what a selection is shown to capture) to a game with dice, and the readings below
settle the questions the designer's rules leave open.

## Context

The maintainer asked for *Grand Dice Chess*, by Vadrya Pokshtya (2022), in the public repository, with the designer's
permission (issue #444): chess's pieces on a 12×12 board, four kings a side, and four dice a turn that say which kinds of
piece may move. The plan posted on the issue asked four questions, and the maintainer answered them: the game goes in the
public repository; it is a game of its own, not a chess variant; a game is drawn "after 20 moves with no capture and no
pawn move"; no pie rule. The designer's preferred source of the rules is the game's page on chessvariants.com; the plan
had been written from the designer's blog post on chess.com.

## Decision

**A game of its own**, `grand-dice-chess`, in `internal/games/dicechess`: its own family, entry in the list, rating and
leaderboard. Chess's move generation is fixed to 8×8 and its tutorials teach check and castling, which this game does
not have; and a variant's games would move chess ratings on dice. It is named *Grand Dice Chess*, the preferred source's
title (the blog post's title adds *Battle*; its rules' heading does not). Its definition credits the designer in
`designers`, and its look draws chess's six shapes on squares.

**The dice live in the position.** The position keeps the turn's four dice, each marked when used, and the state of a
splitmix64 generator seeded from the start's seed (`Seeded`), as Courtfall does. `Apply` throws the next seat's dice
from it when a turn ends, so `Legal` and `Apply` stay pure and deterministic. `Redact` zeroes the generator for every
viewer, seats and spectators alike, and `Determinize` gives the bots one of their own: the dice of the turn are known,
the next throws are not. `CanTakeBack` is false across a throw. A custom start position carries its own generator, as
its author wrote it: such a game is unrated and its author knows the position anyway.

**A turn is one impulse.** Each selection is one piece's move for an unused die of its kind (which die is implied by the
piece), or `done`, which ends the turn with the dice left unused. The impulse ends when the fourth die is used, on
`done`, when no unused die has a move left, or when the last king is taken; the other seat's dice are thrown there, so
the throw ends the impulse as ADR 0114 asks. A turn in which nothing can move at all is a single `done`, which its player
still submits. The selections before the last can be taken back in the page, which is the player's own pending move.

**It hides nothing a selection could reveal** (`HidesNothing`): the generator is the only secret, and only a turn's last
selection uses it, which `SelectionEffects` already refuses to play because `CanTakeBack` says it threw (ADR 0142). So the page
shows what a move would capture, as in chess, except for the move that ends the turn.

**Notation** is chess's long form (ADR 0144) with two-digit ranks: `f6-f7`, `Nb2-c4`, `Rd1xd7`, `g11-g12=Q`, and `done`.
A turn is its selections joined by `; `. The dice are not in the notation: they follow from the start's seed and the
moves, and every position, in the history too, carries its own in its view.

**The page's dice panel is generic.** A ruleset's view may carry `dice: [{value, piece, used}]`; the page then shows each
die's number with the icon of the piece it moves in the impulse card, a used one dimmed, and a screen reader hears each
die's number and piece (`game.dice`, `game.die`, `game.die_used`). No game is named in the page. Ending the turn is the
ruleset's `done` action, a button like Courtfall's *End turn*, labelled by the ruleset like every game's actions (a
game's own words are not translated yet: issue #253).

### The rules as read

Where the two sources differ, the preferred one wins. They do not contradict each other: the preferred source says two
things the blog leaves open, which were also the plan's readings.

- **The order of the moves.** The preferred source: the dice's moves are made in any order the player chooses. The blog
  says only "four moves at the same time". They are made one after another, each on the board the one before left.
- **Two dice of a kind.** The preferred source: they may move the same piece again, or another piece of that kind. The
  blog is silent.
- **The setup** is the same in both diagrams: rooks on a, d, i and l and queens on e and h of ranks 1 and 4; knights on
  a, b, k and l, bishops on c, d, i and j and kings on f and g of ranks 2 and 3; pawns on ranks 5 and 6; Black mirrored.

Where both are silent:

- **A pawn's die** may be left unused only while none of the seat's pawns has a move, a capture included ("blocked" is
  read as having no pawn move at all). The other dice may be used first, even to block one's own pawns; a pawn freed by
  an earlier move of the turn must move.
- **A die whose kind has no move** is lost, and the turn ends by itself when no unused die has a move left.
- **A promoted pawn** may move as its new kind for a later unused die of that kind. It becomes a queen, rook, bishop or
  knight, never a king.
- **No en passant**: there is no double step for it to answer.
- **The last king taken** ends the game at once, whatever dice are left. A king may stand where it can be taken.
- **The draw** (the maintainer's answer): `DrawMoves` (20) moves in a row with no capture and no pawn move. A *move* is
  read as ADR 0114 defines it, the selections of one impulse: here one seat's whole turn of up to four piece moves. The 20
  count both seats' turns together, ten each, since the answer did not say "each" as chess's fifty-move rule does
  ("fifty moves each" in `chess.yaml`). A turn with any capture or pawn move starts the count again.
- **No pie rule** (the maintainer's answer), and no draw by repetition or by agreement beyond the platform's.

## Consequences

- Random play lasts about 160 to 190 turns a game, and the draw ends about a quarter of random games; a game between
  players, who capture and push pawns on purpose, should meet it less often. Should the count be meant per seat, it is
  the one constant `DrawMoves` (and the texts that say 20) to change.
- All four bots play it through `Determinize`; a bot does not end its turn early while it has a capture (`BotGuide`).
- bingle-3d draws it from the API with its chess pieces on a 12×12 board, and needs the dice and the end of the turn.
