# 0187. A position is laid by hand on the server

Status: accepted (2026-12-24). Builds on [ADR 0021](0021-custom-start-positions-and-takebacks.md) (custom starts).

## Context

A game may start from any position, but nothing helps anybody make one: a position is the engine's own document,
and a ruleset's part of it is known to the ruleset alone. bingle-3d is to have a test room, where a player puts any
piece anywhere, sees its animations, has a fight played out, and keeps positions to play from. A client that wrote
such a document itself would hold the rules of every game it did it for, which no client does
([ADR 0124](0124-the-server-says-what-things-are-clients-decide-how-they-look.md)).

## Decision

**A client asks for a change, and the server answers with the position it makes** (`POST /game-defs/{id}/arrange`).

- **Nothing is stored and there is no room.** A request has the position to change, and the answer has the new one,
  what may be changed next, and the view to draw. A room would have seats, clocks, a history, a limit on how many
  are made and somebody to clean up after; a position laid by hand has none of these until a game is started from
  it, which is the ordinary `start_state`.
- **The game says what there is to change**: things to put (pieces, and marks that are not pieces), settings of a
  seat, and the fights the pieces allow. A client draws that list and knows no game.
- **A declared game of pieces on a board has it for nothing.** A ruleset opts in (`state.Arranger`), and the list of
  games says which have it (`arranges`). A game of cards and a rule pack in WebAssembly have not.
- **The answer has two documents**: the whole position, to keep and to send back, and the view to draw. A view is
  redacted, and a game started from one could lack what the rules need. Chance that nobody has seen is cleared from
  the position, as from an export. No selection has been played in it: its count begins at nothing, whatever was
  played out in it before.
- **A fight is declared by a selection of the game's own**, in a position made ready for it, and played out in one
  answer. Its selections come as the `move` events a socket would have sent, so that
  a client shows them with what it already has. The choices are random, among those the bots' playouts consider, and
  their number is bounded.
- A refusal is in the player's words.

## Consequences

- API 1.52.0: a route, and `arranges` in the list of games. It needs the capability `play`, as the training
  environments do.
- A ruleset's checks of a position (`Validate`) are what keeps a client from sending nonsense: a position is checked
  as it arrives and again before it is answered.
- The web page has no such room. One could be made of the same endpoint.
