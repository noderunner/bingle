# 0173. An invite-only game has a seat code

Status: accepted (2026-11-30), for issue #486. Replaces the line "an invitation or the link is the way in" of
[ADR 0107](0107-who-can-find-a-game.md).

## Context

An invite-only game is on no list, but until now anybody with its link could sit in an open seat. A creator who
wanted to bring in somebody without an account, by sending the link to a friend by mail, had no way to keep the seat
for that person: a forwarded link gave the seat to whoever opened it first. A kept seat (ADR 0107) needs an account
and a friendship, and an invitation from a schedule (ADR 0109) an account.

## Decision

The maintainer's answers to the questions of the issue:

- **One code per game**, made by the server when an invite-only game is made: **six digits**, easy to read out. It
  is not strong security, only an extra layer that keeps the seats for the guests they are meant for.
- **It gates taking an open seat, and nothing else.** Anybody with the link can still open the game, watch it and
  read its lobby chat, as ADR 0107 decided.
- **It is separate from the link.** The lobby shows the creator both, to send together (by mail from their own
  program, for example), and the link alone does not seat anybody. The code is in no URL the page makes.
- **It never changes.** A creator whose code has leaked makes a new game.
- **Who needs no code:** the creator (the principal that made the game, or its account), and the accounts invited to
  it: a seat kept for them (ADR 0107), or an invitation of any kind, from the friends list or a schedule (ADR 0109),
  whatever they answered. They sit as before.
- **Coming back to a seat is not taking one.** A player who sat with the code returns to their seat without it, on
  any device that is the same principal: the same account, or for a guest the same guest key (ADR 0067). Nobody
  else can take that seat, code or not.
- **The same rule at every front door.** The check is in the session layer's `JoinGameAt`, which `POST
  /games/{code}/join` (`seat_code`), the game's WebSocket (`?seat_code=`) and MCP's `join_game` (`seat_code`) all call.
  A missing or wrong code is a `403`.
- **Wrong codes are limited per game**: five within 15 minutes, and then the game takes no code for the rest of that
  window, not even the right one, so a guesser learns nothing. A limit per game rather than per guesser holds
  however many addresses or guest keys the guesser uses: about 480 tries a day against a million codes. Its cost is
  that somebody trying codes can hold up the real guest for a quarter of an hour. The counts are in memory, as the
  chat's limits are, and a restart forgets them.
- **`GET /games/{code}`** sends `seat_code` to the creator alone, and `seat_code_needed` to whoever must give it, so
  that a client asks for the code only when it is needed. `POST /games` returns `seat_code` too.

## Consequences

- An invite-only game made before this has no code (`''`), and its seats stay open to its link as before.
- A guest who opens the link sees a field for the code beside their name. The bingle-3d client's *Open in client*
  link is not offered there, since that client does not yet send a code.
- Issue #487 builds on this, so that a guest with the code can answer a muster.
