package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"

	"github.com/noderunner/bingle/internal/engine/catalog"
)

// Ruleset is the Go implementation of a game whose rules the declarative
// DSL cannot express — hidden choices, dice, per-unit conditions, turns made
// of many small decisions. A game opts in with `"engine": "ruleset"` in its
// definition and registers the ruleset in its catalog.Module.
//
// The definition still describes the board, seats, pieces and display; the
// ruleset takes over everything the `actions` and `win_condition` of a
// declarative game would do. It keeps its own data (terrain, conditions,
// resources, the pending decision) in the position's ext payload, and it
// speaks the engine's ordinary vocabulary — Selection, MoveResult, Gesture — so the
// session, API, MCP, bots, environments and the web UI work unchanged.
//
// A decision is one selection: a ruleset turn is a sequence of selections,
// often by the same seat, grouped into impulses by ImpulseEnds, and ImpulseSeat says whose decision the position is waiting for.
type Ruleset interface {
	// Start returns the opening position. seed seeds the game's chance (0
	// is valid but predictable).
	Start(game *catalog.CompiledGame, seed uint64) (*BoardState, error)
	// ImpulseSeat is the seat the position waits for, or 0 once it is over.
	ImpulseSeat(game *catalog.CompiledGame, st *BoardState) int
	// Legal lists every decision seat may make, in a deterministic order.
	Legal(game *catalog.CompiledGame, st *BoardState, seat int) []Selection
	// Apply validates and applies one decision. It must reject exactly the
	// moves Legal does not list.
	Apply(game *catalog.CompiledGame, st *BoardState, seat int, mv Selection) (*MoveResult, error)
	// Format and Parse convert a move to and from its notation.
	Format(game *catalog.CompiledGame, mv Selection) string
	Parse(game *catalog.CompiledGame, text string) (Selection, error)
	// Gestures decomposes a legal selection into the gestures that build it.
	Gestures(game *catalog.CompiledGame, mv Selection) []Gesture
	// Validate checks a position document (a custom start).
	Validate(game *catalog.CompiledGame, st *BoardState) error
	// Outcome reports whether the position is over, and who won.
	Outcome(game *catalog.CompiledGame, st *BoardState) Outcome
}

// SeededRuleset is implemented by rulesets whose start position carries a
// secret seed: the session records the start document so replays reuse it.
type SeededRuleset interface {
	Ruleset
	Seeded() bool
}

// HiddenInfo is implemented by rulesets with secrets (a committed choice, the
// random number generator) that clients must not see while a game is live.
type HiddenInfo interface {
	Ruleset
	// Redact returns a copy of st fit to show viewer: viewer 0 is the
	// public (spectators, opponents, events); a seat sees its own secrets.
	// The copy also carries the ruleset's derived view for clients.
	Redact(game *catalog.CompiledGame, st *BoardState, viewer int) *BoardState
	// RedactMove hides what a move record reveals while it is unresolved;
	// st is the game's current position.
	RedactMove(game *catalog.CompiledGame, st *BoardState, mv Selection, notation string) (Selection, string)
	// Determinize returns a copy of st in which everything viewer cannot
	// know is replaced by a random sample, for searching and simulating.
	Determinize(game *catalog.CompiledGame, st *BoardState, viewer int, rng *rand.Rand) *BoardState
}

// Open is implemented by rulesets that implement HiddenInfo only to attach
// their derived view: they keep nothing from any seat, so what a selection
// would do may be worked out and shown (SelectionEffects).
type Open interface {
	HidesNothing() bool
}

// TakesNothing is implemented by rulesets in which no selection takes a piece
// off the board or turns one over (Fendo: pieces and fences are only added or
// moved), so SelectionEffects has nothing to find and does not apply every
// legal selection to look: in a game with many options that is a search of its
// own.
type TakesNothing interface {
	TakesNothing() bool
}

// SaysArrivals is implemented by rulesets that say themselves which pieces a
// selection brings to a position (Effects.Puts), since SelectionEffects cannot
// find it for them by comparing positions: the game keeps secrets, or no
// option is applied (TakesNothing). It tells seat nothing it may not know.
type SaysArrivals interface {
	// Arrivals is empty for a selection that brings nothing, and nil for one
	// of which it cannot be said.
	Arrivals(game *catalog.CompiledGame, st *BoardState, seat int, mv Selection) []Arrival
}

