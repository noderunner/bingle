# 0175. A muster counts everybody holding a seat at its table

Status: accepted (2026-11-30), for issue #487. Amends [ADR 0109](0109-scheduled-games.md): those counted in a muster
are no longer the creator and invited accounts alone.

## Context

A muster (ADR 0109, so named by ADR 0139) agrees on a time among those it counts: its creator and the accounts
invited. Since ADR 0173 an invite-only game has a seat code, which its creator can send with the link to somebody
without an account. That guest can take a seat in the muster's lobby, but had no say in the time, so it could be
agreed without them.

## Decision

The maintainer's answers to the issue's questions:

- **Everybody holding a seat is counted**, besides the creator and the invited accounts. In an invite-only game
  that is a guest, or an account, who sat down with the seat code. A seat is the one moment the server knows
  somebody is in. A bot is nobody. Somebody who leaves their seat is no longer counted, and their answers go with
  them. An invited account's answers stand, seated or not: its invitation counts it.
- **They are known by their principal** (ADR 0067), not by an account. A seat holder's answers are kept by
  principal (`slot_principal_votes`), beside the accounts' (`slot_votes`). A guest who signs up or signs in keeps
  them: the principal's rows go with it when it is merged (ADR 0068). Creating a muster and inviting by handle stay
  for accounts.
- **Somebody who sits down after a time was agreed opens the vote again**, while that time is still to come.
  Everybody's answers are kept, the times stay as offered, and the time waits for the newcomer's answer as it
  waits for anybody's. The invited accounts are told the time is open again. The time agreed is kept, as it was
  sent to calendars: agreeing again updates their entries, and closing the game takes them back. A game set for one
  time from the start (no times to choose from) has no vote to open: a newcomer sees its time.
- **Once a time is agreed, the times offered and their answers are kept** (they used to be deleted), so that the
  vote can open again. A page is shown them only while they are being answered.
- ***Schedule with those who've answered* leaves out a silent seat holder** as it does an invitation, and the 48
  hours of ADR 0109 hold for them too.
- **A guest is told in the lobby alone**: the time agreed, and *Add to calendar*, a file with no people in it. No
  address is asked for, so no new personal data is kept.

## Consequences

- `POST /games/{code}/schedule/vote` is answered for anybody holding a seat in the game, not only for an account.
  `GET /games/{code}`'s `schedule.people` lists the seat holders with `seated` and the `name` they sit under, in
  place of a `handle`.
- A muster whose table fills up and empties again can swing between a time agreed and an open vote. That is the
  price of counting whoever is at the table; the creator can still offer new times or cancel.
