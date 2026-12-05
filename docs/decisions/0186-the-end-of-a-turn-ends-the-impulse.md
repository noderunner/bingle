# 0186. The end of a turn ends the impulse

Status: accepted (2026-12-05). Amends [ADR 0114](0114-impulses-selections-moves-and-gestures.md)'s *Where an impulse
ends*.

## Context

ADR 0114 ends an impulse only where the next choice is another seat's, where it depends on something the seat
cannot know yet, or where the game ends. A game in which the turn order may give one seat several turns in a row
then makes those turns one impulse. In Cthulhu Wars a player with Power keeps taking turns once every other player
has none, so the rest of the Action Phase became one impulse: a player's Capture and Done could not be sent, the
captured Cultist stayed on the map, and Back took the turn back after Submit, in the browser and in bingle-3d alike.
Othello and Ataxx did the same when the opponent had to pass.

A player who ends their turn expects it to be played: it is shown to the table, and it is not theirs to take back.

## Decision

**An impulse also ends where a selection ends its seat's turn by the rules, whoever has the next turn.**

- The engine's result of a selection says so (`MoveResult.TurnEnded`), and `ImpulseEnds` honours it.
- A declared game's turn ends where it always did (the end of a turn of several selections, ADR 0115): with
  `pass_when_stuck`, a seat that moves again because the other is stuck now sends each turn by itself.
- A Go ruleset sets it where its own turn ends. Cthulhu Wars sets it wherever a player's turn ends: on Done, on
  Pass, and where the turn ends by itself.
- A ruleset that sets nothing keeps ADR 0114's boundary, and so does a rule pack in WebAssembly (ADR 0147), whose
  results carry no such field.
- The boundary still follows from the position and the rules alone, never from a seat's settings: the end of a turn
  is the rules', not the player's. A seat still may not submit part of a turn.

## Consequences

- Stored games are not touched: positions are stored, and a recorded impulse of several turns still replays one
  selection at a time.
- A bot's search, the selections query and a client's pending move follow `ImpulseEnds` and need no change.