// keepsSecrets is HasSecrets, except for a ruleset that says it hides nothing.
func keepsSecrets(game *catalog.CompiledGame) bool {
	if rs, ok := RulesetOf(game); ok {
		if o, ok := rs.(Open); ok && o.HidesNothing() {
			return false
		}
	}
	return HasSecrets(game)
}

// UndoGuard is implemented by rulesets where chance makes taking moves back
// unfair: rewinding across a die roll would let a player see the dice and
// choose again.
type UndoGuard interface {
	// CanTakeBack reports whether the game may return from after to before.
	CanTakeBack(game *catalog.CompiledGame, before, after *BoardState) bool
}

// CanTakeBack reports whether rewinding a game from after to before is
// allowed (always, unless the ruleset forbids it).
func CanTakeBack(game *catalog.CompiledGame, before, after *BoardState) bool {
	if rs, ok := RulesetOf(game); ok {
		if g, ok := rs.(UndoGuard); ok {
			return g.CanTakeBack(game, before, after)
		}
		return true
	}
	return !cardsTurnedUp(game, before, after)
}

// Searchable is implemented by rulesets that know when a decision is not
// worth searching (the setup of a skirmish): search bots then play a random
// legal move at once.
type Searchable interface {
	WorthSearching(game *catalog.CompiledGame, st *BoardState) bool
}

// WorthSearching reports whether a search bot should think about st at all
// (always, unless the game's ruleset says otherwise).
func WorthSearching(game *catalog.CompiledGame, st *BoardState) bool {
	if rs, ok := RulesetOf(game); ok {
		if s, ok := rs.(Searchable); ok {
			return s.WorthSearching(game, st)
		}
		return true
	}
	// A game of patience plays from its hint order (ADR 0122).
	return game.Patience == nil
}

// Heuristic is implemented by rulesets that can value a position for a seat
// — a number in [-1, 1] — so search bots have something to chase
// when the game is too long to play out.
type Heuristic interface {
	Heuristic(game *catalog.CompiledGame, st *BoardState, seat int) float64
}

// RepetitionGuard is implemented by rulesets whose bots could shuffle
// pieces back and forth without achieving anything. It lets a caller notice
// that a decision only rearranges a seat's pieces into an arrangement the
// seat has already had recently.
type RepetitionGuard interface {
	// RepeatKey describes where seat's pieces stand (and nothing else).
	RepeatKey(game *catalog.CompiledGame, st *BoardState, seat int) string
	// Repositions reports whether mv merely rearranges pieces.
	Repositions(mv Selection) bool
}

// RepetitionGuardOf returns game's ruleset as a RepetitionGuard, if it is one.
func RepetitionGuardOf(game *catalog.CompiledGame) (RepetitionGuard, bool) {
	rs, ok := RulesetOf(game)
	if !ok {
		return nil, false
	}
	g, ok := rs.(RepetitionGuard)
	return g, ok
}

// BotGuide is implemented by rulesets that know which of the legal decisions
// are worth a computer player's consideration: the strategy tips of the game
// (never give up a Gate, do not spend every Power point at once, ...). The
// session lets the built-in bots choose among the guided moves only, so every
// bot — random included — plays within the sense of the game, while people
// keep the full list of legal moves.
type BotGuide interface {
	// GuideMoves returns the moves of legal a bot should consider at st, best
	// first or in the original order. It must return at least one move when
	// legal is not empty and must only return moves taken from legal.
	GuideMoves(game *catalog.CompiledGame, st *BoardState, seat int, legal []Selection) []Selection
}

// GuidedMoves narrows legal to the moves the game's ruleset recommends to a
// bot (all of them unless the ruleset is a BotGuide).
func GuidedMoves(game *catalog.CompiledGame, st *BoardState, seat int, legal []Selection) []Selection {
	rs, ok := RulesetOf(game)
	if !ok && game.Patience != nil && len(legal) > 1 {
		return patienceGuide(game, st, legal)
	}
	if !ok || len(legal) < 2 {
		return legal
	}
	g, ok := rs.(BotGuide)
	if !ok {
		return legal
	}
	if guided := g.GuideMoves(game, st, seat, legal); len(guided) > 0 {
		return guided
	}
	return legal
}

