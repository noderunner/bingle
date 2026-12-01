package session

import (
	"fmt"
	"sort"
	"strings"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/engine/state"
)

// GameInfo is a complete, client-facing description of a game definition:
// everything a UI needs to draw the board, label the pieces and offer the
// right actions without parsing position IDs or knowing game-specific
// rules, and everything an AI client needs to read the rules.
type GameInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Version is the game's semantic version; Prototype says its rules are not
	// final, and that this game is the version of them that Version names.
	Version   string `json:"version,omitempty"`
	Prototype bool   `json:"prototype,omitempty"`
	// Private marks a game built from the private overlay (ADR 0140).
	Private bool `json:"private,omitempty"`
	// Withdrawn marks a game that is no longer offered for a new game; games
	// of it already made play on.
	Withdrawn bool `json:"withdrawn,omitempty"`
	// Clients are the clients other than the web page that the game has
	// files for (ADR 0147), listed at /game-defs/{id}/clients/{client}.
	Clients []string `json:"clients,omitempty"`
	Rules   []string `json:"rules,omitempty"`
	// Endings word the game's own end reasons (ADR 0150): a reason, or
	// reason:detail, as the words that follow "won" or "a draw". The
	// platform's own reasons are not here: every client words those.
	Endings     map[string]string `json:"endings,omitempty"`
	Notation    string            `json:"notation"`
	NotationDoc []string          `json:"notation_help,omitempty"`
	Seats       []SeatDefDTO      `json:"seats"`
	// ExtraColors are the colors a piece may have that no seat plays (Fist's
	// neutral pawn), in the definition's order: a client that paints a color
	// by seat paints these after the seats' (ADR 0154).
	ExtraColors []string   `json:"extra_colors,omitempty"`
	Board       BoardDTO   `json:"board"`
	Pieces      []PieceDTO `json:"pieces"`
	Pools       []PoolDTO  `json:"pools,omitempty"`
	// Cards describes the suits, card types and zones of a card game.
	Cards *CardsDTO `json:"cards,omitempty"`
	// Counters are reserve pools that hold no pieces, only a number per
	// seat (captured stones).
	Counters []CounterDTO   `json:"counters,omitempty"`
	Actions  []ActionDTO    `json:"actions"`
	Reserves map[string]int `json:"reserves,omitempty"`
	Opening  *OpeningDTO    `json:"opening,omitempty"`
	WinRules []string       `json:"win_rules,omitempty"`
	// Goals are the regions of the board each seat must connect, as data, so
	// that a client can show each seat's goal in its own way (ADR 0124). Only
	// connect rules are given; win_rules has them all.
	Goals []GoalDTO `json:"goals,omitempty"`
	// Scores lists tallies worth showing live (e.g. Tak's flats on top).
	Scores []ScoreDTO `json:"scores,omitempty"`
	Family string     `json:"family"`
	// Engine is "ruleset" for games whose rules are written in Go: their
	// moves are a sequence of small decisions, and positions carry a
	// derived view (tints, badges, counters) under state.ext.view.
	Engine string `json:"engine,omitempty"`
	// View says the positions carry a derived view under state.ext.view, as
	// a ruleset's do, though the rules are declared: a game of patience
	// (ADR 0122).
	View bool `json:"view,omitempty"`
	// Seeded says the game is dealt from a seed (ADR 0136): send one as
	// "seed" when creating a game to play that deal again.
	Seeded bool `json:"seeded,omitempty"`
	// Display is the legend for the tints and badges of a ruleset's or an
	// install pack's view (ext.view), and of a declared game's end_of_turn tints.
	Display *DisplayDef `json:"display,omitempty"`
	// CountLabels says what a count selection means after an action.
	CountLabels map[string]string `json:"count_labels,omitempty"`
	// Params are the definition's tunable numbers (victory points needed).
	Params map[string]any `json:"params,omitempty"`
	// Guide lists the tabs of the rules window when the game ships its own
	// long-form guide; fetch the pages from /game-defs/{id}/guide.
	Guide []GuideTabInfo `json:"guide,omitempty"`
	// Options are the setup choices the game offers its creator (which cults
	// sit at the table, an expansion); send the chosen ones as "options" when
	// creating the game.
	Options []dsl.OptionDef `json:"options,omitempty"`
	// SetupCatalog says the setup page draws a picker from
	// GET /game-defs/{id}/setup-catalog.
	SetupCatalog bool `json:"setup_catalog,omitempty"`
	// DefaultClockMinutes is the time the setup suggests for a game clock, when
	// the game names one (ADR 0081).
	DefaultClockMinutes int `json:"default_clock_minutes,omitempty"`
	// Start is the starting position (what a new game looks like), for
	// previews.
	Start StartDTO `json:"start"`
	// Preview is a sample game in play (the squares as in Start.Cells) for
	// games that start with an empty board; absent when the start is picture
	// enough.
	Preview map[string][]PieceOnBoardDTO `json:"preview,omitempty"`
	// SampleView is a game in progress, in the shape of the state's ext.view, for a
	// game whose table is not a board (state.Sampler).
	SampleView any `json:"sample_view,omitempty"`
}

