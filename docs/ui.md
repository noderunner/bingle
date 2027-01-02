# Web UI

Plain ES modules served from `internal/web/static` — no build step
(ADR 0013). Three pages:

* **Home** (`/`, `js/home.js`): an italic *fun fact* (`js/facts.js`, a new one
  at random on every load) over one card with three tabs — *Games*, *Puzzles*
  and *Global Chat* (see *The home page* below). The bar at the top has three
  icons: *Active games*, *Join Game* and the *profile*.
* **Profile** (`/profile`, `js/profile.js`): three tabs, `#tab-settings`,
  `#tab-badges` (an account's only) and `#tab-finished`, with the panels
  `#panel-settings` (name, email and the email notification switch, friends,
  ratings), `#panel-badges` and `#panel-finished` (the finished games). The
  address names a tab other than Settings (`/profile#badges`). For an account, its badges in
  `#badges-list`: every badge there is, `li[data-badge][data-earned]`, those not
  yet earned `.unearned` (greyed out), filtered by the chips `#badge-filter`
  (platform or a game) and `#badge-shown` (all, earned, not yet), remembered in
  the browser.
* **Player** (`/players/{handle}`, `js/player.js`): an account's badges as others
  see them, in `#player-badges` (only those held; `.badge-also` marks one the
  reader holds too), and its listed ratings. A guest is asked to sign in for those.
  Anybody sees its statistics, `#player-stats-box`, where it has any: `#player-stats-game`
  chooses among the games they are of, and `#player-stats` is the same report as the
  setup page's *Player Stats* tab (below).
  A badge is drawn (`js/badges.js`) as `.badge-medal`: its game's icon
  (`img.badge-icon`, from the game's `web.yaml`), or the page's trophy
  (`svg[data-icon="trophy"]`) for a platform badge or one with no icon, greyed out
  (`.unearned`) when not earned yet, with `.medal-bot` at its lower left and
  `.medal-people` (a gold star) at its lower right for the ways it was earned. A
  badge opens nothing: its item says all there is.
* **Game** (`/game/{code}`, `js/game.js`): board, players, hands, move list,
  history, undo/resign, analysis, rules, export.
  * `js/game-state.js`: the page's state (`S`) and the accessors that only read it, which the page's modules share.
  * `js/game-analysis.js`: analysis, with *Import moves…* and *Play from here…*.
  * `js/game-tutorial.js`: the tutorial a room plays: its card, its steps and the scripted replies.
  * `js/game-help.js`: the "?" button and the modal behind it, which the options window's sections share.
  * `js/game-reactions.js`: the reactions dock of the options window, and the page's reaction settings.
  * `js/game-autoplay.js`: the Auto-Play Timeout section of the options window, and loading and saving the option.
  * `js/game-keyboard.js`: the keys of the game page: Enter, Escape, Backspace, the arrows, Home and End.

## Languages

Every page is in the language the account or the browser chose, or else the browser's own, with `<html lang dir>`
set by the server; Arabic is laid out right to left, boards and notation left to right. The **Language** setting is
in the profile window (`#profile-window-language`) and on the profile page (`#profile_language`). The page's words
come from `t()` in `js/i18n.js`: see [docs/languages.md](languages.md) and [ADR 0141](decisions/0141-interface-languages.md).

## Time zones

A time to turn up at is told in the reader's time zone: the one an account chose in its **Time zone** setting (the
profile window's `#profile-window-time-zone`, the profile page's `#profile_time_zone`; for accounts only), else the
browser's own. The server writes the zone chosen into every page (`<meta name="bingle-time-zone">`), and `js/times.js`
formats a time in it (`formatTime`), fills a datetime-local field in it (`fieldValue`) and says how a time typed in one
is sent (`typedTimes`): as a moment in the browser's own zone, or as the wall time and the zone, which the server reads.
It holds the tournament pages, a lobby's time and its muster's times, the setup page's schedule (`#schedule-tz` names
the zone), invitations in the friends list and the tour's card. When a signed-in page asks who it is and the browser's
zone is not the one the account has, it sends it (`POST /auth/browser-time-zone`), for the account's mail
([ADR 0171](decisions/0171-a-players-time-zone.md)).

## Identity

A player is a guest (a browser, by its guest key) or a signed-in account ([ADR 0067](decisions/0067-principals-and-guest-keys.md),
[ADR 0068](decisions/0068-accounts-sessions-and-passwords.md)); a seat is its owner's. The browser remembers
`{room code → name}` in `localStorage` (`bingle.games`), merged with the server's "My games". Opening a game you have no name for shows a
small gate: join an open seat, continue as a seated player's name, or watch.

## The fitted game page

