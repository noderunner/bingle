# Writing a game definition

A game is one definition, written in YAML (embedded with `go:embed`, loaded
with `dsl.MustLoad` and registered with `catalog.Module`). Everything below is
optional unless marked **required**. `internal/games/tak/tak.yaml` is the
fullest worked example; the `internal/games/classics/*.yaml` files (Amazons, Ataxx, Pente and Brandubh show the newer actions)
cover the rest, and `tests/testdata/tictactoe.yaml`, a test fixture, is the
smallest complete game. *The file*, after this list, covers includes, anchors, the
schema and converting from JSON.

```
id, name                      required
description, rules[]          shown in the lobby, rules dialog and MCP get_game_info
version, designers[], publisher   the implementation's semver (raise it with every change to the
                              definition or Go code; below 1.0.0 shows a Beta mark), and who made the game
prototype                     the rules are not final: version names the rules and is part of the id
                              (family-version), see *Prototypes* below
family, variants[]            group sibling games / derive them from this document
options[]                     setup choices a creator makes (bool, seat-choice, multi-choice,
                              book-swap, area-choice)
pie_rule                      standard | optional: the game can be played with the pie rule, and
                              the creator chooses (the catalog brings the box, and the swap
                              action for a game on the generic engine — a ruleset offers the
                              swap in its own moves, as Blooms does)
default_clock_minutes         the time the setup suggests when a game clock is chosen, 1 to 60
                              (absent: 10); does not turn a clock on; a variant's patch can
                              set its own, for a bigger board with longer games (ADR 0081)
bots                          how the server's built-in bots search the game, where it differs
                              from their defaults (see *bots* below, ADR 0181)
board                         required: generator or explicit graph, regions, style
                              (a "hexhex" board takes size2 as well: four long sides and two
                              short ones, a hexagon with no middle cell — Meridians)
                              (a "grid" takes boards: that many boards side by side, their
                              files running on and none a neighbour of another's — Alice chess)
seats[]                       required
pieces{}                      required
reserves{}                    starting "hand", per seat, by reserve pool
setup[]                       pieces on the board at the start
preview[]                     a sample game in play for pictures of the game (for a game that starts empty):
                              pieces and colors, sent by the API as `preview` (ADR 0164)
turn_order                    required: round-robin, optional opening phase
actions[]                     place / move-stack / jump / slide / leap / step / pass
                              (pieces with a movement primitive also get "step")
facts{}                       what the rules can report a selection did, for badges (ADR 0129)
badges[]                      the game's own badges, see docs/badges.md (ADR 0130)
win_condition                 required: none | callback | rules
notation                      generic (default) | ptn
cards                         suits, decks and zones of a card game
```

## The file

YAML is only how a definition is written. It is turned into JSON as it is
loaded, and everything after that — variants, the catalog, the API, the bots,
the MCP tools — sees JSON, so a client never needs a YAML parser
([ADR 0075](decisions/0075-yaml-definitions-and-includes.md)). A `.json`
definition still loads, unchanged.

**Every field name is checked.** A field the engine does not know, including
one inside a variant's patch, is an error that names the file, line and column
(`dsl: tak.yaml:12:5: unknown field "lable" in PieceDef`), instead of being
ignored. Names are matched exactly, case included.

**Includes** split a large definition across files. `!include` replaces any
value with the contents of another file, named relative to the file that
includes it:

```yaml
board: !include board.yaml
pieces: !include pieces.yaml
variants:
  - !include variants/cthulhu-wars-3p.yaml
```

An include stays inside the game's own files: no absolute paths, no `..` out
of the folder, no symbolic links, no cycles, at most 16 deep. A game split
this way lives in a `definition/` folder (the private overlay's Yinsh is one,
ADR 0127): the main file holds the identity, rules
text, seats and display, and the long parts sit beside it. A JSON definition
cannot include.

**Anchors, aliases and merge keys** repeat a block without copying it:

```yaml
pieces:
  knight: &unit {shape: round, tags: [unit], stack: {coverable: false}}
  archer: {<<: *unit, shape: square}   # every key of knight, shape replaced
```

A definition may expand to at most 64 MB, aliases included.

**The schema.** `docs/game-definition.schema.json` is the JSON Schema of a
definition, generated from the Go types with each field's comment as its
description (`go run ./scripts/genschema` after changing them; a test fails
while it is out of date). A top-level definition names it on its first line,

```yaml
# yaml-language-server: $schema=../../../docs/game-definition.schema.json
```