// Weigher is implemented by rulesets that prefer some selections to others in
// a search: a capture to a quiet move, say. Where a guide (BotGuide) can only
// leave a selection out, a weight says how much more likely it is. MCTS draws
// its playouts by weight, and its tree tries the heaviest selections first and
// leans towards them while a node has few visits. Weigh is pure, as Legal is:
// no I/O and no clock, so a seeded search still replays.
type Weigher interface {
	// Weigh returns a weight > 0 for each of sels, in sels' order. sels are
	// legal at st for seat, after the guide.
	Weigh(game *catalog.CompiledGame, st *BoardState, seat int, sels []Selection) []float64
}

// WeigherOf returns game's ruleset as a Weigher, if it is one.
func WeigherOf(game *catalog.CompiledGame) (Weigher, bool) {
	rs, ok := RulesetOf(game)
	if !ok {
		return nil, false
	}
	w, ok := rs.(Weigher)
	return w, ok
}

// Weights asks w for the weights of sels, and returns nil, which a search
// takes as no preference, unless there is one finite weight > 0 for each.
func Weights(w Weigher, game *catalog.CompiledGame, st *BoardState, seat int, sels []Selection) []float64 {
	if w == nil || len(sels) < 2 {
		return nil
	}
	ws := w.Weigh(game, st, seat, sels)
	if len(ws) != len(sels) {
		return nil
	}
	for _, x := range ws {
		if !(x > 0) || math.IsInf(x, 1) {
			return nil
		}
	}
	return ws
}

// Sampler is implemented by rulesets whose game cannot be pictured by pieces on a
// board. Sample returns the view of a game in progress, as Redact would send it to a
// spectator, for a client to draw where it offers the game. It must come out the same
// every time: nothing about it is random but the fixed deal it starts from.
type Sampler interface {
	Sample(game *catalog.CompiledGame) any
}

// SampleOf returns a game's sample view, or nil for a game that has none.
func SampleOf(game *catalog.CompiledGame) any {
	if rs, ok := RulesetOf(game); ok {
		if s, ok := rs.(Sampler); ok {
			return s.Sample(game)
		}
		return nil
	}
	if game.Patience != nil {
		return patienceSample(game)
	}
	return nil
}

// Reactor is implemented by rulesets with reactions: abilities a player may
// use on another player's turn, in the gap after that player's action (an
// interrupt, as card and board games have them). Such a decision asks a
// player who is not the one acting whether they want to use the ability, which
// can stall a game when the other players must wait for an answer; the
// session therefore declines for a person by default ("auto-pass"), and asks
// them only on the occasions they chose: when the action was aimed at them
// (Reaction.Targeted), after any other player's action, or after chosen
// players' actions. Bots are always asked.
type Reactor interface {
	// PendingReaction reports whether the decision st waits for is an
	// optional reaction: who may react, whose action opened the window, which
	// ability it is and the move that declines it. It returns nil otherwise.
	PendingReaction(game *catalog.CompiledGame, st *BoardState) *Reaction
	// ReactionAbilities lists the reaction abilities of seat's faction (what a
	// client offers the settings of when to be asked for), each flagged with
	// whether the seat can use it yet — so the choice can be made before it is
	// earned.
	ReactionAbilities(game *catalog.CompiledGame, st *BoardState, seat int) []ReactionAbility
}

// Reaction describes a pending decision that is a reaction window.
type Reaction struct {
	// Seat is who decides; Trigger is the seat whose action opened the window.
	Seat    int `json:"seat"`
	Trigger int `json:"trigger"`
	// Ability names what may be used ("Devolve").
	Ability string `json:"ability"`
	// Targeted says the action (or battle) that opened the window was aimed
	// at the reacting seat: at the player, at one of its units or at an area
	// where it has a unit or a Gate. Effects that follow an action are not
	// actions and never open a window.
	Targeted bool `json:"targeted,omitempty"`
	// Pass is the move that declines the reaction.
	Pass Selection `json:"-"`
}

// ReactionAbility is one reaction of a seat's faction.
type ReactionAbility struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text,omitempty"`
	// Held is true once the seat can use it (a spellbook it has earned). The
	// faction's reactions are listed from the start, so that the player can
	// choose when to be asked before the first window opens.
	Held bool `json:"held"`
	// AskAlways says the player is asked about it on every occasion until
	// they choose otherwise (Madness: a unit of theirs may be sent away in
	// any battle, so a person must not miss the question).
	AskAlways bool `json:"ask_always,omitempty"`
}

// PendingReaction asks the game's ruleset (when it is a Reactor) whether the
// position waits for an optional reaction.
func PendingReaction(game *catalog.CompiledGame, st *BoardState) *Reaction {
	rs, ok := RulesetOf(game)
	if !ok {
		return nil
	}
	r, ok := rs.(Reactor)
	if !ok {
		return nil
	}
	return r.PendingReaction(game, st)
}