Every game, once out of the lobby, is drawn by `renderFitted` (a phone has its own pages for the area maps and the card
games, in `renderMobile` and `renderMobileCards`: see [the phone page of a map](#the-phone-page-of-a-map)) ([ADR 0092](decisions/0092-a-game-page-that-fits-the-screen.md)). `body.fit-screen` makes
the page exactly as tall as the window, with no page scroll and no footer. The `.board-column` is as wide as the board
can be drawn at that height (`--board-aspect`, from the board's `viewBox`; the map's canvas; a fixed shape for a board
that grows, such as a free board's), leaving `#play-rail` at least `--rail-least`.
The rail has what is left, up to 40rem, and any width beyond that is shared by the outer margins. It holds the cards in
one column and scrolls by itself, keeping its place across redraws: the tutorial (which stays in view at the top of the rail as it scrolls) and any notices, `#impulse-card`,
`#players-card` (`#seat-stack` at a table of three or more), voice, chat and history. On an upright screen under 980px
wide, the rail goes under the board, whose row is no taller than the board.

- **A table of cards** (`.boardless`) has no shape of its own. The rail is at most 26rem and the table takes the rest of
  the width, with cards sized to the window. The column scrolls if a pile of cards runs long.
- **A map** (`.areas`) sits at the top of its column under the round bar, with a wider rail (`--rail-least`). What is
  under it (`#map-under`, the battle and an exchange at the map's left edge) keeps its height, and the map takes what is
  left. The card of the unit last clicked (the page script's `unitInfoCard({brief: true})`, `.map-overlay`) is laid
  over the map, inside its frame, in the corner farthest from the unit (`data-corner`, `nw|ne|sw|se`, from where the
  click was); a click on the map away from the units closes it, a click on the card does not. A map short of height
  is drawn narrower than its column, so the round bar and `#map-under` are as wide as the map is drawn, and the card's
  corners are the map's (`--map-width` and `--map-height` on `.board-wrap`, kept by a `ResizeObserver` in `fitToMap`).
  The rules for the map's own picture are written `#board > svg`, so that they leave the icons of a card over it alone. The rail's cards take turns behind
  `.rail-tabs`: `#rail-tab-seats`, `#rail-tab-talk` and `#rail-tab-history`. Every pane stays on the page, so a message being typed survives a change of tab.
  The talk and the history fill the height the rail has left.
- **A seat's card** is a summary: its numbers and an `.expand-toggle`. Open (`.seat-more`), Cthulhu Wars has a line between its sections and its words in the cult's color (`--seat-ink`); another game's
  have a `.faction-heading`. `.spellbook-grid` holds `.spell-tile`s in two columns: the six requirements, then the spellbooks
  to come. A spellbook earned takes the place of a met requirement, in listed order, since the server keeps which are
  met and which are held but not which paid for which. `S.expanded` is the one card open, a seat's or `#neutral-window`.
  A phone shows each seat whole, on a page of its own (`seat-<n>`).

No `.status-bar` is drawn on this page. While a game is being played, `#status-message` stays as `.sr-only` for screen
readers. For a result, history, analysis or a game waiting for an opponent, the message and the bar's buttons (`#rematch`,
`#return-live`, `#analyze-here`, `#exit-analysis`, `#play-from-here`) are in `#impulse-card`, whose heading says which it
is. The game's badges are in `.table-badges`, with `#conn-badge` shown only when the connection is not live.

`#impulse-card` holds the move bar and what the player chooses from: their hand and the move cards (`#cards-panel`).
Its height is limited to the rail's, and it scrolls inside if it needs more. On the player's turn it has `.acting`, which pins it to the edges of the rail, so it
is in view however far the rail is scrolled. It neither moves the rail nor takes the keyboard.

Once a piece is chosen, `#pending-move` shows the game's `piece_action` word and the piece's picture. *Back* (`#back`)
is the only button that undoes a gesture here: `#reset-move` is not drawn, and Esc still clears the move. A selection in Blooms
is a color and a cell, so the two did the same thing; a game whose selections take more gestures will need to look at this when it joins.

## The phone page of a map

Turning the phone changes what it shows (`renderMobile`). Upright, it has the cards, swiped between: the actions (with the
status, any tutorial and notices), the round, each seat, the history and the chat. On its side, `body.m-landscape`
gives the whole screen to the map, with no bars, for tapping areas, moving units, pinching and dragging. On the player's
turn `#m-turn-note` says so, and asks them to hold the phone upright when the next choice is not on the map. A pending
move carries across the turn of the phone. On the history's page the list itself scrolls (`#events` or `#move-list`, not
the pane around it), as on a computer, so it opens on the newest move and the buttons to the first and the latest position
take the list with them.

`isLandscape` asks the device (`screen.orientation`), not the window: an on-screen keyboard makes an upright window
wider than it is tall. With a mouse, on the phone layout asked for in the options, the window's shape decides. A touch
screen no taller than 500px counts as a phone, since a large phone on its side is wider than the 900px that otherwise
marks one. A player with the phone's rotation locked sees only the cards.

**Hover cards on a touch screen.** A touch screen has no hover, so every hover card (`hoverCard` in `js/tooltip.js`: a
unit's icon, a spellbook, a requirement, a neutral item, a hand's tile) opens on a **tap** instead, pinned
(`.hover-card.pinned`): it stays until a touch anywhere outside it, or a second tap on what opened it. A pinned card takes
the touch, so it can be read and scrolled. An element that does something when clicked (a button, a link) keeps doing it
on a tap and opens no card, unless it asked for `keepOnClick` (the setup's tiles), when the tap does both. The tap is
told from a mouse by the pointer's type, and the hover and focus a browser makes up after a touch are ignored. This is
the default for every hover card: a new one needs nothing more.

**A piece's card.** A piece kind's `rules` is on a card: its picture, name and text. With one such kind the card is on
the hand's tiles only. With two or more (`piecesHaveCards` in `js/game.js`) it is also on the rows of the Supply card and
on the board, for the piece on top of a square as the viewer was sent it, with the height of a stack (what is in it, when
the pieces differ) and the words of the square's tint. On the board (`restCards` in `js/tooltip.js`, one set of listeners
on the board's svg, not one per square) it opens when the pointer has rested half a second, at once on keyboard focus,
and by touch. It stands beside the board where it fits, and a click, which stays the move's, closes it until the pointer
has left the square. Where a tap is a move, on the board, the hand and the supply, a **long press** (half a second, not
moved) pins the card and is no tap. A button that cannot be used hears nothing, so its card is on its `.card-holder`; a
row of the supply is a tab stop, a disabled tile of the hand is not. A square or row with a card has no native title; its
`aria-label` stays, and an open hover card describes its element (`aria-describedby`). A look's `display.piece_cards`
names the places a card opens, of `board`, `hand` and `supply` (`cardsAt`; Element's: the Supply card alone); unset, all.

## How moves are entered

The server lists every legal move of the position
(`GET /api/games/{code}/selections`). Each selection carries `gestures`, the
ordered gestures that enter it:

| action | steps |
|---|---|
| step | `pos(from)`, `pos(to)` |
| place | `piece(type)`, `pos(square)` |
| move-stack | `pos(from)`, `count(n)`, then one `pos` per piece dropped |
| jump | `pos(from)`, then one `pos` per landing square |
| slide, leap | `pos(from)`, `pos(to)` — and `pos(aim)` when the slide shoots |
| pass, swap | `action(id)` — a single button |

`js/builder.js` (`MoveBuilder`) filters that list by the gestures made so far
and reports which may come next. The page highlights next squares,
enables next piece buttons in the hand, and shows a pick-up count picker. Forced
choices (one piece type, one count) are taken automatically. When the
gestures spell out a legal move it is complete: with *preview and confirm* on
(default) the resulting position is previewed via `simulate` and a **Submit**
button appears; otherwise the move is sent immediately. Before that, a slide
that shoots shows its piece where it went once the destination is chosen, so
the aim is chosen from there (`movedSoFar` in `game.js`: every move still
possible shares its `from` and `to` and has an `aim`; a declared game's only).

Because the UI only follows the server's list, any new game works without UI
changes. (Keyboard play is described at the end.) Hovering an empty target
square previews the piece a click would place, in the color it will have.

In the words of [ADR 0114](decisions/0114-impulses-selections-moves-and-gestures.md), each option listed here is one
selection, and its `gestures` are the clicks that enter it.

## Turn tracking

* Status bar: whose turn, a *Your turn* badge, move number, connection state.
* The seat strip of the player to move is highlighted.
* The tab title gets `● Your turn — …` and the tab icon an orange dot;
  browser notifications fire when it becomes your turn, or you earn a badge,
  while the tab is hidden. They are on by default for an account and off for a
  guest (`js/browser-notify.js`). A site cannot give itself the browser's
  permission, so an account's first page offers it once, in a small card whose
  *Turn on* asks the browser; *No thanks*, the game page's *Notify me* box or
  blocking them in the browser turns them off. The lobby tab shows `(n) Bingle` for n games waiting on you and
  refreshes every 20 seconds.
* "Last move N min ago" and the lobby's *Your games* list (turn-flagged).
* Optional **per-move time limits** (set when creating the game): a countdown
  appears on the strip of the player to move, turns red in the last minute,
  and when it reaches zero the page asks the server, which ends the game on
  time and tells everyone.
* An optional **game clock** (a chess clock, for a game of two seats or more, with `#clock-handicap` only at two; off
  unless the setup asks for it): *every* seat strip carries its own clock
  (`.clock[data-clock="<seat>"]`), the running one marked `.running` and
  counting down to the turn's deadline while the others hold still. The first
  player to run out forfeits, told to the page the same way. The field in the
  setup is `#clock-field`: `#clock_seconds` chooses no clock, minutes or a long
  time (2 hours, 1 day), and with minutes `#clock_minutes` takes any whole number
  from 1 to 60, starting at the game's `default_clock_minutes` (10 if it names
  none) until the player types their own. `#clock-handicap` gives each player the
  same pair (`#clock_seconds_1` with `#clock_minutes_1`, and `_2`); choosing
  a clock clears the time per move and the other way round, as a game is
  played with one or the other. With a clock chosen, `#clock-increment-row`
  offers `#clock_increment`, the time added for each move, which the seat's
  clock mentions in its tooltip.

* **Rated games.** The setup offers `#rated-field` with `#rated` to a signed-in
  player at a table of two. Choosing it picks *A friend*, shuts the other opponents,
  and sets a clock if there is none; a handicap, a time per move or taking the clock
  away gives the choice up. The game page has `#rated-badge`, each seat a
  `.badge.rating[data-rating]` with the change once the game is over, and
  `#rating-note` when a result did not count. Auto-Play is not offered. The home page's *Ratings* tab (`#panel-ratings`, `js/ratings.js`) has
  `#leaderboard-game` and `#leaderboard tr[data-handle]`, then the bot ladder
  (`#bot-ladder`, `js/botladder.js`: a game's `select` and `tr[data-bot]`, ADR 0160),
  which the guide to the bots repeats at the end of its section on it
  (`#bot-ladder-guide`); the profile has `#ratings-box`.

* **Tournaments.** The home page's *Tournaments* tab (`#panel-tournaments`,
  `js/tournaments.js`) lists them in `#tournament-list`, and offers `#tournament-new`
  to whoever holds `create_tournament`. `/tournament/{id}` (`#tournament-page`) has
  `#tournament-status`, `#tournament-actions` (`#t-open`, `#t-enter`, `#t-leave`,
  `#t-start`, `#t-abandon`, `#t-edit`: only what the server would allow),
  `#tournament-entries` before it starts, `#tournament-standings` after (no score or S-B in a knockout), a knockout's
  `#tournament-bracket` (a column a round, `.bracket-round`, its matches in order and the winner `.won`; it
  scrolls inside itself when narrow, and runs from the right in a language written that way), and
  `#tournament-schedule`. It reads the tournament again every 30 seconds while it is
  open or running. A tournament game has `#tournament-badge`, a link back, and no
  Auto-Play. No rule of a tournament lives in the page. A real-time tournament reads
  itself every 5 seconds and adds `#t-check-in` and `#tournament-check-in` during its
  check-in, `#tournament-your-game` while the player has a game going on and
  `#tournament-break` between rounds. Its game has `#first-move` until the player's first
  move, and `#next-game` once their next game has started.

## History, Back, analysis

* The move list and ⏮ ◀ ▶ ⏭ browse any past position read-only (the position
  comes from `GET …/state?at_ply=N`), a move at a time: the selections of one
  impulse are one entry and one step (ADR 0114).
* **Replay game** steps through the moves automatically; the address bar
  carries `#move=N` while you browse so a position can be shared.
* **Offer draw** / **Resign**: a draw offer shows as a banner on the
  opponent's page with *Accept* / *Decline*; any move withdraws it.
* **A move is built in the page and sent whole** ([ADR 0114](decisions/0114-impulses-selections-moves-and-gestures.md)).
  Each selection asks the server what may follow (`GET …/selections?made=…&ply=N`)
  and, while the impulse goes on, the page holds it as the pending move: the board
  shows the position after it, and nothing is sent. The page keeps the pending
  move in local storage (`bingle.pending.<room>.<seat>`), so a reload brings it
  back; one made at a ply the game has left is dropped. The selection that ends the
  impulse waits for *Submit* (`#submit-move`, Enter), unless the player turns off
  `#opt-confirm`, and then the whole move goes in one call, with its `ply`. **Back**
  (`#back`, Backspace) clears a gesture, then takes the last selection off the
  pending move, without the server. A button such as *End turn* plays at once:
  pressing it is the Submit. A move with nothing left to choose, such as a forced pass,
  always gets `#submit-move`, as nothing else could play it.
* A game for one seat, and a tutorial (whose script counts selections), send each
  selection as it is made. In a game for one seat Back takes a move back with
  `POST …/undo`, but not one that drew or turned a card up; a tutorial takes back
  nothing it has sent. Rows of an impulse not yet over (a tutorial's, or a game
  stored before moves were sent whole) stay out of the move list until it is over ([ADR 0086](decisions/0086-games-for-one-player.md), as narrowed).
* **Resign** concedes, and needs a second click to confirm.
* **Hint** (only in games against bots, or in analysis / review of a finished
  game) asks a bot what it would play (minimax where piece counts matter, MCTS
  elsewhere): the squares are ringed, the banner shows the move — with MCTS its
  estimated chance of winning and the next-best moves — and *Use it* fills it
  in for you.
* **Analyze** (from the live position or any past one) lets you play moves for
  both sides in a scratch variation. Each move is applied by
  `POST …/simulate`; nothing is stored. *Take back* steps the line back.
  *Import moves…* plays a pasted move list (PTN or one move per line; move
  numbers, results and comments are ignored) out from the analysis position,
  stopping at the first illegal move. *Play from here…* turns the position into a new game (against a
  bot or a friend, from either seat): the new room starts from that position.

The *TPS* button (Tak) copies the position on screen — live, historical or in
analysis — as a TPS string for other Tak tools, and *Image* downloads it as an
SVG.

## The home page

**Fun fact.** `js/facts.js` holds the snippets — game theory in game design,
the algorithms that play games (minimax, alpha-beta, Monte Carlo tree search)
and facts about the implemented games. One is drawn at random when the page
loads (`#fun-fact`). Keep them checkable: the Tak figures are *computed*, not
quoted — the number of ways a board can be filled within each side's pieces
(a stack is any sequence of colors with a flat, a wall or a capstone on top;
a generating function over the piece budgets), an upper bound on the positions
that can arise: 2.6 × 10^37 for 5×5 and 3.7 × 10^53 for 6×6.

**Tabs** (`#tab-games`, `#tab-puzzles`, `#tab-analysis`, `#tab-chat`; arrow keys
move between them, and the URL hash — `/#puzzles`, `/#analysis`, `/#chat` —
selects one).

* *Games*: the gallery (`.game-card`). Picking a game replaces the gallery by
  its **setup** (`#game-setup`, with tabs: `#setup-tab-new` *Create Game*, `#setup-tab-tutorials`, `#setup-tab-practice`, `#setup-tab-active`;
  a preview, the description, the variants as the list `#setup-variant` in `#setup-variants` (under it `#setup-designer`, the designers of a variant whose designers are not its family's), then `#create-game-form`, whose name is the profile's); *All games*
  goes back, the page's own tabs (`#home-tabs`) away until then, and `/?game=ID` opens the setup of a game directly. For a game of
  two seats the *Opponent* list also has **Two bots** (`@bots`: nobody plays;
  `#botmatch-a|b|speed` choose the bots and the pace, and you watch the match
  as a spectator — `POST /api/bot-matches`). **Start from** (`#start-mode-field`,
  for two-seat games without chance) chooses *A move log*: upload a file
  (`#import-file`) or paste (`#import-text`) a PTN document (a `[Size]` header
  is enough to pick the Tak board) or just a list of moves. The record is
  validated move by move — an illegal move is reported by its number — and
  then opened in a review room as a spectator, with the full move list, replay
  and analysis. `[Player1]` / `[Player2]` headers name the seats and a `[TPS]`
  header sets the start position.
* *Puzzles*: see *Puzzles* below.
* *Analysis* (`js/analysis.js`, built the first time the tab is shown): where a
  batch of bot-versus-bot games is set going for **any** game and read. *Run Batch*
  (`#analysis-game`, one `#analysis-seats .analysis-bot` per seat of the chosen
  game, `#analysis-games`, `#analysis-rotate`, `#analysis-start`) above the
  batches (`#analysis-batches li[data-batch]`, each titled by its game's name
  alone, with its status, *Report* and a link to the full one at `/batches/{id}`).
  *Report* (`[data-open-batch]`) opens the batch's card on `.analysis-seat-card`,
  *Win Rate by Seat* (the win rate of each seat with a 95% Wilson interval and a
  marker at an even share), and `.analysis-endings`, *Result Summary*; it follows
  the batch while it runs, and *Report* again closes it. *Bot Report* (`#analysis-bot-report`) opens the chosen game's
  bot report (ADR 0184), or asks for it when there is none. The reports are rows above the batches
  (`#analysis-bot-reports li[data-bot-report]`, hidden when there are none) with their status or *Out of date*,
  *Stop* (`[data-stop-report]`) for whoever asked, and *Report* (`[data-open-report]`), which opens the findings
  (`.bot-report-findings`), the numbers (`.bot-report-text`, English and left to right in every language) and *Make
  Again* (`[data-make-report]`). While the tab is shown, a book in the top bar
  (`#open-bot-guide`) opens **the guide to the bots**, *Game Analysis with Bots*, in
  a window like the rules window (`#bot-guide-dialog`, `#analysis-guide`): `GET
  /api/bot-guide`, Markdown rendered by `js/markdown.js` with its drawings from
  `/api/bot-guide/assets/`, under the window's title rather than its own.
* *Global Chat* (`js/global-chat.js`): one room everybody shares
  (`#global-chat-log`, `#global-chat-name`, `#global-chat-input`,
  `#global-chat-send`, the emoji picker of the game chat). History comes from
  `GET /api/chat`; new messages arrive over `/ws-chat` (reconnecting, and reading
  what was said before each time it opens), and a
  badge (`#chat-tab-badge`) counts the messages the person has not read: those
  that arrive while another tab shows, and those said while this browser was
  away — the newest message it has shown is remembered
  (`localStorage` `bingle.chat.seen`), so coming back to the page says how much
  was missed. Reading the tab clears it.

**A picture behind a map.** A game whose look names `board.art` (in `web.yaml`, per variant) draws it behind its areas (`image.map-art`, `svg.has-art`): the areas are then transparent, there only to be clicked and lit up. The same element is used on every redraw, so a move does not make it flash. Its look's `data.ice_glyphs` draws `.ice-glyphs` over it, with the layer `#opt-layer-ice` in the game options (`bingle.layer.ice`). `data.glyph_marks` puts an area's Desecrate glyph where the board prints it (`.area-glyph-badge.printed`, no disc); elsewhere it stands in a round badge beside the name. The glyphs' shapes are in `cw-map-glyphs.js`, generated.

**Setup options.** A game's `bool` options are check boxes: under the seats for a
table of three or more, or of factions (`#slots-field`), and in a field
of the game's own for a game of two (`#setup-options`, hidden when the game has
none). The **pie rule** (`#option-pie-rule`) is one of these: it starts ticked
for a game normally played with it (Hex, Gomoku) and unticked for a game that
only offers it, and it is sent as an option only when it differs from that, so
the plain game keeps the plain id and the other choice opens `<id>~pie` or
`<id>~nopie`.

**Top bar** (`js/topbar.js`, also on the profile page). Its icons are drawn by
`js/ui-icons.js` (each `svg.ui-icon[data-icon]`, so a page or a test can tell
which picture a button carries).

*Active games* (`#open-active-games`) opens `#active-games-dialog`: the list of this browser's games that are not finished
(`#my-games li`), with title, opponent, *Your turn* / *Their turn* / *Waiting* / *In the
lobby*, how many seats are still open (`.badge.open-seats[data-open-seats]`), *Open*, and
✕. The ✕ resigns from a game in play after asking, and says so if that ends it for the whole
table; a game that has not started only leaves the list, after asking
([ADR 0101](decisions/0101-the-x-resigns-and-games-are-found-where-they-are-wanted.md)). On a screen narrower than 560px a game of this list, and of the
*Join Game* window's, takes two lines: its name and players (and the ✕) above, its badges and its button below.

The games of a game are in its setup (`#setup-tab-active`: `#setup-active-list li`, each with
*Watch*), and *Join Game* (`#open-join`) lists the tables waiting for players
(`#join-open-games li`, each with `button[data-join]`).

Its badge (`#active-badge`) counts the games where it is your turn, which also
shows in the tab title and on the tab icon. *Join Game* (`#open-join`, a plus, `data-icon="plus"`) opens `#join-dialog` (`#join-game-form`: `#room_code`, which takes
a code or a link, and `#join-submit`; then *Public Lobbies*). It takes an open seat, or a place to watch at a full table, under the
name in the profile ([ADR 0102](decisions/0102-joining-and-reading-back.md)). An unread count is `.unread-count` on *Open*.

The speech-bubble icon (`#open-friends`, its badge `#dm-badge` counting what waits to be read or answered) opens
**`#friends-dialog`**, for signed-in accounts ([ADR 0105](decisions/0105-friends.md)). On the left: adding by handle
(`#friend-add`), *Friend requests* (`#friend-requests`, `[data-accept]`, `[data-decline]`), *Game invitations*
(`#friend-invites`, *Accept* is `[data-join-invite]`, *Decline* or for news *Dismiss* is `[data-dismiss]`), the friends with a dot for who is online (`#friends-list`,
`.friend-dot.online`) and *Waiting for an answer* (`#friend-outgoing`, `[data-cancel]`). On the right, for the friend
chosen (`#dm-title`): *Call*, *Invite to game* (`#friend-invite`, then `#friend-invite-game` and `#friend-invite-send`),
*Remove friend* (`#friend-remove`), *Block* (`#friend-block`) and the conversation (`#dm-log`): its latest 100 messages, and older ones loaded as it is scrolled to the top, keeping the reader's place (ADR 0168). The window opens on the most recent conversation; with none, the chat area is blank. A request and an invitation have *Block* too
(`[data-block]`); each asks first. Any friend can be written to, online or not, and finds the message when they come back
(ADR 0169); only one who can be rung (`can_call`) has *Call*. A correspondence with somebody who is no longer a friend says so
(`#dm-offline`) and has no box. How many messages are unread is the server's, the same on every device: the badges count
the other's messages after the last read, and showing a correspondence in the open window marks it read (`POST /dm/read`),
which clears it on the account's other pages. The profile page has the switches for mail about requests (`#friend-mail`), for
mail when a friend writes while you are away (`#friend-dm-mail`), for being invited to games (`#friend-invites`, on by default) and for being seen online (`#friend-presence`), and
lists those blocked (`#blocked-box`, `#blocked-list`, *Unblock* is `[data-unblock]`), shown only when there are some.

In the setup, a signed-in player can keep a seat for a friend: in the seat's list under *Reserve for a friend* (`.slot-select`, value `friend:<handle>`), or
for a table of two under *A friend* (`#reserve-friend`). *Invite only* (`#invite-only`) keeps a game off every list. In the lobby a kept seat has `[data-reserved]`, the host
can give it up (`[data-act="release"]`), and a visitor with no seat to take sees `#lobby-all-reserved`. ([ADR 0107](decisions/0107-who-can-find-a-game.md))
An invite-only game's lobby shows its creator the **seat code** under the link (`#seat-code`, *Copy code* `#copy-seat-code`). A visitor who
needs it types it beside their name (`#lobby-seat-code`, or `#gate-seat-code` at a table of two with no lobby), where the *Open in client*
link is then left out; the top bar's *Join* sends them to the game to watch, and to type it there. ([ADR 0173](decisions/0173-an-invite-only-game-has-a-seat-code.md))

In every chat a player's handle is a badge (`.handle-badge[data-handle]`). To a signed-in player it offers a friend request (`#friend-pop`,
`#friend-pop-send`, or `#friend-pop-accept` if they have asked); it does nothing for a friend, for yourself, or for a guest.

With *Real-Time Game* ticked, a signed-in player's setup has *When to Play* (`#schedule-field`, `input[name="schedule-mode"]`: `now`, `time`, `windows`, the last called a **muster**: several times offered, for the players to choose from), with a time
(`#schedule-at`) or times (`.schedule-slot`, `#schedule-add-slot`), and who to invite (`.schedule-friend`, `#schedule-handles`). A muster's first time starts as an hour from now, and each one added as a day after the last field's time (empty if that is past the 30 days). The lobby then has `#lobby-schedule`: when it is
(`#schedule-when`, `#schedule-ics`), or the times to answer (`#schedule-slot-list input[data-slot]`, `#schedule-decide`, `#schedule-new`), and `#schedule-cancel`. ([ADR 0109](decisions/0109-scheduled-games.md))
Whoever holds a seat answers the times too, a guest who came with the seat code included, and `#schedule-people` names them as they sit
([ADR 0175](decisions/0175-a-muster-counts-everybody-at-its-table.md)).

The person icon (`#open-profile`) opens **`#profile-dialog`**, a floating window
rather than a page: *My Name* (`#profile-window-name`, saved as you leave the field; a guest who has not chosen one
has a two-word name from `js/names.js`), for a guest *Move to Another Device* (`#guest-box`), for a signed-in account **Here Now**
(`#profile-here`, `#here-list li[data-address]`, `#here-count`) — everybody whose browser has
said it is here in the last few minutes, your own entry marked `.me`, with a
button beside each of the others (`[data-friend-action]`): *Add friend*, *Requested*, *Answer*, or for a friend
*Message*, which opens the friends list on them — and *All Settings* (`#profile-page-link`), the page of the
email notifications and the finished games. `js/here.js` tells the server every
minute that somebody is here (every eight seconds while a window that shows the
list is open). Only a signed-in account is listed, under its handle; a guest is told that guests are not
listed ([ADR 0073](decisions/0073-account-only-features.md)).

**The top bar of a game** carries the same icons as the main page — the active games with the
count of those waiting for you (`#open-active-games`), joining a game (`#open-join`) and the
profile (`#open-profile`) — after *Rules* and *Options*, so it is easy to see that it is your turn in
another game and to switch to it. The title and icon of the tab stay the game's own.

**Profile** (`/profile`). The settings are kept in this browser: the name (`bingle.name`, offered when creating or joining), and
`bingle.profile` = `{email, notify}`. The email and the switch are *stored
only* — nothing is sent or read by the server until the email notifications
(`docs/history/email-notifications-plan.md`) are built. *Finished games*
(`#finished-games li`) lists the games of this browser that have ended, with
*Review*.

## Games with a Go ruleset (Courtfall)

Games whose `info.engine` is `"ruleset"` draw a few extra things from the
position's derived view (`state.ext.view`, so it also works in history and
analysis) and the game's `display` legend:

* terrain **tints** (and glyphs) on hexes, condition **stones** beside units,
  the active unit's dashed ring, deployment zones during setup;
* a scoreboard per seat in the seat strip (Court, Momentum and VP with pips);
* the **prompt** — what the position is waiting for — in the status bar;
* an **exchange panel**: both sides' dice with their success numbers and
  tallies, the opponent's commit as "committed in secret", and your failed
  dice as buttons while you may reroll;
* a **dice panel** (`#dice`), from `view.dice` (`[{value, piece, used}]`): each die of the
  turn with the icon of the piece it moves, a used one dimmed, in the impulse card (Grand
  Dice Chess); a screen reader hears each die's number and piece;
* the history card's *Friendly* view telling every move (from `GET /history`), and a
  *Key* tab in the rules window that explains the tints and marks;
* a flat decision list instead of paired moves.

Decisions are entered position-first: click a unit or hex, then pick the verb
that applies (Activate, Strike, Shove…) and, where it asks, a number (attack
dice, VP to buy). Decisions are submitted at once — there is no preview step
for these games — and moves that depend on dice are never previewed.

## Themed sets of cards

The create form has a **Cards** field (`#card-set-field`, `#card-set`) for a game whose deck is
standard (`cards.standard` in the game's info: at most eight suits, and nothing but plain cards of a
suit and a rank, and jokers). `#card-set-preview` shows a set's back, its eight suits (those the game
does not reach dimmed, `.ts-unused`) and its four jokers.

The set belongs to the table ([ADR 0085](decisions/0085-card-sets-belong-to-the-table.md)): it is
stored with the game, sent to everyone as `card_set`, kept by a rematch and by *Play from here*, and
there is no way to change it at the table. `js/card-sets.js` holds the sets and draws them;
`js/card-lettering.js` letters the ranks. A themed card has the class `themed` and `data-set`. Its
tooltip gives the set's name for the suit and the one the rules use when it is another: *9 of Tree Frogs
(hearts)*, but *9 of Hearts* in Classic Extended. The
suit pictures on a board of terms follow the set (the Tricks fixture's page script draws them from it).

## Player Stats

**Player Stats** ([ADR 0188](decisions/0188-a-players-statistics-are-summaries-of-their-games.md)): a signed-in player has the setup tab
`#setup-tab-stats`, after *Active Games*, for a game whose page script exports `playerStats`. `js/player-stats.js` draws it in
`#setup-stats`: the filters `select[name=faction]` and `select[name=opponents]`, then each section as
`section.player-stats-section`. A chart is `.player-stats-chart`: bars, or a line for each series round by round
(`svg.chart`), that are `aria-hidden`, with their numbers in a table under *As a table*. The lines leave out a round that fewer than one
in seven of the games reached; the table has it. A number that comes from one game links to it, for the player whose report it is. With no finished game there is one line.

## Games of patience (Solitaire)

A view with `solitaire` is drawn by `js/solitaire.js` (`.sol-table`, still `#card-table`), not `cards.js`'s
table. **Klondike, Spider and FreeCell** have `.sol-top` (`#sol-stock`, `.sol-waste`, the free cells and
foundations) over `.sol-columns` of `.sol-column`; a pile has `data-pile` (`t3`, `w`, `f1`, `c2`) and a pile that
takes the cards in hand now has the class `sol-target`. The player's seat strip counts the moves so far, a take-back
adding one: `#seat-moves` (`data-counter="moves"`), the `moves` pictogram and the number (`view.moves`,
[ADR 0135](decisions/0135-patience-is-scored-by-its-moves.md)); a preview has none. A game's seed
(`seed`, [ADR 0136](decisions/0136-a-deal-of-patience-has-a-seed.md)) is `#seed-badge` on the players card, a button that copies
it, and a finished game has `#replay-deal`, *Play this deal again*. The setup page's `#seed-field` (*Deal*) is shown for a
game whose info says `seeded`, and `?seed=` fills it. For such a game a signed-in player also has the setup tab
`#setup-tab-deals` (*Deal History*): `#setup-deals-list` has a row for each finished game, with its seed (`button.deal-seed`, which
fills in *Deal*), its score (`.deal-score`) and when it was played.

A game won in front of its player ([ADR 0137](decisions/0137-a-game-of-patience-won-is-celebrated.md)) sends each card not yet home to its foundation
(`.sol-flyer`, from where the table last drew it; the foundations are `.sol-homing` meanwhile), and then `js/victory.js`
puts `#victory` (`.victory-<set>`, or `.victory-classic` for the game's own cards) over the page for 4 s: a canvas and the set's
suit pictures as sprites, with `.victory-banner` saying "Solved in N moves!". A click or a key ends it. It needs the card
table's `live` flag, and is left out under `prefers-reduced-motion`.

A move is two gestures in the server's `gestures`, `from-<pile>-<count>` and `to-<pile>`: a card a move can start with is a
`button[data-from]`. Clicking one picks it up (`sol-picked`), or plays it at once if it has one place to go. Clicking
it again sends it to its foundation if it can go, and otherwise lets go. It can also be dragged: `.sol-ghost` follows
the pointer, the cards on top of it come along, and a drop on a pile that does not take them plays nothing. The width
of the table decides the size of the cards, so ten columns fit a phone.

Where colors are the rule (`view.alternate`), a card at a table with a themed set also shows its classic suit,
`.sol-color`, since the set's suits are not red and black. A set whose colors alternate warm and cool as red and
black do (Classic Extended, [ADR 0149](decisions/0149-a-card-set-whose-colors-alternate.md)) needs no such mark.

**Bowling Solitaire** has `#sol-sheet` (ten `.sol-frame[data-frame]`, each with `.sol-mark`s and `.sol-frame-total`),
`#sol-rack` (`.sol-pin[data-pin]`, a button when it can be part of a play, `.down` when it is down), `#sol-balls` and
`#sol-gone`. Pins are chosen in any order and held in the page, and a ball (`button[data-throw]`) is offered only when
it can take exactly those. Throwing it enters those gestures in the server's order: the pins by letter, then
`ball-<pile>`. In a tutorial only the step's pins can be chosen (`sol-wanted`).

A face-up card anywhere on the table shows twice as large under the pointer or with the focus (`.pc-zoom`, as in a
hand), and not while one is being dragged. In a game's setup, `#setup-preview` draws `.sol-preview`, a table with nothing
to click, from the game info's `sample_view`, and it wears the set chosen under *Cards*.

A game with one seat has no Submit, its Resign button says **Give up**, and the setup form asks for no opponent.

## Card tables and hands

A game with a `cards` section draws a **card table** (`js/cards.js`, `#card-table`): what the
players share in the middle (the trick, the piles, the last trick with who took it marked), the board of terms beside it
where the game has one, and the viewer's own zones below. The other players' hands are not drawn;
the list of players says how many cards each one holds.

**Your own hand** — any zone whose visibility is `owner`, so this is every card game:

* it arrives **in order**: the server sorts a private hand by suit, in the game's own order of
  suits, then by the value of the rank, with cards of no suit last (`cards.Table.View`), so a hand
  reads the same way however it was dealt (and an agent reading the state sees the same);
* a card shows **twice as large** while the pointer is over it or it has the focus;
* it can be **rearranged**: press a card and drag it along the hand, and the cards it would land in
  front of make room for it (`.pc-dragging`, `.pc-shift`). The order is this browser's own
  (`localStorage` `bingle.handOrder`, by room, zone and seat), not the server's, so it survives
  every redraw and reload; a card the order does not know — one just dealt or drawn — goes after
  the ones it does, which means a fresh deal comes out sorted again. Dragging a card never plays
  it: the click that ends the drag is swallowed. **Alt+←** and **Alt+→** move the card that has
  the focus, for playing without a pointer.

## Options, seats, accounts and lobbies

How a map of areas, its battles and a table of cults are drawn is Cthulhu Wars' own, in the private
overlay (ADR 0127): its `docs/ui.md` there. A map of areas drawn without a game's script is the graph
of its anchors (`render.js`), its areas clickable at once.

### The game options window

The bar at the top of the page has **Rules** (`#show-rules`) and **Options**
(`#open-options`). *Options* opens `#game-options`, a floating, non-modal panel
(it stays open while the game goes on and closes with ×, Esc or the button), built
by `js/options.js` and filled by `game.js`; it lives outside the area that is
redrawn on every move, and a section is rebuilt only when its signature changes.
Its sections:

* **Reactions** (`#options-reactions`) — when the game asks you about your
  reactions, described below;
* **Auto-Play Timeout** (`#options-autoplay`) — a person's option, described
  below;
* **Map layers** (area maps) — *Area Names* and *Units*, and between them the
  layers the game's page script adds (`mapLayers`: Cthulhu Wars' *Glyphs*, *Sigils*
  and, on a Primeval map, *Glacier Glyphs*), each `#opt-layer-<id>`, remembered as
  `bingle.layer.<id>` across games;
* **Display** — coordinates, legal-move and last-move highlights, animation,
  the pace at which moves are shown (`#opt-move-pace`, below), the board style of a hex board (`#opt-hex-style`, below), the board theme,
  preview-and-confirm (games without dice), turn notifications;
* **Tools** — *Flip board*, *Analyze*, *Hint*, *Image*, *Export*, *TPS*/*PTN*;
* **Share this game** — the link (`#share-link`, `#copy-link`);
* **Table** — fill an open seat with a bot, or take one as a spectator;
* **Game** — *Offer draw*, *Resign*/*End game* (`#resign`).

There is no Players card or Tools card in the side column any more: the seat
panels of a table of three or more (or the seat strips of a two-player game) show who sits where.

### The board style of a hex board

A hex board can be drawn as **Hexagons** or as a **Hex grid**, where each space is a point of a
triangular lattice and the stones sit on the points, as on a Go board. The choice is the browser's,
per game family (`bingle.hexStyle.<family>`), and changes only the picture: the positions, their
names and the moves are the same. Until a player chooses, the definition's `board.style` decides
(`points` is the grid, so Meridians starts there). The board keeps its orientation in either style.
A free board offers no choice, because it has no board to draw. See
[ADR 0078](decisions/0078-hex-board-styles.md).

### The size of a hex board

On the game page a cell of a hex board is never drawn narrower than 24 CSS pixels, the smallest
target a finger can be asked to hit (WCAG 2.5.8). `render.js` says what size of picture that is
(`--board-min-width` and `--board-min-height`), the fitted layout gives the board that much room
where it has it, and where it has not, `#board` scrolls both ways. It opens on the board's middle
and stays where the player left it when the page is redrawn. The coordinates are as large as every
board's (13 units of the picture) and grow where that would draw them under 9 px, to 28 units at
most. Pictures of a board (the list, the setup page, the tour) are always fitted whole, and a free
board is fitted to its tiles. See
[ADR 0176](decisions/0176-a-hex-board-stops-shrinking-at-a-tappable-cell.md).

### Playing several seats

A game created with `also_seats` (the home page's *Myself* opponent, or *You*
for several seats of a table) seats the creator more than once: the other seats
are players of their own, named *Alice · Black Goat*. The page knows them by
that name (`S.mine`) and acts for the one to move, so a mock game alone needs
no second browser; every reaction is put to the player there (it is not passed
for them, and the page offers no reaction settings).

### Accounts

`js/account.js` drives the four account pages ([ADR 0068](decisions/0068-accounts-sessions-and-passwords.md)), one
template (`account.html.tmpl`) chosen by `data-page`: **sign in** (`/login`: `#login-handle`, `#login-password`,
`#login-go`; a `?return=` path is where it goes after, and an account given its password goes to `/account` instead),
**sign up** (`/signup`: `#signup-handle`, `#signup-email`, `#signup-password`), **confirm** (`/account/confirm?t=`:
`#confirm-go`, because following the link alone must not confirm) and **the account** (`/account`: `#account-who`,
`#account-must-change`, the password form `#password-old`/`#password-new`/`#password-go`, `#logout-go`). Each reports in
`#account-result`. Sign-in has a second step (`#second-form`, `#second-code`: six digits are a code, anything else a
recovery code) and a link to **forgot** (`/forgot`: `#forgot-who`, `#forgot-go`) and **reset** (`/account/reset?t=`:
`#reset-password`, `#reset-code`, `#reset-go`). The account page's two-step box (`#tf-box`, ADR 0069) shows the state
(`#tf-state`, `#tf-needed` for an administrator who must set it up), asks for the password (`#tf-password`), sets it up
(`#tf-setup`, then the QR code `#tf-qr` (ADR 0074), `#tf-secret`, `#tf-uri`, `#tf-code`, `#tf-enable`), lists the recovery codes once (`#tf-codes`), and
turns it off or renews the codes (`#tf-off-code`, `#tf-off`, `#tf-renew`). Providers (ADR 0070) add a button each to sign in and sign up (`#oidc-buttons`, `#signup-oidc-buttons`: `#oidc-<id>`),
the handle a newcomer chooses (`#oidc-signup-form`, `#oidc-handle`, `#oidc-go`), and the account page's linked sign-ins
(`#oidc-box`: `#oidc-link-<id>`, `#oidc-unlink-<id>`, which takes the password from `#tf-password`). An account without a
password sets one (`#password-title` reads "Set a password", with no old one to give). `#login-error` and `#oidc-error`
show the `?error=` a provider's callback came back with. The account page lists the account's API tokens (`#tokens-list`, `#token-revoke-<id>`), makes one (`#token-name`,
`#token-scope-<scope>`, `#token-go`; `#token-new` shows it once) and links administrators to **administration**
(`/admin`, `js/admin.js`, ADR 0071): the mode (`#caps-mode`), the drift badge (`#caps-drift`), a box per class and
capability (`#cap-user-<cap>`, `#cap-guest-<cap>`, saved on change, `#caps-result`), the limits (`#caps-limits`, a row a kind and a column a class), and
invitations (`#invite-go`, `#invite-link`), the days direct messages are kept (`#dm-days`, saved by `#dm-days-go`, ADR 0168); its tables are `table.admin-table`. Anybody else is told (`#admin-refused`); an
administrator who only lacks the second factor off the server's own machine is told so, with a link to it (`#admin-second-factor`). A seat's strip and a chat line show who holds it beside the name (ADR 0072): `.badge.account` (`@handle`, at a seat a button, `data-handle`) or
`.badge.guest`, and `.handle-badge`, `.chat-guest`. Either handle's button opens `#friend-pop`: the account's medals in
`#pop-badges` and its page, `#pop-player` ("Your page" for your own), and a friend request when one can be made; a guest's
menu has only the page. The profile window (`#open-profile`) of a guest has `#guest-box`, *Move to another device*: `#guest-copy` (the key
and its `#guest=` link, `#guest-link`, `#guest-key`, copied to the clipboard), `#guest-rotate`, `#guest-discard`, and
`#guest-use-key` with `#guest-use` to adopt a key; any page opened with `#guest=bgg_…` adopts it, takes it out of the
address and reloads. "My games" merges `GET /api/me/games` into `bingle.games`. The account page adds the address
(`#account-email`), the handle (`#handle-new`, `#handle-go`) and the sessions (`#sessions-list`, `#sessions-end`); the
admin page announcements (`#announce-card`, under *Announcements* below) the audit log (`#events-rows`: local time, account, the kind as a tag, `.event-kind.bad` for failures), and, for whoever holds
`moderate` (an administrator, or a moderator who sees this card alone), *Ratings* (`#ratings-card`, ADR 0157): a player's handle
(`#ratings-player`, `#ratings-go`) lists their rated games (`#ratings-rows`, a row a game with `data-room`), each with *Remove*,
which asks first, or who removed it; `#ratings-result` says whether the ratings were recomputed or the change reversed. A
tournament's standings show a removed game under the player's handle (`.rating-removed`): the change and the moderator. The top bar's profile window starts with who the browser is (`#profile-account`): a guest gets *Sign in*
(`#profile-signin`, back to the page afterwards) and, where the server allows it, *Sign up* (`#profile-signup`); an
account gets `#profile-account-who` ("Signed in as @ana"), *Your account* (`#profile-account-link`), *Administration*
for an administrator (`#profile-admin-link`) and *Sign out* (`#profile-signout`). The icon's title says the same.
A page offers only what the browser may do (its `caps` from `GET /auth/me`): without `dm`, or to a guest, the friends icon
(`#open-friends`) stays hidden; without `run_batch` the home page's practice card is hidden and the Analysis tab shows
`#analysis-signin` instead of its form; without `notify` the game options have no email section and the profile page
shows `#notify-accounts-only` instead of the address and the switch. The profile page's `#account-box` says whether the browser is a guest (`#login-link`, `#signup-link`)
or signed in (`#account-link`). None of them keeps anything in the browser's storage: the cookies are `HttpOnly`.

### Email notifications

`js/notify-ui.js` holds the browser's side: the contact this browser made (`bingle.contact` = `{id, secret, address}`; the
server never sends an address back) and the per-game setting, which only the guest that holds the seat may read or
change (ADR 0067): a browser that did not take the seat is told so (`#notify-no-token`). The **profile page** has the address, the switch, the status
(`#notify-status`, polled while the address waits for its confirmation), *Send the confirmation again*
(`#notify-resend`), *Forget my address* (`#notify-forget`) and the note naming the sender (`#notify-whitelist`,
`.notify-from`); the game's **options window** has an *Email notifications* section (`#options-notify`: `#notify-on`,
`#notify-mode-always`, `#notify-mode-away` with `#notify-away`, `#notify-hint`, the same note). Both say where the
mail comes from so the person can whitelist it. The links in the mails open `/notify/confirm?t=` and `/notify/stop?t=`
(`js/notify.js`), pages whose button POSTs the token: following a link alone changes nothing. See [email.md](email.md).

### Voice chat

There is no voice card: `js/voice.js` puts a **microphone** in the head of the chat card
(`#voice-join`, `voiceControls()`, which `game.js` hands to `chatCard`) for seated players when somebody else could be
in the call, on the computer layouts and on the chat page of the phone layout. A press joins the call, and the
microphone lights up (`aria-pressed`, `.on`); pressed again it opens the call's panel in the top bar (below), which
has who is in the call with a volume for each, mute, deafen, leave, push to talk and the microphone and speakers. A
line under the chat card's head (`#voice-note`) says why the microphone could not be opened, or where the call is
when it is in another game. The call lives in module state
(the page redraws on every move; the card is rebuilt from it) and has a **WebSocket of its own**
(`/ws/{code}?only=voice`), so it does not depend on the page; `game.js` still hands it the
`voice` events of the page's socket (who is in the game's call)
and asks it to resync when that socket reconnects. Speaking players' dots light up
(`.speaking`) from an `AnalyserNode` on each stream. See [voice.md](voice.md).

