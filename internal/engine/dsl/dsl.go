// Package dsl defines the JSON game-definition DSL and parses it into Go
// types. It deliberately knows nothing about which primitive/board-generator
// names are actually implemented — that cross-check happens later, in
// internal/engine/catalog, so this package stays free of a dependency on
// (and import cycle with) the primitives/catalog packages.
//
// The DSL grew in two layers. The original (v1) layer describes a board
// graph, single-occupant pieces with a movement primitive, a setup and a
// round-robin turn order. The v2 layer — all of it optional, so v1
// documents parse unchanged — adds what stacking/placement games like Tak
// need: per-seat reserves ("hand"), declarative actions (place / move-stack),
// piece stacking attributes, board regions, an opening phase, declarative
// win rules, a notation style and rendering hints.
package dsl

import (
	"encoding/json"
	"fmt"
	"strings"
)

// GameDefinition is the top-level shape of a game-definition JSON document
// (see docs/history/plan.md section 6.1 for the annotated example this mirrors).
type GameDefinition struct {
	ID   string `json:"id"`
	Name string `json:"name"`

	// Family groups sibling variants of one game in pickers; ExpandVariants
	// sets it on every expanded document (to the base document's ID).
	Family string `json:"family,omitempty"`
	// Description is a short paragraph about the game, shown when the player
	// hovers over the game in the picker.
	Description string `json:"description,omitempty"`
	// Version is the semantic version (major.minor.patch) of this game's
	// implementation: the definition and the Go code behind it. It is raised
	// whenever either changes, and the picker marks every game below 1.0.0 as
	// a beta. Variants share their base document's version. A prototype's
	// version names its rules instead, and is part of its id (see Prototype).
	Version string `json:"version,omitempty"`
	// Prototype marks a game whose rules are not final. Each version of its
	// rules is a game of its own, with the id family-version ("mycelium-1.0.0"),
	// so a game in progress keeps the rules it started with. The family's name
	// alone means its newest version (ADR 0098).
	Prototype bool `json:"prototype,omitempty"`
	// Designers are the people who designed the game; Publisher is the most
	// recent publisher, when there is one. Both are shown in the picker.
	Designers []string `json:"designers,omitempty"`
	Publisher string   `json:"publisher,omitempty"`
	// Rules is human-readable rules text, one paragraph per element,
	// shown in the UI and served to AI clients by the get_rules tool.
	Rules []string `json:"rules,omitempty"`
	// Endings word the game's own end reasons, the ones its rules report
	// beyond the platform's (a resignation, a timeout, no moves): each reason
	// as the words that follow "won" or "a draw" ("with four white
	// marbles"). A key "reason:detail" words one detail of a reason, and
	// stands for the reason and its detail together. Like the rest of a
	// game's own words they are the game's, in its language (ADR 0150).
	Endings map[string]string `json:"endings,omitempty"`

	Board Board     `json:"board"`
	Seats []SeatDef `json:"seats"`
	// ExtraColors are piece colors besides the seats' own that a position
	// may hold (Fist's neutral verdigris pawn, Blooms' second color of each
	// player); no reserve may.
	ExtraColors []string            `json:"extra_colors,omitempty"`
	Pieces      map[string]PieceDef `json:"pieces"`

	// Reserves is each seat's starting hand: reserve pool -> count. A
	// pool is named by the "pool" attribute of piece types (default: the
	// piece type's own name), so several piece types can draw on one
	// supply (Tak's flat and standing stones). Every seat (color) gets its
	// own copy of these counts.
	Reserves map[string]int `json:"reserves,omitempty"`

	Setup []SetupEntry `json:"setup,omitempty"`
	// Preview is a sample of a game in play, for a picture of a game that
	// starts empty (Gomoku, Hex, ...): the list of games and the setup page
	// draw it, and the API sends it to every client (ADR 0164). It is pieces
	// and colors, never paint. Like
	// setup, entries on one square stack from the bottom up. A square the
	// board does not have (a smaller variant of the game) is left out.
	Preview   []SetupEntry `json:"preview,omitempty"`
	TurnOrder TurnOrderDef `json:"turn_order"`

	// Actions declares the non-movement-primitive things a player may do on
	// their turn (placing a piece from the reserve, moving a stack, ...).
	// Pieces whose movement names a primitive additionally get an implicit
	// "step" action.
	Actions []ActionDef `json:"actions,omitempty"`

	// Deal lists what happens to the cards before the first move, in order:
	// a seeded shuffle, then deals into zones (ADR 0119).
	Deal []DealDef `json:"deal,omitempty"`

	// Patience makes the game a game of patience (ADR 0122).
	Patience *PatienceDef `json:"patience,omitempty"`

	// EndOfTurn lists effects that happen, in order, whenever a turn ends,
	// before it is judged (ADR 0116).
	EndOfTurn []EndOfTurnDef `json:"end_of_turn,omitempty"`

	// Facts lists, by name, the facts the game's rules can report about what
	// a selection did (ADR 0129): a declared game's actions and effects, or a
	// Go ruleset's Apply. A badge may count only these.
	Facts map[string]FactDef `json:"facts,omitempty"`

	// Badges are the game's own badges (ADR 0130), known as family.id.
	Badges []BadgeDef `json:"badges,omitempty"`

	WinCondition WinConditionDef `json:"win_condition"`

	// Notation selects the move-notation style: "" / "generic", or "ptn"
	// (Tak's Portable Tak Notation; requires an algebraic grid).
	Notation string `json:"notation,omitempty"`

	Callbacks CallbackRefs `json:"callbacks,omitempty"`

	// Engine says who implements the rules: "" (the declarative actions and
	// win rules of this document) or "ruleset" (a Go ruleset registered with
	// the module takes over move generation, validation and scoring; the
	// document still describes the board, seats, pieces and display).
	Engine string `json:"engine,omitempty"`
	// Params are free-form numbers and strings a ruleset reads (victory
	// points needed, caps, ...). Variants change them with a merge patch.
	Params map[string]any `json:"params,omitempty"`
	// Display is data for clients to draw what the position document carries
	// beyond pieces: terrain tints and per-unit badges of a ruleset game.
	Display *DisplayDef `json:"display,omitempty"`
	// Cards defines the suits, decks and zones of a card game (see CardsDef).
	Cards *CardsDef `json:"cards,omitempty"`
	// Guide is the game's long-form rules document: tabs of Markdown text
	// (with tables and images) shown in the rules window.
	Guide *GuideDef `json:"guide,omitempty"`

	// Variants lists sibling games derived from this document by a JSON
	// merge patch (e.g. a different board size). See ExpandVariants.
	Variants []VariantDef `json:"variants,omitempty"`

	// PieRule says whether the game is played with the pie rule — the second
	// player may take the first player's side instead of replying to the
	// opening move — and whether the table may choose: "standard" (played
	// with it unless the table turns it off), "optional" (played without it
	// unless the table asks for it), "on" or "off" (settled: a game derived
	// from one of the two above), or absent (the game has no pie rule).
	// The catalog brings the setup option with it, and the swap action for a
	// game on the generic engine; a ruleset game offers the swap in its own
	// moves. See catalog.applyPieRule and ADR 0056.
	PieRule string `json:"pie_rule,omitempty"`

	// DefaultClockMinutes is the time each player starts with that the setup
	// suggests when a game clock is chosen, in whole minutes from 1 to 60
	// (absent: 10). It does not turn a clock on. A variant with longer games,
	// such as a bigger board, can set its own. See ADR 0081.
	DefaultClockMinutes int `json:"default_clock_minutes,omitempty"`

	// Bots is how the server's built-in bots search this game, where it
	// differs from their defaults (ADR 0181). A variant changes it by merge
	// patch like anything else.
	Bots *BotsDef `json:"bots,omitempty"`

	// Options lists the setup choices the game offers its creator (which
	// cults sit at the table, an expansion to include). A ruleset that
	// implements catalog.Deriver turns the chosen options into a game
	// definition of its own — a derived game, named base~suffix — so every
	// combination is an ordinary game for the rest of the platform.
	Options []OptionDef `json:"options,omitempty"`
}