so an editor with the YAML language server (VS Code's YAML extension, for one)
completes field names and flags mistakes as you type. Tell it about includes
with the setting `"yaml.customTags": ["!include scalar"]`; it checks the value at
an include as the file name it is, so it may flag that line as the wrong type.

**Converting.** `bingle dsl convert game.json` prints a JSON definition as
YAML, keys in their order; `bingle dsl convert game.yaml` prints the JSON a
YAML definition loads as, its includes resolved and its fields checked.

## board

```yaml
board:
  generator: {type: grid, width: 5, height: 5, adjacency: orthogonal4, labels: algebraic}
  style: squares
```

* `generator.type` is `grid` (rectangular; `adjacency` is `orthogonal4`,
  `orthogonal8` or `diagonal4` — diagonal links only, as on a draughts board),
  `hex` (a `width` × `height` parallelogram of hexagons as in
  Hex: cells `a1` … from the top-left, six neighbours each; no stack moves on
  hex boards) or `hexhex` (a hexagon with `size` cells per side — 5 for
  Yavalath, 8 for Havannah; cells keep their position in the enclosing
  `2·size−1` square, so some IDs such as `a1` do not exist). Hexhex boards
  have the regions `edge`, `corners`, `corner-0`…`corner-5` and the six sides
  without corners: `top`, `bottom`, `upper-left`, `lower-left`,
  `upper-right`, `lower-right`. A board has at most 4,096 positions.
* `labels`: `xy` (default, positions are `"x,y"` with y growing downwards) or
  `algebraic` (`a1` is bottom-left, files are letters, ranks numbers; up to
  26 columns).
* `style`: `squares` (default; filled checkered cells) or `points` (pieces sit
  on line intersections, as in Go). On a hex board these are the default of a
  choice the player can change in the options window: `squares` draws hexagons,
  `points` a hex grid of points and lines, as Meridians does.
* Every grid and parallelogram hex board has the regions `left`, `right`,
  `top`, `bottom`.
  Add your own with `"regions": {"home-1": ["a1","b1"]}`.
* Instead of a generator you can list `positions` (optionally with `x`/`y`
  layout) and `edges`. Explicit boards draw as node/edge graphs.

## seats, pieces, setup

```yaml
seats:
  - {seat: 1, color: white, label: White}
  - {seat: 2, color: black}
pieces:
  flat:
    label: Flat stone
    code: F
    shape: square
    pool: stone
    tags: [road, flat]
  wall:
    label: Standing stone
    code: S
    shape: wall
    pool: stone
    tags: [blocker]
    stack:
      coverable: false
      flattenable_by: [cap]
      flatten_to: flat
```

* A color is a name, never paint ([ADR 0154](decisions/0154-a-color-is-a-name-and-paint-is-each-clients-own.md)).
  The web page paints the color words `white`, `black`, `red`, `blue`, `green`,
  `yellow`, `orange`, `purple`, `teal`, `sand`, `brown`, `grey`, `crimson` and `jade` as they say,
  and any other color by seat: in the order of the seats that play it, then of
  `extra_colors`, each gets the paint of a word the game does not play, so two
  such colors never look the same. What a screen reader hears is still the
  color's own name.
* `shape`: `disc` (default), `square`/`flat`, `wall`, `cap`, `ring`,
  `diamond`, `triangle`, `cross`.
* `code` is the short letter used by notation, TPS and the text board.
* **A seat that plays several colors** ([ADR 0117](decisions/0117-groups-by-color-enemies-by-seat.md))
  lists them in `colors`, its `color` first: `{seat: 1, color: red, colors: [red, yellow]}`.
  A piece type with a fixed `color` the seat plays is placed in that color;
  anything else in the seat's `color`, and a piece type in another seat's color
  is that seat's alone to place. A piece in any of the seat's colors is
  the seat's: it may move it, its pieces block rather than capture it, it
  flanks for `custodian` and `flips`, and the win rules count it. A group for
  `captures` is still one color, and a placement never captures a group of the
  mover's other color. Reserves and pools stay under the seat's `color`. A
  color belongs to one seat at most and is not also in `extra_colors`.
* **How a game looks is not in the definition** but in the game's `web.yaml`
  ([ADR 0124](decisions/0124-the-server-says-what-things-are-clients-decide-how-they-look.md), and
  *A game's look* in [ui.md](ui.md)): a seat's blend, a board's borders and rim, the cards' back,
  `no_hands`, and what a tint, a badge or a suit is painted in (`paint`,
  [ADR 0154](decisions/0154-a-color-is-a-name-and-paint-is-each-clients-own.md)) and a badge's
  glyph. The definition cannot hold these: a definition that names `blend`, `borders`,
  `display.no_hands`, a tint's or badge's `color` or `glyph`, a suit's `color` or `cards.back`
  fails to load with the loader's unknown-field error
  ([ADR 0166](decisions/0166-a-definition-cannot-say-how-a-game-looks.md)). Two keys stay,
  for a game with no look of its own (a test fixture, a pack): a piece's `shape` and the board's
  `style`, which the game info sends; every shipped game leaves them to its look, which
  `TestNoDefinitionCarriesItsLook` holds it to.
* `tags` classify pieces for win rules and scores.
* `pool` names the reserve pool a *placed* piece is drawn from (default: the
  piece type itself). Pieces sharing a pool share a supply — Tak's flat and
  standing stones.
* `stack.coverable: false` means nothing may be moved onto a square topped by
  this piece, except a piece listed in `flattenable_by`, which turns it into
  `flatten_to` (see the `move-stack` action's `flatten` options).
* A piece with `"movement": {"primitive": "step", "occupancy": "capture-or-empty"}`
  gets the implicit `step` action: move one graph step, optionally capturing.
  `occupancy` is `empty-only`, `capture-or-empty` or `capture-only`.
  `"directions"` restricts the steps (and jumps) to compass names (`N`, `NE`,
  …) or, relative to the seat's `"forward"` (`N`/`E`/`S`/`W` on its seat
  entry), `forward`, `backward`, `left`, `right`, `forward-left`, … .
* `"promote": [{"seat": 1, "region": "top", "to": "king"}]` turns a piece
  that ends a move in the region into another type.
* `setup` entries (`{"position","piece","color"}`) naming the same position
  build a stack, first entry at the bottom.

## reserves and actions

```yaml
reserves: {stone: 21, cap: 1}
actions:
  - id: place
    type: place
    pieces: [flat, wall, cap]
    source: reserve
  - id: move
    type: move-stack
    carry_limit: board-size
    flatten: {final_square_only: true, alone_only: true}
```

**`place`** puts a piece on an empty square.

| field | meaning |
|---|---|
| `pieces` | placeable piece types (the first is the default) |
| `source` | `reserve` (default; decrements the pool) or `supply` (unlimited) |
| `region` | only squares of this region |
| `gravity` | direction name (`S`): only squares supported by a piece or the board edge |
| `captures` | `{}`: after placement, opposing orthogonal groups with no empty neighbour are removed; a placement leaving its own group without liberties is illegal unless it captures (`{"allow_suicide": true}` lifts that) — Go |
| `ko` | `true` (needs `captures`): may not recreate the position as it was before the opponent's last move |
| `flips` | `{"require": true}`: the placed piece flips every straight run of opposing pieces it brackets against a piece of its own color; with `require` the placement is only legal if it flips something (Othello) |
| `custodian` | `{"lengths": [2], "count_in": "captured"}`: runs of opposing pieces flanked by the new piece and one of yours are removed (Pente); see *custodian captures* |

**`pass`**: `{"id": "pass", "type": "pass"}` — a move that does nothing (it
still ends the turn). Combine with the `passes` end trigger below.

**`move-stack`** (grid boards): pick up the top *n* pieces of a stack you
control (top piece is yours), carry them in a straight line without turning
back, and drop at least one piece on every square entered; the bottom of the
carried group is dropped first.

| field | meaning |
|---|---|
| `carry_limit` | integer, or `board-size` / `board-width` / `board-height` |
| `flatten.final_square_only` | flattening is only allowed on the last square |
| `flatten.alone_only` | the flattener must be the only piece dropped there |

**`step`** (explicit): when per-direction rules differ — Breakthrough's
straight moves must not capture but its diagonal moves may — declare steps as
actions instead of per-piece movement:

```yaml
- id: advance
  type: step
  pieces: [pawn]
  directions: [forward]
  occupancy: empty-only
- id: diagonal
  type: step
  pieces: [pawn]
  directions: [forward-left, forward-right]
  occupancy: capture-or-empty
```

**`jump`** (grid boards): capture by hopping over an adjacent enemy piece onto
the empty square directly beyond. The piece's `movement.directions` limit the
hop directions.

| field | meaning |
|---|---|
| `mandatory` | while any jump is available, only jumps are legal |
| `chain` | the same piece keeps hopping in one move; a chain must be played to its end, and a promotion ends it |

A jump move is `from` plus the list of landing squares; the squares hopped over
are removed. Notation: `c1xe3xg5`.

The turn can also *start* with a restricted phase:

```yaml
turn_order:
  type: round-robin
  seats: [1, 2]
  opening:
    plies: 2
    actions: [place]
    pieces: [flat]
    owner: opponent
```

`"pass_when_stuck": true` on `turn_order` skips a seat that has no legal move
(Othello); when nobody can move an `end` rule with `no-legal-moves` finishes
the game. A seat that moves again because the other is stuck sends each turn
as a move of its own (ADR 0186).

During the first `plies` plies only the listed actions/pieces are allowed;
`owner: "opponent"` makes placed pieces take the opponent's color and come out
of the opponent's reserve (Tak's swap rule).

### A turn of several selections

By default a turn is one selection of any action. `turn_order.turn` makes it
several (ADR 0115): a list of parts, each with the actions it may use and how
many selections it takes.

```yaml
turn_order:
  type: round-robin
  seats: [1, 2]
  turn:
    - {actions: [place], min: 2}        # Connect6: two stones a turn...
  opening:
    plies: 1
    turn:
      - {actions: [place]}              # ...after a first turn of one
```

| field | meaning |
|---|---|
| `actions` | the action ids the part may use (required) |
| `min` | selections the part must have, from 0 (default 1) |
| `max` | selections it may have (default `min`, or 1 when `min` is 0) |
| `distinct` | `piece`: no two selections of the part place or move the same piece type |

- The legal selections are the current part's. Once it has its `min`, the next
  part's actions are legal too, and choosing one moves on; a part with `min: 0`
  is passed over the same way. An action in two parts counts in the current one.
- **`done`** ends the turn once every part left has its `min`. The catalog adds
  it to a game that declares a turn: notation `done`, a *Done* button, and an
  action of that id may not be declared.
- The turn ends after `done`, when the last part has its `max`, or when nothing
  but `done` is legal. `pass` and `swap` are whole turns: a swap comes only at
  the start of one.
- Until the turn ends the seat stays, so the selections are one impulse: the page
  builds them as a pending move and sends them together, written joined by `; `
  (`c3; d4`).
- The ply counts turns, and so do `opening.plies`, the `ply-limit` trigger,
  `swap`'s `plies`, ko and `passes`. Win rules are checked after every selection,
  so a turn can end the game halfway; `ply-limit`, `passes` and `no-legal-moves`
  wait for the end of the turn.
- The position keeps the turn in progress in its `turn` field: the part, its
  selections, and the pieces `distinct` has used.
- An `opening` may have a `turn` of its own for its plies.

There are no conditions between parts ("move the ring you just marked"):
those are a game's own rules, for a Go ruleset.

**`swap`** (two seats): the pie rule — `{"id": "swap", "type": "swap", "plies": [1]}`
(default: only the second player's first move). Taking it changes nothing on
the board: the players change seats, so the opening move belongs to the player
who was second, and the first player answers it — the turn stays with the
mover's seat (the session layer exchanges the seats' occupants). Notation
`swap`; the UI offers a *Swap sides* button.

Games do not usually declare the action themselves: **`pie_rule`** does it
(ADR 0056). `"pie_rule": "standard"` is a game normally played with the rule
(Hex, Gomoku) and `"optional"` one that only offers it; either way the catalog
adds a `bool` setup option, `pie-rule`, for the creator — whose check box
starts at the game's own practice — and, for a game on the generic engine, the
`swap` action when the rule is in play. A table that chooses otherwise plays a
**derived game**, `<id>~pie` or `<id>~nopie` (the built-in `pieDeriver`, so a
declarative game needs no Go code); choosing what the game does anyway keeps the
plain id. The two settled values, `"on"` and `"off"`, are what those derived
documents carry, and `catalog.PieRuleOn` reads them. A declaration is refused
where the rule cannot work: a game of other than two seats, a seat with a
`forward` direction (the rule was weighed only for games whose two sides play
alike), or a game that declares a `swap` action of its own. A Go ruleset
may declare it too: the option and the derived games are the catalog's, but
the swap move is the ruleset's own — offered and applied in its `Legal` and
`Apply` when `PieRuleOn` holds (Blooms does: `swap` as the second player's
first reply).

### Effects at the end of a turn

`end_of_turn` lists effects that happen, in order, whenever a turn ends: after
its last selection, after `done` or after a `pass`, but not after a `swap`
([ADR 0116](decisions/0116-effects-at-the-end-of-a-turn.md)). They come before
the turn is judged, so the win rules, `pass_when_stuck` and `no-legal-moves`
see the position after them.

```yaml
reserves: {captured: 0}
end_of_turn:
  - effect: remove-groups
    condition: no-liberties   # no empty position beside the group
    whose: opponents          # default; or mover, or all
    count_in: captured        # a reserves pool credited to the mover
    tint: fenced              # a key of display.tints
display:
  tints:
    fenced: {label: Fenced bloom, text: Taken when the turn ends.}   # its paint is in web.yaml
```

* A group is the connected top pieces of one color. `whose` goes by seat, so
  with several colors a seat (`colors`) `opponents` takes every color the
  mover does not play.
* Every group that qualifies is decided on the same position, then all are
  removed together.
* With `tint`, the state the server sends carries `ext.tints`: every group
  that meets the condition, whoever's it is, so a player sees what the end of
  a turn will take. It is worked out each time and never stored.
* `captures` and `custodian` still act as a piece lands; a game may use both.

### slide (and compound moves)

```yaml
id: move
type: slide
pieces: [queen]
occupancy: empty-only
max_distance: 0
then: {type: shoot, piece: arrow}
```

A piece in `pieces` slides any distance (up to `max_distance` when set) along
a straight line without passing over other pieces; `directions` restricts the
lines (default: every direction the board's `adjacency` offers, so
`orthogonal8` gives queen moves and `orthogonal4` rook moves) and `occupancy`
is `empty-only` (default), `capture-only` or `capture-or-empty`.
`forbid_region` names squares the action's pieces may pass over but never stop
on (Hnefatafl's corners and throne, for everyone but the king, who gets his own
slide action). A slide may also carry `custodian` captures (below).

`then` makes the move compound: after sliding, the mover must also *shoot* — put
a `piece` from the unlimited supply on any empty square reachable by a slide
from the destination (the square just left counts as empty). Notation is
`from-to/aim` (`d1-d5/f5`), structured moves carry `aim`, and the UI builds it
as three clicks (piece, destination, target). Amazons is this
and nothing else (`internal/games/classics/amazons.yaml`).

### custodian captures

```yaml
id: place
type: place
pieces: [stone]
source: supply
custodian:
  lengths: [2]
  count_in: captured
```

After a placement or slide, along each direction a run of exactly `length`
opposing pieces closed off by another piece of the mover's color — or by an
empty square of an `anvils` region (corners, empty throne) — is removed
(Pente's captured pairs, Hnefatafl's sandwiches; a piece moved *into* a flank
is safe). `count_in` credits a reserve pool with the number of pieces
taken — declare it in `reserves` with 0 and win with a `pool` rule. Pools no
piece draws from are shown as per-seat counters next to the player's name.

### leap

```yaml
id: move
type: leap
pieces: [blob]
max_distance: 2
clone_distance: 1
infect: true
```

A piece lands on an empty square at most `max_distance` board steps away
(steps follow the board's adjacency, ignoring what is in between, so on an
`orthogonal8` grid it is the Chebyshev distance and on a hex board the hex
distance). Within `clone_distance` the piece stays where it was — a clone —
and further out it jumps, vacating its origin. `infect` converts every
opposing piece adjacent to the landing square (Ataxx).

### card-move

```yaml
cards:
  decks:
    move:
      extra:
        - {id: tiger, label: Tiger, moves: [[0, 2], [0, -1]]}   # [right, forward]
seats:
  - {seat: 1, color: red, forward: N}
  - {seat: 2, color: blue, forward: S}
actions:
  - {id: move, type: card-move, hand: hand, pieces: [master, student], pass_on: side, stuck: spend}
```

A move card ([ADR 0120](decisions/0120-move-cards.md)) lists the squares a piece
may reach as `[right, forward]` offsets, read through the moving seat's
`forward`, so the second player's cards read upside down. A `card-move` plays a
card from the seat zone `hand`: one of the mover's `pieces` leaps by one of its
offsets, never onto a piece of its own side, and captures what it lands on.
Then the mover takes every card in the table zone `pass_on` and the used card
goes there, face up. With `stuck: spend`, a seat that no card lets move spends a
card anyway. Notation is `tiger:c1-c3` and `tiger:pass`; the gestures are the
card, then the piece's square and its destination.

## facts

A fact is something a selection did that the rules report, so that a badge can
count it ([ADR 0129](decisions/0129-the-rules-report-facts.md)): a stone
placed, a group taken, a spellbook earned. A game lists every fact it can
report, and a badge may count only those:

```yaml
facts:
  fenced: {description: The mover takes a group.}
  drew_elder: {description: A seat draws an Elder Sign., secret: true}
actions:
  - {id: place, type: place, pieces: [stone], source: supply}
end_of_turn:
  - {effect: remove-groups, condition: no-liberties, fact: fenced}
```

* A name is lower case letters, digits and underscores, starting with a
  letter. `played`, `won`, `drawn` and `lost` are the platform's counts of
  results and cannot be a game's facts. Every fact needs a `description`.
* `fact` on an action reports it for the mover every time the action is
  applied. On an `end_of_turn` effect it is reported for the mover when the
  effect takes something, once however much it takes.
* `secret: true` marks a fact whose existence tells something hidden. Facts
  are stored with their move and are not sent to clients yet; whatever sends
  them later holds a secret one back until the game ends.
* A Go ruleset lists its facts in its YAML the same way and reports them from
  `Apply` (below). A variant can add facts with its patch.

A game's `badges` count its facts; [badges.md](badges.md) says how they are
built.

## win_condition

```yaml
win_condition:
  type: rules
  rules:
    - id: road
      type: connect
      tag: road
      regions:
        - [left, right]
        - [top, bottom]
      reason: road
    - id: flats
      type: end
      when: [reserve-empty, board-full]
      decide: {type: most, tag: flat}
      reason: flat-win
```

Rules are evaluated in order after every move; the first that fires decides.

* `connect`: a seat wins when a connected group of its pieces (matched by the
  **top** piece of each square: `tag` and/or `piece`) touches both regions of
  any pair. If several seats connect at once the mover wins. Add `"seat": N` to
  restrict a rule to one seat — in Hex each player connects a different pair
  of edges.
  Instead of `regions`, `"of": [...regions], "touch": N` fires for a group
  touching at least N of the listed regions — Havannah's bridge (two of the
  six `corner-*`) and fork (three of the six sides).
