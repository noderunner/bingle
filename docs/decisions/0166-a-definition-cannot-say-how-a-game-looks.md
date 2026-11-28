# 0166. A definition cannot say how a game looks

Status: accepted (2026-11-28), for issue #248. Finishes the definition side of
[ADR 0124](0124-the-server-says-what-things-are-clients-decide-how-they-look.md) and keeps
[ADR 0134](0134-an-api-version-and-a-schema-of-its-messages.md)'s line on the API.

## Context

Since ADR 0124, a game's look lives in its `web.yaml`, and every shipped definition has left its appearance fields
out: `TestNoDefinitionCarriesItsLook` held them to that. The definition format still accepted the fields, and the game
info still copied them into what the API sends. So a new definition, or a pack someone else writes, could carry a look
that the page ignores and the API passes on.

## Decision

**The definition format no longer has these fields:**

- `seats[].blend`;
- `board.borders`;
- `display.no_hands`;
- a tint's or a badge's `color` and `glyph` (`display.tints.*`, `display.badges.*`);
- a suit's `color` (`cards.suits.*`);
- `cards.back`, with its `color` and `text`.

The loader decodes strictly. So a definition or a pack's `game.yaml` that names one of them fails to load with the
loader's unknown-field error (`json: unknown field "blend"`, or the YAML loader's `unknown field "blend" in …` with its
line), and a pack that has one is left out. Its look goes in its `web.yaml`. The catalog's check of `board.borders`'
regions goes with the field.

**The API's copies stay, constant or unset, until the API's next major version.** `GameInfo` has types of its own for
what it used to send straight from the definition (`DisplayDef`, `OverlayDef`, `SuitDef`, `CardBackDef`). They have
the same names, fields and descriptions, so `docs/api.schema.json` does not move and neither does `version.API`. Their
`no_hands`, `color`, `glyph` and `text` fields are never set, and neither are `SeatDefDTO.blend` and
`BoardDTO.borders`. That was already true of every shipped game, so what the API sends is byte for byte what it sent.
They leave with the API's next major version, which the maintainer decides on.

**Three fields stay in the definition:**

- `preview`: a sample position is the game's own, pieces and colors
  ([ADR 0164](0164-a-sample-position-is-the-games-own.md)).
- `pieces.*.color`: a piece type in a color of its own is a rule, since the rules read whose the piece is
  ([ADR 0117](0117-groups-by-color-enemies-by-seat.md), ADR 0124's addendum).
- `board.style` and `pieces.*.shape`: a game with no look of its own is still drawn by them, through the game info's
  `board.style` and `pieces[].shape`. The tests' fixtures do this: Freeplay's `points` board and Tic-Tac-Toe's
  `cross`. A pack without a `web.yaml` can too. `TestNoDefinitionCarriesItsLook` still holds every shipped game to
  leaving both to its look.

## Consequences

- This is a breaking change for pack authors: a pack whose `game.yaml` has one of these fields stops loading until
  they move it to `web.yaml` (`docs/packs.md`).
- `tests/look` checks that each dropped field is refused, and pins what the game info sends of a look for a board game
  and a card game.