// BotsDef is how the built-in bots search a game: what suits the game, never
// what a search costs (positions, iterations and time are the server's and a
// batch's). The names are a batch player's own (bots.Config). A zero (or
// false) keeps the bot's default, and a bot's own setting (a batch player's, a
// match's) wins over the game's.
type BotsDef struct {
	// MinimaxDepth caps how deep minimax searches, in plies (1 to 64;
	// default 6).
	MinimaxDepth int `json:"minimax_depth,omitempty"`
	// MinimaxNoConnectivity turns off the connection term of minimax's
	// heuristic. A pack's search has no such term, so it does nothing there.
	MinimaxNoConnectivity bool `json:"minimax_no_connectivity,omitempty"`
	// MCTSPlayoutPlies bounds one random playout of MCTS (1 to 1000; default
	// 120).
	MCTSPlayoutPlies int `json:"mcts_playout_plies,omitempty"`
	// MCTSExploration is MCTS's UCT exploration constant (above 0, up to
	// 100; default 1.4).
	MCTSExploration float64 `json:"mcts_exploration,omitempty"`
}

// OptionDef is one setup choice of a game, described for clients.
type OptionDef struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Kind is "bool" (a check box), "seat-choice" (each seat picks one of
	// Choices, no two the same), "multi-choice" (any number of Choices),
	// "book-swap" (a cult picks one of Choices to replace its Slot) or
	// "area-choice" (each of Slots lies on a position of the board).
	Kind string `json:"kind"`
	// Text explains the option.
	Text string `json:"text,omitempty"`
	// Choices are the values of a seat-choice or multi-choice option.
	Choices []OptionChoice `json:"choices,omitempty"`
	// Slots (kind "book-swap") are the things a choice may replace, each in
	// the cult named by its ID: the page offers a Choice for every Slot whose
	// cult is at the table. Those of an "area-choice" are what the creator lays
	// on the board: its value is a map from each Slot's ID to a position's, or
	// to a list of them where the Slot has a Max.
	Slots []OptionChoice `json:"slots,omitempty"`
	// Default is the value when nothing is chosen: a bool, or for a
	// seat-choice the choice ids per seat.
	Default any `json:"default,omitempty"`
}

