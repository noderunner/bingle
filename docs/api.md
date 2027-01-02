# HTTP & WebSocket API

Base path `/api` (JSON). Every error is `{"error": "<message>"}` with a status
code: `400` bad input or an illegal move, `403` not your turn / not a player,
`404` unknown room or game, `409` wrong game state (not active, seats full,
nothing to undo). Room codes are case-insensitive.

`GET /api` lists where to start, and `GET /api/docs` serves this page from the server. A path the
API does not have is `404 {"error"}` and a wrong method `405 {"error"}`, both pointing back at
`GET /api`.

**Versions** ([ADR 0134](decisions/0134-an-api-version-and-a-schema-of-its-messages.md)). `GET /api`
reports `version`, the server's, which moves with every change to it, and `api_version`, the
semantic version of the API's messages, which a client built apart from the server compares with
the one it was built for. Every answer under `/api` and the WebSocket handshake also carry it in
the `Bingle-API-Version` header. Its major moves when a change can break a client (a field or
endpoint removed or renamed, a type or meaning changed, a new event or status a client must
handle), its minor for what a client may ignore (a new endpoint, optional field or event), its
patch for the schema's descriptions alone. A client ignores the fields it does not know.

**Schema.** `GET /api/schema` serves [api.schema.json](api.schema.json), the JSON Schema (2020-12)
of the messages of that `api_version`, generated from the server's Go types: `x-endpoints` gives
the request and response of each endpoint of the index, the lobby's calls among them, and of a
signed-in account's calls (the token sign-in, `/auth/me`, `/auth/logout`, friends, `/here` and direct
messages), of voice chat (`/rtc/config` and a game's `/voice`) and of the practice batches (`/api/batches`,
on a server that runs them; a spec and a report have JSON forms of their own, written out as `$defs/BatchSpec`,
`$defs/StartBatchRequest` and `$defs/BatchReport`), `x-error` the error body,
`$defs/WebSocketEvent` the events of `/ws/{code}`, `voice` and `rtc` among them, and `x-dm-events` and
`$defs/DirectWebSocketEvent` those of `/ws-dm`. `$defs/SignalData` is what a browser puts in a
call's messages, which the server passes on unread ([voice.md](voice.md#for-a-client-that-is-not-a-browser)).
A position (`state`) is left open: each game has its own. The rest of the API is described here
alone.

**Who is asking** ([ADR 0067](decisions/0067-principals-and-guest-keys.md)). A request comes from a
*guest* when it carries a guest key — the `bingle_guest` cookie of a browser, or
`Authorization: Bearer bgg_…` from a script — and is anonymous otherwise. A seat belongs to the
guest that took it: `player_name` says which seat a request means, and the seat's owner alone may
act for it (`403` for anybody else). A seat taken by an anonymous request belongs to nobody and is
acted for by name, as every seat once was, until the first guest to act for it becomes its owner.
A browser signed in to an account (ADR 0068) carries the `bingle_session` cookie instead, and its
seats are the account's; see *Accounts* below. `POST /api/guest` makes a guest for a script (`201 {key}`; `429` past 60 an hour from one address);
an unknown or expired bearer key is `401`. A browser never calls it: its first state-changing
request from bingle's page makes its guest and sets the cookie. A state-changing request proved by
the cookie must carry the header `X-Bingle-Session` (bingle's page sends it; a cross-site form
cannot), or it is `403`. A key unused for `BINGLE_GUEST_IDLE` (90 days) stops working.

Position documents appear as `state` (full: `cells` = stacks bottom-to-top,
`reserves`, `ply`) next to the legacy `board_state` (position → top piece).

## Getting started with curl

A game of Hex on the 9×9 board against the built-in random bot, from nothing. Every game is played
the same way: ask for the legal moves, send one back by its notation.

**1. Find a game, and how its moves are written.** `GET /api/game-defs` lists every game; one game's
description has its `rules` and its `notation_help`.

```sh
B=http://localhost:8080
curl -s $B/api/game-defs                 # [{"id": "hex-9", "name": "Hex (9×9)", "seats_required": 2, …}, …]
curl -s $B/api/game-defs/hex-9           # {"rules": […], "notation_help": ["Place a piece: just name the square.", …], "options": […], …}
```

**2. Become somebody.** A guest key says which seats are yours. Send it with every request.

```sh
KEY=$(curl -s -X POST $B/api/guest | jq -r .key)    # {"key": "bgg_…"}
A="Authorization: Bearer $KEY"
```

**3. Create the game.** With `opponent` a bot fills the other seat and the game starts at once.
Without it the game waits for a second player, who joins with
`POST /api/games/{code}/join {"player_name": "Ben"}` and their own key.

```sh
curl -s -X POST -H "$A" $B/api/games -d '{"game_def_id": "hex-9", "player_name": "Ana", "opponent": "random"}'
# {"room_code": "5SU9GG", "seat": 1, "color": "red", "status": "active"}
CODE=5SU9GG
```

**4. See whose impulse it is, and what they may do.** `impulse_seat` is the seat to act; the legal
moves are that seat's.

```sh
curl -s -H "$A" $B/api/games/$CODE/state
# {"state": {"v": 2, "cells": {}, "ply": 0}, "impulse_seat": 1, "status": "active", "move_seq": 0, "winner_seat": null, …}
curl -s -H "$A" $B/api/games/$CODE/selections
# {"seat": 1, "ply": 0, "made": [], "options": [{"notation": "a1", "action": "place", "piece": "stone", "to": "a1", "gestures": […]}, …], "complete": false}
```

**5. Play a move.** `player_name` says which of your seats is moving. The bot's reply comes back in
the same answer, under `bot_moves`, and `state` is the position after it.

```sh
curl -s -X POST -H "$A" $B/api/games/$CODE/moves -d '{"player_name": "Ana", "notation": "d4"}'
# {"move": {"seq": 1, "seat": 1, "notation": "d4", …},
#  "state": {"state": {"cells": {"c1": [{"piece": "stone", "color": "blue"}], "d4": [{"piece": "stone", "color": "red"}]}, "ply": 2},
#            "impulse_seat": 1, "status": "active", "move_seq": 2, …},
#  "bot_moves": [{"seq": 2, "seat": 2, "notation": "c1", …}]}
```

**6. Look at the board.** `observe` draws it as text and lists your moves when it is your impulse.

```sh
curl -s -H "$A" "$B/api/games/$CODE/observe?player_name=Ana" | jq -r .board_text
#    a   b   c   d   e   f   g
#  1 .   .   bS  .   .   .   .
#  2   .   .   .   .   .   .   .
#  3     .   .   .   .   .   .   .
#  4       .   .   .   rS  .   .   .
#  …
```

**7. Play on until `status` is `finished`**, then read `winner_seat` and `end_reason` (with no winner, `drawn_seats`
lists the seats that shared a draw while the others lost, and `all_lost` says every seat lost; with neither, every seat
drew: ADR 0133), or give up with
`POST /api/games/{code}/resign {"player_name": "Ana"}`. `GET /api/games/{code}/moves` is the record.
Against a person, wait for their move by polling `state` or by listening on `GET /ws/{code}`.

When something is wrong the answer says so:

```sh
curl -s -X POST -H "$A" $B/api/games/$CODE/moves -d '{"player_name": "Ana", "notation": "z9"}'
# 400 {"error": "state: cannot parse move \"z9\" in this game's notation"}
curl -s -X POST $B/api/games/$CODE/moves -d '{"player_name": "Ana", "notation": "a1"}'      # no key
# 403 {"error": "session: that seat is somebody else's (it was taken in another browser)"}
```

## Accounts (`/auth`, ADR 0068)