**The call outlives the page.** While a call is up the site moves between its pages (`/`,
`/game/{code}`, `/profile`) **without reloading the document** (`js/nav.js`): a click on a link
fetches the page, swaps the content of the body, and runs the new page's script as a fresh module;
the call's module, socket and `<audio>` elements (`data-persist`) stay. What the old page made
(window/document listeners, timers, sockets, media-query listeners) is undone when it is left, and
the modules that keep a page's state (`chat.js`, `render.js`, `tooltip.js`) reset on each move
(`onNavigate`). A request cannot be undone that way, and the game page's modules (`game-*.js`) are
not run again, so they share their state (`game-state.js`) with the next game's run: they make
their requests through `game-state.js`'s `api`, which `boundToPage` (`nav.js`) binds to each run,
and an answer that comes after the page was left never settles, so no code of the old page acts on
it (no error is shown for it either). A new module of the game page takes `api` from
`game-state.js`, never from `api.js`; what outlives a page (the call, direct messages) keeps
`api.js`'s own. A module that keeps a page's state binds its requests the same way, anew in its
`onNavigate` hook (`chat.js`: the chat of a game left, or a line just said there, stays out of the
next game's). The call's own requests are never dropped; an answer of the call that names its game
(who is in it) is taken only while the call, or with no call the game on screen, is that game
(`voice.js`'s `syncRoster`). Code of the old page that waits on something other than a request (a
dialog, a frame) is not stopped. With no call up, links load pages as they always did. A **button for the call**
(`#voice-chip`, a microphone with a green dot, orange when muted) sits in the top bar of every
page while the call is up, with the room code when it is not the game on screen; it opens a
panel (`#voice-pop`) headed *Channel - {room code}* (`#voice-pop-title`), with *Go to the game*, *Mute*, *Deafen*,
*Leave*, who is in the call (`voiceMembers()`), push to talk and its key, and the microphone and speakers when there
is a choice (`voiceSettings()` in `voice.js`). A direct call with a friend (`js/dm-call.js`) shows the same button,
its panel headed *Channel - @handle* with *Mute*, *Leave* and the two of you. On the page of another game the
microphone in the chat says where the call is (`#voice-elsewhere`), and a press of it moves the call there.

### Lobbies, chat and reactions

A game made with *wait in a lobby* (or any table of more than two seats that
has not started) shows `js/lobby.js` instead of the board: the **invite link**
(`#invite-link`, *Copy link* `#copy-invite`; built from `BINGLE_PUBLIC_URL`
when the server has one, else from the address the page was opened at), one row
per seat (`#lobby-seats li[data-seat]`: who sits there, *Sit here* to move,
*Add bot* with the kind to add, the host's *Remove*), a form for a visitor with
no seat (`#lobby-join`; what is typed there, or at the gate, stays through a redraw) and, for the host — the first human to sit — *Fill the
open seats with* bots (`#fill-bots`) and **Start game** (`#start-game`, enabled
once every seat holds a player or a bot). Bots are named after the faction they
play and their kind (*Black Goat (MCTS)*), and the lobby shows *MCTS bot*.

In a game whose seats are factions chosen at setup (Cthulhu Wars' cults, Council's houses) anyone at the table can change
the **faction of an open seat** from the list in its row (`select.lobby-faction-select`,
`#faction-<seat>`): the factions held by a player or bot are greyed out, a faction played
from another open seat changes places with it (one chosen for seat 4
while seat 3 plays it moves seat 3 to seat 4's). The game takes the id of
the new table, the page loads its names and colors again, and a visitor's
*Take this seat* list shows the new factions. A table set up with a pool of factions
says so in `#lobby-pool`, lists only those, and gives a player the list on their own row too.

`js/chat.js` is the **chat card** (`#chat-card`: `#chat-log` lines
`.chat-line[data-id,data-seat]`, `#chat-input`, `#chat-send`, and `#chat-name`
for a spectator, who speaks under a name of their own). An **emoji** button
(`#emoji-button`) opens a panel (`#emoji-panel`, groups of `.emoji-cell
[data-emoji]`: faces, hands, game, mythos, hearts, and the last twelve used
first, remembered as `bingle.recentEmoji`) whose emoji go in at the cursor; the
panel stays open for several picks and closes with Esc, the button or a click
elsewhere. Seated players and
spectators share it, in the lobby and in the game; new lines arrive over the
game's WebSocket as `chat` events, the draft and the focus survive the page's
redraws, and the badge `#chat-unread` counts lines that came in while the tab
was hidden.

A player whose faction has a **reaction** (Great Cthulhu's Devolve, the
Crawling Chaos's Madness, the Black Goat's Necrophagy, the Windwalker's
Cannibalism, the Sleeper's Energy Nexus, and every cult's Unspeakable Oath when
the High Priests are in) gets the **reaction settings** in the game options
window (`#options-reactions`), from the first move (*not earned yet* until the
spellbook is, so the choice can be made early) and for as long as the game is
played. A reaction asks its owner for an answer, which holds the table up, so
the game **passes it for the player unless they ask to be asked** — the other
way round from earlier versions. The occasions to be asked on:

Every reaction has a block of its own (`.reaction-ability[data-ability=<id>]`: the
Crawling Chaos has *Madness* and, with the High Priests, the *Unspeakable Oath*), with these
boxes, whose ids carry the ability id:

* **When I'm targeted** (`#ask-<id>-targeted`, on by default) with a **?** button
  (`#ask-<id>-help`) that opens a modal (`#ask-targeted-dialog`, closed with
  *Got it*, `#ask-targeted-dialog-close`) explaining the option: an opponent's
  action aimed at the player, at one of its units or at an area where it has a
  unit or a Gate asks; what happens inside a battle (Madness moving a unit, a
  retreat…) is not an action and never does;
* **After any other player's action** (`#ask-<id>-all`);
* **After chosen players' actions** (`#reactions-<id>`, one checkbox `#ask-<id>-seat-<seat>`
  per other player);

and a sentence saying what the choice means (`#ask-<id>-state`). **Madness starts with every
box ticked** (a unit of the player's may be sent away in any battle, so a person is asked
whoever fights); the others start with *when I'm targeted*. It can be changed at
any time, above all while the other players are acting — the window may stay
open. Built-in bots are asked every time and have no settings; an AI client
that joins over MCP starts with *after any other player's action*.

The page is rebuilt on every move, so the settings live *outside* the rebuilt
area (the options window is a child of `body`, not part of `#game-root`): they
are built once, updated in place, show a choice before the server has answered,
send their requests one after another and never let an answer to an older
question put an older choice back — a click that straddles a move is not lost.

When the game asks, the move bar offers the reaction's moves and *Pass (do not use
X)*, and beside it *Stop being asked:* with one button for each reason that made
it ask — *when I'm targeted* (`#ask-stop-targeted`), *after <player>'s actions*
(`#ask-stop-trigger`), *after any action* (`#ask-stop-all`) — which make the same
choice on the spot and pass the question when nothing else asks for it. The move
list marks the passes the game made for a player with *(auto)*.

### The Auto-Play Timeout

A person's option in the game options window (`#options-autoplay`; not shown to
bots, spectators or in a lobby): a switch **Let a tactical bot play my turn if I
take too long** (`#autoplay-on`), a timeout in **days, hours and minutes**
(`#autoplay-days|hours|minutes`, *Set* `#autoplay-save` or Enter saves them; a
minute at least, 365 days at most), a **?** (`#autoplay-help`, modal
`#autoplay-help-dialog`) and a sentence (`#autoplay-state`) saying whether it is
on and, while it is the player's turn, when the bot would play. It is **off by
default** and starts at **24 hours**. When the player's turn to act (their own
turn, or a reaction waiting for their answer) has waited for the timeout since
the last move in the game, a tactical bot takes the decisions of that turn for
them until play passes to someone else (`auto_play` on the moves, *(auto-play)* in
the move list, a badge in the History). Every move — the person's, the bot's —
starts the count again.