// OptionChoice is one value of a seat-choice option.
type OptionChoice struct {
	// Recommended (a Slot of a book-swap) is the id of the Choice that suits it best.
	Recommended string `json:"recommended,omitempty"`
	// Max (a Slot of an area-choice) is how many positions the Slot may lie on
	// at the most, each once: its value is then a list of at least one of them,
	// or a position alone. Without it a Slot lies on one.
	Max   int    `json:"max,omitempty"`
	ID    string `json:"id"`
	Label string `json:"label"`
	// Color is the seat color the choice brings with it.
	Color string `json:"color,omitempty"`
	// Needs is the id of a bool option without which a table is refused this choice: a client offers it only while that
	// is on. A game made with the option on has a parameter of that name that is true.
	Needs string `json:"needs,omitempty"`
	Text  string `json:"text,omitempty"`
}

// GuideDef lists the tabs of a game's rules guide. A tab's File names a
// Markdown document in the module's assets.
type GuideDef struct {
	Tabs []GuideTab `json:"tabs"`
}

// GuideTab is one tab of a rules guide.
type GuideTab struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	File  string `json:"file"`
}

// DisplayDef is the legend of a ruleset game's overlays: what each tint and
// badge key in the position's view means and how to draw it.
type DisplayDef struct {
	// Tints colors board cells by key (terrain).
	Tints map[string]OverlayDef `json:"tints,omitempty"`
	// Badges are small marks drawn on a cell (a unit's condition).
	Badges map[string]OverlayDef `json:"badges,omitempty"`
	// Courts and other named choices a ruleset offers are described in
	// text: key -> one-line description.
	Terms map[string]string `json:"terms,omitempty"`
}

// TintOf is the tint d declares under key; d may be nil.
func (d *DisplayDef) TintOf(key string) (OverlayDef, bool) {
	if d == nil {
		return OverlayDef{}, false
	}
	t, ok := d.Tints[key]
	return t, ok
}

// OverlayDef is one entry of a DisplayDef legend. How a client draws it (its
// paint, a badge's mark) is the client's (ADR 0154: the web page's web.yaml).
type OverlayDef struct {
	Label string `json:"label"`
	// Text explains the effect.
	Text string `json:"text,omitempty"`
}

// VariantDef describes one variant of a base definition.
type VariantDef struct {
	// ID is the variant's complete game-definition ID.
	ID string `json:"id"`
	// Name overrides the base name when non-empty.
	Name string `json:"name,omitempty"`
	// Patch is an RFC 7386 JSON merge patch applied to the base document.
	Patch json.RawMessage `json:"patch,omitempty"`
}

// Board describes the game's board graph as exactly one of: a built-in
// Generator (e.g. a grid), or an explicit hand-authored graph given as
// Positions and Edges (the escape hatch for irregular/hex boards). Which
// form is actually used is validated by the future board/catalog packages,
// not here.
type Board struct {
	Generator *BoardGenerator `json:"generator,omitempty"`
	Positions []Position      `json:"positions,omitempty"`
	Edges     []Edge          `json:"edges,omitempty"`

	// Regions names sets of positions (e.g. a player's home row) that win
	// rules and placement restrictions can refer to. Grid boards always
	// have "left", "right", "top" and "bottom" built in.
	Regions map[string][]string `json:"regions,omitempty"`

	// Style is a rendering hint for clients: "squares" (cells are filled
	// squares, the default) or "points" (pieces sit on line intersections,
	// as in Go) "none" (no board at all, as in a card game), or, on a hex board, "free" (no board is drawn: only the
	// tiles on the table and the cells a tile may go to, fitted to the
	// picture, as in Hive). A hex board is drawn as hexagons, or with "points" as a
	// grid of intersections joined by lines; either way the player may switch.
	Style string `json:"style,omitempty"`
}