| Method & path | Body | Response |
|---|---|---|
| `POST /auth/signup` | `{handle, email, password, invite?}` | `202 {status}`: a link to confirm the address is mailed. `400` a bad handle, address or password (10–256 characters); `409` the handle is taken; `403` signing up is closed or the server has no mail; `429` too many tries. An address that is an account's already gets the `202` and no mail |
| `POST /auth/confirm` | `{token}` (from the mailed link, `/account/confirm?t=`) | `{handle}`; `400` used or too old (48 hours) |
| `POST /auth/login` | `{handle, password, token?}` or `{code}` | `{kind, handle, display_name, must_change_password?}` and the `bingle_session` cookie; `401` the handle or the password is wrong (one answer for both); `403` not confirmed yet; `429` too many tries (10 a minute per address, 10 per 15 minutes per handle). The browser's guest, if it was one, becomes the account's. With `token: true` (a client that is not a browser, ADR 0138), no cookie: `{token: "bgs_…", expires, me}`, or `{second_factor: true, pending}` for an account with a second factor; a guest key sent as the bearer becomes the account's, and stops working. With `{code}` in place of the handle and the password (the sign-in code of a client's setup file, `bgc_…`, ADR 0151): `{token, expires, me}` whether `token` is set or not, and no second factor asked for; `401` for a code that was spent, is over 24 hours old or was never one |
| `POST /auth/logout` | | ends this session |
| `POST /auth/password` | `{old, new}` | a new session cookie (with a session token: `{token, expires, me}`, a new one); every other session of the account ends |
| `GET /auth/me` | | `{kind: "account"\|"guest"\|"anonymous", handle?, display_name?, must_change_password?, second_factor?, recovery_codes_left?, needs_second_factor?, password?, linked?, providers?: [{id, label}], accounts, signup, caps?, account_caps?, tour_seen?, announcements?, language, language_choice?, translation?, translate_chat, time_zone?, time_zone_choice?, browser_time_zone?}`: `account_caps`, for a guest or newcomer, is what an account may do here; `tour_seen`, that this guest or account has skipped or finished the welcome tour (ADR 0139); `announcements`, the ids of the announcements waiting for it, oldest first: published after it was made, not withdrawn and not yet closed (ADR 0155), absent when none is; `language`, the interface's language for this request, and `language_choice` the one chosen, absent for the browser's own (ADR 0141); `translation`, that chat can be shown here in `language` (the server has a translation service and this browser holds `translate`), and `translate_chat` the switch for it (ADR 0143); for an account, `time_zone`, the IANA time zone its times are told in: `time_zone_choice`, the one it chose, else `browser_time_zone`, the one its browser last sent; absent with neither, when its mail is in UTC (ADR 0171) |
| `POST /auth/tour-seen` | | `{tour_seen: true}`: the welcome tour is seen, and the main page does not offer it again. A browser's first request makes its guest, so a newcomer's is marked too; `401` from a client that is nobody |
| `POST /auth/announcements-seen` | `{ids}`: the announcements the card showed | `{announcements}`: those still waiting. An id that is no announcement is passed over; `401` from a client that is nobody |
| `POST /auth/language` | `{language}`: a language's code (`en`, `es`, `fr`, `de`, `pt-BR`, `zh-Hans`, `ja`, `ko`, `ru`, `ar`), or `""` for the browser's own | `{language, language_choice?}`: an account keeps it, and the browser keeps it in the `bingle_lang` cookie (ADR 0141); `400` no such language |
| `POST /auth/translate` | `{on}`: chat shown in the reader's language, or as written | `{translate_chat}`: an account keeps it, and the browser keeps it off in the `bingle_translate` cookie (ADR 0143) |
| `POST /auth/time-zone` | `{time_zone}`: an IANA time zone (`Europe/Paris`), or `""` for the browser's own | `{time_zone?, time_zone_choice?}`: the zone in force and the one chosen. For an account; its times on the page and in mail are told in it (ADR 0171); `400` not a time zone |
| `POST /auth/browser-time-zone` | `{time_zone}`: the IANA time zone the browser is in | `{time_zone?, time_zone_choice?}`: kept for an account's mail when it chose none; the page sends it only when it is not `browser_time_zone` already; `400` not a time zone |
| `POST /auth/second` | `{code}` or `{recovery_code}`, and `pending?` | the second step of a sign-in (ADR 0069): after a password answered `{second_factor: true}` and the `bingle_login` cookie (five minutes, five wrong codes). With the `pending` of a token sign-in instead of the cookie, `{token, expires, me}`. `401` a wrong or spent code, or the sign-in ran out |
| `POST /auth/client` | `{code}` | a client trades the code of a link that opened it (ADR 0163). An account's code (`bgc_…`, as `POST /auth/login {code}` takes it): `{token, expires, me}`, a session of the client's own. A guest's (`bgj_…`): `{guest_key}`, a new key of that guest. Nothing is merged, whatever the bearer: a link can come from anybody's page. `401` for a code that was spent, is over a minute old (a day, for a setup file's) or was never one; `429` past 30 guests' codes an hour from one address. Under `/auth`, so a closed server lets a client that is not signed in reach it |
| `POST /auth/totp/setup` | `{password}` | `{secret, uri, qr_svg}`: a key for an authenticator app, not yet in use; `qr_svg` is the link as a QR code (ADR 0074) |
| `POST /auth/totp/enable` | `{code}` | `{recovery_codes: [ten], me}`: on, a new session cookie, every other session ended |
| `POST /auth/totp/disable` | `{password, code \| recovery_code}` | off; a new session cookie |
| `POST /auth/recovery` | `{password}` | `{recovery_codes}`: ten new ones, the old ones gone |
| `POST /auth/forgot` | `{who}` (a handle or an address) | `202` whether or not there is such an account; a reset link (an hour, once) is mailed if there is |
| `GET /auth/oidc/{id}/start` | `?return=` (a path), `?link=1` (signed in: link to this account) | to the provider (ADR 0070), with a `bingle_oidc` cookie |
| `GET /auth/oidc/{id}/callback` | the provider's `code` and `state` | to the `return` path signed in; to `/login?second=1` for a second factor; to `/signup?provider=` to choose a handle; to `/login?error=` (or `/account?error=`) otherwise |
| `POST /auth/oidc/finish` | `{handle}` | `{me, return}`: the account a provider vouched for, signed in |
| `POST /auth/oidc/unlink` | `{provider, password}` | the account, no longer signing in with it; `400` if it is the last way in |
| `POST /auth/handle` | `{handle}` | the account, renamed; the old handle is held for it for 30 days (`409` a handle that is taken or held) |
| `GET /auth/sessions` | | `{sessions: [{id, created_at, last_seen_at, agent, current?}]}` |
| `POST /auth/sessions/end-others` | | every other session of the account ends |
| `GET /auth/admin/events` | | `{events: [{at, account?, kind, detail?}]}`: the latest 200 of the audit log (the admin group) |
| `GET /auth/tokens` | | `{tokens: [{id, name, scopes, created_at, last_used_at?}], scopes}`: the account's API tokens (not through a token) |
| `POST /auth/tokens` | `{name, scopes}` | `201 {token}`, shown once |
| `DELETE /auth/tokens/{id}` | | the token stops working |
| `GET /auth/admin/caps` | | `{mode, signup, caps: [{capability, user, guest}], limits: [{class, kind, per_minute}], drift}` (the admin group, signed in, never a token) |
| `PUT /auth/admin/caps` | `{class, capability, allowed}` | the matrix, changed |
| `GET /auth/admin/settings` | | `{dm_days}`: how many days a direct message is kept, 60 unless set (the admin group, signed in, never a token; ADR 0168) |
| `PUT /auth/admin/settings` | `{dm_days}` | the settings, changed and in the audit log (`setting-changed`); `400` outside 1 to 365 |
| `POST /auth/admin/invites` | | `201 {code, path, expires}`: an invitation to sign up, a week, once (`BINGLE_SIGNUP=invite`) |
| `GET /auth/admin/announcements` | | `{announcements: [{id, title, body, published_at, withdrawn?, pictures?}]}`: every one, newest first |
| `POST /auth/admin/announcements` | `{title, body}`: a line of at most 120 characters, and Markdown of at most 20000; or a `multipart/form-data` form of `title`, `body` and `pictures` files, PNG or JPEG, each named as the body shows it (letters, digits, `.`, `-`, `_`, ending `.png`, `.jpg` or `.jpeg`) | `201 {id, title, body, published_at, pictures?}`: published now, with its pictures (ADR 0155); `400` without a title or body, or a picture badly named or not a PNG or JPEG; `413` more than 12 pictures, or one over 1 MiB, or 4 MiB in all |
| `POST /auth/admin/announcements/{id}/withdraw` | | the announcement, `withdrawn: true`: offered and listed no more; `404` none |
| `POST /auth/admin/announcements/{id}/delete` | | `204`: deleted for good, with its pictures and who has seen it; `404` none |
| `POST /auth/reset` | `{token, password, code? \| recovery_code?}` | a new password, every session ended; an account with a second factor needs its code (`401` without) |

**Capabilities** (ADR 0071). Each class (guest, user; administrators may do everything) holds a
set of capabilities, and a request that needs one it lacks is `403`; one past its class's limit per
minute is `429` (MCP's tools count towards limits of MCP's own: [mcp.md](mcp.md)). `GET /auth/me` lists the browser's `caps`. On a server in `closed` mode an API
request from anybody not signed in is `401`, outside `/auth`. **API tokens** (`Authorization: Bearer
bgl_…`, made on the account page) act as their account within their scopes (`play`, `create_game`,
`read_metrics`), never with an administrator's powers. **Session tokens** (`Authorization: Bearer
bgs_…`, from a sign-in with `token: true`, ADR 0138) are a native client's session: the whole account,
as a browser's cookie is, with no `X-Bingle-Session`. They are listed in `/auth/sessions` under the
client's `User-Agent`, and end as a browser's session does: signing out, ending the others, a new
password, or 14 days unused (90 at most). An ended one is `401`.

An account whose password must be changed (a seeded or command-line one) gets `403` for any
state-changing request outside `/auth` until it does; so does an administrator without a second
factor, except on a genuine loopback connection. Five failures in a quarter of an hour (passwords
for a handle, codes for an account) lock it for a minute, doubling, an hour at most (`429`).

## Guests and "My games" (ADR 0072)

| Method & path | Body | Response |
|---|---|---|
| `GET /api/me/deals?game_def_id=` | | `{deals: [{seed, won, moves, chosen?, room_code, ended_at}]}`: a signed-in account's finished games of one game of patience, the latest first (at most 200), with the seed each was dealt from; `moves` of a won game is its score. A guest gets `403` (see *Seeds* below) |
| `GET /api/me/games` | | `{games: [{room_code, game_def_id, name, status, seats, updated_at}]}`: the games the asker (a guest or an account) has a seat in, the latest first, at most 60, finished and waiting ones included (`seats` are the names played under, not indices) |
| `GET /api/guest/key` | (the page's header, the guest cookie) | `{key, link}`: this browser's guest key, to copy to another device; `409` for a browser that is not a guest |
| `POST /api/guest/adopt` | `{key}` | this browser becomes that guest, its own merged in (a signed-in account takes the guest in instead); `400` for any key that does not work, `429` past ten tries an hour |
| `POST /api/guest/rotate` | | a new key in the cookie; every copy of the old one stops working; the seats stay |
| `POST /api/guest/discard` | | the guest's key stops working; this browser's next action makes a new guest |

A seat in a game's answer and its state events carries `handle` (an account holds it) or `guest`
(a guest does), and, in `GET /games/{code}`, `yours` when it is the asker's; so does a chat line
(`handle`, `guest`). A chat line the server wrote, such as a badge announced, has `server: true`
and no seat. A name that is an account's handle, or a reserved one, is `409` for anybody but
that account.

## Games

| Method & path | Body / query | Response |
|---|---|---|
| `GET /tournaments` | | `{tournaments:[{id, name, game_def_id, game_name, format, status, clock_seconds, clock_increment_seconds?, games_per_pairing, rated, pie_rule, min_players, max_players, rounds?, players, organiser, current_round, total_rounds?, created_at, started_at?, ended_at?, real_time?, starts_at?, check_in_seconds?, round_break_seconds?, first_move_seconds?, next_round_at?}]}`: open for entries first, then running, then the rest; drafts only for who runs them |
| `POST /tournaments` | `{name, description?, game_def_id, format (round_robin, swiss, elimination), clock_seconds, clock_increment_seconds?, games_per_pairing? (1 or 2; default 2), rated? (default true; a prototype cannot be rated, and defaults to false), pie_rule? (default true), min_players?, max_players?, rounds? (Swiss), real_time?, starts_at? (RFC 3339), or zone and local_starts_at? (a wall time, `2026-03-29T14:30`, in that IANA zone; ADR 0171), check_in_seconds? (60 to 86400; default 900), round_break_seconds? (0 to 3600; default 60), first_move_seconds? (at least 10, shorter than the clock; default 120 or half the clock)}` | `201` and the tournament, a draft. Needs `create_tournament` |
| `GET /tournaments/{id}` | | the fields above and `description?, end_detail?, standings:[{handle, withdrawn?, checked_in?, place?, score, played, won, drawn, lost, buchholz?, sonneborn_berger, seed?, out?}], bracket?:[{round, matches:[{first?, second?, scores?, winner?, bye?, done}]}], schedule:[{round, games:[{first, second?, room_code?, done, scores?, reason?}]}], you:{entered, withdrawn?, organiser, checked_in?, out?, game?}` |
| `PUT /tournaments/{id}` | the same as `POST` | a draft's new settings. The organiser's |
| `POST /tournaments/{id}/open` | | a draft opens for entries. The organiser's |
| `POST /tournaments/{id}/enter` | | enters the caller's account. Needs `enter_tournament` |
| `POST /tournaments/{id}/check-in` | | checks the caller in to a real-time tournament, during its check-in. Needs `enter_tournament` |
| `POST /tournaments/{id}/leave` | `{handle?}` | the caller leaves, or the organiser removes `handle`; in a running tournament that forfeits their games (below) |
| `POST /tournaments/{id}/start` | | closes the entries and plays round 1. The organiser's. A real-time tournament starts by itself, and answers 409 |
| `POST /tournaments/{id}/abandon` | | ends it, and its games with no result. The organiser's; an administrator may do all the organiser may |
| `GET /game-defs` | | `[{id, name, seats_required, description, board_width, board_height, family, version, designers?, publisher?, tutorials?, private?, clients?, withdrawn?, arranges?, digest}]` (`arranges` says positions of the game may be laid by hand, by `POST /game-defs/{id}/arrange`, below; `withdrawn` marks a game no longer offered for a new game, which a list to choose from leaves out: it stays listed to name the games already made of it, which play on, and making a new one by any endpoint answers `400`, ADR 0177; `version` is the game's semantic version: below 1.0.0 is a beta, unless `prototype` is set, when each version of the rules is listed as a game of the family and `version` says which: ADR 0098; `tutorials` how many tutorials are offered with this game; `private` marks a game built from the private overlay: ADR 0140; `clients` names the clients other than the web page it has files for, below; `digest` is the `ETag` of the game's description, next, so a client that keeps what it made from one asks again only when it is another) |
| `GET /game-defs/{id}` | | full description, its SHA-256 as its strong `ETag` (`If-None-Match` answers `304`) (`start` is the starting position, of a fixed sample for a game set up anew at each table: it never changes (ADR 0164); `preview`, when the game starts empty, a sample game in play for pictures; `sample_view`, for a game whose table is not a board, a game in progress in the shape of a state's `ext.view`): `rules`, `notation_help`, `board` (positions with layout, regions, borders, and `boards?`, each board's `positions` for a game played on several side by side, as Alice chess is: the rules see one board, and a client draws each as its own), `pieces`, `extra_colors?` (the colors a piece may have that no seat plays, in the definition's order: a client that paints an unknown color by seat paints these after the seats', ADR 0154), `pools`, `actions`, `opening`, `win_rules`, `endings?` (the game's own end reasons, or `reason:detail`, as the words that follow "won" or "a draw": `{"count": "on rings"}`; the platform's reasons are not in it, ADR 0150), `goals?` (the regions each seat must connect, as data: `[{seat?, type: connect, regions?, of?, touch?, tag?, piece?}]`, Hex's `{seat: 1, type: "connect", regions: [["top", "bottom"]]}`; a client skips a type it does not know), `scores`, `default_clock_minutes?`, `private?`, `clients?` and `withdrawn?` (as in the list) |
| `GET /game-defs/{id}/setup-catalog` | | what the setup page's picker draws, for a game whose description says `setup_catalog: true`: `{tabs:[{id, label, items:[{kind, id, name, option, value?, group?, budget?, …}]}], presets:[{id, name, game_def_id, options}], swaps?, tokens?, homebrew?}`. An item's `option` and `value` are what to send in `options` to choose it (`true` where it has no `value`). Those of `tokens` are items too, each with `slots`: what to send for one is a map from each slot's `id` to the position it lies on (an `area-choice`), or to a list of up to `max` different ones where the slot has a `max`, no two slots on the same one. Such an item may say where they can lie: `areas`, the ids of the layout's positions that may be named, and `barred`, those of them that may not while a faction is at the table, by its `value` (`{"north": ["harbor"]}`, for one that begins there). `homebrew` is an item too, a switch whose own `items` may be chosen only while it is. `404` for any other game |
| `POST /game-defs/{id}/arrange` | `{options?, position?, seat?, changes?: [{do, …}], play?}` | `{game_def_id, position, state, seat, kit, moves?}`: a position laid by hand ([below](#a-position-laid-by-hand)), for a game the list says `arranges` of (`400` for any other, and for a change that cannot be made, in words for the player). Nothing is kept on the server. Needs `play` |
| `GET /setup-profiles?family=` | | `{profiles:[{id, name, owner, mine, shared, game_def_id, options}]}`: the caller's own saved setups for that family of games, then up to 100 that others shared. Open to guests |
| `POST /setup-profiles` | `{name, game_def_id, options, shared}` | an account saves a setup, replacing its own of the same name (any case). `name` up to 40 characters; `options` must make a game of `game_def_id`, else `400`. `403` for a guest; `409` past 30 per family |
| `DELETE /setup-profiles/{id}` | | `204`. The owner's to do, or an administrator's (signed in by hand) for a shared one. `403` for a guest, `404` for anyone else |
| `GET /game-defs/{id}/guide` | | the rules guide as Markdown pages `{game, generated?, tabs:[{id, title, markdown}]}` — the game's own, or one generated from its definition (`generated: true`) |
| `GET /game-defs/{id}/assets/{path}` | | a file of the game's guide (images); the server draws none of its own (a guide's map of an areas board is drawn by the game's page script, `figure:` in [dsl.md](dsl.md)). Served inert (`Content-Security-Policy: sandbox`, `nosniff`); `404` for anything outside the module's files |
| `GET /game-defs/{id}/clients/{client}` | | `{game, client, files:[{path, size, sha256, content_type}]}`, in path order: the files `client` (`bingle-3d`) draws the game with, from its install pack ([packs.md](packs.md#clients), ADR 0147). The server never reads them. `404` for a game with no files for that client |
| `GET /game-defs/{id}/clients/{client}/files/{path}` | | one of them, sent from the disk. Its `sha256` is its strong `ETag`: `If-None-Match` answers `304`, and `Range` and `If-Range` are served. Inert (`Content-Security-Policy: sandbox`, `nosniff`) and an attachment. `404` for a path not in the index; `500` if the file changed on the server's disk after it was listed |
| `GET /client` | | `{builds: [{platform, version, file, size, sha256, api?, signature?}]}`: the builds of the bingle-3d client this server offers, for each platform the newest it has that can use its API ([client-builds.md](client-builds.md), ADR 0151). `signature` is the 88 base64 characters of the `<archive>.sig` file beside the archive, when the folder has one in the right form: **not the server's word**, which checks nothing and holds no key, and only a client with the project's public key can tell if it is genuine. `404`, like the two below, on a server with no `BINGLE_CLIENT_BUILDS` |
| `GET /client/files/{file}` | | one build's archive, sent from the disk as a client's file is: its `sha256` its strong `ETag`, `Range` served, an attachment. `404` for a file not on offer; `500` if it changed on the server's disk after it was listed |
| `POST /client/setup` | | `bingle-3d-setup.toml` (`application/toml`, `Cache-Control: no-store`): `format`, `server` (the address the request came to) and, for a signed-in account, `name` and a `sign_in_code` for `POST /auth/login`; for a guest, its `guest_key`; with `BINGLE_TLS_SELFSIGNED`, `certificate_sha256`. `403` for an API token, an account whose password must be changed and an administrator with no second factor yet; `429` past ten an hour for an account |
| `POST /client/download` | `{file}` | `{url, setup}`: where to download that build of bingle-3d with the asker's setup file beside the program (ADR 0174): `/api/client/download/{ticket}`, good once within a minute (`setup` true), or the published archive's address for a request with nobody behind it. As `POST /client/setup` for who may ask; `404` for a build not on offer |
| `GET /client/download/{ticket}` | | the archive with the setup file in it (an attachment, `Cache-Control: no-store`, no `ETag`, no ranges). It is not the published build and claims neither its hash nor its signature. `404` once used or after a minute; `503` while a tar's prefix is still being made |
| `POST /client/code` | | `{code}`: a code for a link that opens the client at a game (`bingle-3d://join?…`, ADR 0163), good once, within a minute, for `POST /auth/client`: `bgc_…` for a signed-in account, `bgj_…` for a guest. It is minted only by this `POST` from the page. `403` for an administrator, an API token, a request with nobody behind it, and as for the setup file; `429` past 30 an hour for a player |
| `GET /game-defs/{id}/web` | | the web page's look for the game's family (its `web.yaml` as JSON, [ADR 0124](decisions/0124-the-server-says-what-things-are-clients-decide-how-they-look.md)): how the page draws it, never what it is. Other clients need not read it. `{}` for a game without one; `404` for an unknown game |
| `GET /game-defs/{id}/tutorials` | | `{family, tutorials:[{id, kind, title, summary?, order?, series?, game, steps, done?}]}` — the tutorials offered with this game (those of its family, but for any marked `variant_only` for another of its variants), rules first, then strategy, then variant tutorials, a series' in its order; `done` when the signed-in account has finished it; an empty list for a game without any ([tutorials.md](tutorials.md)) |
| `GET /game-defs/{id}/tutorials/{tutorial}` | | one tutorial with its steps, as written ([tutorials.md](tutorials.md#the-format)), and `guide`: one entry per step, `{play_gestures?: [[{kind, value}]], show_state?}` — the selections each of the learner's moves is made of (a client points the learner at them its own way) and the position a step with `show` depicts, as the learner sees it; `next: {id, title}`, the tutorial after it in its series, if any; `404` if unknown |
| `POST /tutorials/done` | `{room_code}` | `{recorded}`: the signed-in account has finished the tutorial the room plays, kept for `done` above. Recorded only when every move of the script has been played; `false` for a guest, whose browser keeps its own; `403` when the room's learner is someone else |
| `POST /tutorials` | `{game_def_id, tutorial, player_name}` | as `POST /games`: a room for the tutorial, on the game it names, from its start (seeded, its `setup` played), with `player_name` in the learner's seat and in every other seat as `player_name · <seat>` for the scripted replies. The room's `GET /games/{code}` says `tutorial: "family/id"`; it is left out of `GET /games` and `/me/games`, and turn notifications are refused (`409`). Needs `play`; counts towards the limit on making games |
| `GET /bots` | | `[{id, label, description}]` |
| `GET /puzzles` | `?game_def_id=&max_win_in=` | `[{id, game_def_id, title, impulse_seat, win_in, plies, tps?, state}]` — positions where the side to move wins by force |
| `GET /puzzles/{id}` | `?reveal=1` adds `first_moves` and a `solution` line | one puzzle; `404` if unknown |
| `GET /games` | `?limit=` (60 max), `?family=` (one game's), `?open_seats=1` (those not started, with a seat free) | `{games: [{room_code, game_def_id, name, family, status, lobby?, seats, open_seats, players[{seat,color,name,bot}], impulse_seat, move_seq, updated_at}]}` — every unfinished game |
| `GET /bot-guide` | | the guide to the bots as Markdown (its drawings under `/bot-guide/assets/`) |
| `GET /here` | | `{people: [{address, name, since, seen}]}` — the accounts that have said they are here lately, by handle (accounts only) |
| `POST /here` | `{here?}` (`false` leaves) | `{address, people[...]}` (accounts only) |
| `POST /dm` | `{to, text}` | the message `{id, from, name, to, text, at}` (accounts only): to a friend, whether or not they are here; it waits for them (ADR 0169). The answer is the same for a friend who is away and one who is hidden. Anybody else is a `403`, the same whether the address is nobody's or somebody's, here or not |
| `POST /dm/history` | `{with, before?, after?, limit?}` | `{messages: [...]}`, oldest first: the latest `limit` (100 unless fewer are asked for, 200 at most), those before the message `before` for reading further back, or the first after the message `after`. A message the other wrote has `translation`, `{lang, from, text}`, in the reader's language once it has been made (ADR 0143); asking also asks for the latest 20 that have none, which arrive as `dm-translation` events. Translations are kept with their message. A correspondence that does not exist, or that a block hides, is `{messages: []}`; a negative number is a `400` |
| `POST /dm/threads` | `{}` | `{address, threads: [{with, name, last_id, last_at, text, count, unread}]}`: `count` is how many messages are kept, and `unread` how many of the other's come after the last this account read, on any device |
| `POST /dm/read` | `{with, id}` | `{ok}` — the correspondence is read up to the message `id`, never back and never past its latest message; the account's other pages are told by a `dm-read` event. A correspondence that does not exist, or that a block hides, is answered the same and nothing changes; an `id` that is not a message's (`0` or less) is a `400` |
| `POST /dm/call` | `{to, join}` | `{ok}` — ring (or answer) somebody, or hang up |
| `POST /dm/signal` | `{to, kind, data}` | `{ok}` — one WebRTC message for the person being called |
| `GET /ws-dm` | (the session: its cookie, or a session token as `Authorization: Bearer`) | pushes `ready`, `dm`, `dm-read`, `dm-translation`, `dm-call`, `dm-rtc`, `badge` and `friends` events for that account (`dm-read`, `{with, last_read_id, unread, last_id}`, is one of its pages reading a correspondence: `unread` counts the other's messages after `last_read_id` up to the message `last_id`) (`dm-translation`, `{id, lang, from, text}`, is a message written to it in its reader's language, as a game's `chat_translation`; while this socket is open, the messages written to the account are put into its language) (a badge it just earned: `{badge, name, description, room, game, hidden?, against}`, see [badges.md](badges.md)) |
| `POST /games` | `{game_def_id, player_name, seat?, opponent?, seat_bots? (`{"2": "random"}`: a bot in chosen seats; the rest stay open), lobby? (wait for the host's `start` even with every seat filled), move_time_seconds?, clock_seconds?, clock_increment_seconds?, rated?, card_set? (a themed set of cards for the table — see below), options? (setup choices — see below), start_tps?, start_state?, start_seat?, seed? (deal a game of patience from this seed — see below)}` | `{room_code, seat, color, status, bot_moves?}` |
| `GET /config` | | `{public_url}`: the configured `BINGLE_PUBLIC_URL` ("" when unset) |
| `GET /announcements` | | `{announcements: [{id, title, body, published_at, pictures?}]}`: every announcement published and not withdrawn, oldest first, for anybody (ADR 0155). `body` is Markdown in the words its administrator wrote, not translated: its slides are split by a line of `---` after a blank line, and it shows its `pictures` by name (`![a game](game.jpg "caption")`) |
| `GET /announcements/{id}/pictures/{name}` | | one picture of an announcement not withdrawn, PNG or JPEG; `404` none |
| `POST /bot-matches` | `{game_def_id, bots, options?, delay_ms?}`: a room where built-in bots hold every seat (`bots`: one id from `GET /bots` per seat, in seat order; in a game of two seats `bot_a` and `bot_b` may name them instead; `options` as in `POST /games`) and play each other at a watchable pace (`delay_ms` between moves, default 700, kept within 150 ms – 10 s); open it as a spectator (`/games/{code}/join` with role spectator, or the WebSocket). Stops when the game ends, after 2 minutes with nobody watching, or at the move cap; at most 12 run at once | `{room_code, status}` |
| `POST /games/import` | `{text, game_def_id?, player1?, player2?}`: load a PTN document or a plain move list into a new room (full history; the rules engine validates every move, an illegal one is reported by number; a `[TPS]` header sets the start) | `{room_code, game_def_id, status, moves, players}` |
| `GET /games/{code}` | | `{game_def_id, status, seats[{seat,color,name,label,bot}], impulse_seat, move_seq, winner_seat, drawn_seats?, all_lost?, end_reason, end_detail, move_time_seconds, clock?, impulse_deadline, server_time, draw_offer_seat, start_state?, start_impulse_seat?, seed?, start_chosen?, lobby?, host_seat?, invite_url}` |
| `POST /games/{code}/join` | `{player_name, role: player\|spectator, seat?, seat_code?}`: `seat` asks for a particular open seat (`409` if taken); a player already seated keeps theirs; `seat_code` is an invite-only game's (see *Seat codes*) | `{role, seat, color, status}` |
| `POST /games/{code}/bots` | `{player_name, bot, seat?}`: a seated player fills the lowest open seat (or `seat`) of a **waiting** game with a built-in bot, named after the seat's faction/color and its kind (`Black Goat (MCTS)`); a game without a lobby starts when the last seat fills | `{seat, name, color, bot, status}`; `403` not seated, `409` full or already started |
| `POST /games/{code}/start` | `{player_name}`: the **host** begins a game waiting in its lobby; every seat must be filled | `{status, lobby, host_seat, move_seq, impulse_seat}`; `403` not the host, `409` seats open / already started |
| `POST /games/{code}/seat` | `{player_name, seat}`: before the game starts, move to an open seat | as `start`; `409` seat taken |
| `POST /games/{code}/leave` | `{player_name}`: give up your seat before the game starts (the host role passes to the next human) | as `start` |
| `POST /games/{code}/remove` | `{player_name, seat}`: the host clears another seat (a person or a bot) before the game starts | as `start`; `403` not the host |
| `POST /games/{code}/seat-faction` | `{player_name, seat, faction}`: in a game whose seats are factions chosen at setup (its `seat-choice` option), before the game starts, anyone at the table changes the faction (one of that option's choices) of an **open** seat — a faction played from another open seat changes places with it; the factions of seats a player or bot holds stay. The game takes the id of the new table (a derived game, `base~…`) and a fresh start position | as `start`; `409` seat taken / faction held by a taken seat / game started / game without factions, `400` unknown faction |
| `GET /games/{code}/reactions` | `?player_name=`: the reactions of your faction (`abilities[{id,name,text,held}]`; `held` is false until the spellbook is earned — the choice below can be made earlier), when the game asks you about them — the choice for each reaction, by ability id (`choices{<id>: {targeted, ask_all, ask_seats}}`; Madness starts with every box ticked, the others with `targeted` only — `ask_always` marks the reaction that asks every time until you say otherwise); `targeted`, `ask_all` and `ask_seats` at the top level are the choice for any reaction not set apart —, the seats that may name (`others`) and the reaction waiting for your answer (`pending {seat, trigger, ability, targeted}`); `fixed` when the choice cannot be changed (a tutorial room, which asks every reaction) | settings; `403` not a player |
| `PUT /games/{code}/reactions` | `{player_name, ability?, targeted?, ask_all?, ask_seats?}`: a person's reactions are **declined for them** unless they ask to be asked — `targeted` when an action is aimed at them (on by default), `ask_all` after any other player's action, `ask_seats` after those seats' actions. Fields left out keep their value. With `ability` (an id from `abilities`; `400` for any other) the choice is for that reaction alone — the Crawling Chaos' Madness and the Unspeakable Oath can differ —; without it, it is made for every reaction. A reaction already waiting is declined at once unless one of these asks for it. Built-in bots are always asked; an AI client that joins over MCP starts with `ask_all`. The earlier body `{all?, seats?}` (what to *pass*) is still understood when none of the fields above is sent. `409` in a tutorial room, whose choice is fixed | settings; `409` fixed |
| `GET /games/{code}/autoplay` | `?player_name=`: your Auto-Play Timeout — `{seat, enabled, timeout_seconds, default_timeout_seconds (86400), deadline? (RFC 3339: when a bot will play, while it is your turn and the option is on), server_time}` | settings; `403` not a person at the table |
| `PUT /games/{code}/autoplay` | `{player_name, enabled?, timeout_seconds?}`: when it is your turn to act (a turn of your own or a reaction waiting for your answer) and nothing has happened in the game for `timeout_seconds` (60 – 31 536 000), a tactical bot plays the decisions of that turn for you. Off by default, 24 hours when on. Its moves are your moves, flagged `auto_play`. `400` for a timeout out of range | settings |
| `GET /games/{code}/chat` | `?after=ID&limit=N`: the latest messages (default 100), or those after `ID` | `[{id, seat (0 = spectator), color, name, text, at, translation?}]`: `translation` is `{lang, from, text}`, the line in the reader's language once it has been made (ADR 0143); asking also asks for the latest 20 lines that have none yet, as opening a socket does; they arrive as `chat_translation` events |
| `POST /games/{code}/chat` | `{player_name, text}`: say something (a seated player under their seat, anyone else as a spectator); ≤ 500 characters, bursts limited (`429`) | the message |
| `GET /chat` | the **global chat** of the home page; `?after=ID&limit=N` as the game chat. No game, no seat: everybody reads it | `[{id, name, text, at, translation?}]`, `translation` as the game chat's |
| `POST /chat` | `{player_name, text}`: say something to everybody; ≤ 500 characters, bursts limited (`429`); the latest 500 messages are kept | the message |
| `GET /notify/config` | whether email notifications are set up | `{enabled, from?}` (`from`: the sender address, so players can allow it) |
| `POST /notify/contact` | `{address, contact_id?, contact_secret?}`: ask to be mailed at an address. Without the id and secret a new contact is made (`contact_secret` is returned once); with them its address is changed. One confirmation link is mailed to the address, nothing else until it is followed. The address is never returned | `{contact_id, contact_secret?, status: pending\|verified\|stopped, masked, confirmation_sent, note?}`; `400` bad address, `403` wrong secret, `404` feature off, `409` the address was stopped |
| `POST /notify/contact/status`, `/resend`, `/forget` | `{contact_id, contact_secret}`: the state of the contact, mail the confirmation again (limited), delete it and every game setting that used it | as above; `403` wrong secret |
| `GET /games/{code}/notify` | `?player_name=`: the seat's setting, for the seat's owner (a guest; never an anonymous request) | `{configured, enabled, away_minutes, contact?: {status, masked}}`; `403` not the seat's owner |
| `PUT /games/{code}/notify` | `{player_name, contact_id, contact_secret, enabled, away_minutes}`: mail the seat when it is its turn (`away_minutes` 0: every time; N: only when the turn waited N minutes; at most 1440). For the seat's owner and, to switch on, a confirmed contact the caller owns | the setting; `403` not the owner or a bad contact secret, `409` address not confirmed or stopped |
| `GET /games/{code}/voice` | who is in the game's voice chat (see [voice.md](voice.md)) | `{peers: [{seat, name}]}` |
| `POST /games/{code}/voice` | `{player_name, active}`: a seated player joins the call (`active: true`, repeated every ~15 s as a heartbeat; a place lapses after 45 s) or leaves it | `{peers}`; `403` not a player |
| `POST /games/{code}/voice/signal` | `{player_name, to, kind, data}`: relay an `offer`, `answer`, `ice` or `retry` message (≤ 16 KB of JSON, ≤ 300 per 10 s) to seat `to`, delivered only to that seat's WebSocket | `{ok}`; `403` sender not in the call, `409` target not in it, `429` too fast |
| `GET /rtc/config` | the `iceServers` a voice call uses: STUN, and a TURN relay with credentials that expire after 6 hours when configured | `{ice_servers: [{urls, username?, credential?}]}` |
| `GET /games/{code}/state` | `?at_ply=N`: the position after N moves (0 = start) | `{board_state, state, impulse_seat, status, move_seq, ply, winner_seat, end_reason}`; `move_seq` and `ply` are both the moves played, a move being one impulse (ADR 0114): the turn of several selections a Blooms player or a Cthulhu Wars Move makes is one. A move's and the selections query's `ply` name it |

**A game against oneself.** `also_seats: [2, 3]` seats the creator in those seats
too (besides `seat`): each is a player of its own named after the creator and the
seat (`Alice · Black Goat`, at most 40 characters), so the game still has a
player for every seat — it starts at once when the table is full (or waits in the
lobby for the host's `start`). Moves are made with the name of the seat to move;
An unknown seat is a `400`.

**Setup options.** A game may list `options` in `GET /game-defs/{id}` — for
Cthulhu Wars `factions` (a `seat-choice`: which of the six cults sits in each
seat, in seat order, none twice) and `high-priests` (a `bool`). `POST /games`
takes their values as `"options": {"factions": ["ww","sl","gc","cc","ys"],
"high-priests": true}`; the game created has an id of its own, `base~choice`
(`cthulhu-wars-5p~ww-sl-gc-cc-ys-hp`), reported as `game_def_id` by
`GET /games/{code}` and accepted by `GET /game-defs/{id}` and `POST /games`
like any other (see [ADR 0028](decisions/0028-derived-games-and-setup-options.md));
`GET /game-defs` lists only the base games. Options that do not fit the
layout (wrong number of cults, a cult twice, an unknown key) are a `400`.
Cthulhu Wars takes whole packs as `bool`s (`dreamlands`, `azathoth`, …) and single
items as lists: `"neutral-units": ["gnorri", "hound-of-tindalos"]` and
`"neutral-books": ["shrivel"]`. One table has one id: every card of a pack named singly is that pack.
`"faction-pool"` lists more factions than seats, those in `factions` among them; `POST /games/{code}/seat-faction` then takes only
those, and a player may change their own seat too (the game's id says it, `-fp2f`, and `params.faction_pool` lists it). It needs `"lobby": true` to
mean anything: without a lobby the pool is ignored and the game starts with `factions`.

`status` is `waiting`, `active` or `finished`. `opponent` seats a built-in bot
in every other seat (the game starts immediately); `seat` chooses the
creator's seat; `move_time_seconds` gives each move a time limit — the player
to move loses on time when it runs out (the clock only runs while the game is
active, and is evaluated whenever the game is read or moved in).

**Tournaments** (ADR 0082) are for accounts and games of two seats. A round starts when the last game
of the one before ends. A game with no moves from one player forfeits on the clock and leaves ratings
alone; the server ends a game whose flag has fallen within about a minute, with nobody looking. A game
says which tournament it belongs to as `tournament: {id, name}`, and takes no Auto-Play. A player who leaves a running tournament forfeits their games in progress
(`end_reason: "forfeit"`) and any round-robin games still to come, is not paired again in Swiss, and what
they have played stands. An abandoned tournament ends its games with `end_reason: "abandoned"`, no
winner and no rating change. Standings are public, and worked out from the tournament's own record, so
they last after retention deletes the games. Retention leaves the games of a running tournament alone.

A **single-elimination tournament** (ADR 0185, `format: "elimination"`) seeds its players by their listed ratings, and the rest
at random after them. `bracket` has every round, those to come too, once it has started: a round's matches are in order,
its first two leading to the first of the next round, and `scores` are by `first` and `second` of the match. A match is
`games_per_pairing` games. A level match has up to two deciding games, one after the other, and then the better seed goes
through. A match in which nobody scored puts both players out (`done` with no `winner`), and so does a deciding game in
which nobody scored; the next opponent has a bye. `place` is by the round reached, and shared. A player who is out
cannot leave (`409`).

A **real-time tournament** (ADR 0090, `real_time: true`) has `status: "check_in"` for its `check_in_seconds` before `starts_at`, when entries are closed and players check in. It starts by itself at `starts_at`: whoever has not checked in is dropped, and with too few left it is abandoned, with `end_detail` saying so. Its games are real-time. A pairing's two games are played one after the other: the second is in the schedule with no `room_code` until the first ends, and a `{"type":"next_game","data":{player, room_code}}` event in the room the player was last in says it has started. A round's next round starts `round_break_seconds` after its last game ends, `next_round_at` meanwhile. While the player to move has not yet moved, the game's `real_time.first_move` says `{seat, by}`: missing it forfeits the game (`end_reason: "no_show"`), and if that was the first player and the other seat shows as disconnected, nobody scores (`end_reason: "no_shows"`). Either way a rated game leaves both ratings unchanged.

**The game clock.** `clock_seconds` plays the game with a chess clock instead:
a number gives every player that many seconds, a list of one time per seat
gives them their own (handicap play). It is for a game of two seats or more and not
together with `move_time_seconds`; running out forfeits at two seats, and at three or
more a tactical bot takes the seat for good (see [Real-time games](#real-time-games)); anything else is a `400`. Each player's
clock runs only while it is their turn — a move takes the time it took off the
mover's own clock — and the first player to run out forfeits, enforced the same
lazy way as a per-move limit. `GET /games/{code}` reports it as
`clock: {running, seats: [{seat, initial_seconds, seconds_left}]}`, the running
seat counting down to `impulse_deadline`; `move` and `state` events carry the same
object, and `get_observation`'s `seconds_left` follows it.

The API takes any time up to 30 days. The page offers 1 to 60 minutes and a few
longer times, and starts at the definition's `default_clock_minutes`, which
`GET /game-defs/{id}` carries when the game names one; the server never applies
it, so a game made without `clock_seconds` has no clock.

`clock_increment_seconds` (up to a day; it needs `clock_seconds`) adds that time to
a player's clock each time they hand the turn on, and the clock reports it as
`increment_seconds`. A turn of several decisions earns it once, a move the server
makes for a player does not earn it, and taking a move back removes it. A clock can
pass what it started with.

**Card sets.** `card_set` draws the cards of a game with a standard deck (`cards.standard`
in the game's definition) in a themed set, for everybody at the table: `ancient`, `amphibians`,
`fantasy`, `lovecraftian`, `atomic` or `classic-extended`. An unknown set, or a game whose deck cannot wear one, is a
`400`. `GET /games/{code}` reports it as `card_set`. It is fixed when the game is created and changes
how the cards look, never the notation: `blue-9` is still `blue-9`.

**Seeds.** A game of patience (`GET /game-defs/{id}`: `seeded`) is dealt from a seed, a whole
number, and the same seed deals the same cards ([ADR 0136](decisions/0136-a-deal-of-patience-has-a-seed.md)). `GET /games/{code}` reports
it as `seed`. Give it as `seed` to `POST /games` to play the deal again. A seed that is not a number, or one for a game that
is not dealt from one, or together with a start position, is a `400`. A game whose seed or start position
the player chose reports `start_chosen`. Such a game keeps no best score and earns no quick-win badge.
`GET /me/deals` is a signed-in account's history of its deals in one game.

**Rated games.** `rated: true` makes the game move both players' ratings when it
ends. It takes a signed-in account, a game of two seats, `clock_seconds` with the
same time for both, no bots, and the standard start; anything else is a `400`, as
is joining as a guest or as the account already in the other seat. Auto-Play answers
`409`. `GET /games/{code}` reports `rated`, each seat's
`rating: {rating, provisional}`, and once the game has ended `rating_status`
(`pending`, `rated`, `no_moves`, `daily_limit`, `void`, or `removed` by a moderator) and `rating_changes:
[{seat, before, after}]`; a `state` event with reason `rated` says the result has
been written. A game a player never moved in, and a game past 5 in 24 hours between
the same two accounts in one game family, change nothing.

| Endpoint | Returns |
|---|---|
| `GET /ratings` | `{games: [{family, name, players}]}`: the games with a leaderboard |
| `GET /ratings/{family}?limit=` | `{family, players: [{rank, handle, rating, provisional?, games}]}`, highest first, at most 100 |
| `GET /players/{handle}/badges` | `{badges: [{badge, name, description, family, game, awarded_at, room?, hidden?, against}]}`, oldest first, one per way each badge was earned (`against`: `people` or `bots`), for accounts only (`403` for a guest). Others see those shown to everyone; the account itself also sees those waiting for their game to end (`hidden`) and the `room` each was earned in ([badges.md](badges.md)) |
| `GET /players/{handle}/stats?game_def_id=&faction=&opponents=` | `{games, report?}`, for anybody, a guest too ([ADR 0188](decisions/0188-a-players-statistics-are-summaries-of-their-games.md)): `games` is `[{family, game_def_id, name, games}]`, those the account has statistics in, the most played first. With `game_def_id`, `report` is `{family, factions?, results, stats?}` over its finished games of that family, narrowed to one `faction` and to `opponents` (`people`: a person at another seat; `bots`: bots at every other). `factions` are those there are to narrow by. `results` is `{games, won, favorites?, factions?, players, opponents, endings, streak, longest_streak}`, each list of `{key, games, won}`, the most played first: `favorites` by faction whatever `faction` says, `opponents` by the bot's name, or `""` for people, who are never named. `stats` is the game's own part, drawn by its page script; any `room` in it is there only for the account itself, while the game is kept. `404` for no such account or game, or a game that keeps no statistics; `400` for another `opponents` |
| `GET /badges` | `{badges: [{badge, name, description, platform?, family?, game?, kind, bot?, bots?, when}]}`: every badge there is to earn, the platform's first, then each game's by its name, for anybody. `kind` is `player`, `rated` or `bot`, `bot` naming a bot badge's weakest bot; `bots` says a player badge is also earned, as its bots award, in a game with a bot at a seat; `family` and `game` are a game's badge's, or a platform badge's that names one ([badges.md](badges.md)) |
| `GET /bot-ratings` | `{games: [{family, name, bots: [{rank, bot, label, rating, provisional?, games, won, drawn, lost}]}]}`: the bot ladder ([ADR 0160](decisions/0160-a-bot-ladder.md)), Tactical, Minimax and MCTS in each game they have played for it, the highest first. It is apart from people's ratings: no bot is in the routes above, and no person here |
| `GET /players/{handle}/ratings` | `{ratings: [{family, name, rating, provisional?, games, won, drawn, lost, listed}]}`: others see only the `listed` ones (5 rated games against at least 3 opponents); the account itself sees all |
| `GET /rated-games?player={handle}` | `{games: [{room_code, family, game, played_at, opponent, score, before, after, tournament?, removed?: {by, at, recomputed}}]}`: the account's rated results, newest first, at most 100, for a moderator (the `moderate` capability; `403` for anybody else, a token included) |
| `POST /rated-games/{code}/remove` | `{room_code, game, recomputed, players: [{handle, before, after?}], others}`: the game taken out of the ratings for both its players ([ADR 0157](decisions/0157-a-moderator-removes-a-rated-game.md)), for a moderator. `recomputed`: the family's ratings were replayed without it, `others` more players moving; otherwise only its own change was reversed. `after` is absent for a player left with no rated game in the family. `404` a room with no rated result, `409` one removed already |

**Removing a rated game** (ADR 0157). A moderator takes one game out of the ratings, for both its players.
Its rows in the history stay, marked removed. When replaying the family's history reproduces every stored
rating, the family is replayed without the game; otherwise the game's own change is subtracted from both
players' ratings and nothing else moves. The players' counters lose it, the game's page says it is not
counted, the audit log has a `rating-removed` entry, and each player with a confirmed address is mailed. A
tournament's result stands, and each player's line of its standings carries `rating_removals: [{room_code,
change, by}]`, the change removed and the moderator's handle, for everybody.

**Restarts.** Time while the server is down costs nobody anything: a turn in
progress, with a clock or a per-move limit, starts again when the server comes up.

**Who is here, and what is going on.** `GET /games` lists every game on the
server that has not finished — waiting for players, sitting in a lobby or being
played — newest change first, with who is seated and how many seats nobody
holds; the *Active games* window shows it beside the browser's own games, so a
person can find a game to watch or an open seat to take. A room code is all it
has ever taken to join a game, so this makes the rooms public to look at: a game
nobody should find is one nobody should be able to join by code either.

`POST /here` says that a signed-in account is looking at bingle ([ADR 0073](decisions/0073-account-only-features.md)).
The list carries its handle and an **address**, a hash of its principal that says nothing about
it and does not change with a rename. An account is forgotten two and a half minutes after it
last said anything, and nothing is stored. Guests are not listed and see no list.

**Friends** ([ADR 0105](decisions/0105-friends.md)) are for signed-in accounts. `GET /friends` lists `friends`
(with `online`), `incoming` and `outgoing` requests and game `invites`. `POST /friends/request` takes a `handle`
(`404` for nobody, `409` when already friends or asked, `429` too soon after a refusal);
`POST /friends/answer` a `handle` and `accept`; `POST /friends/remove` a `handle`, for a friend or your own request;
`POST /friends/invite` a `handle` and a `room` you have a seat in (`403` otherwise); `POST /friends/invite-answer` a `room` and `accept`; `POST /friends/dismiss` a `room`, which also declines one unanswered.
`GET` and `PUT /friends/settings` hold `mail_requests`, off by default, `mail_messages`, off by default (a mail when a friend
writes while the account has no page open: at most one a correspondence until it is read, saying who wrote and never what,
ADR 0169), and `show_presence`, on by default
([ADR 0106](decisions/0106-presence-can-be-hidden.md)): off, the account is on no list and looks to anybody else as if it had gone,
though it can write first. `can_write` on a friend is always true, since a friend can be written to whether or not they are
here, and `can_call` says that a friend can be rung: they are online, or look offline but have written or rung within two
hours. Changes arrive as a `friends` event on `/ws-dm`.
`POST /friends/block` and `POST /friends/unblock` take a `handle`, and `GET /friends/blocks` lists your own `blocked`
([ADR 0156](decisions/0156-blocking-is-silent.md)). A block removes the friendship, and from then on the blocked account's
requests and invitations to a muster are answered as usual but never reach you; messages, calls and invitations to games
are refused as to anybody who is not a friend. You get `409` asking or answering somebody you have blocked, and `400`
inviting them to a muster.

**Who can find a game** ([ADR 0107](decisions/0107-who-can-find-a-game.md)). `POST /games` takes `reserved_seats` (`{"2": "ana"}`, friends of a
signed-in creator, always with a lobby; otherwise `403`) and `invite_only`. `GET /games` then shows what this viewer may find: no invite-only
games, and friends-only games (`friends_only`, all seats held or kept) only to the creator's friends and those a seat is kept for
(`reserved_for_you`). `open_seats` counts the seats this viewer could take. `GET /games/{code}` has `reservations` and `invite_only`. Taking a
seat kept for somebody else is a `403`. `POST /games/{code}/release` with a `seat` is the host giving one up.

**Seat codes** ([ADR 0173](decisions/0173-an-invite-only-game-has-a-seat-code.md)). An invite-only game has a `seat_code` of six digits,
which `POST /games` returns and `GET /games/{code}` sends to its creator alone. Taking an open seat there (`POST /games/{code}/join`, the
WebSocket, MCP's `join_game`) needs it as `seat_code`, except for the creator and the accounts invited to the game (a kept seat, or an
invitation from the friends list or a schedule); `GET /games/{code}` says `seat_code_needed` to whoever must give it. Spaces in it are
ignored. A missing or wrong code is a `403`, and after five wrong codes in 15 minutes the game takes none, not even the right one, with
`429` until the window has passed. Watching and coming back to one's own seat need no code.

**Scheduled games** ([ADR 0109](decisions/0109-scheduled-games.md)), for accounts and real-time games. `POST /games` takes `schedule`: `at` (RFC 3339) or `slots`
(up to 20), within 30 days, and `invite`, a list of exact handles. `GET /games/{code}` then has `schedule` (`status`: `scheduled`, `polling`, `no_agreement`, `started`,
`closed`; `start_at`, `decide_by`, `people`, `slots`). `POST /games/{code}/schedule/vote` takes `slot` and `on`; `/decide`, `/slots` and `/cancel` are its creator's.
A muster counts everybody holding a seat at its table besides those invited ([ADR 0175](decisions/0175-a-muster-counts-everybody-at-its-table.md)): such a
seat holder, a guest who came with the seat code above all, may `vote` too, is listed in `people` with `seated` and the `name` they sit under
(in place of a `handle`), and is no longer counted once they leave their seat. Somebody who sits down after a time was agreed sets `status` back
to `polling` until they answer; `slots` are listed only while `status` is `polling` or `no_agreement`.
`GET /games/{code}/schedule.ics` is its calendar file. The game never starts by itself: from its time on, any seated player can `POST /games/{code}/start`.
In place of `at` or `slots`, `schedule` (and `/slots`) can take `zone`, an IANA time zone, with `local_at` or `local_slots`: wall times with no zone
of their own (`2026-03-29T14:30`), read in that zone as RFC 5545 reads a calendar's local time ([ADR 0171](decisions/0171-a-players-time-zone.md)). A time that
happens twice, when the clocks go back, is the first of the two; one the clocks skip going forward is read with the offset before the change, so
02:30 in Paris on the day the clocks go forward is 03:30 summer time. `400` for a name that is not a zone. `GET /friends`' `invites` carry
`start_at` for a game with a time.

**Direct messages.** A friend can write to a friend, and two friends who are here can put a voice
call up between them. A message is addressed to an **address** and sent by the signed-in account, under
its handle. Messages are stored as plain text, by the two accounts, and deleted once they are older
than the number of days an administrator sets (`dm_days`, 1 to 365, 60 unless set; [ADR 0168](decisions/0168-direct-messages-are-kept-for-days-an-administrator-sets.md)),
at most 5,000 a pair; they are in the database's backups. Only the two accounts can read a
correspondence; while either has blocked the other it is hidden from both, as one that does not exist,
and deleting an account deletes its correspondences for both. A friend can be written to whether or not
they are here: the message waits for them, and how far each account has read is kept by the server
([ADR 0169](decisions/0169-direct-messages-are-a-mailbox-between-friends.md)). Somebody hidden who wrote can be
rung for two hours after. Messages are pushed over `GET /ws-dm`, which the
session authenticates. A message or call to anybody but a friend is a `403`, a call to a friend who is not here a `404`, writing without having
said you are here a `403`, a guest's request a `403` (the `dm` capability), and a flood a `429`.

The **call** is WebRTC between the two browsers, with `/dm/signal` relaying the
offer, the answer and the candidates to the other side's `/ws-dm` socket, as a
game's voice chat does over its room. Both sides must have joined
(`/dm/call` with `join: true` — the second one is answering) before a signal is
relayed; otherwise `409`. Hanging up (`join: false`) while only being rung declines: the caller
gets a `dm-call` end with `declined: true`; hanging up a call ends it for both sides. A ring
still waiting for an answer when `/ws-dm` opens (after signing in, or a reconnect) follows its
`ready` event, so a ring made while no socket was open is not lost; a client may get the same
ring twice.

**One voice at a time.** A principal (an account, or a guest) joining a game's voice chat
(`POST /games/{code}/voice`) or a direct call is held to one call: joining a new one takes it out
of the old, which is told about it (the room gets a `voice` leave event, the other end of a direct
call a `dm-call` end with `dropped: true`). An anonymous API client is not tracked and keeps the
old free-for-all.

**Custom start positions.** `start_tps` (PTN games such as Tak; the TPS says
who moves first) or `start_state` (a position document — the `state` object of
any state, observation or simulate response — with `start_seat` moving first;
default is the game's first seat) begins the game from that position instead
of the standard one: puzzles, endgame practice, "play from here". The
position is validated (squares, pieces and colors must exist) and must not
already be decided; otherwise `400`. The room remembers it: `?at_ply=0`,
and `export` use it, and `GET /games/{code}` returns it as
`start_state` / `start_impulse_seat`.

Games with `engine: "ruleset"` (Courtfall, Cthulhu Wars) return a *public view* of every
position: secrets (the dice generator, a committed choice) are masked, the
ruleset's derived `state.ext.view` is attached, and `start_state` / exports of
a live game carry no seed. The view is the game's own and is left open: a client draws the keys
it knows (see [dsl.md](dsl.md), *Go rulesets*). Beside a seat it may carry `counters` (numbers) and
`details`, which describe themselves so that a client that does not know the game can show them
(`SeatDetail` in [api.schema.json](api.schema.json), [ADR 0172](decisions/0172-a-seats-details-describe-themselves.md)):
`{id, label, kind, …}`, the value under the member named after the kind. Of kind `seat`
(`{"id": "target", "label": "Target", "kind": "seat", "seat": 2}`), another seat, shown by that
seat's label; of kind `pieces`, pieces standing by the seat and not on the board, each kind as
`{piece, color, count, of}` (a pool: `{"id": "pool", "label": "Units", "kind": "pieces", "pieces":
[{"piece": "cultist", "color": "green", "count": 4, "of": 6}]}`); of kind `rows`, lines in the
game's words, each `{text, done, note}`, where `done` marks it done or not yet and a line without
it has no mark (a checklist). A client leaves out a detail of a kind it does not know. In a game with cards the view's
`table` lists the zones (`ZoneView`); one with `from` holds cards that were last together in that
zone, and `taken_by` is the seat that took them: a finished trick
([ADR 0182](decisions/0182-a-finished-trick-says-where-it-was-played.md)). `GET /api/game-defs/{id}` adds `engine`, `display`
(tint/badge legend), `count_labels` and `params`; a board's positions carry the `name`
and `tags` of those that have them (the areas of a map), and nothing about how they are
drawn: an area's outline is the client's (the web page's `web.yaml`); `guide` lists the
tabs of a hand-written rules guide; its `actions` list the verbs
that appear as buttons.

## Moves

| Method & path | Notes |
|---|---|
| `POST /games/{code}/moves` | body `{player_name, notation}` **or** `{player_name, action?, piece?, from?, to?, count?, path?, drops?, aim?}` **or** legacy `{player_name, from, to}`, each with an optional `ply` (`409` if the game has moved on). `notation` may be a whole impulse, its selections joined by `; ` (`blue@d4; black@f6`): it is applied all or nothing and must end the impulse (ADR 0114). Response `{move, state, bot_moves?}`; `bot_moves` are replies a bot opponent played immediately (already reflected in `state`). |
| `GET /games/{code}/moves` | history, one entry per move (impulse, ADR 0114): `[{seq, ply, seat, color, from, to, captured, captures?, action, piece, count, path, drops, aim, notation, created_at, selections?}]`; `seq` and `ply` are its number; `captures` lists every position the move took a piece from (`captured` is the first). A move of several selections lists them in `selections` (each with its own `seq`, its row) and has the last one's fields and their notations joined by `; `. `?since_ply=N` for the moves after the Nth |
| `GET /games/{code}/selections` | `?made=…&ply=N`: what the seat on impulse may select after the selections `made` (in notation, joined by `; `; empty for the first), ADR 0114: `{seat, ply, made, options:[{notation, action, piece, from, to, count, path, drops, aim, gestures, captures?, converts?, converts_to?, puts?}], complete, may_end?, state?}`; `piece` is the kind of piece the selection has to do with, by its id in the game's `pieces`; a ruleset may name a card or an ability there instead, which is no id of a kind: what to show is in `puts`; `path` is the positions the selection goes through, in order: with `from` and no `count`, the landings of a piece that hops from one to the next, the last of them `to` (a client may draw each leg as a hop); with `count`, where a stack drops, the last of them `to`, and `drops` is the count dropped on each. A ruleset may also send positions nothing moves through, with neither `from` nor `to`; a step, slide, leap or placement sends none. `drops` may mean something else in a ruleset (one game sends what happens to each piece jumped), so read it only beside `count`. The same fields mean the same in a played move and in `moves` and `move` events. `gestures` are the clicks that enter a selection (`[{kind, value}]`, kind `piece`, `pos`, `count` or `action`), and a piece's destinations are the options `from` its square. `captures` are the positions whose pieces the selection takes off the board (a draughts chain's jumped men, the stones a Go or Pente placement takes; not a conversion), so a client can show them before the move is confirmed; absent for none, in a game with secrets, and for a selection that rolls or draws (ADR 0142). `converts` are the positions whose pieces it turns over where they stand (Othello's flips, Fist's ace converting what it jumps), absent as `captures` are, and `converts_to` the color word each of them turns to, by position (`{"d4": "black"}`; ADR 0153). `puts` are the pieces that stand on a position after the selection and did not before, `[{at, piece, color}]`, one entry for each, by position and from the bottom of a stack up: a piece placed, one that lands there (also where `from` and `to` say so), both pieces of a castling, and what a pawn promotes to, but not a piece turned over where it stands. `piece` is a kind of the game's pieces, or a badge of its `display` legend, whose `color` is empty. An empty list when nothing arrives (a pass, an ability), and absent when the server does not say: in a game with secrets, unless its ruleset says it, and for a selection that rolls or draws (ADR 0189). `complete` says the selections made are a whole move to send as one; `state` is the position after them as that seat sees it, also sent once `complete`, as the position after the whole move, but only in a game that hides nothing and where the last selection rolls, draws and turns up nothing; absent otherwise (a selection that ends an impulse may show the seat what it could not know, ADR 0142). `may_end`: a game for one seat may send them as they are. `409` if the game is no longer at `ply`. In a game with secrets (`engine: "ruleset"`) the options of a seat with an owner go to that owner alone, and anybody else gets an empty list (ADR 0112). It replaces `moves/legal` and `legal-moves?from=` |
| `POST /games/{code}/undo` | `{player_name}`: in a game for one seat only, take back the last move, unless it drew or turned a card up (ADR 0114, narrowing ADR 0086). `409` in any other game, where a move is a whole impulse and nothing sent can come back |
| `POST /games/{code}/resign` | `{player_name}` |
| `POST /games/{code}/hint` | `{player_name, at_ply?, moves?, bot?}`: a bot's choice (default: `minimax` where piece counts matter — Tak, Othello, draughts — otherwise `mcts`) for the current position, or after `at_ply` moves + a variation → `{notation, gestures, impulse_seat, bot, win_rate?, alternatives?}` (MCTS reports its estimated chance of winning, 0–1, and the best few moves; minimax only the move). Only for players, and only against bots or after the game (`409` otherwise) |
| `POST /games/{code}/draw` | `{player_name, action: offer\|cancel\|accept\|decline}`: offer a draw to a human opponent, in a game of two seats; accepting ends the game (`end_reason: agreement`); any move withdraws an offer. `409` for nonsensical requests (no offer to answer, bot opponent, a game of more than two seats, where an offer stored before can still be cancelled or declined). The offer is `draw_offer_seat` in game/state responses. |
| `POST /games/{code}/simulate` | `{moves:[notation…], at_ply?}`: apply a line to the current or a past position without changing the game; returns the resulting `state`, `impulse_seat`, `game_ended`, `legal_moves` (each with `captures`, `converts`, `converts_to` and `puts`, as in `selections`) and, for Tak, the position as `tps` |

## A position laid by hand

`POST /game-defs/{id}/arrange` changes a position and answers with the one it makes
([ADR 0187](decisions/0187-a-position-is-laid-by-hand-on-the-server.md)), for a client that lets somebody try
things out: put any piece anywhere, see a fight played, start a game from there. The server keeps nothing: the
client holds the position between requests, and may write it to a file.

- `position` is the whole document. Send it back to change it further, or as `start_state`, with `seat` as
  `start_seat`, to `POST /games`. Without one the game's start is changed (`options` as for a new game; the answer's
  `game_def_id` is the game they make, whose id later requests name). `state` is the same position as a table shows
  it, to draw. Draw `state` and keep `position`: the one a table sees may lack what the rules need.
- `kit` is what may be changed next: `things` (`{id, label, color?, piece?, badge?, group?, left?}`: a piece, or a
  badge of the game's legend; `left` is how many more may be put), `settings` (`{id, label, group?, seat?, value,
  most}`: what a seat has that is not on the board; one of 0 or 1 is had or not) and `fights` (`{id, label, at,
  seat}`: those the pieces allow where they stand).
- `changes` are made in order, all or none, at most 200:

| `do` | with | |
|---|---|---|
| `put` | `thing`, `color?`, `at` | one more of it there |
| `take` | `thing`, `color?`, `at` | one fewer |
| `move` | `thing`, `color?`, `at`, `to` | one goes there |
| `clear` | | everything is taken off the board |
| `set` | `setting`, `value` | |
| `turn` | `seat` | it is that seat's turn |
| `fight` | `fight` | it is declared, and waits for its first choice. The last change of a request |
| `rest` | | what is under way is laid aside |

- `play` plays the `fight` out, each choice made at random among those a bot would think of, and lays the position to
  rest after it. `moves` are the selections made, the one that declared the fight first, as the `move` events of a
  socket (below), `seq` from 1, for a client to show as it shows a game's.

## Agent and archive helpers

| Method & path | Notes |
|---|---|
| `GET /games/{code}/observe?player_name=` | decision context: `board_text`, `tps`, `state`, `legal_moves` (when it is your turn), `last_move`, `done`, `result`, `reward` (+1/−1/0), `seconds_left` |
| `GET /games/{code}/export` | game record: moves + notation, initial/final state, result; `?format=ptn` for a PTN document (Tak) |

## WebSocket `GET /ws/{code}?name=NAME&role=player|spectator[&only=voice][&seat_code=CODE]`

Server-push only. With `only=voice` the socket belongs to a **voice call**, not to a page: it
carries just `joined` and the `voice` and `rtc` events (below), is the only one that receives `rtc`, and does
not count as the player looking at the game (no effect on "your turn" mail). The server has
subscribed before it sends `joined`, so a client that waits for `joined` misses no call message. The first message is
`{"type":"joined","data":{role,seat,color,status,connected[],move_seq}}`, where `move_seq` is the selections played so far, read after subscribing: a client that loaded fewer missed a move event and should load the game again. Afterwards:

* `{"type":"move","data":{seq, seat, color, notation, from, to, captured, captures?, action, piece, count, path, drops, aim, ply, ends_impulse?, impulse_seat, game_ended, winner_seat, drawn_seats?, all_lost?, end_reason, status, board_state, state, auto?, auto_play?, reaction?, locked?, impulse_deadline?, server_time?}}`: one event per selection, `seq` counting selections; `ply` is its impulse, and `ends_impulse` marks the last selection of a move. `locked` (a draw or a card turned up, which Undo cannot take back) comes in a game for one seat only
* `{"type":"state","data":{reason, removed?, status, impulse_seat, move_seq, ply, winner_seat, end_reason, seats[], board_state, state, …}}`
  — sent when something other than a move changed the game (`reason` is
  `join`, `leave`, `seat`, `faction`, `start`, `undo`, `resign`, `timeout`, `draw-offer`, `draw-declined`,
  or `draw-cancelled`, `draw-agreed`; an `undo` carries `removed`). State events
  also carry `draw_offer_seat`.

* `{"type":"chat","data":{id, seat, color, name, text, at}}` — a chat message.
* `{"type":"chat_translation","data":{id, lang, from, text}}` — chat message `id` in this socket's reader's language (ADR 0143), when the server has a translation service and the reader has not turned it off. It follows the `chat` event, when it is ready; a socket gets only its reader's language. `from` is the line's language (a BCP 47 primary subtag, `und` when unknown). Show `text` as plain text.
* `{"type":"connection","data":{seat, connected}}` — a seat connected or disconnected (see [Connection](#connection)).
* `{"type":"kick_vote","data":{votes:[{seat, votes, needed, voters, expires_at}]}}` — the votes open to replace a player have changed (see [Real-time games](#real-time-games)).
* `{"type":"seat_replaced","data":{seat, name, reason}}` — a bot has taken the seat from `name`, for `kicked` or `timeout`.
* `{"type":"slow_turn","data":{seat, stage}}` — a real-time game has waited on `seat` past its first (1) or second (2) warning (see [Real-time games](#real-time-games)).
* `{"type":"voice","data":{kind: "join"|"leave", seat, name}}` — somebody joined or left the voice chat.
* `{"type":"rtc","data":{from, kind, data}}` — a voice-call message from seat `from`; sent
  **only to the `only=voice` connection of the seat it is addressed to** (a player's socket), never to the room.

## WebSocket `GET /ws-chat`

Server-push only, no parameters: every message of the global chat (`POST /api/chat`) as
`{"type":"chat","data":{id, name, text, at}}`, each followed by a `chat_translation` event as a game's socket has them.
The socket listens before it opens, so every line said once it is open comes over it; a client reads
`GET /api/chat?after=` once it is open for anything said before.

A move event may carry `auto: true`: the server declined a reaction for a person
(their reactions are declined unless they asked to be asked — see `/reactions`),
or `auto_play: true`: a tactical bot played it for a person whose Auto-Play
Timeout ran out (see `/autoplay`). The move lists (`GET …/moves`) carry the same
flags.

A move, in the event and in the lists, carries `reaction: true` when it answered a reaction of
its seat, the server's declined ones (`auto`) and those a player or a bot chose: the position
before it waited for that seat's optional reaction. A client that tells a seat's turns from its
answers (the web page marks the moves since a player's last turn) skips these. It is worked out
from the position before the move, so a move listed later says what it said live; for a game whose
rules the server no longer has it is `auto` alone, and it is never sent for a game with no reactions.
A move of several selections has it when any of them does. It says nothing of the reaction (who
opened it, which ability) beyond that the seat's own move answered one.

A client that misses events can always re-read `GET /games/{code}` and
`/state`. Joining over the socket as a `player` with an unknown name takes an
open seat (same rules as `POST …/join`, with an invite-only game's `seat_code` in the query).

## MCP

`POST /mcp` speaks Streamable HTTP MCP. See [mcp.md](mcp.md).

## Training environments

`/envs`, `/env-specs/{game}` and `/matches` expose the in-memory environments
of the MCP `env_*` tools over plain HTTP — see
[mcp.md](mcp.md#training-over-plain-http-and-python) for the table and the
bundled Python client.

## Practice batches (`/api/batches`)

Bot-versus-bot games run in the background and measured (see ADR 0034). Any game can be batched;
a game whose family registers a practice study (`batch.Study`, [ADR 0126](decisions/0126-a-game-describes-its-own-practice.md))
also picks per seat, measures more than the outcome and adds its own part to the report. Where the study is a
`batch.PlayerStudy` too, its players have statistics at `GET /players/{handle}/stats`. Cthulhu Wars'
picks a cult per seat, has the option `hp` (the High Priests) and reports per cult.

| Route | |
|---|---|
| `POST /api/batches` | start (queue) a batch. Body: `name`, `base` (game id), `options` (the study's: `["hp"]`; a spec saved with `high_priests: true` reads as that), `players` [`{faction, bot: random\|tactical\|minimax\|mcts, mcts_iterations, mcts_playout_plies, mcts_exploration, minimax_nodes, minimax_depth, minimax_no_connectivity, tuning}`] one per seat ([search options](#a-bots-search-options); `faction` is the study's pick, a Cthulhu Wars cult `gc\|cc\|bg\|ys\|ww\|sl`, for every seat or none; `tuning` sets guide knobs by name), `games` (at most the limit below, 5000 by default), `seed`, `rotate`, `max_plies`, `event_games` (default 0; the wizard sends 20), `workers`, and `limits` (an administrator's own session only: see below). 201 with the batch; `400` for a spec over a limit, `403` for `limits` from anybody else, `429` for a full queue or a spent allowance |
| `GET /api/batches` | `{batches, default_workers, limits}`, newest first; `limits` are the server's (see below) |
| `GET /api/batches/{id}` | the batch: status (`queued running done cancelled failed interrupted`), `done`/`games`, `games_per_minute`, spec, and `limit` (`"time"`) when a limit ended it (its status is then `cancelled`) |
| `GET /api/batches/{id}/report` | `{batch, report}`: the aggregate of the games finished so far: every game's (by seat, by bot and its settings, length, how games ended) and the study's beside it (Cthulhu Wars' `factions` and `area_names`: per cult win rate + interval, by seat, by round, spellbooks, units, actions, areas, each with a win-rate lift) |
| `GET /api/batches/{id}/games` | one row per finished game (seating, winner, end, plies, rounds) |
| `GET /api/batches/{id}/games/{n}/events` | the decisions of game *n* (only the first `event_games` keep them) |
| `POST /api/batches/{id}/cancel`, `DELETE /api/batches/{id}` | stop; delete with its games |

MCP: `start_batch`, `get_batch`, `list_batches`, `cancel_batch` (starting and cancelling need `run_batch` there too, as the routes do; the reads need none). Pages: `/batches`, `/batches/{id}`.

### Bot reports (`/api/bot-reports`)

What each bot's search does in a game, and what of it is out of line ([ADR 0183](decisions/0183-a-bot-report-says-what-the-searches-did.md)),
made in the background, one at a time, on one CPU and in the batches' turn ([ADR 0184](decisions/0184-a-bot-report-is-made-on-the-server.md)).
The newest report of each game is kept.

| Route | |
|---|---|
| `GET /api/bot-reports` | `{bot_reports}`, one entry a game: `game_def_id`, `status` (`queued running done failed`), `error` and `limit` (`"time"`) of one that failed, `can_stop`, and `kept` `{game_version, engine, out_of_date, finished_at}` when there is a report to read, also while another is made |
| `GET /api/bot-reports/{game}` | `{bot_report, report, text}`: that entry, the kept report (`BotReport` in the schema) and its numbers as text, in English, without its `findings` |
| `POST /api/bot-reports/{game}` | make one: `202` with the entry. One queued or running is answered with as it is. `404` for a game not listed or made with options, `400` for a withdrawn one, `429 {error, limit, max}` with no room: `queue` (8 on the server), `queued_per_player` (1) or `reports_per_day` (10). Needs `run_batch` |
| `DELETE /api/bot-reports/{game}` | stop the one queued or running: `204`, and `403` for anybody but whoever asked or an administrator's own session. Needs `run_batch` |

### A bot's search options

A player of a batch, and each bot of `POST /api/matches` (`bot_a_settings` and `bot_b_settings`, objects of the same
fields), may set how its bot searches. Each option is for the bot named and others take no notice of it; zero, `false`
or left out keeps the default: the game's own where its definition sets one (`bots:`, ADR 0181), and the table's
otherwise. A game that turns `minimax_no_connectivity` on has it on whatever a player says.

| Field | Bot | Default | |
|---|---|---|---|
| `mcts_iterations` | `mcts` | a second a move | search iterations a move instead of wall-clock time: reproducible for a seed |
| `mcts_playout_plies` | `mcts` | 120 | how long one random playout may run |
| `mcts_exploration` | `mcts` | 1.4 | the UCT exploration constant |
| `minimax_nodes` | `minimax` | 30,000 | positions examined a move |
| `minimax_depth` | `minimax` | 6 | how deep it may search, in plies |
| `minimax_no_connectivity` | `minimax` | `false` | `true` leaves the connection term out of the heuristic |

A report's `bots` has one entry for each bot and settings, so players of one bot with the same settings share one.
`bot` is the bot's id, and where anything was set for that bot `name` is the id and what was set, such as
`minimax depth=4` or `mcts iterations=200 exploration=0.5`. It is the same whether a setting equals the default or
not: `minimax depth=6` is an entry of its own beside `minimax`. A seat's `bots` lists ids alone. In a match,
`bot_iterations` applies to a bot whose settings have no `mcts_iterations`. An entry is named by what the spec set,
so `minimax` is the bot at the game's own settings; the report's `game_bots`, and the spec's, say once what those
were when the batch was queued (absent where the game sets nothing, and for a batch from before API 1.44).

Every option but `minimax_no_connectivity` has a ceiling (below), for a batch and for a match. A game's own setting is
held only to fixed bounds when the game loads (the default ceilings), not to an operator's.

### Limits on batches

A batch takes the server's CPUs, memory and database, so it is limited ([ADR 0161](decisions/0161-limits-on-batch-jobs.md)),
and it is background work: it plays on the CPUs live play leaves, giving way to it between plies, so a batch of more
`workers` than that takes turns ([ADR 0162](decisions/0162-games-with-people-go-first.md)).
`GET /api/batches` lists them as `limits`; the operator sets each with an environment variable
([build.md](build.md)).

- **Ceilings**, one batch's: `workers` (games at once), `mcts_iterations`, `mcts_playout_plies` (1000),
  `mcts_exploration` (100), `minimax_nodes` and `minimax_depth` (64) (a bot's search a move; `POST /api/matches` holds
  its bots' settings, not `bot_iterations`, to these five too, as the server has them),
  `max_plies` (a game's length), `games`, `event_games` (games that keep their decisions) and `minutes` (wall-clock time
  from the moment it starts playing). A spec over one is refused up front: `400 {error, limit, max}`, `limit` naming the
  ceiling (`games`, `workers`, `mcts_iterations`, `mcts_playout_plies`, `mcts_exploration`, `minimax_nodes`,
  `minimax_depth`, `max_plies`, `event_games`, or `name` for a name over
  200 characters). A batch that reaches `minutes` stops, keeps the games it played, is `cancelled` and has `limit:
  "time"`. What a spec leaves to the defaults (`workers`, `max_plies`) is kept within the ceilings.
- **Allowances**, a player's and the server's: `queue` (batches waiting, the whole server's), `queued_per_player`
  (queued or running), `stored_per_player` (kept) and `games_per_day` (games started in 24 hours: a batch counts its
  games while it is queued or running and the games it played after). A request with no room is `429 {error, limit,
  max}`, `limit` naming the allowance. A player is the principal the request acts for; requests with none share one.
  An administrator's own session is not held to the allowances.
- **Raising a limit for one batch**: `limits` in the spec, an object of the ceilings above (`{"games": 20000, "minutes":
  2000}`), each that is set in place of the server's, kept with the spec. Only an administrator's own session may send
  it (never an API token, which has none of the group's powers): anybody else gets `403`, over MCP too.

`start_batch` refuses the same way: an error result whose structured content is `{error, status, limit, max}`, `status`
being the `400`, `403` or `429` the route answers with.

### GET /api/games/{code}/history

What every move of the game did, as the game narrated it, oldest first: `[{"ply":12,"seat":2,"lines":["..."]}]`, `ply` being the move's number (the parts of one move are told together). A position's own `ext.log` keeps only the latest events; this joins the part each move added. A game with no `ext.log` that narrates each move in `ext.events` is told from those, each by the seat that made the move. `[]` for a game that does not narrate. The history card's Friendly view reads it.

### Real-time games

`POST /api/games` with `"real_time":{}` plays a game in real time, fixed from then on and shown as `real_time` on the game. Its players are expected to stay until it ends. It works with a clock, a time per move or neither, and a flag falls within a few seconds even with nobody looking. A tutorial room is never real-time.

With no timer, at a table with at least one other person, `real_time` takes `first_warning_seconds` (default 120) and `second_warning_seconds` (default 300, counted from the first), each from 30 to 3600. The game's `real_time.wait` then says `{seat, stage, first_warning_at, second_warning_at}` for the person it is waiting on, and restarts at every decision the game accepts. Each warning is pushed as a `slow_turn` event. Past the second, `POST /api/games/{code}/auto-play-impulse` with `{"player_name":"Alice"}` has a tactical bot play that one impulse, marked as auto-play. It takes another player whose seat shows as connected, and answers 409 otherwise, or when no turn is on offer. If the slow player's seat shows as disconnected at that moment, the bot goes on playing their turns without a wait until they reconnect.

**Replacing a player** (ADR 0091). In a real-time game that is not rated, `POST /api/games/{code}/kick-vote` with `{"player_name":"Alice","seat":2}` is Alice's vote to have a tactical bot take that player's seats for good, opening a vote if none is open against them. It answers 409 if she has no connected seat, if fewer than two other people are connected, if the seat is hers or a bot's, or if she opened a vote against that player that failed in the last 5 minutes. The game's `real_time.kick_votes` lists `{seat, votes, needed, voters, expires_at}`, and each change is pushed as a `kick_vote` event. Those counted are the connected people plus the target, a vote counts while its voter is connected, and it passes with more than half of those counted. It lapses after 2 minutes, and lives in memory, so a restart forgets it.

When a bot takes a seat, for this or because its time ran out at a table of three or more (see [the game clock](#games)), the seat's `name` and `bot` become the bot's, and `replaced` says `{name, reason ("kicked" or "timeout"), move_seq}`: that person played the seat's moves up to and including `move_seq`. The seat is off the clock, and a `seat_replaced` event says so. That person can watch but not take a seat in the game again: joining as a player answers 409.

### Connection

`GET /api/games/{code}/connections` returns `{"seats":[1,3]}`: the seats that show as connected. A seat is connected while at least one WebSocket that joined for it is open (`GET /ws/{code}` as a player, not as a spectator and not with `only=voice`). The server pings each game socket every 15 seconds and closes one that does not answer within 10, and a seat with no socket left shows as disconnected after 20 seconds, so a reload goes unnoticed. A client that holds no socket shows as disconnected. It lives in memory only. The socket's first event, `joined`, carries the same list as `connected`, and every change is pushed to the room as `{"type":"connection","data":{"seat":1,"connected":true}}`.