## The rules window

The **Rules** button is a **rule book** (`js/ui-icons.js`,
`svg[data-icon="rules"]`, named *Rules* for a screen reader) wherever the word
used to stand: the top bar of a game (`#show-rules`) and the setup of a game on
the home page (`#game-rules-button`). It opens a floating dialog with one tab
per page of the game's guide (see ADR 0026), plus a client-side *Controls* tab:

* tabs with arrow/Home/End keyboard navigation (roving tab stop), the last
  tab per game remembered;
* Markdown pages rendered by `js/markdown.js` without `innerHTML`: headings,
  emphasis, lists, tables with alignment, callouts, collapsible sections,
  columns, keycaps, code, images and inline piece icons;
* a *On this page* table of contents beside long pages and a search box that
  looks through every page, listing hits as *Tab › Heading* with a snippet.
  It finds what is folded away too (`::: details`): a hit opens the part it is
  in and goes there, as a link to a heading in one does;
* games without their own guide get one *Rules* page built from the definition;
  the abstract games ship one *Rules* tab with the full rules and diagrams
  (ADR 0053).

## The footer and the help button

Every page ends with a small footer (`.site-footer`): `bingle v0.4.0 · MIT License · GitHub` — the version of the
engine itself (`internal/version`, apart from the versions of the games) and a link to the project, then *Discord* when
the server sets `BINGLE_DISCORD_URL` (also `<meta name="bingle-brand" data-discord>`, read by `brandDiscord()`).
The top bar of the main page, the profile and every game ends with a **?** button (`#open-help`, `js/topbar.js`)
that opens `#help-dialog`: the version where a heading would be (`.help-version`, read from
`<meta name="bingle-version">`) beside the close button, then *Recent changes*, then one line of buttons: *Tour*
(`#help-tour`, the welcome tour again, on any page), *API* (`#help-api`), *GitHub* (`#help-github`; *Source on
GitHub* under another brand), *Discord* (`#help-discord`, only when the server has a link, whatever its brand) and *Report Issues* (`#help-issues`, the project's issues page, only under Bingle's
own name).