// HasReactions reports whether the game's rules ask seats optional reactions at all.
func HasReactions(game *catalog.CompiledGame) bool {
	rs, ok := RulesetOf(game)
	if !ok {
		return false
	}
	_, ok = rs.(Reactor)
	return ok
}

// AnswersReaction reports whether a move by seat made in st answers a reaction: st waits for
// that seat's optional reaction. It is all a client may learn of the window, which the seat's
// own move shows already.
func AnswersReaction(game *catalog.CompiledGame, st *BoardState, seat int) bool {
	r := PendingReaction(game, st)
	return r != nil && r.Seat == seat
}

// ReactionAbilities lists the reaction abilities of seat's faction in st,
// flagged with whether it holds them yet (none for a game without reactions).
func ReactionAbilities(game *catalog.CompiledGame, st *BoardState, seat int) []ReactionAbility {
	rs, ok := RulesetOf(game)
	if !ok {
		return nil
	}
	r, ok := rs.(Reactor)
	if !ok {
		return nil
	}
	return r.ReactionAbilities(game, st, seat)
}

// ErrFactionHeld is what SeatFactionOptions returns for a faction that a taken
// seat plays: it cannot change places.
var ErrFactionHeld = errors.New("state: that faction is played by a seat that is taken")

// SeatFactions is implemented by rulesets whose seats are factions chosen when
// the game is set up: while a game waits in its lobby, the faction of an open
// seat may be changed. A game calls its factions what it likes (a cult, a
// house); the platform says faction.
type SeatFactions interface {
	// SeatFactionOptions returns the setup options (see catalog.Deriver) of the
	// table that has faction in seat instead of what sits there now. A faction
	// that another open seat plays changes places with it; taken marks the
	// seats a player or bot holds, whose factions stay. It returns nil options
	// when nothing changes, and an error for a faction that does not exist,
	// cannot sit at this table or is held by a taken seat.
	SeatFactionOptions(game *catalog.CompiledGame, seat int, faction string, taken map[int]bool) (map[string]any, error)
}

// FactionOfSeat is implemented by rulesets whose seats play factions: it names
// the faction seat plays in game, by the key a badge's seat.faction uses
// (ADR 0130), or "" for none.
type FactionOfSeat interface {
	SeatFaction(game *catalog.CompiledGame, seat int) string
}

// SeatFaction is the faction seat plays in game, or "" for a game whose seats
// play none.
func SeatFaction(game *catalog.CompiledGame, seat int) string {
	rs, found := RulesetOf(game)
	if !found {
		return ""
	}
	f, found := rs.(FactionOfSeat)
	if !found {
		return ""
	}
	return f.SeatFaction(game, seat)
}

// OwnSeatFactions is implemented by a SeatFactions ruleset where a table may be set up
// for its players to choose their factions: they may then change their own seats' too.
type OwnSeatFactions interface {
	PlayersChooseFactions(game *catalog.CompiledGame) bool
}

// PlayersChooseFactions says a seated player may change the faction of their own seat.
func PlayersChooseFactions(game *catalog.CompiledGame) bool {
	rs, found := RulesetOf(game)
	if !found {
		return false
	}
	own, found := rs.(OwnSeatFactions)
	return found && own.PlayersChooseFactions(game)
}

// SeatFactionOptions asks the game's ruleset (when it is a SeatFactions) for the
// options of the table with seat's faction changed; ok is false for a game
// whose seats have no faction to choose.
func SeatFactionOptions(game *catalog.CompiledGame, seat int, faction string, taken map[int]bool) (options map[string]any, ok bool, err error) {
	rs, found := RulesetOf(game)
	if !found {
		return nil, false, nil
	}
	sc, found := rs.(SeatFactions)
	if !found {
		return nil, false, nil
	}
	options, err = sc.SeatFactionOptions(game, seat, faction, taken)
	return options, true, err
}

// SetupCatalogs is implemented by rulesets whose setup page draws a picker of
// what can be in the game (Cthulhu Wars) rather than a list of check boxes. What
// it returns is JSON for that page; what is chosen still reaches the game as
// ordinary setup options (see catalog.Deriver).
type SetupCatalogs interface {
	SetupCatalog(game *catalog.CompiledGame) (any, error)
}

