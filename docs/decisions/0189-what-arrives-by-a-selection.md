# 0189. A selection says which pieces arrive by it

Status: accepted (2027-01-01), for issue #575. Extends ADRs 0142 and 0153.

## Context

A legal selection's `piece` is a kind of piece in most games, and in a ruleset it may be the name of a card or an
ability instead. Nothing in the answer said which, nor whether the piece is put down at `to` or taken off there. A
client that shows a move before it is sent had to guess, and bingle-3d guessed wrong (bingle-3d#440): it showed a
piece where an ability was used. ADR 0124 has the server say what things are and the client decide how they look.

## Decision

- **Each legal selection carries `puts`**, `[{at, piece, color}]`, in the selections query and simulate's
  `legal_moves` (API 1.56.0): the pieces that stand on a position after it and did not before, one entry for each,
  sorted by position and from the bottom of a stack up.
- **It is what the board shows, and not how it came about.** A piece that moves arrives where it lands as one that is
  new does, whether `from` says so or not; castling brings two; a pawn that promotes arrives as what it becomes; a
  wall flattened in Tak is a flat that was not there. A piece turned over where it stands is in `converts` and not
  here. So a client needs no rule about which case it has.
- **It says the color**: an opening where seats place each other's pieces needs it, and a seat may play several.
- **Nothing arrives and not known are told apart.** `puts` is an empty list for a pass, an ability or a fence, and
  absent where the server does not say: where `captures` are left out too, in a game with secrets and for a selection
  that rolls, draws or turns up a card. A client shows nothing for the first, and for the second may go by `piece`
  as before.
- **It is found as `converts` is**, from the same apply to a copy, by comparing each position before and after, in
  the same pass over the board. Every ruleset and every WebAssembly pack has it without a word of its own.
- **A ruleset may say it itself** (`state.SaysArrivals`), where the comparison cannot be made: Fendo, whose options
  are not applied at all (`TakesNothing`), and a game that keeps secrets, where what a selection does may tell the seat
  what it may not know. One whose pieces arrive alike whatever the secrets are answers with `state.SampledArrivals`,
  as Courtfall does (its secrets are the dice and a committed split): the same comparison, in a sample of what the
  seat cannot know, which is always the same one and so can tell nothing of what is there instead. It may say of one
  selection that it cannot be said, and it may name a badge of its legend as what arrives, with no color.
- **`piece` stays what it is.** Clients read it, and a name there is what an interface labels the choice with.
- **MCP's tools do not carry it.** A program that plays reads the position after the move, and a list of every
  option would cost it a third more text for what it can work out. Nor does a played move, as for `converts`.

## What was turned down

- **Absent where nothing arrives**, as the issue suggested: a client could not tell that from a server that does not
  say, and would guess again.
- **Leaving out what `from` and `to` already say**: shorter answers, for a rule that every client would have to know
  and that a promotion, a castling and a stack each break.

## What it costs

Nothing more is applied, so the time is that of one more list: a midgame query on Go 19x19 went from 8.1 to 8.4 ms, on
Hex 19x19 from 4.85 to 4.96 ms, and chess stayed at 1.4 ms (`tests/selections`, medians of three). The answer is a third
longer where every option is one stone (Go 19x19: 39.6 to 52.4 kB, Hex 19x19: 37.8 to 50.2 kB; chess 7.4 to 9.5 kB),
before it is compressed.
