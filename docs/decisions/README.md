# Architecture Decision Records

Short records of choices made for the `bingle` project during the requirements interview (see `docs/architecture.md` for how they fit together). Each ADR is context + decision + consequences, kept intentionally short. Read these before reopening a choice — if a constraint changes, add a new ADR that supersedes the old one rather than editing history.

| # | Decision |
|---|----------|
| [0001](0001-json-dsl-with-go-escape-hatch.md) | Hybrid game definition: JSON DSL + Go escape hatch |
| [0002](0002-json-over-yaml-for-dsl.md) | JSON over YAML for the DSL (superseded by 0075) |
| [0003](0003-board-as-graph-model.md) | Board modeled as a generic graph, not a fixed grid |
| [0004](0004-rest-and-websocket-transport.md) | REST + WebSocket transport |
| [0005](0005-room-code-matchmaking.md) | Room codes over a public lobby |
| [0006](0006-name-only-player-identity.md) | Name-only player identity, no session token (superseded by the accounts plan, ADR 0067–0073) |
| [0007](0007-spectator-support.md) | Read-only spectators via room code |
| [0008](0008-full-move-history-persistence.md) | Full move-history persistence |
| [0009](0009-sqlite-database.md) | SQLite over PostgreSQL |
| [0010](0010-async-turn-timing.md) | Async turn timing, no enforced clock |
| [0011](0011-generic-mcp-server.md) | Single generic MCP server, not per-game |
| [0012](0012-optional-tls.md) | TLS optional, off by default |
| [0013](0013-net-http-plus-lightweight-frontend.md) | net/http + lightweight frontend, no SPA build |
| [0014](0014-single-binary-process-model.md) | Single binary, goroutines instead of multiple processes |
| [0015](0015-engine-v2-stacks-and-actions.md) | Engine v2: stacks, reserves and declarative actions |
| [0016](0016-compatible-state-views.md) | Position document with a compatible legacy view |
| [0017](0017-notation-and-move-steps.md) | Canonical notation and click-by-click move steps |
| [0018](0018-undo-resign-and-bots.md) | Undo (replaced by 0083), resign and built-in bots |
| [0019](0019-training-environments.md) | In-memory gym-style environments for training |
| [0020](0020-move-time-limits.md) | Optional per-move time limits, enforced lazily |
| [0021](0021-custom-start-positions-and-takebacks.md) | Custom start positions, and take-backs with consent (replaced by 0083) |
| [0022](0022-slides-and-compound-moves.md) | Slides and compound moves |
| [0023](0023-model-observations-and-puzzles.md) | Model-ready observations and proven puzzles |
| [0024](0024-hints-imports-and-http-environments.md) | Hints, game import and environments over HTTP |
| [0025](0025-go-rulesets-and-hidden-information.md) | Go rulesets, chance and hidden information |
| [0026](0026-area-maps-and-rules-guides.md) | Area maps, more than two seats and rules guides |
| [0027](0027-reactions-lobbies-and-chat.md) | Reactions with auto-pass, lobbies with invite links, chat |
| [0028](0028-derived-games-and-setup-options.md) | Setup options and games derived from a definition (cults at the table, expansions) |
| [0029](0029-game-options-window-and-solo-seats.md) | The game options window; playing several seats of a table oneself |
| [0030](0030-gate-occupants-are-units-and-action-cards.md) | The unit on a Gate is a unit of its own; every action button has a price and a card (taking and losing a Gate superseded by 0132) |
| [0031](0031-free-step-off-oath-asked-and-spellbook-marks.md) | A free step-off, the Oath asked after every action, spellbook marks, captured units |
| [0032](0032-desecrate-rolls-first-and-locks-in.md) | Desecrate rolls first and the unit is chosen after; a rolled die locks the move in |
| [0033](0033-first-player-reactions-reversed-and-auto-play.md) | The first player of the game, reactions passed by default (and "when I'm targeted"), the Auto-Play Timeout, cults chosen in the lobby |
| [0034](0034-practice-batches-and-metrics.md) | Practice batches: a metrics observer, stored per-game records, reports |
| [0035](0035-phone-layout-for-cthulhu-wars.md) | A phone layout for Cthulhu Wars: swipeable full-screen views, a bottom bar, an automatic or forced choice |
| [0036](0036-fist-one-move-is-one-turn.md) | Fist: a Go ruleset where one move is one whole turn; extra piece colors |
| [0037](0037-onitama-cards-in-the-view.md) | Onitama: the cards travel in the view; Red always starts |
| [0038](0038-blooms-two-stage-turns.md) | Blooms: a turn of one or two placements, fenced blooms captured at the end of the turn |
| [0039](0039-hive-on-a-large-hex-field.md) | Hive: tiles on a large hex field, with the expansion insects |
| [0040](0040-fendo-fences-in-the-view.md) | Fendo: the fences travel in the view and are drawn on the board edges |
| [0041](0041-hive-without-a-board.md) | Hive without a board, in the Universal Hive Protocol (and rules pages with their own endings) |
| [0042](0042-yinsh-rings-and-rows.md) | Yinsh: ring moves, rows, and the opponent's decisions inside a turn |
| [0043](0043-card-games.md) | A card framework (decks in the DSL, zones, hidden hands, a card table) and Nyet! on it |
| [0044](0044-azathoth-neutral-spellbooks-and-monsters.md) | Cthulhu Wars: the Azathoth faction's neutral spellbooks and Monsters, and neutral books in place of timer books |
| [0045](0045-opener-of-the-way-and-tcho-tcho.md) | Cthulhu Wars: the Opener of the Way and the Tcho-Tcho |
| [0046](0046-loyalty-cards-terrors-and-independents.md) | Cthulhu Wars: Loyalty Cards (neutral Monsters, Terrors), the Independent Great Old Ones, the new packs and the faction glyphs |
| [0047](0047-home-page-tabs-profile-and-global-chat.md) | The home page: tabs, top-bar icons, a profile page, a global chat and fun facts |
| [0048](0048-optional-native-tls.md) | Optional native TLS with automatic Let's Encrypt certificates |
| [0049](0049-voice-chat.md) | Voice chat: a WebRTC mesh with signalling over REST and the room socket |
| [0050](0050-email-notifications.md) | Email notifications: contacts, seat tokens, TLS-only SMTP |
| [0051](0051-cthulhu-wars-capture-choice-and-neutral-window.md) | Cthulhu Wars: capturing the Cultist on a Gate, a window of the neutral items, glyphs off without Yellow Sign (capture superseded by 0131) |
| [0052](0052-calls-across-pages-top-bar-and-per-reaction-choices.md) | A voice call that outlives the page, the top bar of a game, and a choice for each reaction |
| [0053](0053-game-versions-beta-rules-pages-and-themes.md) | Game versions and the Beta mark, one Rules page for the abstract games, coordinates outside themed frames |
| [0054](0054-changelog-nyet-table-and-removing-the-demo.md) | A changelog in the help window, Nyet!'s table (classic suits, animals, pictures for the board, phone views) and the Demo game removed |
| [0055](0055-the-order-of-a-hand.md) | The order of a hand: sorted by suit and value in the view, rearranged by dragging in the browser |
| [0056](0056-the-pie-rule-as-a-setup-choice.md) | The pie rule as a setup choice: the `pie_rule` attribute, the catalog's own swap action and deriver |
| [0057](0057-the-game-clock.md) | The game clock: a store of time per seat in one JSON column, charged by the move, with the forfeit on the existing lazy enforcement |
| [0058](0058-all-games-who-is-here-and-the-icons.md) | All the games of the server in a second tab, who is here (a browser's secret and the address it hashes to), the profile as a window, and the icons of the bar |
| [0059](0059-direct-messages-and-their-calls.md) | Direct messages addressed to a browser and signed by its secret, kept in memory only, with a one-to-one voice call and one voice per person at a time (its "Nothing is stored" replaced by 0168, and "not a mailbox" by 0169) |
| [0060](0060-the-analysis-tab.md) | The Analysis tab: bot batches generalised to every game, win rates per seat and per bot with intervals, and an embedded guide to the bots |
| [0061](0061-courtfall-odds-and-the-standard-arena.md) | Courtfall: a tested table of the odds of a dice pool, and a standard arena as a setup option (`courtfall~arena`) for quick games and for batches |
| [0062](0062-meridians.md) | Meridians: a centreless hexagon from the generalised hexhex generator, and a ruleset where a group with no path to a friend dies |
| [0063](0063-what-a-log-line-may-say.md) | What a log line may say: route patterns not paths, a room code as two characters and a hash, and a test that enforces it |
| [0064](0064-metrics-on-a-second-listener.md) | Metrics: `prometheus/client_golang` on a registry of our own, a private listener with a token off loopback, labels as a whitelist, and the histogram buckets chosen once |
| [0065](0065-the-connection-must-be-secure.md) | The connection must be secure: TLS, a generated certificate or a trusted proxy; the default bind becomes loopback, and a trusted proxy turns every loopback exemption off |
| [0066](0066-mycelium.md) | Mycelium: a confluence as one decision per spread and per hyphae conversion, curved strands found by a bounded exact search, and the spent cells that let a cluster spread once a phase |
| [0067](0067-principals-and-guest-keys.md) | Principals and guest keys: a seat is its owner's, resolved once per request into the context; anonymous requests keep unowned seats; seat tokens retired |
| [0068](0068-accounts-sessions-and-passwords.md) | Accounts, server-side sessions and Argon2id passwords; signing up with a confirmed address; the guest becomes the account; the seeded administrator changes its password first |
| [0069](0069-second-factor-and-lockout.md) | TOTP on the standard library with replay protection, ten recovery codes, the admin group's second factor (waived on genuine loopback), backoff, and resetting a forgotten password by mail |
| [0070](0070-oidc.md) | Generic OpenID Connect sign-in (x/oauth2, go-oidc): PKCE, a state bound to the browser, a nonce; links by address only when the provider and the server both vouch for it |
| [0071](0071-capabilities-modes-and-tokens.md) | The capability matrix seeded from YAML and owned by the database, hybrid and closed, scoped API tokens that never carry admin powers, per-class limits, invitations |
| [0072](0072-identity-in-the-interface.md) | Handles reserved for their accounts and held after a rename, seat and chat markers, "My games" on the server, and the guest key copied to another device |
| [0073](0073-account-only-features.md) | Direct messages, who is here, the global chat and notifications are accounts'; confirmed contacts grandfathered and offered the way to an account; ADR 0006 retired |
| [0074](0074-a-qr-code-of-our-own.md) | The second factor's QR code is drawn by `internal/qr`, a byte-mode, level-M, version 1–10 encoder of our own, rather than a dependency |
| [0075](0075-yaml-definitions-and-includes.md) | Definitions written in YAML and loaded as JSON; `!include` within a game's own files, anchors, unknown fields refused with file and line, a generated JSON Schema, `bingle dsl convert` |
| [0076](0076-retiring-games.md) | Retiring a game: unfinished games end at startup with no result, every game stays readable as a record (410 for anything more), the page shows it; Tic-Tac-Toe and Connect Four retired, kept as test fixtures |
| [0077](0077-tutorials-are-data-played-by-the-engine.md) | Tutorials are YAML in the game's files, positions given as moves, rules/strategy/variant kinds, a seed for games with chance, every tutorial replayed against the engine in the tests |
| [0078](0078-hex-board-styles.md) | A hex board is drawn as hexagons or as a grid of points: the player's choice per game family, kept in the browser, with `board.style` as the default |
| [0079](0079-clock-increments-and-restarts.md) | The clock gains an increment that taking a move back removes, and a restart costs nobody time, on a clock or a per-move limit |
| [0080](0080-rated-games-and-results.md) | Rated games: Glicko-2 per family, chosen at setup, written after the game ends from a mark made in the transaction that ends it, and kept apart from the games retention deletes |
| [0081](0081-clock-minutes-and-game-defaults.md) | The setup takes 1 to 60 minutes and keeps two long times, and a game's definition can suggest a time, which never turns a clock on |
| [0082](0082-correspondence-tournaments.md) | Correspondence tournaments: round robin and Swiss, a sweep instead of a scheduler, results copied to the tournament's own tables, and turn mail by default |
| [0083](0083-a-move-stands.md) | A move stands once the turn has passed: take-backs are gone, Back takes back steps of the turn still being played, and a move that cannot come back waits for Submit in every game (partly replaced by 0114) |
| [0084](0084-tutorial-pictures-need-not-be-reachable.md) | A tutorial's `pieces` draws any board the game can draw, reachable or not, and `illegal` marks what must not be done |
| [0085](0085-card-sets-belong-to-the-table.md) | A themed set of cards is chosen when a game is set up and is the same for everyone at the table; its art and its lettering are drawn in code |
| [0087](0087-the-setup-shows-the-variant-chosen.md) | Variants are chosen from a list; a table of cards shows a game in progress from its own rules; a tutorial can belong to one variant |
| [0086](0086-games-for-one-player.md) | A game can have one seat: it starts at once, moves never wait for Submit, every move can be taken back, and only clearing the table is a win (narrowed by 0114) |
| [0088](0088-connection-replaces-presence.md) | A seat is connected while a socket that joined for it is open: server pings, a grace period, and the opt-in presence mark gone |
| [0089](0089-real-time-games.md) | A real-time game is chosen at setup; without a timer the slow player and then the table are warned, and another connected player may have a bot play the turn |
| [0091](0091-taking-over-a-seat.md) | A bot can take a seat for good: by a vote in a real-time game, or when time runs out at a table of three or more, and the clock now works at any number of seats |
| [0090](0090-real-time-tournaments.md) | A real-time tournament starts by itself at its start time: check-in, one game of a pairing at a time, a break between rounds, and a first-move deadline where a no-show forfeits |
| [0092](0092-a-game-page-that-fits-the-screen.md) | A game page is as tall as the window and never scrolls: the board fills one side, the cards scroll beside it, and on your turn the actions are pinned in view; Blooms first |
| [0116](0116-effects-at-the-end-of-a-turn.md) | Effects at the end of a turn: `end_of_turn` removes the groups with no liberties of the mover's opponents, credits a pool, and can tint them |
| [0117](0117-groups-by-color-enemies-by-seat.md) | Groups by color, enemies by seat: a seat may play several `colors`; groups stay one color, ownership goes by seat |
| [0118](0118-a-move-limit-decided-by-a-pool.md) | A move limit decided by a pool: `decide: {type: most, pool: …}` compares each seat's reserve pool, as Blooms' captures |
| [0127](0127-commercial-games-in-a-private-overlay.md) | Commercial games are built from a private overlay: a repository checked out at `internal/games/private`, compiled in with `-tags private`; Cthulhu Wars moves into it |
| [0128](0128-data-packs.md) | Data packs: a game as a zip of data an admin installs (withdrawn: a game is part of a build, ADR 0127) |
| [0126](0126-a-game-describes-its-own-practice.md) | A game describes its own practice: a `batch.Study` gives a game's batches their picks, measures, report and guide knobs, so batches and tuning name no game |
| [0129](0129-the-rules-report-facts.md) | The rules report facts: `Apply` returns named facts about what a selection did, each game lists the ones it can report, and they are stored with their move |
| [0130](0130-badges.md) | Badges: few, declared in YAML, built from a fixed set of parts, earned during play or at the end by workers off the move path, kept as rows that never change, and seen by every registered user |
| [0131](0131-cthulhu-wars-the-captured-cult-chooses.md) | Cthulhu Wars: the captured cult, not the captor, chooses which of its Cultists is taken, so it can keep the one on its Gate |
| [0132](0132-cthulhu-wars-a-gate-is-taken-on-its-takers-turn.md) | Cthulhu Wars: a Gate is taken only on its taker's turn, and a lost holder is replaced only by a unit of its own kind |
| [0133](0133-a-shared-draw-and-a-loss-for-everyone.md) | A game may end in a draw shared by some seats (the others lose) or a loss for every seat: `Outcome.Drawn`, `AllLost`, `games.shared_result` |
| [0134](0134-an-api-version-and-a-schema-of-its-messages.md) | The API has a version of its own (`api_version`, the `Bingle-API-Version` header) and a JSON Schema of its messages, generated from the Go types and served at `GET /api/schema` |
| [0143](0143-chat-translated-by-a-local-service.md) | Chat translated by a service on the server's own network, named in `BINGLE_TRANSLATE_URL`: notation and handles kept out by markers, a fixed prompt with the line as data and answers checked, one request per line and language through a bounded queue, stored with the chat it translates (direct messages in memory only, until 0168), and on by default for guests and accounts |
| [0141](0141-interface-languages.md) | The interface in ten languages: a JSON catalog per language with English as the fallback, the language chosen by the account, the browser's cookie or `Accept-Language` and written into `<html lang dir>` by the server, the page's `t()` loaded before its modules, and right to left by logical properties with boards left to right |
| [0142](0142-what-a-selection-captures.md) | What a legal selection captures is sent with it, worked out by applying it to a copy, left out in games with secrets and for a roll or a draw; conversions are not captures, and played moves list every capture |
| [0144](0144-chess-notation-and-draws.md) | Chess records moves in long algebraic notation, which needs no position, and reads SAN and UCI too; promotion is a third gesture; repetition, the fifty-move rule, stalemate and too little material draw at once |
| [0145](0145-chess-variants.md) | Chess960, Crazyhouse, Antichess, Atomic and Alice are variants of one chess ruleset; Chess960 is drawn from the seed and castles king then rook; Crazyhouse hands are reserves; Alice is one 16×8 grid (its drawing superseded by 0148); Bughouse waits on simultaneous impulses |
| [0146](0146-alice-moves-are-made-on-their-own-board.md) | An Alice move is clicked and written on its own board (`Bj5xi6`), the older form naming the twin still read; a look may divide a board of squares with a line (superseded by 0148) |
| [0147](0147-rules-as-webassembly-in-an-install-pack.md) | Accepted in two halves, judged apart: rules kept as they are (small games; the overlay for the rest; ABI 0 promises nothing), client files kept and extended. A game's rules as a WebAssembly module in a pack read from `BINGLE_PACKS` at start-up, run by wazero behind a `state.Ruleset` adapter, sandboxed with no I/O, a fixed clock and seed, a memory cap and a deadline per call. And every client's files in the pack (`clients/<client>/`), unread by the server, listed with their hashes and served by the API, so one generic build of a client plays a private game on any server; Zèrtz was the test case |
| [0148](0148-a-game-on-several-boards.md) | A grid may be several boards side by side (the generator's `boards`), one graph for the rules; the API lists each board's positions and every client draws each apart; the look's `divide` is gone |
| [0149](0149-a-card-set-whose-colors-alternate.md) | Classic Extended: the four classic suits and clovers, moons, arrows and hourglasses, two suits to a color, warm at odd places and cool at even ones; a set that alternates so needs no classic-suit mark where colors are the rule |
| [0150](0150-a-games-own-endings-are-worded-in-its-definition.md) | A game words its own end reasons in its definition (`endings`, a reason or reason:detail as the words after "won"), and the API sends them in its info; the platform's reasons stay the clients' to word |
| [0151](0151-the-server-offers-the-3d-client-and-a-setup-file.md) | A server offers the builds of bingle-3d its operator keeps in `BINGLE_CLIENT_BUILDS` (a folder per version, the newest per platform that can use its API), from a menu on the logo, whose name stays the link home; the setup file names the server and carries a one-use, 24-hour sign-in code for an account or a guest's key, and never a session |
| [0152](0152-a-renamed-game-keeps-its-past.md) | A game is named for the rules it plays and credits their designer (Reversi becomes Othello, by Goro Hasegawa); a renamed game lists its former ids, which still find it, and what was stored under them moves once at start-up |
| [0153](0153-what-a-selection-converts.md) | What a legal selection turns over is sent with it as `converts`, and the color each turns to as `converts_to`, found from the same apply as its captures by comparing each position before and after (same height and kinds, other colors, not captured); played moves do not carry it |
| [0154](0154-a-color-is-a-name-and-paint-is-each-clients-own.md) | A color is a name the rules give a set of pieces, shared by every player; paint, what a client draws it as, is each player's own, and every style keeps the colors apart and in order of lightness, with a key beside each name; the drawing side says `paint`, and the word is spelled `color` |
| [0155](0155-major-announcements-shown-once.md) | An administrator's major announcement is shown once in the tour's card, on the main page only and never with the tour, to each guest or account made before it was published, until they close it; seen marks follow a merged guest; Recent Changes links every one not withdrawn under the release it came after, and opening it there marks nothing |
| [0156](0156-blocking-is-silent.md) | Blocking a player: by handle from the friends window, it removes the friendship and stops requests, invitations to games and musters, messages and calls; it is silent (the blocked get the answers of somebody who removed them and does not respond); chat and game reactions are untouched; only the blocker sees blocks, in the profile |
| [0158](0158-voice-chat-is-for-players-only.md) | Voice chat is for a game's players only: a spectator cannot listen or join, and there is no setting to allow it (decided by the maintainer, #244) |
| [0159](0159-no-media-server-until-growth-needs-one.md) | No media server is built until growth brings an actual need; then an SFU is the default strategy (decided by the maintainer, #245) |
| [0157](0157-a-moderator-removes-a-rated-game.md) | A moderator removes one rated game from the ratings, for both players: the family is replayed without it when its history reproduces every stored rating, otherwise only its own change is reversed; tournament results stand and their standings name the moderator; audit log and mail; a card on /admin for whoever holds `moderate` |
| [0162](0162-games-with-people-go-first.md) | Games with people go first: one CPU budget every pool shares, a reserve for live play (`BINGLE_LIVE_CPUS`) that background work never takes, background giving way between plies and taking turns; a batch's records written together so its writes do not hold up a move |
| [0163](0163-a-link-opens-the-3d-client-at-a-game.md) | A link opens the 3D client at a game: `bingle-3d://join` or `watch`, with the server, the room and a code good once for a minute that the client trades for its own sign-in as the same player; none for an administrator |
| [0166](0166-a-definition-cannot-say-how-a-game-looks.md) | A definition cannot say how a game looks: `blend`, `borders`, `no_hands`, the legend's and suits' `color` and `glyph`, and `cards.back` leave the format and fail to load as unknown fields; the API's copies stay, unset, until its next major version; `preview`, `pieces.*.color`, `board.style` and `pieces.*.shape` stay |
| [0167](0167-the-final-harvest-is-a-chess-variant.md) | The Final Harvest is a chess variant (`chess-harvest`) with its own seats, pieces and position, played by `harvest.go`; its 32 gravestones are drawn from the seed; a knight's jump goes over anything and a Reaper with no capture loses; the pie rule is optional; the setup names a variant's designers when they are not its family's |
| [0168](0168-direct-messages-are-kept-for-days-an-administrator-sets.md) | Direct messages are stored as plain text by the pair of accounts for `dm_days` (1 to 365, 60 unless an administrator sets it, in `server_settings`), at most 5,000 a pair; only the two accounts read them, a block hides them from both as if they did not exist, and a deleted account takes its correspondences with it; `POST /dm/history` pages with `before` and `limit` (replaces "Nothing is stored" in 0059; writing to somebody away is 0169's) |
| [0169](0169-direct-messages-are-a-mailbox-between-friends.md) | Direct messages are a mailbox between friends: a friend is written to whether or not they are here, answered alike whether away or hidden; how far each account has read is the server's (`direct_reads`, `POST /dm/read`, the `dm-read` event, `unread` in the list); an opt-in mail (`mail_messages`), at most one a correspondence until read, says who wrote and never what; `can_call` says who can be rung (replaces "not a mailbox" in 0059 and the refusal of an offline friend in 0105 and 0106) |
| [0170](0170-grand-dice-chess-is-a-game-of-its-own.md) | Grand Dice Chess is a game of its own (`grand-dice-chess`); its dice and their generator are in the position, the generator hidden from every view and redrawn for the bots; a turn of four dice is one impulse ended by the last die, `done`, no die with a move left or the last king, and the next dice are thrown there; the page shows a view's `dice` generically; a draw after 20 moves (turns, both seats together) with no capture and no pawn move, and no pie rule |
| [0171](0171-a-players-time-zone.md) | A player's time zone is their browser's (sent by the page, never worked out from an address) or the one their account chose; the page and mail tell times to turn up at in it, mail saying which zone (UTC when none is known) and the calendar staying in UTC; a wall time typed in a zone is read by the server, a repeated hour as its first time and a skipped one with the offset before the change |
| [0172](0172-a-seats-details-describe-themselves.md) | A game's view stays open and games register no schema; a seat's `details`, beside its counters, describe themselves by kind (`seat` alone so far), and a client leaves out a kind it does not know |
| [0173](0173-an-invite-only-game-has-a-seat-code.md) | An invite-only game has a seat code of six digits, made with it, which its creator sends with the link: taking an open seat needs it, except for the creator and the accounts invited; watching does not, and wrong codes are limited per game |
| [0165](0165-mcp-has-rate-limits-of-its-own.md) | MCP has rate limits of its own: `mcp_create_game` and `mcp_chat`, the twins of REST's, counted apart by the same limiter and key, set in the capabilities file (guest 30 and 30, user 120 and 60 a minute); a call over one is an error result with the limit and when to retry |
| [0164](0164-a-sample-position-is-the-games-own.md) | A sample position is the game's own: `preview` stays in the definition and the API sends it, reversing ADR 0124's row that moved it to the web file |
| [0161](0161-limits-on-batch-jobs.md) | Limits on batch jobs: ceilings a spec is refused over (workers, a bot's search, plies, games, decisions kept, name), a time limit that ends a batch and marks it, a player's allowances (queued, kept, games a day), an administrator's own session raising them for one batch; each an operator's setting; the batch is not slowed |
| [0160](0160-a-bot-ladder.md) | The bot ladder: Tactical, Minimax and MCTS play each other nightly (`BINGLE_BOT_LADDER`, midnight UTC by default) in each game family of two seats, for Glicko-2 ratings in a table of their own that never meets people's; one run at a time, in the batches' turn, bounded by games a pairing and a time limit; shown in the Ratings tab and the bot guide |
| [0140](0140-the-overlays-games-are-marked-private.md) | The private overlay's games are registered with `registry.RegisterPrivate` and marked `private: true` in the API, one flag rather than a word for their origin |
| [0139](0139-a-welcome-tour.md) | A welcome tour of slides is offered once on the main page to each guest and account, marked on the principal and in the browser; its pictures are drawn by the page's own code (the 3D client's are screenshots), and its slides follow what the server offers |
| [0138](0138-a-native-client-signs-in-with-a-session-token.md) | A client that is not a browser signs in with `token: true` and gets a session token, `bgs_…`: a browser's session in all but how it is carried, ended and listed the same way; a guest key sent with the sign-in merges into the account |
| [0137](0137-a-game-of-patience-won-is-celebrated.md) | A game of patience won in front of its player sends the cards home, then shows a few seconds of a picture in the spirit of its cards: fireworks for the game's own, a scene of its own for each themed set |
| [0136](0136-a-deal-of-patience-has-a-seed.md) | A game of patience records and shows the seed it was dealt from; a player may give one to play a deal again, a deal they chose keeps no best score and earns no quick-win badge, and an account has a deal history per variant (`GET /me/deals`) |
| [0135](0135-patience-is-scored-by-its-moves.md) | A game of patience is scored by the moves it was won in, the fewer the better: taking a move back uses one; a winner's score is kept in `scores` by the results worker, and a badge's `moves: {at_most}` asks for a win within so many |
| [0125](0125-a-binarys-games-are-chosen-when-it-is-built.md) | A binary's games are chosen when it is built: each game registers itself from a file of `internal/games/all` that a `no_<package>` build tag leaves out |
| [0124](0124-the-server-says-what-things-are-clients-decide-how-they-look.md) | The server says what things are and each client decides how they look: appearance leaves the definition and the API for a per-client file (`web.yaml`), and every game can be drawn without one |
| [0123](0123-tutorials-come-in-series-of-lessons.md) | Tutorials come in series of named lessons: the card's head names both, dots track progress, *Start Next Tutorial* leads on, Keep Playing is the tutorial's to offer, and an account keeps what it has finished |
| [0122](0122-a-patience-vocabulary.md) | A patience vocabulary: columns, foundations, cells, stock and `off` as parameters, compiled to one action; Solitaire's notation kept |
| [0119](0119-a-seeded-deal-at-the-start.md) | A seeded deal at the start: a declared game may hold `cards` and `deal` them into zones before the first move; draws during play and dice wait |
| [0115](0115-a-declared-turn-of-several-selections.md) | A declared turn may have several selections: parts with a `min`, a `max` and `distinct`, moved through by choosing, and `done` to stop |
| [0114](0114-impulses-selections-moves-and-gestures.md) | An impulse is what one seat chooses before the game needs another seat or chance, submitted at once; selections are its parts, a move its data and gestures the interface's, and a selections query lets bots and clients walk it |
| [0120](0120-move-cards.md) | Move cards: a card lists `moves` read by the seat's `forward`; a `card-move` action plays it and passes it on; `absent` gains `of_seat` |
| [0121](0121-a-card-turned-up-cannot-be-taken-back.md) | A card turned up cannot be taken back: in a declared game, a selection that shows a seat a card it could not see ends the impulse |
| [0113](0113-the-api-describes-itself.md) | The API says where to start at `GET /api`, and serves its own docs (added to by 0134) |
| [0112](0112-legal-moves-go-to-whoever-holds-the-seat.md) | In a game with secrets, legal moves go to whoever holds the seat |
| [0111](0111-a-tutorial-points-at-the-page-by-name.md) | A tutorial points at the page by name, not by selector |
| [0110](0110-branding.md) | An instance can have a name and an icon of its own, set at start |
| [0109](0109-scheduled-games.md) | Scheduled games: a lobby that stays open, invitations with calendar files, and agreeing the earliest common time |
| [0108](0108-a-great-old-one-emerges.md) | A Great Old One's first awakening is a show on the map, its art procedural SVG, with a badge in the history to replay it |
| [0107](0107-who-can-find-a-game.md) | Seats kept for friends, friends-only and invite-only games: lists and seats are restricted, not the game (partly replaced by 0173) |
| [0106](0106-presence-can-be-hidden.md) | An account can choose not to be seen online: hidden from friends and from *Here now* alike (a message to a hidden friend stored, as to one away, since 0169) |
| [0105](0105-friends.md) | Friends: requests, messages only between friends, stored invitations to games (messages stored since 0168, and written to a friend who is away since 0169) |
| [0104](0104-the-setup-asks-for-no-name.md) | The setup asks for no name, and Cthulhu Wars' setup has titled sections, with a card for each sand-timer spellbook |
| [0103](0103-one-history-card.md) | The history is one card with one set of step buttons, written out in words or as notation, and not two tabs |
| [0102](0102-joining-and-reading-back.md) | Join Game joins or watches by itself, under the profile's name; unread chat is counted by the browser; the rule of the History tab goes to your last move in the Moves tab |
| [0101](0101-the-x-resigns-and-games-are-found-where-they-are-wanted.md) | The ✕ of an active game resigns from it, after asking; a game's games are in its setup, and tables looking for players in Join Game |
| [0100](0100-a-move-gathers-its-units.md) | Cthulhu Wars: the page gathers the units of a Move from one area and sends them to one destination, and a Move always waits for Done (partly replaced by 0114) |
| [0099](0099-impulses.md) | The seat to act is the impulse seat, everywhere, and the impulse card names it over what it is asked to choose, for everyone (partly replaced by 0114) |
| [0098](0098-prototype-games-and-rules-versions.md) | Prototype games: each version of the rules is a folder holding the whole game and a game of its own, `family-version`; the family's name means the newest, and a game keeps the version it started with |
| [0097](0097-every-map-is-traced.md) | Cthulhu Wars: every Earth and Primeval board up to five players is traced, the two four-player Primeval boards become layouts, and each board's own print decides its borders and Glaciers |
| [0096](0096-earth-glyphs-and-starts-follow-the-board.md) | Cthulhu Wars: Earth's glyphs and the Black Goat's and Crawling Chaos' starts follow the printed boards |
| [0095](0095-a-map-traced-from-a-scan.md) | A map may be traced from a scan and have a generated picture behind it, with no pixel of the scan in the repository |
| [0094](0094-the-cthulhu-wars-setup-picker.md) | Cthulhu Wars' setup is a picker of single items, each still an option of the create call; saved setups are an account's, shared by choice |
| [0093](0093-cthulhu-wars-later-cards-and-the-primeval-map.md) | Cthulhu Wars: the later Loyalty Cards share one action, and the Primeval Map is drawn by hand |