**Recent changes** (`#help-changes`) is the changelog. The newest release (`GET /api/changelog`) is read when the
page loads, and a dot on the **?** (`#help-badge`) says it is newer than the release this browser last marked read
(`localStorage` `bingle.changelog.seen`). The window then lists every release since that one, newest first
(`GET /api/changelog/entries?since=`), each an `article.help-change[data-version]` with one heading, its version
and date (`.help-change-head`, `0.4.0 · 2026-10-26`): the release's own `### Bingle Core 0.4.0` is left out as a
repeat, and a game's section keeps its heading. A release is in the reader's language when
`docs/changelog/<code>.md` has it, else in English, which the answer's `lang` says and the article marks
(`lang="en" dir="ltr"`). They sit in a box that scrolls (`#help-changes-body`), under
*Mark all as read* (`#help-mark-read`). Opening the window is not reading it: the dot stays until that button is
pressed. A browser that has never marked anything read is shown the newest release alone, and once everything is
read the window shows the newest release with no button. Under each release it shows, the window links the
announcements published on or after its date and before the next newer one's (the newest has those after it too),
newest first: `ul.help-announcements`, an `a.help-announcement[data-announcement]` each by its title, from
`GET /api/announcements`, which every published announcement not withdrawn is in. A link shows that announcement
alone in the tour's card and marks nothing seen.