// BoardGenerator configures a built-in board generator: a "grid" of
// Width x Height positions with a given Adjacency mode ("orthogonal4" /
// "orthogonal8"), a "hex" parallelogram of hexagonal cells, or a "hexhex"
// hexagon with Size cells per side.
type BoardGenerator struct {
	Type   string `json:"type"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Size   int    `json:"size,omitempty"`
	// Size2, for a "hexhex" board, is the length of its four long sides,
	// Size being its two short ones: a hexagon with no middle cell, which
	// Meridians is played on. Absent (or equal to Size) = every side alike.
	Size2     int    `json:"size2,omitempty"`
	Adjacency string `json:"adjacency"`
	// Labels is "xy" (positions named "x,y", the default) or "algebraic"
	// (positions named like chess squares: "a1" is bottom-left).
	Labels string `json:"labels,omitempty"`
	// Boards, for a "grid", is how many boards of Width x Height the game
	// is played on, side by side (Alice chess: 2). Their columns, and
	// algebraic files, run on from one to the next (board B of Alice is
	// files i to p), no square neighbours a square of another board, and
	// clients draw each as a board of its own. Absent = one board.
	Boards int `json:"boards,omitempty"`
}

// Position identifies a single hand-authored board position in an explicit
// (non-generated) board graph.
type Position struct {
	ID string `json:"id"`
	// X and Y optionally give the position's layout coordinates (any unit;
	// y grows downwards) for rendering.
	X *float64 `json:"x,omitempty"`
	Y *float64 `json:"y,omitempty"`

	// Name is the position's name, for a position that has one: an area of
	// a map, like a country or an ocean. How it is drawn (its outline in a
	// map of areas) is the client's (the web page's web.yaml, ADR 0124).
	Name string `json:"name,omitempty"`
	// Tags classify the position for the rules ("ocean", "land", ...).
	Tags []string `json:"tags,omitempty"`
}

// Edge connects two hand-authored positions (by ID) in an explicit board
// graph.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// PieceDef describes one named piece type available to the game, and how it
// moves.
type PieceDef struct {
	Movement MovementDef `json:"movement"`

	// Label is the human-readable name ("Standing stone").
	Label string `json:"label,omitempty"`
	// Code is a short ASCII code used in notation and text renderings
	// (e.g. "S" for a Tak wall).
	Code string `json:"code,omitempty"`
	// Rules is a short explanation of how the piece moves, shown when the
	// pointer rests on the piece's button.
	Rules string `json:"rules,omitempty"`
	// Shape is a rendering hint: disc, square, flat, wall, cap, ring,
	// diamond, triangle or cross.
	Shape string `json:"shape,omitempty"`
	// Tags classify the piece for win rules and stack rules (e.g.
	// "road", "flat").
	Tags []string `json:"tags,omitempty"`
	// Pool names the reserve pool this piece type is drawn from when
	// placed; empty means a pool named after the piece type itself.
	Pool string `json:"pool,omitempty"`
	// Stack describes how this piece interacts with stacking.
	Stack StackDef `json:"stack,omitempty"`
	// Promote lists promotions: a piece of this type that ends a move in the
	// given region becomes another type (draughts men becoming kings).
	Promote []PromoteDef `json:"promote,omitempty"`
	// Color is a fixed color for a piece type that is its own color
	// (Blooms' four stones), used where the type is drawn on a button.
	Color string `json:"color,omitempty"`
}

// PromoteDef is one promotion rule.
type PromoteDef struct {
	// Seat restricts the rule to one seat (0 = every seat).
	Seat int `json:"seat,omitempty"`
	// Region is the board region where promotion happens.
	Region string `json:"region"`
	// To is the piece type promoted to.
	To string `json:"to"`
}

// StackDef describes how a piece behaves when other pieces try to move onto
// its square.
type StackDef struct {
	// Coverable, when explicitly false, forbids moving or dropping pieces
	// onto a square whose top piece is this one. Absent means true.
	Coverable *bool `json:"coverable,omitempty"`
	// FlattenableBy lists piece types that may flatten this piece (move
	// onto it anyway, turning it into FlattenTo) despite it being
	// uncoverable.
	FlattenableBy []string `json:"flattenable_by,omitempty"`
	// FlattenTo is the piece type this piece becomes when flattened.
	FlattenTo string `json:"flatten_to,omitempty"`
}

// MovementDef names a movement primitive (resolved against the primitive
// registry by the future catalog package) and its occupancy mode.
type MovementDef struct {
	Primitive string `json:"primitive"`
	Occupancy string `json:"occupancy"`
	// Directions optionally restricts the directions the piece may step or
	// jump in. Entries are compass names ("N", "NE", ...) or, relative to
	// the owning seat's Forward: "forward", "backward", "left", "right",
	// "forward-left", "forward-right", "backward-left", "backward-right".
	// Empty means every direction the board offers.
	Directions []string `json:"directions,omitempty"`
}

// SeatDef declares one seat a player can occupy, and the color of piece
// that seat plays.
type SeatDef struct {
	Seat  int    `json:"seat"`
	Color string `json:"color"`
	// Colors lists every color the seat plays, Color first (ADR 0117):
	// pieces in any of them are the seat's, while a group is still one
	// color. Empty means just Color.
	Colors []string `json:"colors,omitempty"`
	// Label is an optional display name for the seat ("White").
	Label string `json:"label,omitempty"`
	// Forward is the seat's forward direction on a grid ("N", "E", "S" or
	// "W"; N is towards the top of the screen). Movement directions such as
	// "forward-left" are relative to it.
	Forward string `json:"forward,omitempty"`
}

// DealDef is one step of the deal at the start (ADR 0119): either a shuffle
// or a deal from one zone to another.
type DealDef struct {
	// Shuffle names a table zone to fill with every card of a deck and
	// shuffle with the game's seed.
	Shuffle string `json:"shuffle,omitempty"`
	// Deck names the deck the shuffle fills the zone with; it may be left
	// out when the game has one deck.
	Deck string `json:"deck,omitempty"`
	// From and To are the zones a deal takes cards from and puts them in.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// Each is how many cards each seat gets, for a seat zone, one at a time
	// in seat order; Count is how many a table zone gets.
	Each  int `json:"each,omitempty"`
	Count int `json:"count,omitempty"`
	// Face is "up" or "down" (default).
	Face string `json:"face,omitempty"`
}

// EndOfTurnDef is one effect at the end of a turn (ADR 0116).
type EndOfTurnDef struct {
	// Effect is "remove-groups", the only effect for now.
	Effect string `json:"effect"`
	// Condition is which groups: "no-liberties", no empty position beside
	// the group.
	Condition string `json:"condition"`
	// Whose is "opponents" (default; every seat but the mover's), "mover"
	// or "all".
	Whose string `json:"whose,omitempty"`
	// CountIn is a pool credited to the mover with the pieces removed.
	CountIn string `json:"count_in,omitempty"`
	// Tint is a key of display.tints: the board marks every group meeting
	// the condition, whoever's it is.
	Tint string `json:"tint,omitempty"`
	// Fact is a fact of the game's facts, reported for the mover each time
	// the effect removes something (once for the effect, ADR 0129).
	Fact string `json:"fact,omitempty"`
}

// FactDef describes one fact a game's rules can report (ADR 0129).
type FactDef struct {
	// Description says what the fact means, for whoever writes a badge.
	Description string `json:"description"`
	// Secret marks a fact whose mere existence tells something hidden (a
	// card drawn): nothing shows it to anyone but its seat before the end.
	Secret bool `json:"secret,omitempty"`
}

// Plays lists the names of every color the seat plays: Colors, or just
// Color. They are names, never paint (ADR 0154).
func (s SeatDef) Plays() []string {
	if len(s.Colors) > 0 {
		return s.Colors
	}
	return []string{s.Color}
}

// SetupEntry places one piece of a given color on a given board position at
// game start. Several entries naming the same position build a stack,
// bottom first.
type SetupEntry struct {
	Position string `json:"position"`
	Piece    string `json:"piece"`
	Color    string `json:"color"`
}

// TurnOrderDef describes how turns rotate among seats, e.g. a "round-robin"
// Type over the given ordered Seats.
type TurnOrderDef struct {
	Type  string `json:"type"`
	Seats []int  `json:"seats"`
	// Opening, if set, restricts the first few plies of the game.
	Opening *OpeningDef `json:"opening,omitempty"`
	// PassWhenStuck makes the turn skip a seat that has no legal move (the
	// next seat that can move plays instead), as in Othello. When nobody can
	// move, the turn stays where it would have gone and an end rule with the
	// "no-legal-moves" trigger finishes the game.
	PassWhenStuck bool `json:"pass_when_stuck,omitempty"`
	// Turn, if set, lists the parts of a turn of several selections (ADR
	// 0115); without it a turn is one selection of any action.
	Turn []TurnPartDef `json:"turn,omitempty"`
}

// TurnPartDef is one part of a turn: up to Max selections of its Actions, at
// least Min of them. A player moves on to the next part by choosing one of its
// actions once this part has its Min, and stops with "done" once every part
// left has its Min.
type TurnPartDef struct {
	Actions []string `json:"actions"`
	// Min is how many selections the part must have (default 1; 0 makes it
	// optional).
	Min *int `json:"min,omitempty"`
	// Max is how many it may have (default Min, or 1 when Min is 0).
	Max int `json:"max,omitempty"`
	// Distinct is "piece": no two selections of the part place or move the
	// same piece type.
	Distinct string `json:"distinct,omitempty"`
}

// OpeningDef restricts the game's first Plies plies: only the listed
// actions/pieces are allowed, and the piece placed may belong to the
// opponent (Tak's "each player places an opposing flatstone first").
type OpeningDef struct {
	Plies   int      `json:"plies"`
	Actions []string `json:"actions,omitempty"`
	Pieces  []string `json:"pieces,omitempty"`
	// Owner is "mover" (default) or "opponent": whose color — and whose
	// reserve — a piece placed during the opening comes from.
	Owner string `json:"owner,omitempty"`
	// Turn, if set, is the turn during the opening's plies, in place of
	// turn_order.turn.
	Turn []TurnPartDef `json:"turn,omitempty"`
}

// ActionDef declares one kind of action a player may take on their turn.
type ActionDef struct {
	// ID names the action; moves carry it as their "action" field.
	ID string `json:"id"`
	// Fact is a fact of the game's facts, reported for the mover each time
	// the action is applied (ADR 0129).
	Fact string `json:"fact,omitempty"`
	// Type is "place", "move-stack", "jump", "slide", "leap", "swap", "step" or "pass". Pieces whose movement
	// names a primitive get an implicit "step" action; declaring a "step"
	// action explicitly instead gives per-direction control (Breakthrough's
	// straight moves cannot capture while its diagonal moves can).
	Type  string `json:"type"`
	Label string `json:"label,omitempty"`

	// --- step (explicit) ---

	// Directions restricts the directions of an explicit step action (see
	// MovementDef.Directions for the vocabulary); empty = every direction.
	Directions []string `json:"directions,omitempty"`
	// Occupancy is the explicit step's destination rule: "empty-only",
	// "capture-only" or "capture-or-empty".
	Occupancy string `json:"occupancy,omitempty"`

	// --- place ---

	// Pieces lists the piece types that may be placed (first = default).
	Pieces []string `json:"pieces,omitempty"`
	// Source is where placed pieces come from: "reserve" (default; the
	// seat's hand is decremented) or "supply" (unlimited).
	Source string `json:"source,omitempty"`
	// Region restricts placement to a named board region.
	Region string `json:"region,omitempty"`
	// Gravity, if set to a direction name ("S"), only allows placement on
	// squares that are supported in that direction by another piece or the
	// board edge (Connect Four).
	Gravity string `json:"gravity,omitempty"`
	// Flips makes a placement flip lines of opposing pieces bracketed by the
	// new piece and another piece of the placer's color (Othello).
	Flips *FlipsDef `json:"flips,omitempty"`
	// Captures makes a placement capture opposing groups left without
	// liberties (Go).
	Captures *CapturesDef `json:"captures,omitempty"`
	// Ko forbids a placement that would recreate the position as it was
	// before the opponent's last move (the simple ko rule).
	Ko bool `json:"ko,omitempty"`
	// Custodian makes a placement (or a slide) capture runs of opposing
	// pieces that are flanked by the moved piece and another piece of the
	// mover's color (Pente's captured pairs; Hnefatafl's sandwiches).
	Custodian *CustodianDef `json:"custodian,omitempty"`

	// --- card-move (ADR 0120) ---

	// Hand is the seat zone holding the cards the mover may play.
	Hand string `json:"hand,omitempty"`
	// PassOn is a table zone: after the move the mover takes the cards in it,
	// then the used card goes there.
	PassOn string `json:"pass_on,omitempty"`
	// Stuck is "spend": when no card moves a piece, a card is played without
	// a move. Empty leaves the seat with no selection then.
	Stuck string `json:"stuck,omitempty"`

	// --- move-stack ---

	// CarryLimit is the maximum number of pieces that may be picked up
	// from a stack: an integer, or "board-size".
	CarryLimit *Quantity `json:"carry_limit,omitempty"`
	// Flatten configures how a flattening piece may be used.
	Flatten *FlattenDef `json:"flatten,omitempty"`

	// --- jump ---

	// Mandatory makes jumping compulsory: while any jump is available for
	// the mover, only jumps are legal (draughts).
	Mandatory bool `json:"mandatory,omitempty"`
	// Chain lets a piece keep jumping in the same move; a chain must then
	// be played to its end.
	Chain bool `json:"chain,omitempty"`

	// --- swap ---

	// Plies lists the plies (0 = before anything was played) at which a
	// swap action may be taken; default [1], the second player's first
	// move (the pie rule).
	Plies []int `json:"plies,omitempty"`

	// --- slide ---

	// ForbidRegion names a board region the action's pieces may not land
	// on (Hnefatafl's corners and throne, for everyone but the king).
	ForbidRegion string `json:"forbid_region,omitempty"`

	// MaxDistance limits how many squares a slide may cover (0 = until
	// blocked). Slides use Pieces, Directions and Occupancy like explicit
	// step actions; the piece may not pass over other pieces. For a leap
	// it is how far (in board steps) the piece may land.
	MaxDistance int `json:"max_distance,omitempty"`
	// Then is a compulsory follow-up to the slide (Amazons' arrow).
	Then *ThenDef `json:"then,omitempty"`

	// --- leap ---

	// CloneDistance is the furthest a leap may go while the piece stays
	// behind (a clone: Ataxx's step of one); beyond it, up to MaxDistance,
	// the piece jumps and its origin is vacated.
	CloneDistance int `json:"clone_distance,omitempty"`
	// Infect makes every opposing piece adjacent to the landing square
	// change to the mover's color.
	Infect bool `json:"infect,omitempty"`
}

// ThenDef is the second half of a compound move: after the slide, the same
// player puts a Piece from the unlimited supply on any empty square the
// slid piece could now slide to (the square it left counts as empty).
type ThenDef struct {
	// Type is "shoot".
	Type  string `json:"type"`
	Piece string `json:"piece"`
	// Directions and MaxDistance default to the slide's own.
	Directions  []string `json:"directions,omitempty"`
	MaxDistance int      `json:"max_distance,omitempty"`
}

// CapturesDef configures liberty captures for a place action: after a stone
// is placed, every opposing group of orthogonally connected stones with no
// empty neighbouring square is removed; a placement that leaves its own
// group without liberties (suicide) is illegal unless it captured something
// or AllowSuicide is set.
type CapturesDef struct {
	AllowSuicide bool `json:"allow_suicide,omitempty"`
}

// CustodianDef configures custodian captures for a place action: after the
// piece lands, along each direction a run of exactly Length opposing pieces
// closed off by one of the placer's own pieces is removed.
type CustodianDef struct {
	// Lengths lists the capturable run lengths (default [2]).
	Lengths []int `json:"lengths,omitempty"`
	// Anvils names board regions whose empty squares count as the closing
	// piece (Hnefatafl's corners and empty throne).
	Anvils []string `json:"anvils,omitempty"`
	// CountIn names a reserve pool that is credited with the number of
	// pieces captured (it must be declared in reserves, usually at 0), so a
	// "pool" win rule can count captures.
	CountIn string `json:"count_in,omitempty"`
}

// FlipsDef configures bracketing flips for a place action.
type FlipsDef struct {
	// Require makes a placement legal only if it flips at least one piece.
	Require bool `json:"require,omitempty"`
}

// FlattenDef constrains when a flattener may flatten a flattenable piece.
type FlattenDef struct {
	// FinalSquareOnly requires the flattening to happen on the last square
	// of the move.
	FinalSquareOnly bool `json:"final_square_only,omitempty"`
	// AloneOnly requires the flattener to be the only piece dropped there.
	AloneOnly bool `json:"alone_only,omitempty"`
}

// Quantity is an integer that may be given either as a JSON number or as a
// named, board-derived keyword ("board-size", "board-width",
// "board-height").
type Quantity struct {
	N       int
	Keyword string
}

// UnmarshalJSON accepts a number or a string keyword.
func (q *Quantity) UnmarshalJSON(data []byte) error {
	var n int
	if err := json.Unmarshal(data, &n); err == nil {
		q.N, q.Keyword = n, ""
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("dsl: quantity must be an integer or a keyword string, got %s", string(data))
	}
	q.N, q.Keyword = 0, s
	return nil
}

// MarshalJSON mirrors UnmarshalJSON.
func (q Quantity) MarshalJSON() ([]byte, error) {
	if q.Keyword != "" {
		return json.Marshal(q.Keyword)
	}
	return json.Marshal(q.N)
}

// WinConditionDef names how the game decides a winner: "none" (no win
// condition), "callback" (deferred to GameCallbacks.CheckWinner) or "rules"
// (evaluate Rules in order after every move; the first that fires decides).
type WinConditionDef struct {
	Type  string       `json:"type"`
	Rules []WinRuleDef `json:"rules,omitempty"`
}

// WinRuleDef is one declarative win/end rule.
type WinRuleDef struct {
	ID   string `json:"id,omitempty"`
	Type string `json:"type"` // "connect", "line", "ring", "reach", "pool", "absent" or "end"
	// Reason is reported as the game's end reason when the rule fires.
	Reason string `json:"reason,omitempty"`
	// Result says what the rule means for the seat that satisfies it:
	// "win" (the default) or "lose" — e.g. Yavalath, where making a line of
	// three loses. A lost game is won by the opponent (a draw when there
	// are more than two seats).
	Result string `json:"result,omitempty"`

	// Tag/Piece select which pieces count (matched against the top piece
	// of each square). Either may be empty to mean "any piece".
	Tag   string `json:"tag,omitempty"`
	Piece string `json:"piece,omitempty"`

	// Regions lists pairs of board region names (connect rules): a seat
	// wins by owning a connected group of matching squares touching both
	// regions of any pair.
	Regions [][]string `json:"regions,omitempty"`

	// Of and Touch extend connect rules to "a group touching at least
	// Touch of these regions" (Havannah's fork: three of the six sides; a
	// bridge: two of the six corners). Use instead of Regions.
	Of    []string `json:"of,omitempty"`
	Touch int      `json:"touch,omitempty"`

	// Region names the target region of a reach rule: a seat wins when one
	// of its matching pieces stands in it.
	Region string `json:"region,omitempty"`

	// Seat restricts a connect/line rule to one seat (0 = every seat). In
	// Hex each player connects a different pair of edges.
	Seat int `json:"seat,omitempty"`

	// Length is the required run length (line rules).
	Length int `json:"length,omitempty"`

	// Piece (above) with type "absent": the rule fires when no piece of
	// that type is left on the board, and then Seat wins (Hnefatafl's
	// captured king). OfSeat, when set, counts only that seat's pieces (ADR
	// 0120: Onitama's two Masters are one piece type).
	OfSeat int `json:"of_seat,omitempty"`

	// Pool and AtLeast configure "pool" rules: a seat wins (or loses, with
	// result "lose") when its reserve pool holds at least AtLeast — e.g.
	// Pente's ten captured stones.
	Pool    string `json:"pool,omitempty"`
	AtLeast int    `json:"at_least,omitempty"`

	// When lists end triggers (end rules): "board-full", "reserve-empty"
	// (some seat has nothing left in hand), "no-legal-moves" (the seat to
	// move has no legal action), "ply-limit" (Plies plies have been
	// played) or "passes" (Count consecutive pass actions).
	When []string `json:"when,omitempty"`
	// Plies is the ply count for the "ply-limit" trigger.
	Plies int `json:"plies,omitempty"`
	// Count is the number of consecutive passes for the "passes" trigger.
	Count int `json:"count,omitempty"`
	// Decide says who wins when an end rule fires.
	Decide *DecideDef `json:"decide,omitempty"`
}

// DecideDef resolves an end rule's winner.
type DecideDef struct {
	// Type is "draw", "most" (highest count of matching top pieces wins,
	// tie = draw), "score" (area scoring: stones plus empty regions that
	// border only that color, plus Komi), "mover-wins" or "mover-loses".
	Type  string `json:"type"`
	Tag   string `json:"tag,omitempty"`
	Piece string `json:"piece,omitempty"`
	// Pool makes "most" compare each seat's reserve pool instead of its
	// pieces on the board (Blooms' captures at the move limit).
	Pool string `json:"pool,omitempty"`
	// Komi maps a seat number (as a string) to bonus points for "score".
	Komi map[string]float64 `json:"komi,omitempty"`
}

// CallbackRefs names optional Go-callback hooks a game definition wants
// wired in by the future catalog package. It is empty for games (like the
// demo) that use the no-op default; fields will be added here as games that
// need named hooks are built.
type CallbackRefs struct {
}

// Home is the id of the game whose module this definition came from, which
// holds its tutorials: one version of a prototype, otherwise the family.
func (d *GameDefinition) Home() string {
	switch {
	case d.Prototype:
		return d.Family + "-" + d.Version
	case d.Family != "":
		return d.Family
	}
	home, _, _ := strings.Cut(d.ID, "~")
	return home
}

// Title is the name to show for one game: a prototype's says which rules it plays.
func (d *GameDefinition) Title() string {
	if d.Prototype {
		return d.Name + " " + d.Version
	}
	return d.Name
}
