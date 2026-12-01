# 0177. A game can be withdrawn from new games

Status: accepted (2026-11-30).

## Context

Hex no longer offers its 7×7 board (#453), and games of it were already under way. The catalog could only
retire a game ([ADR 0076](0076-games-can-be-retired.md)), which is for a game bingle no longer ships: at the
next start every unfinished game of it ends with no result, a tournament of it is abandoned, and a finished
one is left as a record without its board.

## Decision

- **A withdrawn game stays registered, and only making a new one of it is refused.** `catalog.Withdraw` marks
  it, `app.WithdrawnGames` lists those withdrawn, and a game made with options (`hex-7~nopie`) is withdrawn
  with its base.
- **Everything made of it before goes on**: a game waiting, in a lobby, scheduled or in play ends as it would
  have, rated as before, and a tournament set up with it starts and plays all its rounds. Its finished games
  keep their boards and replays, ratings and badges.
- **Refused**: a new game by any door of the session (the API, MCP, a lobby, a schedule, an import, a
  tutorial), a bot match, a new tournament or a change of a draft to it, a batch, and a training environment
  or match. A draft already set to it can still be changed.
- **The API still lists it**, with `withdrawn: true`, so a client can name and draw the games already made of
  it. A list to choose from leaves it out. A finished game of it offers a new game of its family in place of a
  rematch.
- **Retiring comes later, by hand**: once no game or tournament of it is unfinished, it may be taken out of
  its definition and retired as ADR 0076 says. That would take the boards off its finished games, so it is a
  decision of its own.

## Consequences

A client that does not know `withdrawn` still lists the game, and is answered `400` when it asks for a new
one. A withdrawn game's definition and tests stay until it is retired.