## The welcome tour

The main page offers a short tour of the platform once to each guest and account (`js/welcome-tour.js`,
[ADR 0139](decisions/0139-a-welcome-tour.md)): `#welcome-tour`, a floating card of slides, each a picture
(`#tour-picture`, with `.tour-stage` inside), a title (`#tour-title`), a few words (`#tour-text`) and, where a
feature is an account's and the player is not, *With an account.* (`#tour-account-note`). A dot for each slide
(`.tour-dot[data-slide]`), *Skip* (`#tour-skip`), *Back* (`#tour-back`) and *Next* (`#tour-next`, *Done* on the
last); the arrow keys move between slides, and Esc closes it. The dialog's `data-slide` names the slide shown.

The slides are `welcome`, `opponents`, `learn`, `client`, `puzzles`, `analysis`, `games`, `compete`, `friends`,
`muster` and, for a guest, `guest` (its key, and what an account adds: `#tour-adds`, with `#tour-signup` where
signing up is open). A slide whose feature the server offers nobody is left out (`slidesFor`, from `/auth/me`'s
`caps`, `account_caps` and `accounts`; `client`, the 3D client's, only where the logo's menu offers a build for Windows or
Linux: `offersClient`).

Each picture is drawn by the page's own code from sample data — `renderBoard`, a real puzzle, `rateBars`,
`gameRow`, `badgeItem`, `guestKeySection` — or built of the page's classes, so it follows the theme and the page.
The 3D client's is two screenshots side by side (`.tour-shots`, `static/tour/`), since the page cannot draw the client.
It is inert and `aria-hidden`, its HTML elements lose their ids, and the frame (`role="img"`) carries its
description.

The tour is offered when `/auth/me` says `tour_seen` is false and the browser's `bingle.tour.seen` is not set,
and not to a newcomer on a server in `closed` mode. Closing it in any way sets both (`POST /auth/tour-seen`).
The browser tests' pages start with `bingle.tour.seen` set; `newChromedpContextWithTour` gives a browser without it.

The card itself is `js/tour-card.js` (`openCard`), which the announcements use too: one card at a time, and with a
single slide no count, dots, *Back* or *Skip*. A slide with no picture hides `#tour-picture`.

## Announcements

An administrator's major announcements ([ADR 0155](decisions/0155-major-announcements-shown-once.md),
`js/announcements.js`) are shown in the tour's card, `#announcement-card`, oldest first: a slide each
(`data-slide="announcement-<id>"`), or several when its body has a line of `---` after a blank line (outside fenced
code), the second `announcement-<id>-2` and so on. A slide's title in `#tour-title` is the heading it starts with, or
else the announcement's; its Markdown, rendered by `js/markdown.js` and not translated, is in `#tour-text`, and shows
the announcement's own pictures by name (`assetBase` `/api/announcements/<id>/pictures/`; no other site's). With several, *Close* (`#tour-skip`) stands where the tour's
*Skip* does. `/auth/me`'s `announcements` lists the ids waiting for the guest or account, and only then does the
main page load the module, and only when it does not offer the tour, so the two never open together. Closing the
card in any way marks every announcement it showed as seen (`POST /auth/announcements-seen`, with `keepalive`).
A game's page never shows it.

The admin page's *Announcements* (`#announce-card`) writes one (`#announce-title`, `#announce-body`, Markdown, and
its PNG or JPEG pictures, `#announce-pictures`) and publishes it with them (`#announce-go`, `#announce-result`), and
lists every one, newest first (`#announce-rows`), each with *Withdraw* or, once withdrawn, *Withdrawn* and *Delete*,
which deletes it and its pictures for good. A draft of one, with its pictures, is kept in `docs/announcements/`.

## The list of games

