# 0171. A player's time zone is their browser's, or the one they choose, and every time to turn up at is told in it

Status: accepted (2026-11-29), for issue #458.

## Context

The page told every time in the browser's own zone (`toLocaleString`), and nobody could choose another. Mail told
times in UTC ("which has no time zone of its reader's to go by"), so an invitation, a game set for a time and a
muster's deadline came in a zone few players live in. An account already keeps the language it chose and its
browser's, and its mail is written in the first of them (ADR 0141). The first request was for the zone to be worked out
from the player's address; the maintainer decided instead that it is the browser's own.

## Decision

- **The zone found is the browser's** (`Intl.DateTimeFormat().resolvedOptions().timeZone`), never worked out from an
  address. From an address the server would need a database of addresses (a licensed download of tens of megabytes to
  keep up to date, and a dependency to read it) or a lookup service told every player's address; and it is wrong
  behind a VPN, a phone network or an office gateway, and behind a proxy it depends on a forwarded header. The browser
  knows its zone exactly, at no cost, and it is what the page has always shown times in; the server only has to
  remember it for mail.
- **An account keeps two zones**, beside its languages: the one it chose (`accounts.time_zone`, `""` for automatic)
  and the one its browser last sent (`accounts.browser_time_zone`). The zone in force (`Account.ZoneName`) is the
  first that is set; its mail is in it, else in UTC (`Account.MailZone`). A database from before has both empty, and
  its accounts are mailed in UTC until a page sends a zone. A guest has no zone kept: its times are its browser's.
- **The page sends the zone found** (`POST /auth/browser-time-zone`) when a signed-in page asks who it is and the
  answer's `browser_time_zone` is not its browser's: once when it changes, not a write on every page load. An account
  that has never opened the page (the 3D client, a token alone) has no zone found until a client sends one.
- **The Time zone setting**, for accounts, is in the profile window and on the profile page: automatic, naming the
  browser's zone, then every zone the browser lists (`Intl.supportedValuesOf("timeZone")`), by its IANA name, which is
  an identifier and not translated. `POST /auth/time-zone` sets it (`""` for automatic), and the page loads again.
- **A zone's name is data from a browser**: before `time.LoadLocation` sees it, it must have the form of an IANA name
  (at most 64 characters of letters, digits and `/_-+`, starting with a letter, no `..`, no leading or doubled `/`),
  and neither `""` nor `Local`. Anything else is a `400` and is not stored, logged or mailed. The binary embeds
  `time/tzdata` (under half a megabyte), so a static build reads the same zones on any host (package `internal/zone`).
- **The page tells a time to turn up at in the zone in force for it**: the zone chosen, which the server writes into
  every page (`<meta name="bingle-time-zone">`), else the browser's own. One module, `js/times.js`, formats them:
  the tournament pages, a lobby's time and its muster's times, the setup page's schedule, invitations in the friends
  list (which now carry a scheduled game's `start_at`) and the tour's card. It reads the page's zone at each call, so it
  holds nothing across a soft navigation. Times that are only a record (a chat line's hour) are left as they were.
- **A time typed in is read in the zone it is shown in.** A datetime-local field holds a wall time with no zone. In the
  browser's own zone the page sends the moment, as before; in a zone chosen that is not the browser's, it sends the
  wall time and the zone (`zone` with `local_at`, `local_slots` or `local_starts_at`), and the server, which has the
  zones' rules, works out the moment. Where a clock change makes a wall time ambiguous, it is read as RFC 5545 reads a
  calendar's local time: a time that happens twice, when the clocks go back, is the first of the two (still summer
  time); a time that never happens, in the hour skipped going forward, is read with the offset in force before the
  change, so it falls as far after the change as it was typed after the hour skipped (02:30 in Paris on the last
  Sunday of March is 03:30 summer time). Go's `time.Date` leaves which of two offsets it picks unspecified, so
  `zone.Wall` decides it, and the tests hold it across a spring and an autumn change in Paris and in Sydney.
- **Mail tells a time in its reader's zone and says which**: its short name where the zone has one (`CET`, `AEDT`,
  `EST`), else its offset from UTC (`UTC+3`, `UTC+5:45`), and `UTC` when no zone is known. The catalogs' date forms
  take it as `{zone}` after the time, in every language. Every mail that states a time does: an invitation for a time,
  a game set for a time, and no time found; the mail for new times offered states none. **The calendar attachment
  stays in UTC**: a calendar shows it in its own zone.
- **The API** (1.35.0): `/auth/me` carries `time_zone` (in force), `time_zone_choice` and `browser_time_zone` for an
  account; the two routes above set them; a schedule, new times and a tournament's start take a wall time and a zone;
  the friends list's invitations carry `start_at`.

## Consequences

- An account opened on two devices in two zones, with nothing chosen, is mailed in the zone of the one that opened the
  page last; choosing a zone settles it.
- A zone a browser knows and Go's zone data does not (a name newer than the binary) is refused, and that account is
  mailed in the zone it had, or UTC.
- The 3D client and other API clients see the zone in force in `/auth/me` and can use it, and can send a zone found
  with `POST /auth/browser-time-zone`; until one does, an account that only plays there is mailed in UTC.