* `line`: `length` of the seat's matching pieces in a row (grid: orthogonal
  and diagonal; hex: along the three hex axes).
* `absent`: `piece` and `seat` — `seat` wins as soon as no piece of that type
  is left on the board (Hnefatafl: the king is captured). With `of_seat`, only
  that seat's pieces of the type count, for a piece both sides have (Onitama's
  Masters, [ADR 0120](decisions/0120-move-cards.md)).
* `pool`: `pool` and `at_least` — a seat wins when its reserve pool holds at
  least that many (the capture counter of Pente; see *custodian captures*).
* `ring`: a seat's matching pieces enclose at least one square (hex boards;
  Havannah). The enclosed square may be empty or hold anything.
* Any of `connect`/`line`/`ring`/`reach` may say `"result": "lose"`: the seat
  that satisfies the rule loses, so its opponent wins (Yavalath's "three in a
  row loses"; put the rule after the "four wins" rule so a four that
  contains a three wins).
* `reach`: a seat wins when one of its matching pieces stands in `region`
  (`"seat": N` restricts the rule to one seat) — Breakthrough's far row.
* `end`: `when` any of `board-full`, `reserve-empty` (some seat has an empty
  hand), `no-legal-moves` (the seat to move), `ply-limit` (with `"plies": N`)
  or `passes` (with `"count": N` consecutive passes); `decide` is `draw`,
  `most` (count of matching top pieces, or with `pool` each seat's reserve pool, as Blooms decides its move limit on captures ([ADR 0118](decisions/0118-a-move-limit-decided-by-a-pool.md)); tie = draw), `score` (area scoring —
  stones plus empty regions bordering only that color, plus `komi` per seat
  number, e.g. `{"2": 6.5}`; the final tally is reported as the game's
  `end_detail`), `mover-wins` or `mover-loses`. "The seat to move has no legal move" is
  `no-legal-moves` + `mover-wins` (draughts).