The *Games* tab shows a card for each game family (`.game-card[data-family]`): the picture
of the start position, or of a sample game in play when the game starts with an empty board
(the definition's `preview`, which the API sends; a game whose board makes a poor picture draws its own, its page script's
`listIcon`, as Solitaire does),
the name, a **Beta** badge (`.badge.beta`, while the game's `version` is below 1.0.0; its title
is the version), the players it takes (`.badge.players`, "2P" or "3–5P": the range of the seat
counts of the game and its variants) and, for a game built from the private overlay, a **Private**
badge (`.badge.private`, from the API's `private`). While the pointer is over a card, or it has the focus, `#game-tip`
shows the name, designers, publisher, description and version. The board size of a game is
chosen in the setup (`#setup-variant`), whose button for the rules is `#game-rules-button`
("Rules").

## Puzzles

The home page's *Puzzles* tab lists positions where the side to move has a forced
win (win at once, or in two or three moves), grouped by game. *Solve* starts a game
from the position against the tactical bot with you on the winning side; a
win means solved. They are generated and proven by `scripts/genpuzzles`
(`internal/puzzles`): bot games are mined for the positions before the
decisive moves and an exhaustive solver confirms that every defence loses.

## Display settings

Stored per browser: show coordinates, highlight legal squares, highlight the
last move, move animations (pieces slide, drop in or flip; honours the OS
"reduce motion" setting), the pace at which moves are shown (below), board theme (wood, slate, green felt, paper),
preview-and-confirm, turn notifications. Hovering a square shows what is on it (useful for stacks).

### How fast moves are shown

The server sends each selection as it is played, and bots answer at once, so several moves often
arrive together. The page holds them back and shows them one at a time
([ADR 0178](decisions/0178-each-client-paces-the-moves-it-shows.md); `js/game-pace.js`, a queue
between the socket and what is drawn). **Move Pace** (`#opt-move-pace`, `bingle.movePace`):

| Pace | Between two impulses | Between two selections of one |
|---|---|---|
| *At once* (`off`) | shown as they come | |
| *Fast* (`fast`) | 400 ms | 250 ms |
| *Normal* (`normal`, the default) | 800 ms | 300 ms |
| *Slow* (`slow`) | 1500 ms | 500 ms |

- A move is shown no sooner than that gap after the one before it was shown, so one that arrives
  alone is shown at once, and a slow opponent costs nothing.
- **A catch-up lasts at most 5 s, or 3 s** in a game with a time per move, a game clock or real
  time, from the first move that has to wait until none does. When the moves waiting would take
  longer, they share what is left equally, and a share under 100 ms shows the rest at once.
- **The player's own move is shown at once**, with whatever waits ahead of it. A move the server
  made for them (`auto`, `auto_play`) waits like any other.
- **What follows the position shown:** the board, the log and the last-move mark, the impulse card
  and the result, the toast that a seat passes, the notice that it is the player's turn. The
  options of the player's turn, reactions and Auto-Play are asked once the last move is shown.
  **What follows the server:** the clocks and the turn's deadline.
- **Nothing waits** on loading the game, `refreshGame` (a reconnect, a `state` event such as an
  undo, a seat replaced, a gap in the events), the history, *Analyze* or a hidden tab: those show
  where the game stands. While moves wait, a click on the board or the cards, or a key outside a
  text field, shows them all and does nothing else.
- **Never queued:** a tutorial, a game for one seat, a game against oneself, and a table of bots
  alone (a bot match, which the server paces).
- **A seat's own secrets:** in a game with secrets the position after each impulse is read in the
  player's own view (`GET …/state?at_ply=`) as the move arrives; a selection inside another seat's
  impulse is shown with that impulse's end.
- **A finished trick** ([ADR 0182](decisions/0182-a-finished-trick-says-where-it-was-played.md)): when
  the position shown has a zone with `from` whose cards are not those it had in the position shown
  before, its cards are drawn in that zone, the card of the seat in `taken_by` marked, and the zone
  itself (*Last trick*) is hidden. This ends when the next move is shown, or after the gap between
  two impulses when none waits; a selection that finished a trick has that gap after it even when
  the same impulse goes on. A player's own last card holds it too, while their move is pending. A
  click or a key, as above, ends it early; a click on a card that can be played also plays it.
  Nothing is held at *At once*, nor where nothing waits or nothing is queued (above).
- **The last move in a seat's paint:** *Highlight last move* marks only the last move shown, at
  any table. At a table of three or more seats it is the last move played on the board (a pass, a
  card or an answer to a reaction leaves the one before it marked), and its squares are tinted in the paint of the seat that
  played it (`.last-move.by-seat`, from `paintLastMove` in `render.js`): a darker shade where a piece
  started from (`.left`) and a lighter one where it passed, went or was placed (`.went`); at a table of two they keep
  the theme's last-move tint. Nothing numbers the moves. A page module that draws its own board gets
  `view.lastMoveColor` (the seat's color, or null) and `view.lastMoveFrom` next to `view.lastMove`,
  and may call `paintLastMove` itself.
- **Show again** (`#show-again`, an icon with an `aria-label`, in the impulse card's heading): for a
  seated player at a table of three or more seats, in the live game, when other seats have moved
  since the player's last full turn (a move they chose that answered no reaction: a move made for
  them, `auto` or `auto_play`, or one the server says answered a reaction, `reaction`, does not
  count). It draws the position at the end of the player's last turn, then the one after each of
  those moves (`GET …/state?at_ply=`, own view, one read ahead), through a queue of its own at
  the pace the player chose (*Normal* at *At once*) and without the catch-up cap. It is drawn over the
  live position: `S.moves`, `S.state` and the clocks are untouched, nothing is offered to play and
  nothing is sent. Each frame marks the move it shows as the last move; the first frame marks none and has no piece animation. It
  ends an impulse's gap after the last frame, or at a click or a key, a move shown, a load, the
  history or *Analyze*. A card table with no squares redraws its cards.
- A test sets `window.bingleTest = {handClock: true}` before the page runs to move the queue's
  clock itself (`window.bingleTest.clock.advance(ms)`); every test browser starts at *At once*
  (`paceOffScript`).

### Illustrated board themes

Games played with stones on a board of cells (Blooms, Hex, Havannah, Yavalath,
Go, Gomoku, Pente, Othello, Tak, Ataxx, Amazons, draughts and the like: every
piece is a disc, ring, chip, cross, cap, wall or flat stone, and the board is no map or free
table) offer six more themes in the *Board theme* list of the options window, under
*Illustrated themes*: **Hot Synthwave Vibes**, **Celtic Rune Fantasy**, **Southwestern
Solstice**, **Moroccan Bazaar**, **Coral Abyss** and **Precious Gemstones**. Everything is drawn in code
(`js/themes.js`): gradients, patterns and filters in one hidden `<svg id="theme-defs">`, a
generated stylesheet (`<style id="theme-style">`, rules for `:root[data-board="…"]`), a
decorated frame inserted behind the cells (`g.theme-decor`: a dusk sky with a neon border,
interlaced knotwork with carved runes, a sunburst over mesas with a Navajo border, a lattice
with arches, a sea with light rays, kelp and bubbles, velvet with a gold rail set with gems) and a small mark on every round stone
(`.theme-mark`: retro slits, a rune, a sun or stepped diamond, an eight-point star, a shine, a cut gem).
With a theme on, the coordinates (`text.coord.coord-out`) stand in a strip outside the frame, in
the page's text color, not on the picture (the `viewBox` of the board grows by the strip).
Each theme paints a stone by its color's name, whichever seat plays it, so Go's first player,
black, is whatever the theme paints `black`. What a theme must keep is the paint contract of
[ADR 0154](decisions/0154-a-color-is-a-name-and-paint-is-each-clients-own.md), which
`tests/look/contract_test.go` holds every look to, the plain ones (wood, slate, green felt, paper:
`style.css`'s `--piece-<word>-fill`) and each illustrated theme, for every shipped game that
offers it, from the colors in play in its definition (each seat's `colors` or `color`, and
`extra_colors`): within a game, the main paints of the colors in play (a stone's `mid`, not its
highlight or rim) are told apart, at least 0.08 apart in OKLab, and the order of lightness is
kept, `white` at least 4 L\* lighter than every other color of its game and `black` at least 4
L\* darker. A color the page does not know is lent the paint of a word its game does not play, so
the first four words lent (`red`, `blue`, `green`, `yellow`) are held apart in every look too. A
new theme's author reads the test for what it asks (the same measure and thresholds as the 3D
client's);
`themes.css` holds the ambient motion (neon, rays, kelp, bubbles), which runs only with *Animate
moves* on and the OS not asking for less motion. A theme the game does not offer (another
game's choice, remembered in `bingle.board`) falls back to wood. Choosing one redraws the board.

## Rendering

`js/render.js` draws the SVG board from the game description
(`GET /api/game-defs/{id}`): grid boards as checkered `squares` or Go-style
`points`, explicit boards as node/edge graphs; coordinates for algebraic
boards; stacks as piles with a height badge; last-move, pending-move and
legal-target overlays. Piece appearance comes from `shape` and the piece's color.

One module, `js/paint.js`, turns a color (a name) into paint, and no other module of the
page reasons about hue ([ADR 0154](decisions/0154-a-color-is-a-name-and-paint-is-each-clients-own.md)).
Callers pass names: `colorClass(color, info)` gives the class (`color-<word>`) and
`colorPaint(color, info)` the CSS value (`var(--piece-<word>-fill)`) for a style that mixes it;
`info` is the game's, by default the game the page shows (`useColors`). `COLOR_WORDS` lists the
fourteen words the page has a paint for; the stylesheet's `--piece-<word>-fill` and `-stroke`
and every board theme's stones paint exactly those (`tests/look` holds them, and keeps a piece's
paint and lists of color words out of the other scripts). A color the page does not know is
painted by seat: in the order of the seats that play it (each seat's `colors` in order), then of
the game's `extra_colors`, it is lent the paint of a word the game does not play (red, blue,
green, yellow, purple, orange, teal, brown, grey, sand, crimson, jade, then white and black), so it differs from
the game's other colors, follows the board theme as the words do, and does not depend on which
pieces are on the board. What a screen reader hears names the color as the definition gives it
(`colorName`: a color word in the page's language, any other as the definition gives it).

Wherever the page names a seat, its **key** stands beside the name (ADR 0154, decision 5):
`seatKey(seat, info)` is a `.seat-key.swatch` (sized by `:where(.seat-key)`, so a row's own rule wins) in the viewer's paint, which a board theme repaints without
a reload, and for a seat of several colors (Blooms) a gradient of them (the web file's `blend`);
its `title` and `aria-label` name every color the seat plays. It is beside the seat strips, the
impulse card's heading, the status line's seat (whose turn, who won), the log's seats and the seats
its lines name (`.log-key`), the flat list of moves (`.seat-dot`), a chat line's author
(`.chat-key`), the setup's and the lobby's seats, the analysis form, the rules' `{seat}` marks, the
phone layout's seat chips, and the names in the lists of games (`.seat-named`). A list of games
(`GET /api/games`) gives a seat one color, so a seat of several shows its first there.

### A game's look: `web.yaml`

What a game *is* comes from its definition and the API; how this page draws it comes from the
game's `web.yaml`, beside its definition ([ADR 0124](decisions/0124-the-server-says-what-things-are-clients-decide-how-they-look.md)).
Only this page reads it: other clients draw a game their own way, and the server serves the file
as it is, as JSON, at `GET /api/game-defs/{id}/web` (an empty object for a game without one).
`api.gameDef` fetches it with the game's info and lays it over the info (`js/look.js`), so the
page reads every field where it always has. A value in the file wins over one the info still
carries; a game without a file is drawn from its info alone, and must be drawable that way.

Each field mirrors the definition's field it replaces, keyed the same way, so moving one keeps its
shape:

```yaml
seats:                         # by seat number
  1: {blend: [red, yellow]}    # a seat of two colors, drawn as a gradient
pieces:
  red: {shape: disc}           # disc, square, flat, wall, cap, ring, diamond, triangle, cross, hex
  hoop: {shape: ring, holds: [red]}  # a red on a hoop is drawn in it, not as a pile
  queen: {shape: hex, glyph: 🐝, edge_paint: '#e0a800'}  # a mark printed on it, and its outline's paint
board: {style: points, borders: {top: white}}   # stacks: count draws a stack as its top piece with its height
                               # on it (Tumbleweed), not as a pile; art: guide/board.webp, a picture of the printed board
                               # among the game's own files, for its page script to draw an areas board on
# A board of hexagons with a line along its outer edge in a color, region by region (Hex's goal sides),
# not cells filled with it (borders fills the region's cells).
#   board: {rim: {top: red, left: blue}}
# A board of squares as a plain grid, not a chequered one, with the squares of its marked
# regions in the board's other paint (where a printed board marks the pieces' start).
#   board: {plain: true, marked: [start]}
# Regions drawn off the board: hidden ones are left out, and the supply's are rows of a card.
#   board:
#     hidden: [captured-1-white]
#     supply: [{region: pool-white, piece: marble, color: white}]
# A map of areas: style areas, a canvas, and an outline for every position (a list, so that
# a variant's replaces the family's whole). The anchor, where the name and the units go,
# defaults to the centre of the largest polygon. look.js joins each to its position's name
# and tags as info.board.areas, and places the position at its anchor.
#   board:
#     style: areas
#     canvas: {width: 1000, height: 600}
#     areas:
#       - {id: asia, anchor: [800, 140], polygons: [[[690, 60], [842, 60], [915, 245], [690, 230]]]}
#       - {id: north-pacific, polygons: [[[0, 60], [130, 60], [130, 320], [0, 320]], [[915, 60], [1000, 60], [1000, 320], [915, 320]]]}
cards:
  back: {paint: '#7a2030', text: BINGLE}
  zones: {hand: {layout: fan}}  # fan, row, stack, splay or grid
  suits: {hearts: {paint: '#c62f2f'}}  # red or black, where the rules ask, is the suit's place in suit_order
display:                       # the definition's display keeps each tint's and badge's label and text
  no_hands: true
  tints: {fenced: {paint: '#e8a898'}}
  badges: {fatigued: {paint: '#f4f1e8', glyph: z}}
data:                          # the game's page script's own, in a shape of its own; nothing
  fill: {asia: '#bc4420'}      # else reads or checks it (Cthulhu Wars' area colors)
picture: list.webp             # the family's picture in the list of games, among its own files:
                               # for a game with no page script to draw one (a pack's)
badges:                        # each of the game's own badges' icon (ADR 0130), by its id in the game:
  deep-call: {icon: guide/glyphs/gc.svg}   # a picture among the module's files; the family's only
variants:                      # a merge patch per game of the family, by id
  blooms-8: {board: {style: points}}
```

**A marked piece.** A piece's `glyph` (at most four characters, no space: an emoji or a letter or
two) is printed on its shape, and its `edge_paint` draws its outline, thicker than another piece's.
Both work on any shape, so a game with no page script can tell its pieces apart: a pack's insects on
`hex` tiles. `look.js` gives each marked shape a name of its own (`marked-1`) that the page draws
as the shape with its mark, so the board, the hand and the rules page all draw it.

**A piece that holds another.** A stack is drawn as a pile, its pieces offset (with a height badge on
a free board, and on a square or point one). A piece's `holds` names the pieces it holds instead: a stack
of exactly two, one of them on top of it, is drawn with both centred and no badge, and is described as
one with the other ("sand ring with white marble"). It is for a game whose board is made of pieces,
such as a ring with a marble on it; every other stack stays a pile.

**Regions off the board.** A look's `board.hidden` names regions whose cells the board leaves out
(the marbles each Zèrtz player has taken, which the seats' counters already show), and
`board.supply` regions drawn in a **Supply** card under the players' card instead
(`game-supply.js`, `#supply-card`): a row each (`.supply-row`, `data-region`), with its piece in its
color and how many of them the region holds. While the player is making a move, a row is a button,
offered when the move can take one of its region's cells next, and pressing it is a click on that
cell. The move being made names the cell by its row's piece ("white marble"), since it is not on
the board. A variant's lists replace the family's. A seat's counter in a ruleset's view that names
a `color` (or in the view an install pack's rules publish, whose seats' part alone the page reads,
since it draws a pack's game as a declared one) is drawn in the seat's strip as that color's piece and its count (`.color-counter`,
"2/4" with `show_max`), and named by the color. A seat's `details` in the same view are drawn after its
counters by their kind ([ADR 0172](decisions/0172-a-seats-details-describe-themselves.md)): one of kind `seat` as
its label and the other seat's key in that seat's paint ("Target: ●", `.detail[data-detail][data-kind]`,
said to a screen reader and in the tooltip as "Target: South"). A detail of kind `pieces` or `rows` takes more room than the
line has, and is drawn under it, folded with the seat's cards (`.seat-more .detail-block`): each kind of piece as
its piece in its color and how many (`.detail-piece[data-piece][data-color]`, "4/6"; none left is drawn faint),
said as "Units: Cultist 4 of 6"; each row as its words, after a mark when it has one (`li.done` ✓, `li.todo` ○,
said as "Done" or "Not yet"), its `note` on hover and to a screen reader. A game whose page script draws its
seats' cards (`seatCards`) draws these its own way. A detail of a kind the page does not know is left out.

**A supply that is not on the board.** A ruleset whose pieces come out of a bag keeps no cell for
them: its view says what the bag holds, `supply: [{piece, color, count}]`, and each entry is a row
of the same Supply card (`.supply-row`, `data-piece`), after any the look's regions give: the piece
in its color and the count, with nothing to press. What a seat has drawn is its reserve, the hand
it places from. A game whose page script draws it (`heldSupply`) has its own picture
in the card in place of the rows, and no title: Element's four stones in a circle, an arrow from each
to the element it replaces, each with what the bag holds of it on a badge.

**A plain board.** A look's `board.plain` draws a board of squares as a plain grid: every square in
the board's light paint (`.cell-bg.light`), ruled apart (`.ruled`, a line in the board's line paint), where a
chequered board alternates. `board.marked` names regions whose squares are in the other paint
(`.cell-bg.dark`), as a printed board marks the squares its pieces start on. Both are the board
theme's paints, so the marks follow the theme the player chooses. `look.Check` takes marked
regions only on a plain board, and only regions of the game.

**A rim.** A look's `board.rim` draws the outer edge of a board of hexagons in colors: a region's name to a color, as `borders`
is, but a line (`path.board-rim[data-color]`, one per color) along the sides of the region's cells that face off the
board, and the cells stay as plain as the rest. A cell in two regions (a corner) gives each of its sides to the region
whose direction from the middle of the board is closest to the side's, so a corner shows both colors. The line is
the paint the stones of that color have (`colorPaint`), on every theme, on the hex grid style as on cells, and
the board turned the other way up. `look.Check` takes a rim on a board of hexagons only, its regions of the board
and its colors the game's, and a region in `borders` is not in `rim` as well.

**A piece of its own color in the hand.** A piece type with a `color` of its own (a stone that is
nobody's, or one of a seat's several) is drawn in that color in the hand, as it is where it is
about to be placed, not in its seat's.

**A `paint` is a value to draw with** (a hex value, `rgb()` or `hsl()` and the like, or a CSS color
keyword), and a `color` is a color's name, one the rules give a set of pieces: a preview entry's and a
border's ([ADR 0154](decisions/0154-a-color-is-a-name-and-paint-is-each-clients-own.md)). A `color` on a
tint, a badge, a suit or the back is refused. The definition's own `color` of a tint, a badge, a suit and the back is filled by nothing and
leaves with the API's next major version (ADR 0134).

`look.Check` holds a look to its games: every seat, piece, tint, badge, zone, suit and area it names
is the game's, every paint a value to draw with, every badge icon a picture among its files, and a game drawn as areas (its variant's board over the family's) has a canvas and
an outline for every position. A position a derived game adds (Cthulhu Wars' Moon) is the page
script's to outline, through its `outlineArea`.

**A game's own page script.** A look may name `script`, an ES module among the module's `Scripts`
(`catalog.Module.Scripts`), served at `/static/games/<family>/<path>`. `api.gameDef` imports it once per
family and hands its exports to the page as `info.page`; shared code asks it for what it draws for that
game alone (`info.page.seatGlyph(label)`) and names no game. A game's scripts import the page's own
modules by absolute path (`/static/js/util.js`), so each is loaded once. A look may name `style` too, a
stylesheet among the same `Scripts`, which `look.pageOf` links once beside the script, and waits for, so a
game's parts are never drawn before their rules: the rules for what the script draws stay with it, and the
public `style.css` holds none of a single game's. Solitaire (its list picture), the Tricks fixture (its board of terms and its players), Council (the
tests' fixture) and the private overlay's games (ADR 0127: Cthulhu Wars' `cthulhuwars/web/`, a `page.js`
and its `cw-*.js`; Hive's tiles, Onitama's Move cards and Nyet!'s pictures) have scripts. What a `page.js` exports, and who asks:

| Export | Asked by |
|---|---|
| `seatGlyph(label)` | `game.js`, beside a seat's name |
| `seatIcon(label, {color, size, title})` | `game.js` and `cards.js`: the player's picture in place of the seat's swatch, and under a trick's cards |
| `choicePanel(ctx)` | `game.js`: what the player chooses from beside the actions, drawn from the game's own view (Onitama's Move cards); `ctx` is `viewContext()` |
| `choiceIcon(desc, ctx, size)` | `cards.js`, the boxes and lines of a board of choices (their words without it) |
| `renderAreaMap(host, info, view, handlers)` | `render.js`, for an `areas` board; `view.layers` says which layers are shown, by id |
| `mapLayers(info)` | `game.js`, the options window: the map's layers beside its names and units, `[{id, label, on}]`, `on` the default |
| `outlineArea(position, info)` | `api.gameDef`, for a position of an `areas` board the look does not outline (one a derived game adds: Cthulhu Wars' Moon); returns `{polygons, anchor}` or `null` |
| `mapKey(info)`, `legendMarker(kind, arg, info)` | `rules.js`, the key to the map |
| `guideFigure(name, info)` | `rules.js`: a guide's `![…](figure:name)`, a picture the game draws itself (Cthulhu Wars' map); `null` shows the alt text |
| `listIcon()` | `home.js`, the games list, for a game whose board makes a poor picture |
| `heldSupply(held, info, {withCard})` | `game-supply.js`: what the view says the supply holds (a bag), drawn the game's own way in the Supply card in place of its rows and title (Element's stones in their circle of replacement), `withCard(node, row)` giving a part of it a row's piece card; `null` draws the rows |
| `createSetup(opts)`, `mountTester(host, info)`, `syncPractice(id)` | `home.js`: the setup picker, the Animation Tester tab, the practice wizard |
| `lobbyPool(info)` | `lobby.js`, what a table was set up with |
| `batchSections(rep, other, length, redraw)`, `pickName`, `pickColor`, `endReason`, `optionName` | `batches.js`, a practice batch's report |
| `playerStats(report, info)` | `player-stats.js`: the sections of a player's statistics in the game, in order (`null` for none), drawn from `report.stats` with that module's `statsSection`, `statsTable`, `statsBars`, `statsLines`, `statsFigures` and `resultsSection`, which draws what every game has; without it there is no tab |
| `statIcon`, `spellMark`, `enterBlock`, `bookRequirements`, `abilitiesBlock`, `unitText`, `neutralTip` | `game.js`, parts of a ruleset's view (counters, marks, unit cards); `stat-icons.js` draws every game's own pictograms |
| `battles(ctx)`, `seatCards(ctx)`, `actionList(ctx)` | `game.js`: factories given the page's parts (`viewContext`) that draw the battles and awakenings, the seats' cards, and the action buttons with their costs |
| `heldPrefix`, `tokenActions`, `unitAction(id)` | `game.js`, the units on a map: the prefix of the piece value of a unit that holds a place (Cthulhu Wars' `gate:`); the actions a click on a token stands for, `{through: [action], inArea: {action: unit type}}` (where a `through` action's unit is followed by an area, it is the one the unit stands in); another seat's unit that a move names with its color (`unit@color`) is chosen by a click on its own token; the unit an action brings on, `{kind, type}` or `null`, whose button `actionList`'s `unitButton` draws |
| `reactionHelp()`, `endReasons`, `drawnMessage(reason, detail)`, `actionLabel(id, label, rv, seat)`, `battleOption` | `game.js`: the reaction help, the game-over line, a button's label, an option's name, in the game's words |
| `groupMove` | `game.js`, a group move: units gathered from any areas on a map and sent into one together, a selection each (Cthulhu Wars' Move, ADR 0100). `counter` is the id of the seat's counter they are paid from; `gathers(view)` whether the seat on impulse gathers units now; `step(notation, view)` the unit a selection moves, `{piece, from, to, cost}` (`from` is `to` for one that stays in its area), or `null`; `room(view, piece, from)` how many units of that piece there may go; `total(steps)` what the steps into one area cost together, or `null` when they cannot go together (until the area is chosen the page shows the least of it). Without it a unit moves alone |
| `noBack(notation)`, `manualActions(view)` | `game.js`: a selection Back is not offered for, because another selection undoes it (stepping off a Gate in place); the actions that stay a click even when they are all that is left (Done, which confirms a Move) |

No shared file imports a game's script, tests a game's id or uses its words: a game without a script is drawn
without these parts, with a plain button for each action, and `tests/look` keeps the words of Cthulhu Wars' units,
Move and direction of play out of the shared scripts. Where the page puts in an element an export returned, or hands
one an element to fill (`mountTester`'s), it marks that element `data-game-script` (`gameDrawn` in `util.js`): its
words are the game's own (`docs/languages.md`).

The schema is `internal/web/look`: a game's module loads the file with `look.MustLoad`, which
refuses an unknown key, and `tests/look` holds every shipped file to its games with `look.Check`.
A piece type's own `color` is not here: the rules read it to say whose the piece is (ADR 0117).
Two tests hold the line: `TestNoDefinitionCarriesItsLook` (`tests/look`) fails when a definition
says how its game looks, and `TestWebEveryGameDrawsWithoutItsLook` draws every board game from its
info alone, as a client that never reads `web.yaml` would.
Games move their look into the file a few at a time (ADR 0124's stages). Every game but Cthulhu Wars
has moved (the classics keep theirs in `classics/web/<game>.yaml`, and Solitaire and Bowling theirs in
`solitaire/web/`, loaded with `look.MustLoadFile`); Cthulhu Wars still carries its in the definition. A zone's `layout` is here
too: the definition says only whether a zone is a `pile` (its cards counted, not listed), and the
page draws a pile without a layout as a stack and any other zone as a row.

## DOM contract used by tests

`#board svg`, `.cell[data-position]` (`.clickable` when a legal next click),
`.piece[data-position,data-piece,data-color,data-level,data-top]`,
`button.hand-piece[data-piece]`, `#count-picker button[data-count]`,
`#submit-move`, `#reset-move`, `#back`, `#resign`,
`.seat-strip .clock[data-clock]` (a seat number with a game clock, `turn` for a
per-move allowance), `#clock-field` with `#clock_seconds`, `#clock-handicap`,
`#clock_seconds_1|2`, `#clock-increment-row` with `#clock_increment`,
`#move-list button.mv[data-seq]`, `#hist-*`, `#analyze`, `#exit-analysis`,
`#rematch`, `#status-message`, `#conn-badge`, `#hint`, `#open-options`,
`#game-options`, `#share-link`,
`#save-image`, `.ghost-piece`,
`.hint-ring`, `#puzzle-list .puzzle-card` (the name for a puzzle game is `#puzzle_player_name`),
`#import-text`, `#fun-fact`, `#game-setup`, `#global-chat-log`,
`#active-games-dialog` with `#my-games li` and `.badge.open-seats`, `#setup-active-list li`, `#join-open-games li`, `#profile-dialog` with
`#profile-window-name`, `#here-list li[data-address]` and `#profile-page-link`,
and `svg.ui-icon[data-icon]` for the icons of the bar;
area maps add `.cell.area[data-position]` with `.area-bg`, `.mark-gate`,
`.token[data-piece,data-color,data-count]` (`.token-target` when it can be
picked), `#round-bar`, `#battle-panel`, `.seat-grid`, `.faction-card`,
`.summon-button[data-piece,data-cost]`, `#unit-info`, `.token-enhanced`, `.sign-chip`,
`.pool-unit`, `.gate-chip .gate-holder[data-holder]`, `#history-card` with
`#history-friendly` / `#history-notation`, `.log-step[data-seq]`,
`#phase-steps`, `#first-mark`, `#pass-confirm`, `#elder-bag`, `#ritual-track .ritual-step`,
`#events .log-fac`, `#options-reactions` with, per reaction (`<id>`:
`devolve`, `madness`, `unspeakable-oath`…), `#ask-<id>-targeted` (and its ?,
`#ask-<id>-help`), `#ask-<id>-all`, `#reactions-<id>` (the list),
`#ask-<id>-seat-<seat>` and `#ask-<id>-state`, `#options-autoplay` with `#autoplay-on`,
`#autoplay-days|hours|minutes`, `#autoplay-save`, `#autoplay-help` and
`#autoplay-state`, `#chat-card` with `#chat-log`,
`#chat-input`, `#chat-send`, `#chat-name`, `#emoji-button`, `#emoji-panel`, the card table
`#card-table` (`.ct-seat.me .zone-hand`, `.pc-slot`, `.pcard.face[data-card]`, `.pc-zoom`, and
`.zone.reorderable` with `.pc-dragging` / `.pc-shift` while a card is dragged), the microphone of the voice chat
`#chat-card h3 #voice-join` (`aria-pressed` while in the call) and the line under it `#voice-note` (`#voice-error`,
or `#voice-elsewhere` when the call is in another game), the top-bar button of a call (`#voice-chip` with
`#voice-chip-code`, and its panel `#voice-pop` with `#voice-pop-title`, `#voice-pop-go|mute|deafen|leave`,
`#voice-peers li[data-voice-seat][data-state]`, `#voice-ptt`,
`#voice-ptt-key`, `#voice-input` and `#voice-output`), and the lobby: `#lobby`,
`#invite-link`, `#copy-invite`, `#lobby-seats li[data-seat]`, `#lobby-join`,
`#lobby-name`, `#lobby-seat`, `#lobby-take`, `#faction-<seat>`, `#fill-bots`, `#start-game`,
`#leave-seat`, `button[data-act=add-bot|move|remove]`; the rules window is `#rules-dialog` with
`[role=tab][data-tab]`, `#rules-panel-<id>`, `.rules-toc`, `#rules-search` and
`#rules-results .rules-hit`; ruleset games add `.cell-bg.tint[data-tint]`, `[data-badge]` stones and rings,
`.action-buttons button[data-action]`, `#exchange[data-resolved]` with
`.die` / `button.die.rerollable[data-die]`, `#events li` and
`.seat-strip [data-counter]` / `.seat-strip [data-detail]` / `.court-tag[data-court]`.

## Keyboard

The board is one tab stop; the arrow keys move between squares (as drawn, so a
flipped board works), Enter/Space picks the square, Backspace takes back the last gesture
of a pending move, Esc clears it and Enter submits a previewed move. With focus
outside the board, ←/→ browse the history and Home/End jump to the start / the
live position. Alt+←/→ moves the card of your own hand that has the focus. Every square has an accessible name ("c3: stack of 2 …").
