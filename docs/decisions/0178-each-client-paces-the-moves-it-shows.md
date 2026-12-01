# 0178. Each client paces the moves it shows

Status: accepted (2026-11-30).

## Context

The server plays bots' replies back to back and publishes one `move` event per selection, each with
the position after it. A page that drew each at once showed only the last: after a person moved
against bots, everything the bots did appeared together, and the log was the only way to learn who
played what (#448).

## Decision

- **The server sends each selection as it is played, and keeps no timings for showing it.** It does
  not pause between bots' moves: that would give everybody at a table one pace, and the server timers
  to keep. A bot match keeps its own `delay_ms`.
- **How fast moves are shown is each client's own**, as paint is ([ADR 0154](0154-a-color-is-a-name-and-paint-is-each-clients-own.md)).
  A client may hold back moves that arrive together and show them one at a time, at a pace its player
  chooses, within four limits:
  1. the player's own move is never held back;
  2. a whole catch-up is held to a few seconds (5 s; 3 s in a timed or real-time game);
  3. the clocks show the server's time, not the position on screen;
  4. whatever shows where the game stands (a load, a reconnect, a `state` event, the history) shows it
     at once and empties what waits.
- The web page's paces (*At once*, *Fast*, *Normal* by default, *Slow*), gaps and caps are in
  [docs/ui.md](../ui.md#how-fast-moves-are-shown). Other clients keep to the same values, in a setting
  of their own (bingle-3d #145).

## Consequences

The API is unchanged. A seat's own view of a game with secrets is read for the position shown
(`?at_ply`), so a selection inside another seat's impulse is shown with that impulse's end. A player
may see a move a few seconds after the server played it; their clock already runs.