// SetupCatalogOf is the catalog of a game's setup page; ok is false for a game
// that has none.
func SetupCatalogOf(game *catalog.CompiledGame) (out any, ok bool, err error) {
	rs, found := RulesetOf(game)
	if !found {
		return nil, false, nil
	}
	sc, found := rs.(SetupCatalogs)
	if !found {
		return nil, false, nil
	}
	out, err = sc.SetupCatalog(game)
	return out, true, err
}

// PlaneEncoder is implemented by rulesets with their own numeric encoding.
type PlaneEncoder interface {
	// PlaneLayout names the channels (viewer-relative) and the plane size.
	PlaneLayout(game *catalog.CompiledGame) (names []string, height, width int)
	// PlaneCells lists the board position at every plane cell, row-major.
	PlaneCells(game *catalog.CompiledGame) []string
	// EncodePlanes fills [channel][y][x] for viewer.
	EncodePlanes(game *catalog.CompiledGame, st *BoardState, viewer int) []float32
}

// ActionLister is implemented by rulesets with a fixed set of move notations.
type ActionLister interface {
	ActionNotations(game *catalog.CompiledGame) []string
}

// TextRenderer is implemented by rulesets that draw their own text board.
type TextRenderer interface {
	Text(game *catalog.CompiledGame, st *BoardState) string
}

// RulesetInfo is what a client needs to label a ruleset game's decisions.
type RulesetInfo struct {
	// Actions are the decision kinds that appear as buttons (step kind
	// "action"), in a sensible order.
	Actions []RulesetAction `json:"actions"`
	// NotationHelp explains the move notation, one line each.
	NotationHelp []string `json:"notation_help"`
	// WinRules says how the game is won and ends, one line each (shown in
	// the generated guide and the MCP rules resource).
	WinRules []string `json:"win_rules,omitempty"`
	// CountLabels says what a count step means after a given action ("how
	// many attack dice"); the empty key is the default.
	CountLabels map[string]string `json:"count_labels,omitempty"`
}

// RulesetAction labels one action id.
type RulesetAction struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Hint is a one-line tooltip.
	Hint string `json:"hint,omitempty"`
	// Source says where the action comes from, when that is worth a mark on
	// its button: "book" for an ability a spellbook gives (earned), and
	// "requirement" for an action that meets a spellbook requirement.
	Source string `json:"source,omitempty"`
	// Impulse is what the player is asked next, once they have chosen this
	// action ("Choose an area to place a gate."). Without one, the page says the
	// action's label and the kind of choice left.
	Impulse string `json:"impulse,omitempty"`
}

// Describer is implemented by rulesets that describe themselves to clients.
type Describer interface {
	Describe(game *catalog.CompiledGame) RulesetInfo
}

// RulesetOf returns game's Go ruleset, if it has one.
func RulesetOf(game *catalog.CompiledGame) (Ruleset, bool) {
	if game == nil || game.Rules == nil {
		return nil, false
	}
	rs, ok := game.Rules.(Ruleset)
	return rs, ok
}

// IsRuleset reports whether game's rules are a Go ruleset.
func IsRuleset(game *catalog.CompiledGame) bool {
	_, ok := RulesetOf(game)
	return ok
}

// NeedsStartRecord reports whether a new game's start position must be
// stored with the game (it carries a random seed that replays must reuse).
func NeedsStartRecord(game *catalog.CompiledGame) bool {
	if rs, ok := RulesetOf(game); ok {
		if sr, ok := rs.(SeededRuleset); ok {
			return sr.Seeded()
		}
		return false
	}
	// A declared game that deals its cards from a seed (ADR 0119, 0122).
	return deals(game)
}

// deals reports whether a declared game deals cards at the start.
func deals(game *catalog.CompiledGame) bool { return len(game.Deal) > 0 || game.Patience != nil }

// Guarded reports whether game's positions may hold what a viewer must not
// see, or a draw that cannot be taken back: a ruleset's, or a declared game
// that deals cards (ADR 0119, 0121). The session sends such a position through
// Public, records its start, and asks CanTakeBack before a move is taken back.
func Guarded(game *catalog.CompiledGame) bool {
	return IsRuleset(game) || deals(game)
}

// Start is InitialState for a new game, which says when a ruleset could not
// start it rather than giving an empty position: rules run from a module can
// fail where rules linked in cannot (a deadline under load, ADR 0147), and a
// game is then not made at all.
func Start(game *catalog.CompiledGame) (*BoardState, error) {
	if rs, ok := RulesetOf(game); ok {
		return rs.Start(game, randomSeed())
	}
	return InitialState(game), nil
}

