# 0172. A seat's details describe themselves by kind, and a game's view stays open

Status: accepted (2026-11-30), for issue #489.

## Context

A game can already put anything in its view: `state.ext.view` is any JSON value, and game-specific content stays
open ([ADR 0134](0134-an-api-version-and-a-schema-of-its-messages.md)). What a game cannot do alone is have a
client **show** something new. Clients draw the view keys they know. Beside a seat, those are `counters`, which are
labelled numbers (with a `color` for a counter of a color). Anything about a seat that is not a number, such as
*which seat this one is out to trap*, needs either a change to every client or a page script, which only the web
page runs and only for a compiled-in game.

The question was asked as "should games register schema extensions with the API, as Kubernetes CRDs do?"

## Decision

- **No registry, and the view stays open.** A game registers no schema. A view is the output of compiled-in or
  sandboxed rules, which the platform already trusts with the position, so validating the view buys little and
  ties every game's change to the API. What is taken from CRDs is their printer columns: **values that describe
  themselves, so a client that has never heard of the game can show them.**
- **A seat's `details` are a list beside its `counters`**, not more keys on a counter. An optional key on a counter
  is safe only when a client that ignores it still shows something true. A counter of a color passes that test
  because it still has a number. A seat value has no number, and a client of today would draw it as a counter with
  no value. Numbers stay in `counters`, so there is one way to send a number.
- **A detail is `{id, label, kind, …}`, with its value in the member named after its kind** (`state.SeatDetail`, the
  `SeatDetail` definition in `docs/api.schema.json`). `label` is in the game's own words, as a counter's is. A detail
  is meaning and never paint ([ADR 0154](0154-a-color-is-a-name-and-paint-is-each-clients-own.md)): what a screen
  reader hears uses its label and the seat's label.
- **The kinds are the ones with a use: `seat` alone so far** (`{"id": "target", "label": "Target", "kind": "seat",
  "seat": 2}`), shown as that seat is shown: its key and its label. (Amended 2026-12-06, at the maintainer's request for
  Element: the web page shows the key alone, in the seat's paint, and its label only in the tooltip and to a screen
  reader.) A kind of color or piece waits for a game that
  needs one without a count (a counter of a color covers the rest). Free text waits for a game that asks, and for a
  way to translate it, as a pack's `display` is translated.
- **A client leaves out a detail of a kind it does not know**, whole: it shows neither its label nor its value. So a
  new kind breaks no client, and a new detail of a known kind, in any game (public, private or a pack), is a change
  to that game alone.
- **A new kind** is a new name with a member of the same name, documented on `state.SeatDetail`, a minor version of
  the API, and an issue for each client.
- **Packs need nothing more.** A pack's view travels in its position's `ext`, which the guest passes through as raw
  JSON, so a pack sends details as a Go ruleset does.
- **The schema types only this.** A game's state, and with it its view, stays untyped in `docs/api.schema.json`;
  `SeatDetail` is defined there for clients written to the schema. Typing the rest of a view's generic keys
  (`tints`, `badges`, `impulse`, `prompt`, `supply`) is a separate check of every ruleset and pack.

## Consequences

- The web page draws a seat detail in the seat's strip after its counters (`.detail[data-detail][data-kind]`), and
  says it in the detail's `aria-label`. bingle-3d draws it in its seat panel after an issue of its own.
- The test card game sends a `seat` detail (the seat across the table) and one of a kind no client knows, and a
  browser test checks both.
- A new board mark or a new interaction is a drawing problem that details do not solve, and stays a change to each
  client.
- "Detail" and ADR 0129's "fact" are different things. A fact is what a selection did, reported for badges. A
  detail is how a seat stands, shown to players.

## Amendment (2026-12-04): pieces and rows

A seat's card in a game such as Cthulhu Wars holds more than its numbers: the units still in its pool, the units of
others it holds, the spellbooks it has earned and the requirements still to meet. The web page drew them from the
game's own view keys with the game's page script, which no other client runs, so the 3D client could not show
them. Two kinds are added, API 1.49.0:

- **`pieces`**: pieces that stand by the seat and not on the board, each kind as `{piece, color, count, of}`: a
  piece type of the definition, the color they are (another seat's, for pieces taken from it), how many, and how
  many in all when that is worth saying. A client draws each kind as it draws that piece, with the count.
- **`rows`**: lines in the game's own words, each `{text, done, note}`. `done` marks a line done or not yet, and a
  line without it has no mark; `note` says more, for a hover card or a screen reader.

**This is the free text the decision held back**, and the game that asks for it is here. Like a detail's label,
a row's words are the game's and are not translated: a game that is translated sends them in its players'
language as it sends its labels, and a way for clients to translate them is still for later. The words a client
adds around them (*done*, *not yet*, *4 of 6*) are its own and translated as the rest of its interface.

A row has no paint and no picture, and a kind of piece has its definition's piece and a color name, never paint
(ADR 0154). A page script that draws a seat's cards draws these details its own way, since it knows the game; the
web page's own drawing is for every other game.
