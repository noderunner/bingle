# 0182. A finished trick says where it was played

Status: accepted (2026-12-01).

## Context

The last card of a trick arrives with the position after the trick was taken, so it was never seen
in the trick (#450). The page knew the trick before only by a zone called `last`, and its taker only
by a caption ending in ` ★`: a name and a glyph doing the work of meaning
([ADR 0124](0124-the-server-says-what-things-are-clients-decide-how-they-look.md)).

## Decision

- **The position says it**, in two optional fields of the view's zone (`cards.ZoneView`): `from`, the
  zone these cards were last in, and `taken_by`, the seat that took them. A trick-taking view sets
  both on its finished trick. `ZoneView` is defined in `docs/api.schema.json`, as `SeatDetail` is
  ([ADR 0172](0172-a-seats-details-describe-themselves.md)). The move event is unchanged.
- **A finished trick is new** when a zone with `from` has other cards than it had in the position shown
  before. A client needs no rule about any game.
- **How long it is shown in place is the client's own pace**
  ([ADR 0178](0178-each-client-paces-the-moves-it-shows.md)): until the next move is shown, or the gap
  between two impulses, ended early by a click or a key; never with *At once*, on a load, in the history
  or in an analysis. Clicking a card that can be played plays it and ends the hold in one click, since
  the position on screen is the game's.
- **Clients draw their own mark** on the taker's card. Views stop sending ` ★`; clients still read it.

## Consequences

An addition to the API (1.45.0). A view that sets neither field is drawn as before.