// InitialStateSeeded is InitialState for a ruleset game with its chance
// seeded by seed; for declarative games the seed is ignored.
func InitialStateSeeded(game *catalog.CompiledGame, seed uint64) (*BoardState, error) {
	rs, ok := RulesetOf(game)
	if !ok {
		return declaredStart(game, seed), nil
	}
	return rs.Start(game, seed)
}

// HasSecrets reports whether game keeps anything from some of its players, so that what a seat
// may do cannot be shown to anybody but that seat: a list of legal moves can name a hand of cards.
func HasSecrets(game *catalog.CompiledGame) bool {
	rs, ok := RulesetOf(game)
	if !ok {
		return cardsSecret(game)
	}
	_, ok = rs.(HiddenInfo)
	return ok
}

// Public returns st as viewer may see it while the game is live. Games
// without secrets return st itself; viewer 0 is the public.
func Public(game *catalog.CompiledGame, st *BoardState, viewer int) *BoardState {
	if rs, ok := RulesetOf(game); ok {
		if h, ok := rs.(HiddenInfo); ok {
			return h.Redact(game, st, viewer)
		}
		return st
	}
	if game.Patience != nil {
		return withPatienceView(game, redactCards(game, st, viewer), viewer)
	}
	return withTints(game, redactCards(game, st, viewer))
}

// withTints gives a declared game's position the cells its end_of_turn
// effects tint, under ext.tints, worked out and never stored (ADR 0116).
func withTints(game *catalog.CompiledGame, st *BoardState) *BoardState {
	if st == nil || st.ext != nil {
		return st
	}
	tints := EndOfTurnTints(game, st)
	if tints == nil {
		return st
	}
	raw, err := json.Marshal(map[string]any{"tints": tints})
	if err != nil {
		return st
	}
	out := st.Clone()
	out.ext = json.RawMessage(raw)
	return out
}

// PublicMove hides what an unresolved move record would give away.
func PublicMove(game *catalog.CompiledGame, st *BoardState, mv Selection, notation string) (Selection, string) {
	if rs, ok := RulesetOf(game); ok {
		if h, ok := rs.(HiddenInfo); ok {
			return h.RedactMove(game, st, mv, notation)
		}
	}
	return mv, notation
}

// Determinize returns a copy of st with everything viewer cannot know
// sampled at random — what a search or a simulation must work on so it
// cannot peek at the dice or at the opponent's committed choice. Games
// without secrets return st itself.
func Determinize(game *catalog.CompiledGame, st *BoardState, viewer int, rng *rand.Rand) *BoardState {
	if rs, ok := RulesetOf(game); ok {
		if h, ok := rs.(HiddenInfo); ok {
			return h.Determinize(game, st, viewer, rng)
		}
		return st
	}
	return determinizeCards(game, st, viewer, rng)
}

// HeuristicValue values st for seat if the game's ruleset can (ok is false
// otherwise).
func HeuristicValue(game *catalog.CompiledGame, st *BoardState, seat int) (float64, bool) {
	if rs, ok := RulesetOf(game); ok {
		if h, ok := rs.(Heuristic); ok {
			return h.Heuristic(game, st, seat), true
		}
		return 0, false
	}
	if p := game.Patience; p != nil {
		// The share of cards home or off, from -1 to 1.
		return 2*float64(patienceOf(game, st).homeCount())/float64(p.Total) - 1, true
	}
	return 0, false
}

// DescribeRuleset returns the client-facing labels of a ruleset game.
func DescribeRuleset(game *catalog.CompiledGame) (RulesetInfo, bool) {
	if rs, ok := RulesetOf(game); ok {
		if d, ok := rs.(Describer); ok {
			return d.Describe(game), true
		}
	}
	return RulesetInfo{}, false
}

// errNoTPS is returned for ruleset games, which have no TPS.
func errNoTPS(game *catalog.CompiledGame) error {
	return fmt.Errorf("state: game %q has no TPS notation", game.Definition.ID)
}

// ListLabeler is implemented by a game whose tables differ too much for their names to fit in a list
// of games. It gives the title for the list, and the few things worth knowing before joining,
// each a short badge.
type ListLabeler interface {
	ListLabel(game *catalog.CompiledGame) (title string, tags []string)
}