* `reason` is stored as the game's `end_reason`.

**Endings.** A reason of the game's own (not the platform's: a resignation, a timeout,
no moves, a line, five in a row) is worded in the definition's `endings`, as the words that follow "won" or
"a draw", and the API sends them in the game's info ([ADR 0150](decisions/0150-a-games-own-endings-are-worded-in-its-definition.md)).
A key `reason:detail` words one detail of a reason, and says it: the page then shows no detail after it. Any game
may have them, a Go ruleset's or a pack's as well:

```yaml
endings:
  count: on rings                         # "White won on rings", "a draw on rings"
  marbles:white: with four white marbles  # the reason marbles, with the detail white
```

`"type": "none"` means free play (no win condition); `"type": "callback"` defers to a
Go `GameCallbacks.CheckWinner` for rules a definition cannot express.

## variants

```yaml
variants:
  - id: tak-3x3
    name: Tak (3×3)
    patch:
      board:
        generator: {width: 3, height: 3}
      reserves: {stone: 10, cap: 0}
```

`patch` is an RFC 7386 JSON merge patch against the base document (written
in YAML like the rest: `null` removes a field); register
with `Catalog.RegisterModule` and every variant becomes a game of its own
(grouped by `family` in the lobby).

## bots

```yaml
bots:
  minimax_depth: 4              # 1 to 64; default 6
  minimax_no_connectivity: true # turn off the connection term of minimax's heuristic
  mcts_playout_plies: 60        # 1 to 1000; default 120
  mcts_exploration: 1.0         # above 0, up to 100; default 1.4
```