// StartDTO is a starting position: stacks per square (bottom first) and each
// color's reserve.
type StartDTO struct {
	Cells    map[string][]PieceOnBoardDTO `json:"cells"`
	Reserves map[string]map[string]int    `json:"reserves,omitempty"`
}

// PieceOnBoardDTO is one piece on a square.
type PieceOnBoardDTO struct {
	Piece string `json:"piece"`
	Color string `json:"color"`
}

// ScoreDTO describes a running tally: how many squares have a top piece with
// the given tag (or of the given piece type) owned by each seat.
type ScoreDTO struct {
	Label string `json:"label"`
	Tag   string `json:"tag,omitempty"`
	Piece string `json:"piece,omitempty"`
}

// SeatDefDTO describes a seat.
type SeatDefDTO struct {
	Seat  int    `json:"seat"`
	Color string `json:"color"`
	Label string `json:"label"`

	// Blend is set by nothing since the definition format dropped it (ADR
	// 0166): it leaves with the API's next major version (ADR 0134).

	// Blend is the two colors a seat is drawn in, when it has two.
	Blend []string `json:"blend,omitempty"`
	// Colors is every color the seat plays, when it plays several (ADR
	// 0117): a piece in any of them is the seat's.
	Colors []string `json:"colors,omitempty"`
}

// GoalDTO is one connect rule: regions of the board (in board.regions) that
// a group of the seat's pieces must join. A client skips a goal whose type it
// does not know.
type GoalDTO struct {
	// Seat is the seat the goal is for; omitted, it is every seat's.
	Seat int `json:"seat,omitempty"`
	// Type is "connect": a connected group of the seat's pieces touches both
	// regions of a pair in Regions, or at least Touch of the regions in Of.
	Type string `json:"type"`
	// Regions are the pairs of regions to connect, any one pair winning.
	Regions [][]string `json:"regions,omitempty"`
	// Of and Touch are the regions of a connect goal and how many of them a
	// group must touch, instead of Regions (Havannah's fork: 3 of the 6 sides).
	Of    []string `json:"of,omitempty"`
	Touch int      `json:"touch,omitempty"`
	// Tag and Piece, when set, say which pieces count: those with the tag,
	// or of that piece type (Tak's road pieces).
	Tag   string `json:"tag,omitempty"`
	Piece string `json:"piece,omitempty"`
}

// BoardDTO describes the board graph and how to draw it.
type BoardDTO struct {
	Kind      string              `json:"kind"` // "grid", "hex" or "explicit"
	Style     string              `json:"style"`
	Width     int                 `json:"width,omitempty"`
	Height    int                 `json:"height,omitempty"`
	Labels    string              `json:"labels,omitempty"` // "xy" or "algebraic" for grids
	Positions []PositionDTO       `json:"positions"`
	Edges     [][2]string         `json:"edges,omitempty"`
	Regions   map[string][]string `json:"regions,omitempty"`

	// Borders is set by nothing since the definition format dropped it (ADR
	// 0166): it leaves with the API's next major version (ADR 0134).

	// Borders maps region name -> seat color, for tinting board edges.
	Borders map[string]string `json:"borders,omitempty"`
	// Boards, for a game played on several boards side by side (Alice
	// chess), lists each board's positions, left to right; absent for one
	// board. The positions are still one board for the rules, laid out as
	// their coordinates say (board B's columns run on from board A's), and
	// a client draws each board as a board of its own.
	Boards []BoardPartDTO `json:"boards,omitempty"`
}

