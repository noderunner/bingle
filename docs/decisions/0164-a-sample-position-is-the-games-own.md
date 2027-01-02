# 0164. A sample position is the game's own

Status: accepted (2026-11-28), for #361, by the maintainer's answer there ("Go with option #1"). It amends the
`preview` row of the audit in [ADR 0124](0124-the-server-says-what-things-are-clients-decide-how-they-look.md). Amended
2027-01-01: the page's fallback to a `preview` in the web file is gone, as the private overlay has followed.

## Context

ADR 0124 moved a game's sample position, its `preview`, from the definition to the web page's `web.yaml`, as
appearance. `docs/api.md` and the API's schema kept `preview` in `GET /game-defs/{id}`, so for 25 public games that
start with an empty board the API promised a sample and sent none, and a client other than the page had nothing to
draw a picture of the game from (bingle-3d #68).

## Decision

A sample position is pieces on squares in colors: it says what the game looks like in play, and holds no paint
(ADR 0154). It is meaning, not appearance. It goes back into the game's definition, as `preview`, where the
catalog checks its pieces and colors and a smaller variant inherits it (a square its board lacks is left out). The API
sends it as documented, and the web page reads it from the game info like every other client.

The web file carries none: `look.File` has no such field, so `look.Check` refuses a file with a `preview`, and the page
draws the definition's alone. (Until 2027-01-01 both still took one where the definition had none, for the private
overlay's Yinsh, whose file had not moved it.) A pack's game carries a preview the same way, as it is the definition's
own field, checked by the same loader.

`version.API` moves by a minor version, as the API now sends an optional field it documented.

## Consequences

- Every public game that had a sample in its web file has it in its definition. `TestNoDefinitionCarriesItsLook` no
  longer lists `preview`, and a new test holds the API's game info to sending it for each.
- A client draws a sample from the API alone, or its own.
- A game's definition answers the same at every request and every start of the server (#524). The `start` it
  sends, and the example of a first move in `notation_help`, are those of a position seeded by one fixed seed
  (`state.SampleStart`), so a game set up anew for each table (Chess960, The Final Harvest, a deal of cards) no longer
  sends a new one with each request. How a table is set up is unchanged. `tests/app` holds every built-in game's
  definition to it.