How the server's own bots search the game, wherever they play it: a room's
bot seat, a hint, a bot match, a batch (and so the bot ladder), `match_bots`, a
training environment's opponent. Set only what a batch has shown suits the game
better than the default, and raise the game's minor `version` with it: seeded
games play differently (a prototype's version stays as it is). The names are a
batch player's own, so a line of a winning spec can be copied here, and a
batch player's or `match_bots` bot's own setting wins over the game's. What a
search costs (`mcts_iterations`, `minimax_nodes`, time) is the server's and a
batch's, not the game's: the loader refuses those names. A value out of its
bounds is refused when the game loads. A variant changes the block by merge
patch (`bots: null` takes it away). A pack's game may set it too, but its
search has no connection term, so `minimax_no_connectivity` does nothing there.
See [ADR 0181](decisions/0181-a-game-says-how-the-bots-search-it.md).

## options

```yaml
options:
  - id: factions
    label: Factions
    kind: seat-choice
    text: Which cult sits in each seat.
    choices:
      - {id: gc, label: Great Cthulhu, color: green}
      # … one per cult
    default: [gc, cc, bg, ys, ww]
  - {id: high-priests, label: High Priests, kind: bool, default: false}
  - id: book-swaps
    label: Neutral spellbook instead of a timer book
    kind: book-swap
    slots:
      - {id: bg, label: Ghroth}
      # …
    choices:
      - {id: shrivel, label: Shriveling}
      # …
  - id: slime-tokens
    label: Slime Tokens
    kind: area-choice
    slots:
      - {id: no-slimes, label: No Slimes Allowed}
      - {id: slimes, label: Slimes, max: 6}
```

Options describe the choices of a creator for clients: `bool` is a check box,
`seat-choice` a list per seat (each `choices[].id` at most once, `color` is the
seat color it brings, `needs` the `id` of a `bool` option that has to be on for the
table to have it: a client does not offer it without, and a game made with that
option has a true parameter of its name), `book-swap` a list of `choices` for every `slots[]`
entry whose cult (the slot's `id`) sits at the table, `area-choice` a position of
the board for each of `slots[]`: `{"no-slimes": "europe", "slimes": "asia"}`,
all of them or none. A slot with a `max` takes up to so many different positions,
as a list: `{"no-slimes": "europe", "slimes": ["asia", "africa"]}`; one alone may
be written either way. Which positions a slot may have is the game's to say: it
refuses the others when the game is made. The values travel in the create call
(`options`) and are turned into a **derived game**, `<id>~<suffix>`, by the game's
`catalog.Deriver` — a ruleset implements `Derive`/`FromSuffix` and returns a
merge patch of this document; see
[ADR 0028](decisions/0028-derived-games-and-setup-options.md). Games without Go code
have no `Deriver`: a create call that passes `options` for one is refused with
400 (*invalid setup options*).

## notation

* Generic: step, slide and leap `from-to` (`2,0-2,1`); slide with a follow-up
  `from-to/aim` (`d1-d5/f5`); place `piece@square` (just `square` when only one
  piece type can be placed); stack move
  `from/count>square:drops>square:drops`; jump `fromxlandxland`.
* `"notation": "ptn"` (needs an algebraic grid): placements `a1`, `Sa1`, `Ca1`;
  stack moves `[count]<square><+|-|<|>>[drops]` such as `3c3>111`. Positions
  can be exchanged as TPS (`x3,12,2S/x5/x5/x5/x5 1 2`).

## patience

A game of patience for one player declares a `patience` block and
`win_condition: {type: patience}` ([ADR 0122](decisions/0122-a-patience-vocabulary.md)).
The block's answers are parameters; the catalog adds one action, `patience`,
and the piles' card zones when the definition leaves them out.

```yaml
patience:
  columns:
    count: 7
    deal: {sizes: [1, 2, 3, 4, 5, 6, 7]}   # face down but the top card; down: [...] or a number per column
    build: {rank: down, suit: alternate}   # rank down|up; suit alternate|same|any
    lift: ordered                          # top | ordered | same-suit | any-face-up
    empty: king                            # any | king | none
  foundations: {count: 4, back: true}      # built up by suit from the ace; back: a card may return
  stock: {draw: 1, to: waste, redeals: unlimited}
  finish: true
win_condition: {type: patience}
```

* **Columns** `t1`…: `deal.sizes` and `deal.down` are one number for every
  column or one per column; `deal.kings_under` puts kings at the bottom (Baker's
  Dozen). `lift_limit: cells` is FreeCell's: a run of at most (free cells + 1) ×
  2^(empty columns).
* **Foundations** `f1`…: `count` a multiple of the suits (8 with two decks);
  a card goes to the first of its suit that takes it.
* **Free cells** `c1`…: `cells: 4`.
* **The stock** is drawn to the waste `w` (`draw`, `redeals`: a number or
  `unlimited`, default 0), or dealt a row at a time onto the columns:
  `{deal: row, columns: all, unless_empty: true}` (Spider; `columns: 3` for
  Scorpion).
* **`off: {run: king-to-ace, suit: same}`** takes each run built from king to ace
  of one suit off the table (Spider, Scorpion).
* The game is won when every card is home or off, and ends when no move is left.
  `finish: true` offers `finish` once everything can go home with nothing hidden.
* Notation is Solitaire's: `t3-t5`, `t3.2-t5` (two cards), `w-f` and `t1-f` home,
  `t1-c` to a free cell, `c2-t4`, `f1-t3`, `draw`, `recycle`, `deal`, `finish`.
* Color is a suit's place in `suit_order` (odd and even places), so a themed set
  of cards keeps it. A hint is Solitaire's order of moves: home first, then a
  card turned over, a column emptied, and the rest; a bot plays from it rather
  than searching. Drawing and turning a card over end the impulse (ADR 0121).

## Go rulesets (`engine: "ruleset"`)

Some games need more than declarative actions: hidden choices, dice,
per-unit conditions, turns made of many decisions. Such a game keeps its
definition for what *is* data — board, seats, pieces, regions, text — and
says who implements the rules:

```yaml
engine: ruleset
params: {vp_to_win: 5, momentum_cap: 5}
turn_order:
  type: round-robin
  seats: [1, 2]
win_condition: {type: ruleset}
display:
  tints:
    green: {label: Overgrowth, text: …}   # its paint and glyph are in web.yaml
  badges:
    fatigued: {label: Fatigued, text: …}
```

The module registers a Go value implementing `state.Ruleset` next to the
definition: `catalog.Module{ID, Definition, Rules: courtfall.New()}`. `actions` and
`win_condition.rules` are not used. A ruleset

* generates and validates every decision (`Legal`, `Apply`) — a turn is a
  sequence of decisions, and `ImpulseSeat` says whose the position waits for;
* keeps its data in the position's `ext` payload and publishes a derived
  `ext.view` (`tints`, `badges`, `seats[].counters`, `seats[].details`, `prompt`, `contest`, `dice`…)
  that the generic UI draws using the `display` legend. `dice` is the dice of the
  turn, `[{value, piece, used}]`, each with the kind of piece it moves (Grand Dice Chess). A counter is
  `{id, label, value}`, with a `max` (`show_max` prints it, as `2/4`) and a
  `note`; one that names a `color` is drawn as that color's piece and its
  count, and named by the color, in place of its label (Zèrtz's marbles taken).
  A seat's `details` are what is not a number, each describing itself by its
  kind (`state.SeatDetail`, ADR 0172): `{id, label, kind: "seat", seat}`
  names another seat, which every client shows by that seat's label;
  `{kind: "pieces", pieces: [{piece, color, count, of}]}` lists pieces standing
  by the seat off the board (a pool, pieces taken), each kind as its piece and
  how many; `{kind: "rows", rows: [{text, done, note}]}` is lines in the
  game's words, each marked done or not yet if `done` is there. A client
  leaves out a kind it does not know, so a new kind is a change to no game but
  the one that sends it;
* in a game with cards, the view's `table` lists the zones (`cards.ZoneView`). A
  trick-taking game sends the last finished trick as a zone with the cards and
  their `captions` (the labels of the seats that played them), `from` (the zone
  the trick was played in) and `taken_by` (the seat that took it), so that a
  client can show it where it was played (ADR 0182);
* reports what a selection did in `MoveResult.Facts`, `{Name, Seat}` where
  the seat is the one the fact is about (0 for the game), naming only the
  game's `facts`: a test plays every game to check it, and the server drops
  and logs any other (ADR 0129). Facts are worked out from the position and
  the selection, like everything `Apply` returns;
* names the faction each seat plays (`SeatFaction`, `state.FactionOfSeat`),
  for a badge's `seat.faction`, when its seats play factions;
* may let positions be laid by hand (`state.Arranger`, ADR 0187): it says what may be put, taken, set and fought in
  a position (`ArrangeKit`), makes one change (`Arrange`), says which selection declares a fight (`Fight`) and when
  nothing is under way (`AtRest`). Every position it returns passes its own `Validate`. A declared game of pieces on a board needs nothing for it;
* may hide information (`Redact`, `RedactMove`, `Determinize`), forbid
  taking moves back across chance (`CanTakeBack`), publish a fixed action
  space and its own observation planes, and give search bots a heuristic.

See [courtfall.md](courtfall.md) and ADR 0025. `params` are plain numbers and
strings the ruleset reads (`CompiledGame.ParamInt`); variants change them with
a merge patch like anything else.

## Area maps

A board of irregular areas (continents, oceans, a wrapped sea) instead of a
grid. The definition says which areas there are, their names and tags, and
which touch: movement and adjacency are ordinary. How they are drawn (each
area's outline, and the canvas it is drawn in) is the client's: the web page
reads it from the game's `web.yaml` (ADR 0124; [ui.md](ui.md#a-games-look-webyaml)).

```yaml
board:
  positions:
    - {id: asia, name: Asia, tags: [land, glyph-dragon]}
    - {id: north-pacific, name: North Pacific, tags: [ocean]}
  edges:
    - {from: asia, to: north-pacific}
```

* `name` — the area's name, sent with the position in the game's info.
* `tags` — free labels the rules read (`ocean`, `land`, `glyph-<name>`):
  games read them through `mapData` in their ruleset, and clients may draw
  by them.

## Rules guide (`guide`)

```yaml
guide:
  tabs:
    - {id: overview, title: Overview, file: guide/overview.md}
    - {id: battle, title: Battle, file: guide/battle.md}
```

The files are embedded with the module (`catalog.Module.Assets`, an `fs.FS`;
`//go:embed guide`) and each tab must exist. They are plain Markdown with a
few extras (callouts `> [!NOTE]`, `::: details Title` … `:::`, `[[Key]]`
keycaps, tables, `![](piece:cthulhu:blue)` piece icons, `![|600](diagram.svg)`
images relative to the game's assets, `![The map|900](figure:map "caption")` for a
picture the game's page script draws (`guideFigure`, ADR 0124: the server draws none, and a
client without the script shows the alt text), `[text](tab:battle#dice)` links). A
game with no `guide` gets one generated *Rules* page (description, rules, how it
ends, notation). The abstract games ship a single `rules.md` with diagrams
(`scripts/guide_diagrams.py` draws the SVGs); add a second tab only where it earns
its place (Fist's pieces, Onitama's cards, drawn by Go from the card table). A look's
`display.no_hands: true` (`web.yaml`) hides the generic reserve panels of a ruleset that draws its own,
`display.piece_cards` names where a piece's card opens (`board`, `hand`, `supply`; unset, everywhere) and
`display.hide_counters` names counters of a seat in the ruleset's view, by id, that the page leaves out.

## cards

A card game defines its cards in `cards` (see ADR 0043). A deck is a
template of every suit × every rank, plus explicit cards:

```yaml
cards:
  suits:
    red: {label: Red, symbol: ●}
  suit_order: [red, blue]
  decks:
    main:
      ranks:
        - {id: "1", value: 1, count: 3}
        - {id: "2", value: 2}
      extra:
        - id: joker
          label: Joker
          text: Wild
          symbols: [★]
          tags: [joker]
          count: 2
      remove: [red-2]
  zones:
    - {id: deck, scope: table, visibility: none, pile: true, counts: true}
    - {id: hand, scope: seat, visibility: owner}
    - {id: trick, scope: table, visibility: flag}
```

* A card type is `<suit>-<rank>` (or an extra card's `id`); a `count` above one
  makes identical copies, named `blue-1#0`, `blue-1#1`, … (`catalog.TypeID`
  strips the `#n`). Suit, rank, value, text, symbols and tags travel to clients
  in the game info; a position names a card by its id only.
* `rank_list` is the short way to write `ranks` when a rank needs nothing but its
  name: `rank_list: A 2 3 4 5 6 7 8 9 10 J Q K`. The ranks come in rising order, as
  integers or letters. An integer is worth itself and a letter one more than the
  rank before it (1 when it comes first), so `2 3 ... 10 J Q K A` is aces high.
* A deck is **standard** when it has at most eight suits and nothing but plain cards
  of a suit and a rank (no `text`, no `symbols`), and jokers: cards with the tag
  `joker`, which need no suit. A game with a standard deck can be set up with a
  [themed set of cards](decisions/0085-card-sets-belong-to-the-table.md) without
  anything in its definition: it wears the first suits of the set, in `suit_order`.
* A zone is a place cards can be: `scope` `seat` (one per seat: a hand, tricks
  won) or `table`. `visibility` says who sees faces: `owner`, `all`, `flag`
  (face-up cards only) or `none`. `pile: true` makes it a pile: a seat is sent
  only the count of the cards it cannot see, and a pile it holds is not sorted into
  hand order. `counts: true` sends a hidden pile as a count only. How a zone is
  drawn (fanned, in a row, stacked, splayed) and the backs of the cards are the
  client's: the web page reads them from the game's `web.yaml` (ADR 0124).
* A variant strips cards with a merge patch of `cards.decks.<deck>.remove`.
* **A declared game deals its cards** before the first move with a top-level
  `deal` ([ADR 0119](decisions/0119-a-seeded-deal-at-the-start.md)):

  ```yaml
  deal:
    - {shuffle: deck}                            # a table zone, filled with the deck (name it with deck: when there are several)
    - {from: deck, to: hand, each: 2, face: up}  # a seat zone: each seat, one card at a time
    - {from: deck, to: side, count: 1, face: up} # a table zone: count cards
  ```

  The shuffle is seeded by the game's seed, so a seed always deals the same
  cards. The position stores the table as `cards`. What a player is sent, and
  what a bot plans on, follows the zones' `visibility`: a zone that hides a
  face (anything but `all`, a face-down deck included) makes the game one with
  secrets. A selection that shows a seat a card it could not see before cannot
  be taken back, and so ends the impulse
  ([ADR 0121](decisions/0121-a-card-turned-up-cannot-be-taken-back.md)). Drawing
  during play and dice are not declared yet; using a card is `card-move`.
* Board `style: "none"` draws no board (the cards are the table).
* In Go, `internal/engine/cards` holds a game's cards in a `Table` of zones: it
  shuffles with a seedable `RNG`, deals, moves and flips cards, and `Redact` /
  `View` give each viewer only the cards they may see. `View` also puts a
  viewer's own private zone — their hand — in order: by suit (in `suit_order`),
  then by the rank's `value`, cards of no suit last. The cards on the table keep
  the order they were dealt in; only the view is sorted, and a player may
  rearrange their hand in the page. The client side is
  `static/js/cards.js` (the card table, with flip and deal animations) and a
  generic board of choices (`view.grid`).

## What a definition can't express

Anything outside the above — hidden information, randomness, effects at the end
of a turn, rules that depend on long position history — needs either a new action type in
`internal/engine/state` (preferred when the idea is reusable: it then works
for every game; ADR 0022 shows how `slide` and `leap` were added), or a Go
ruleset as described above (ADR 0025; Courtfall and Cthulhu Wars are). The small
`callback.GameCallbacks` hook (veto a move, name a winner) remains for
declarative games that need only that.

## Prototypes

A game whose rules are not final sets `prototype: true`, and each version of its rules is a game of its
own, so that a game in progress keeps the rules it started with and a table can choose which to play
([ADR 0098](decisions/0098-prototype-games-and-rules-versions.md)):

```
internal/games/mycelium/
  versions.go        Modules() lists the versions
  v1.0.0/            the whole game: definition, Go ruleset, guide, tutorials
    mycelium.yaml    id: mycelium-1.0.0, family: mycelium, version: 1.0.0, prototype: true
```

To make a new version:

1. Copy the folder of the version it starts from to `vX.Y.Z`, and leave the old one as it is.
2. In the new definition set `id: family-X.Y.Z` and `version: X.Y.Z`, and do the same in the `ID` of its
   `module.go` and the `game` of its tutorials.
3. Add the new package to `Modules()` in `versions.go`.
4. Point a copy of the game's tests at it (`tests/mycelium` imports the folder it tests).

The newest version is what the family's name (`mycelium`) means and what the setup chooses first. A new version
is made only when the maintainer asks for one. Any other change, to the rules or not, is made in the folder of the
version it belongs to, with no change to the version. A prototype's games are not rated.
The web client is shared by all versions, so a new version's view must not break what an old one draws.

## Converting a Go ruleset

When the DSL grows enough to declare a game that a Go ruleset plays today, the declaration replaces
the ruleset in two steps, so nothing changes for the players by accident:

1. The declaration arrives in the game's folder next to the ruleset, but only its test compiles
   it, under an id of the test's own, and plays the two side by side with `tests/difftest`. They
   must agree on every legal selection by its notation, every position, every result and where
   every impulse ends, over a random
   battery of seeded games. Anything the two keep in different places, such as each seat's
   captures, is compared through each side's `Extra`. The ruleset stays the one the server plays.
2. One release later, the declaration takes over under the game's id and the ruleset is deleted.
   Positions the ruleset stored are converted once, at start-up: the module's `Upgrade` turns an
   old position document into the declared game's (Blooms' captures move to its `captured` pool,
   a turn halfway through becomes the turn in progress), and leaves a converted one alone.

The id stays the same, so ratings and the record of the game's versions carry over. The
reasoning, and which games are candidates, are in the DSL coverage audit plan.

A game whose id changes lists its old ids in its module's `Formerly` (Othello, once `reversi`): an
old id still finds the game, a game made with it is stored under the new one, and everything stored
under it (games, ratings, tournaments, scores, setups, badges) moves to the new id once, at start-up
(ADR 0152).