// BoardPartDTO is one of the boards a game is played on.
type BoardPartDTO struct {
	Positions []string `json:"positions"`
}

// PositionDTO is one board position with layout coordinates (y grows
// downwards), and the name and tags of a position that has them (an area
// of a map: its tags say ocean, land, glyph-dragon…).
type PositionDTO struct {
	ID   string   `json:"id"`
	X    float64  `json:"x"`
	Y    float64  `json:"y"`
	Name string   `json:"name,omitempty"`
	Tags []string `json:"tags,omitempty"`
}

// CounterDTO is a per-seat number kept in a reserve pool.
type CounterDTO struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Max is the count a win rule wants (Blooms' captures), 0 for none.
	Max int `json:"max,omitempty"`
}

// PieceDTO describes a piece type.
type PieceDTO struct {
	Type      string   `json:"type"`
	Label     string   `json:"label"`
	Code      string   `json:"code,omitempty"`
	Rules     string   `json:"rules,omitempty"`
	Shape     string   `json:"shape"`
	Color     string   `json:"color,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	Pool      string   `json:"pool"`
	Coverable bool     `json:"coverable"`
	CanStep   bool     `json:"can_step,omitempty"`
}

// PoolDTO describes a reserve pool: a hand of pieces that placed piece
// types are drawn from.
type PoolDTO struct {
	ID     string   `json:"id"`
	Label  string   `json:"label"`
	Pieces []string `json:"pieces"`
	Start  int      `json:"start"`
}

// ActionDTO describes an action a player can take.
type ActionDTO struct {
	ID         string   `json:"id"`
	Type       string   `json:"type"`
	Label      string   `json:"label"`
	Pieces     []string `json:"pieces,omitempty"`
	CarryLimit int      `json:"carry_limit,omitempty"`
	// Hint is a one-line tooltip (ruleset games). Source says where the
	// action comes from when its button should show it: "book" or
	// "requirement".
	Hint   string `json:"hint,omitempty"`
	Source string `json:"source,omitempty"`
	// Impulse is what the player is asked next, once they have chosen this action.
	Impulse string `json:"impulse,omitempty"`
}

// OpeningDTO describes the opening phase.
type OpeningDTO struct {
	Plies   int      `json:"plies"`
	Actions []string `json:"actions,omitempty"`
	Pieces  []string `json:"pieces,omitempty"`
	Owner   string   `json:"owner"`
}

// GameInfo describes the game definition registered under id.
func (m *Manager) GameInfo(id string) (GameInfo, error) {
	cg, ok := m.catalog.Get(id)
	if !ok {
		return GameInfo{}, fmt.Errorf("%w: %q", ErrGameDefNotFound, id)
	}
	info := buildGameInfo(cg)
	info.Withdrawn = m.catalog.Withdrawn(id)
	return info, nil
}

// SetupCatalog is what the setup page of a game with a picker draws it from.
func (m *Manager) SetupCatalog(id string) (any, error) {
	cg, ok := m.catalog.Get(id)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrGameDefNotFound, id)
	}
	out, ok, err := state.SetupCatalogOf(cg)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: %q has no setup catalog", ErrGameDefNotFound, id)
	}
	return out, nil
}

func buildGameInfo(cg *catalog.CompiledGame) GameInfo {
	def := cg.Definition
	notation := def.Notation
	if notation == "" {
		notation = "generic"
	}
	info := GameInfo{
		ID:          def.ID,
		Name:        def.Name,
		Description: def.Description,
		Version:     def.Version,
		Prototype:   def.Prototype,
		Private:     cg.Private,
		Clients:     clientNames(cg),
		Rules:       def.Rules,
		Endings:     def.Endings,
		Notation:    notation,
		NotationDoc: notationHelp(cg),
		Reserves:    def.Reserves,
		ExtraColors: def.ExtraColors,
	}
	if rs, found := state.RulesetOf(cg); found {
		_, info.SetupCatalog = rs.(state.SetupCatalogs)
	}

	for _, s := range def.Seats {
		label := s.Label
		if label == "" {
			label = strings.ToUpper(s.Color[:1]) + s.Color[1:]
		}
		info.Seats = append(info.Seats, SeatDefDTO{Seat: s.Seat, Color: s.Color, Label: label, Colors: s.Colors})
	}

	// Board.
	b := cg.Board
	style := def.Board.Style
	if style == "" {
		style = "squares"
	}
	bd := BoardDTO{Kind: b.Kind(), Style: style, Width: b.Width(), Height: b.Height()}
	if def.Board.Generator != nil {
		bd.Labels = def.Board.Generator.Labels
		if bd.Labels == "" {
			bd.Labels = "xy"
		}
	}
	explicitXY := map[string][2]float64{}
	named := map[string]dsl.Position{}
	for _, p := range def.Board.Positions {
		if p.X != nil && p.Y != nil {
			explicitXY[p.ID] = [2]float64{*p.X, *p.Y}
		}
		named[p.ID] = p
	}
	n := b.Len()
	for i, id := range b.Positions() {
		pd := PositionDTO{ID: string(id), Name: named[string(id)].Name, Tags: named[string(id)].Tags}
		c, hasCoord := b.Coord(id)
		xy, hasXY := explicitXY[string(id)]
		switch {
		case hasCoord && b.IsHex():
			// Pointy-top hexagons: each row is shifted half a cell right,
			// and rows are 3/4 of a cell height apart (in units where a
			// cell is one wide).
			pd.X, pd.Y = float64(c.X)+float64(c.Y)/2, float64(c.Y)*0.8660254
		case hasCoord:
			pd.X, pd.Y = float64(c.X), float64(c.Y)
		case hasXY:
			pd.X, pd.Y = xy[0], xy[1]
		default:
			// No layout given: spread positions over a square-ish block so
			// the board is at least visible.
			cols := ceilSqrt(n)
			pd.X, pd.Y = float64(i%cols), float64(i/cols)
		}
		bd.Positions = append(bd.Positions, pd)
	}
	for _, ids := range b.Boards() {
		part := BoardPartDTO{Positions: make([]string, len(ids))}
		for i, id := range ids {
			part.Positions[i] = string(id)
		}
		bd.Boards = append(bd.Boards, part)
	}
	if !b.IsGrid() && !b.IsHex() {
		seen := map[[2]string]bool{}
		for _, id := range b.Positions() {
			for _, nb := range b.Neighbors(id) {
				a, c := string(id), string(nb)
				if a > c {
					a, c = c, a
				}
				if !seen[[2]string{a, c}] {
					seen[[2]string{a, c}] = true
					bd.Edges = append(bd.Edges, [2]string{a, c})
				}
			}
		}
	}
	if names := b.RegionNames(); len(names) > 0 {
		bd.Regions = map[string][]string{}
		for _, name := range names {
			ids, _ := b.Region(name)
			out := make([]string, len(ids))
			for i, id := range ids {
				out[i] = string(id)
			}
			bd.Regions[name] = out
		}
	}
	info.Board = bd
	if def.Guide != nil {
		for _, t := range def.Guide.Tabs {
			info.Guide = append(info.Guide, GuideTabInfo{ID: t.ID, Title: t.Title})
		}
	}

	// Pieces and pools.
	poolPieces := map[string][]string{}
	for _, name := range cg.PieceTypes {
		pd := def.Pieces[name]
		rp := cg.Pieces[name]
		label := pd.Label
		if label == "" {
			label = name
		}
		shape := pd.Shape
		if shape == "" {
			shape = "disc"
		}
		info.Pieces = append(info.Pieces, PieceDTO{
			Type:      name,
			Label:     label,
			Code:      pd.Code,
			Rules:     pd.Rules,
			Shape:     shape,
			Color:     pd.Color,
			Tags:      pd.Tags,
			Pool:      rp.Pool,
			Coverable: rp.Coverable || def.Engine == "ruleset",
			CanStep:   rp.Primitive != nil,
		})
		poolPieces[rp.Pool] = append(poolPieces[rp.Pool], name)
	}
	var poolIDs []string
	for id := range poolPieces {
		if _, hasReserve := def.Reserves[id]; hasReserve {
			poolIDs = append(poolIDs, id)
		}
	}
	sort.Strings(poolIDs)
	// Reserve pools no piece draws from are plain counters (Pente's captured
	// stones): shown next to each seat, never as a hand.
	var counterIDs []string
	for id := range def.Reserves {
		if _, used := poolPieces[id]; !used {
			counterIDs = append(counterIDs, id)
		}
	}
	sort.Strings(counterIDs)
	// A pool a win rule counts towards shows its target.
	target := map[string]int{}
	for _, r := range def.WinCondition.Rules {
		if r.Type == "pool" && (target[r.Pool] == 0 || r.AtLeast < target[r.Pool]) {
			target[r.Pool] = r.AtLeast
		}
	}
	for _, id := range counterIDs {
		label := strings.ToUpper(id[:1]) + id[1:]
		info.Counters = append(info.Counters, CounterDTO{ID: id, Label: label, Max: target[id]})
	}
	for _, id := range poolIDs {
		label := id
		if p, ok := def.Pieces[id]; ok && p.Label != "" {
			label = p.Label
		} else if len(poolPieces[id]) == 1 {
			if p := def.Pieces[poolPieces[id][0]]; p.Label != "" {
				label = p.Label
			}
		} else if len(label) > 0 {
			label = strings.ToUpper(label[:1]) + label[1:] + "s"
		}
		info.Pools = append(info.Pools, PoolDTO{ID: id, Label: label, Pieces: poolPieces[id], Start: def.Reserves[id]})
	}

	// Actions.
	for _, a := range cg.Actions {
		info.Actions = append(info.Actions, ActionDTO{
			ID: a.ID, Type: a.Type, Label: a.Label, Pieces: a.Pieces, CarryLimit: a.CarryLimit,
		})
	}
	info.SampleView = state.SampleOf(cg)
	if len(cg.EndOfTurn) > 0 {
		// A declared game's end_of_turn tints are drawn from its legend.
		info.Display = displayOf(def.Display)
	}
	if cg.Patience != nil {
		info.View = true
		info.Seeded = state.DealtBySeed(cg)
		info.Actions = append(info.Actions, ActionDTO{ID: "finish", Type: "patience", Label: "Finish", Hint: "Everything can go home from where it lies: send it"})
	}
	if ri, ok := state.DescribeRuleset(cg); ok {
		info.Engine = "ruleset"
		info.Display = displayOf(def.Display)
		info.CountLabels = ri.CountLabels
		info.Params = def.Params
		info.NotationDoc = ri.NotationHelp
		for _, a := range ri.Actions {
			info.Actions = append(info.Actions, ActionDTO{ID: a.ID, Type: "ruleset", Label: a.Label, Hint: a.Hint, Source: a.Source, Impulse: a.Impulse})
		}
	} else if _, ok := state.RulesetOf(cg); ok {
		// An install pack's rules describe nothing (ADR 0147), but they
		// publish a view as a ruleset does, and its tints and badges are
		// worded in the definition's display.
		info.Display = displayOf(def.Display)
	}

	if op := def.TurnOrder.Opening; op != nil {
		owner := op.Owner
		if owner == "" {
			owner = "mover"
		}
		info.Opening = &OpeningDTO{Plies: op.Plies, Actions: op.Actions, Pieces: op.Pieces, Owner: owner}
	}

	info.Cards = cardsDTO(cg)
	info.WinRules = describeWinRules(cg)
	info.Goals = goals(cg)
	info.Family = familyOf(def.Family, def.ID)
	info.Options = def.Options
	info.DefaultClockMinutes = def.DefaultClockMinutes

	start := state.InitialState(cg)
	info.Start = StartDTO{Cells: map[string][]PieceOnBoardDTO{}, Reserves: start.Reserves()}
	for _, id := range start.Occupied() {
		for _, o := range start.Stack(id) {
			info.Start.Cells[string(id)] = append(info.Start.Cells[string(id)], PieceOnBoardDTO{Piece: o.Piece, Color: o.Color})
		}
	}
	for _, e := range def.Preview {
		if !cg.Board.HasPosition(board.PositionID(e.Position)) {
			continue // a smaller variant of the game that lacks the square
		}
		if info.Preview == nil {
			info.Preview = map[string][]PieceOnBoardDTO{}
		}
		info.Preview[e.Position] = append(info.Preview[e.Position], PieceOnBoardDTO{Piece: e.Piece, Color: e.Color})
	}
	for _, r := range def.WinCondition.Rules {
		// A count of pieces on top; a pool is shown by its counter.
		if r.Type == "end" && r.Decide != nil && r.Decide.Type == "most" && r.Decide.Pool == "" {
			label := r.Decide.Tag
			if label == "" {
				label = r.Decide.Piece
			}
			if label != "" {
				label = strings.ToUpper(label[:1]) + label[1:] + "s on top"
			}
			info.Scores = append(info.Scores, ScoreDTO{Label: label, Tag: r.Decide.Tag, Piece: r.Decide.Piece})
		}
	}
	return info
}

// goals are the connect rules of a game won by declared rules, the ones that
// win (a rule that loses is no goal).
func goals(cg *catalog.CompiledGame) []GoalDTO {
	wc := cg.Definition.WinCondition
	if wc.Type != "rules" {
		return nil
	}
	var out []GoalDTO
	for _, r := range wc.Rules {
		if r.Type != "connect" || r.Result == "lose" {
			continue
		}
		out = append(out, GoalDTO{
			Seat: r.Seat, Type: r.Type, Regions: r.Regions, Of: r.Of, Touch: r.Touch, Tag: r.Tag, Piece: r.Piece,
		})
	}
	return out
}

func describeWinRules(cg *catalog.CompiledGame) []string {
	wc := cg.Definition.WinCondition
	switch wc.Type {
	case "none":
		return []string{"This game has no win condition; play is free-form."}
	case "callback":
		return []string{"The game's custom rules decide the winner."}
	case "patience":
		return []string{"You win when every card is home. A game with no move left ends without a win, and Give up ends one at any time."}
	case "ruleset":
		if ri, ok := state.DescribeRuleset(cg); ok && len(ri.WinRules) > 0 {
			return ri.WinRules
		}
		return []string{"The game's own rules decide the winner (see its rules)."}
	}
	var out []string
	for _, r := range wc.Rules {
		who := "Win"
		if r.Result == "lose" {
			who = "Lose"
		}
		what := "pieces"
		if r.Tag != "" {
			what = "'" + r.Tag + "' pieces"
		} else if r.Piece != "" {
			what = "'" + r.Piece + "' pieces"
		}
		switch r.Type {
		case "connect":
			if len(r.Of) > 0 {
				out = append(out, fmt.Sprintf("%s by building one connected group of your %s that touches at least %d of: %s.", who, what, r.Touch, strings.Join(r.Of, ", ")))
				break
			}
			var pairs []string
			for _, p := range r.Regions {
				pairs = append(pairs, p[0]+" to "+p[1])
			}
			out = append(out, fmt.Sprintf("%s by connecting %s with a chain of your %s (orthogonally/adjacent). If both players connect on the same move, the mover wins.", who, strings.Join(pairs, " or "), what))
		case "line":
			if r.Result == "lose" {
				out = append(out, fmt.Sprintf("Lose by making a line of %d or more of your pieces (unless the same move wins another way).", r.Length))
			} else {
				out = append(out, fmt.Sprintf("Win by getting %d of your pieces in a row.", r.Length))
			}
		case "ring":
			out = append(out, fmt.Sprintf("%s by enclosing at least one square with a closed loop of your %s.", who, what))
		case "reach":
			out = append(out, fmt.Sprintf("%s by getting one of your %s onto the %s.", who, what, r.Region))
		case "end":
			var when []string
			for _, w := range r.When {
				switch w {
				case "board-full":
					when = append(when, "the board is full")
				case "reserve-empty":
					when = append(when, "a player has no pieces left in hand")
				case "no-legal-moves":
					when = append(when, "the player to move has no legal move")
				case "ply-limit":
					when = append(when, fmt.Sprintf("%d plies have been played", r.Plies))
				case "passes":
					when = append(when, fmt.Sprintf("%d passes happen in a row", r.Count))
				}
			}
			outcome := ""
			if r.Decide != nil {
				switch r.Decide.Type {
				case "draw":
					outcome = "the game is a draw"
				case "mover-wins":
					outcome = "the player who just moved wins"
				case "mover-loses":
					outcome = "the player who just moved loses"
				case "score":
					outcome = "the higher score wins (stones plus surrounded territory, with komi)"
				case "most":
					f := r.Decide.Tag
					if f == "" {
						f = r.Decide.Piece
					}
					if f == "" {
						f = "pieces"
					} else {
						f = "'" + f + "' pieces"
					}
					outcome = "the player with the most " + f + " on top wins (a tie is a draw)"
				}
			}
			out = append(out, fmt.Sprintf("The game ends when %s; %s.", strings.Join(when, " or "), outcome))
		}
	}
	return out
}

func notationHelp(cg *catalog.CompiledGame) []string {
	if ri, ok := state.DescribeRuleset(cg); ok {
		return ri.NotationHelp
	}
	if cg.Definition.Notation == "ptn" {
		return []string{
			"Moves use Portable Tak Notation (PTN). Squares are file letter + rank number, a1 = bottom-left.",
			"Placement: 'a1' places a flat stone; prefix 'S' for a standing stone (wall) or 'C' for a capstone: 'Sc3', 'Cd4'.",
			"Stack move: [count]<square><direction>[drops], direction is + (up/north), - (down/south), < (west), > (east). Count defaults to 1; drops is one digit per square entered, bottom pieces first, and may be omitted when everything is dropped on the first square. Example: '3c3>111' picks up 3 from c3 and drops 1 on each of d3, e3, f3; 'c3+' moves the top stone one square up; '2d2<' moves 2 stones one square west.",
		}
	}
	var out []string
	has := map[string]bool{}
	multiPiece := false
	for _, a := range cg.Actions {
		has[a.Type] = true
		if a.Type == catalog.ActionPlace && len(a.Pieces) > 1 {
			multiPiece = true
		}
	}
	if has[catalog.ActionStep] {
		out = append(out, "Move a piece: '<from>-<to>'.")
	}
	if has[catalog.ActionSlide] {
		thenAim := false
		for _, a := range cg.Actions {
			if a.Type == catalog.ActionSlide && a.Then != nil {
				thenAim = true
			}
		}
		if thenAim {
			out = append(out, "Slide a piece and shoot: '<from>-<to>/<target>' (the target is where the shot lands after the slide).")
		} else {
			out = append(out, "Slide a piece: '<from>-<to>'.")
		}
	}
	if has[catalog.ActionLeap] {
		out = append(out, "Clone or jump a piece: '<from>-<to>'.")
	}
	if has[catalog.ActionJump] {
		out = append(out, "Jump (and keep jumping): '<from>x<landing>[x<landing>...]'.")
	}
	if has[catalog.ActionPlace] {
		if multiPiece {
			out = append(out, "Place a piece: '<piece>@<square>'.")
		} else {
			out = append(out, "Place a piece: just name the square.")
		}
	}
	if has[catalog.ActionMoveStack] {
		out = append(out, "Move a stack: '<from>/<count>><square>:<drops>[><square>:<drops>...]'.")
	}
	if has[catalog.ActionPass] {
		out = append(out, "Pass: 'pass'.")
	}
	if has[catalog.ActionSwap] {
		out = append(out, "Swap sides (pie rule): 'swap'.")
	}
	// A concrete example from the opening position.
	if start := state.InitialState(cg); true {
		if moves := state.LegalSelections(cg, start, state.StartSeat(cg, start)); len(moves) > 0 {
			out = append(out, "Example of a legal first move: '"+state.FormatMove(cg, moves[0])+"'.")
		}
	}
	return out
}

func ceilSqrt(n int) int {
	r := 1
	for r*r < n {
		r++
	}
	return r
}

// CardsDTO is what a client needs to draw the cards of a game: the suits and
// every card type (the position names cards by id only), what a back looks
// like and the zones.
type CardsDTO struct {
	Suits     map[string]SuitDef `json:"suits"`
	SuitOrder []string           `json:"suit_order"`
	Types     []CardTypeDTO      `json:"types"`
	Back      CardBackDef        `json:"back"`
	Zones     []dsl.ZoneDef      `json:"zones"`
	// Standard says the deck can wear a themed set of cards (see card_set on
	// creating a game).
	Standard bool `json:"standard,omitempty"`
}

// CardTypeDTO is one kind of card.
type CardTypeDTO struct {
	ID      string   `json:"id"`
	Suit    string   `json:"suit,omitempty"`
	Rank    string   `json:"rank,omitempty"`
	Label   string   `json:"label"`
	Value   int      `json:"value"`
	Text    string   `json:"text,omitempty"`
	Symbols []string `json:"symbols,omitempty"`
	Tags    []string `json:"tags,omitempty"`
}

func cardsDTO(cg *catalog.CompiledGame) *CardsDTO {
	cc := cg.Cards
	if cc == nil {
		return nil
	}
	out := &CardsDTO{Suits: map[string]SuitDef{}, SuitOrder: cc.Suits, Zones: cc.Def.Zones, Standard: cc.Standard()}
	for id, s := range cc.Def.Suits {
		out.Suits[id] = SuitDef{Label: s.Label, Symbol: s.Symbol, Text: s.Text}
	}
	ids := make([]string, 0, len(cc.Types))
	for id := range cc.Types {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		t := cc.Types[id]
		out.Types = append(out.Types, CardTypeDTO{ID: t.ID, Suit: t.Suit, Rank: t.Rank, Label: t.Label, Value: t.Value, Text: t.Text, Symbols: t.Symbols, Tags: t.Tags})
	}
	return out
}

// The API's own copies of the definition's legend and card types: the
// definition format no longer holds how a game looks (ADR 0166), while the
// API goes on sending what it sent, these fields unset, until its next major
// version (ADR 0134).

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

	// NoHands is set by nothing since the definition format dropped it (ADR
	// 0166): a look's no_hands says it (web.yaml). It leaves with the API's
	// next major version (ADR 0134).

	// NoHands hides the generic reserve ("hand") panels: the ruleset's own
	// view shows what a seat holds.
	NoHands bool `json:"no_hands,omitempty"`
}

// OverlayDef is one entry of a DisplayDef legend. What a client paints it in
// is the client's (ADR 0154: the web page's web.yaml).
type OverlayDef struct {
	Label string `json:"label"`
	// Color is filled by nothing (TestNoDefinitionCarriesItsLook holds every
	// definition to that): what a client paints a tint or badge in is the
	// client's (ADR 0154: the web page's web.yaml says paint). It leaves with
	// the API's next major version (ADR 0134).
	Color string `json:"color,omitempty"`

	// Glyph is set by nothing since the definition format dropped it (ADR
	// 0166): it leaves with the API's next major version (ADR 0134).

	// Glyph is a short text mark (badges).
	Glyph string `json:"glyph,omitempty"`
	// Text explains the effect.
	Text string `json:"text,omitempty"`
}

// SuitDef is one suit: how it is named and its pip. What a client paints it
// in is the client's (ADR 0154: the web page's web.yaml), and whether it is
// red or black, where the rules ask, is its place in suit_order (ADR 0122).
type SuitDef struct {
	Label string `json:"label,omitempty"`
	// Color is filled by nothing (TestNoDefinitionCarriesItsLook holds every
	// definition to that): what a client paints a suit in is the client's
	// (ADR 0154: the web page's web.yaml says paint). It leaves with the API's
	// next major version (ADR 0134).
	Color string `json:"color,omitempty"`
	// Symbol is the text drawn as the suit's pip (a glyph or a short word).
	Symbol string `json:"symbol,omitempty"`
	// Text is a longer description (shown in the rules and on hover).
	Text string `json:"text,omitempty"`
}

// CardBackDef is the back of a card. What a client paints it in is the
// client's (ADR 0154: the web page's web.yaml).
type CardBackDef struct {
	// Color is filled by nothing (TestNoDefinitionCarriesItsLook holds every
	// definition to that): what a client paints the back in is the client's
	// (ADR 0154: the web page's web.yaml says paint). It leaves with the API's
	// next major version (ADR 0134).
	Color string `json:"color,omitempty"`

	// Text is set by nothing since the definition format dropped it (ADR
	// 0166): it leaves with the API's next major version (ADR 0134).

	Text string `json:"text,omitempty"`
}

// displayOf is the API's copy of a definition's legend, or nil.
func displayOf(d *dsl.DisplayDef) *DisplayDef {
	if d == nil {
		return nil
	}
	out := &DisplayDef{Terms: d.Terms}
	marks := func(in map[string]dsl.OverlayDef) map[string]OverlayDef {
		if in == nil {
			return nil
		}
		m := make(map[string]OverlayDef, len(in))
		for k, o := range in {
			m[k] = OverlayDef{Label: o.Label, Text: o.Text}
		}
		return m
	}
	out.Tints, out.Badges = marks(d.Tints), marks(d.Badges)
	return out
}
