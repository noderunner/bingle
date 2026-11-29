// Package look is the web page's appearance file for a game: web.yaml, beside
// the game's definition (ADR 0124). The definition says what things are; this
// file says how the web page draws them. Only the web page reads it. Another
// client ignores it and draws the game its own way, and the server serves its
// bytes without reading them.
//
// The types here are the file's schema. A game's module loads its web.yaml
// with Load, which checks every key against them, and Check holds what the
// file names to the game's definition.
package look

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"unicode"
	"unicode/utf8"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
)

// FileName is the appearance file's name in a game's folder.
const FileName = "web.yaml"

// File is a game family's web.yaml. Each field mirrors the definition's field
// it replaces, keyed the same way, so moving a field from the definition into
// this file keeps its shape.
type File struct {
	// Seats is keyed by seat number ("1").
	Seats   map[string]Seat  `json:"seats,omitempty"`
	Pieces  map[string]Piece `json:"pieces,omitempty"`
	Board   *Board           `json:"board,omitempty"`
	Cards   *Cards           `json:"cards,omitempty"`
	Display *Display         `json:"display,omitempty"`
	// Preview is a sample position as a file written before ADR 0164 kept
	// it. A sample position is the definition's (it says what the game is,
	// not how it looks), the API sends it, and the page reads it from there;
	// look.js still takes this one where the definition has none, for a game
	// whose file has not moved it yet (the private overlay's), and
	// tests/look refuses it in the public games' files.
	Preview []dsl.SetupEntry `json:"preview,omitempty"`
	// Data is what the game's page script reads and nothing else does, in a
	// shape of the script's own: Cthulhu Wars' color for each area and where
	// its glyphs are printed. Nothing checks it but the script; variants
	// patch it like the rest.
	Data map[string]any `json:"data,omitempty"`
	// Script is the game's own page script, a path among the module's
	// Scripts (served under /static/games/{family}/): an ES module whose
	// exports the page asks for the parts it draws for this game alone.
	Script string `json:"script,omitempty"`
	// Style is the game's own stylesheet, a path among the module's Scripts
	// like Script: the rules for what its page script draws, which the page
	// links once it has asked for one of the family's games.
	Style string `json:"style,omitempty"`
	// Badges is the icon of each of the game's own badges (ADR 0130), keyed
	// by its id within the game (deep-call, not cthulhu-wars.deep-call). A
	// badge without one, and every platform badge, is drawn with the page's
	// own trophy. The family's alone: a variant has no badges of its own.
	Badges map[string]BadgeIcon `json:"badges,omitempty"`
	// Picture is the family's picture in the list of games, a PNG, JPEG,
	// WebP or SVG among the game's own files, for a game whose board makes
	// a poor one and that has no page script to draw its own (an install
	// pack's). The family's alone, as its badges are.
	Picture string `json:"picture,omitempty"`
	// Variants patches the file for one game of the family, by its id, as
	// a JSON merge patch (the definition's variants work the same way).
	Variants map[string]File `json:"variants,omitempty"`
}

// BadgeIcon is how a badge is drawn: Icon is a picture among the module's
// files, served at /api/game-defs/{family}/assets/{icon}.
type BadgeIcon struct {
	Icon string `json:"icon"`
}

// Seat is how a seat is drawn.
type Seat struct {
	// Blend is the two colors a seat that plays both is drawn in, as a
	// gradient on its swatch and label.
	Blend []string `json:"blend,omitempty"`
}

// Piece is how a piece type is drawn. A piece type's own color (Blooms'
// stones) is not here: the rules read it to say whose the piece is (ADR 0117),
// so it stays in the definition.
type Piece struct {
	// Shape names what the page draws: disc, square, flat, wall, cap, ring,
	// diamond, triangle, cross, hex, a chess piece (pawn, knight, bishop,
	// rook, queen, king), donut and chip, or a shape the game's page script
	// adds.
	Shape string `json:"shape,omitempty"`
	// Glyph is a short text mark the page prints on the piece, an emoji or a
	// letter or two: Hive's insects on their hex tiles.
	Glyph string `json:"glyph,omitempty"`
	// EdgePaint is what the piece's outline is drawn in, thicker than
	// another piece's: each insect's tile edged in its own color.
	EdgePaint string `json:"edge_paint,omitempty"`
	// Holds names the pieces this one holds: a stack of two, with one of them
	// on top of this one, is drawn as one piece inside the other, not as a
	// pile (a marble in its ring).
	Holds []string `json:"holds,omitempty"`
}

// Board is how the board is drawn.
type Board struct {
	// Style is squares, points, none, free or areas.
	Style string `json:"style,omitempty"`
	// Borders tints board edges: region name -> seat color.
	Borders map[string]string `json:"borders,omitempty"`
	// Art is a picture of the printed board, a path among the game's own
	// files, for the game's page script to draw it behind an areas board (the
	// shared page draws no areas board itself). A variant names its own.
	Art string `json:"art,omitempty"`
	// Canvas is the coordinate space of an areas board's outlines.
	Canvas *Canvas `json:"canvas,omitempty"`
	// Areas outlines each position of an areas board, in the canvas. It is a
	// list, as the definition's positions are, so a variant's list replaces
	// the family's whole: each map has areas of its own.
	Areas []Area `json:"areas,omitempty"`
	// Hidden names regions whose cells the board leaves out, as if they
	// were not there: where a game keeps what the seats' counters already
	// show (the marbles each player of Zèrtz has taken).
	Hidden []string `json:"hidden,omitempty"`
	// Supply names regions drawn in a card of their own, under the
	// players' card, and not on the board: a row each, with the pieces in
	// it counted. A row the move being made can start from is a button, and
	// pressing it is a click on its region's cell (Zèrtz's pool).
	Supply []SupplyRow `json:"supply,omitempty"`
	// Stacks says how a stack of pieces is drawn: as a pile (left out), or
	// "count", as its top piece with its height printed on it (Tumbleweed's
	// stacks, which are as high as the stacks that see them).
	Stacks string `json:"stacks,omitempty"`
	// Plain says a board of squares is a plain grid and not a chequered one:
	// every square in the board's light paint, ruled apart.
	Plain bool `json:"plain,omitempty"`
	// Marked names regions whose squares a plain board draws in its other
	// paint, the dark squares' of a chequered one: the squares a printed
	// board marks, such as where the pieces start.
	Marked []string `json:"marked,omitempty"`
}

// SupplyRow is one row of the supply card: a region, and the piece and
// color it holds, which the row shows and counts (and shows when the region
// is empty).
type SupplyRow struct {
	Region string `json:"region"`
	Piece  string `json:"piece"`
	Color  string `json:"color"`
}

// Canvas is the width and height of an areas board's coordinate space.
type Canvas struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Area is how one position of an areas board is drawn.
type Area struct {
	// ID is the position's.
	ID string `json:"id"`
	// Polygons outline the area: each is a list of [x, y] corners in the
	// canvas. More than one draws one area in several pieces (an ocean
	// that wraps round the edge of the map).
	Polygons [][][2]float64 `json:"polygons"`
	// Anchor is where the area's name and its tokens are centred; without
	// one, the centre of its largest polygon.
	Anchor *[2]float64 `json:"anchor,omitempty"`
}

// Cards is how a card game's cards and zones are drawn.
type Cards struct {
	Back  *CardBack            `json:"back,omitempty"`
	Zones map[string]Zone      `json:"zones,omitempty"`
	Suits map[string]SuitPaint `json:"suits,omitempty"`
}

// CardBack is how the backs of the cards look: their paint, and a word
// printed on them (Nyet!'s).
type CardBack struct {
	Paint string `json:"paint,omitempty"`
	// Color is the old key for Paint (see OldColors).
	Color string `json:"color,omitempty"`
	Text  string `json:"text,omitempty"`
}

// Zone is how a zone of cards is laid out: "fan" (a hand, overlapping, all
// faces), "row" (side by side), "stack" (its top card and a count), "splay"
// (a cascade, each card partly covering the last) or "grid". Without one the
// page draws a pile (the definition's pile: true) as a stack and anything
// else as a row.
type Zone struct {
	Layout string `json:"layout,omitempty"`
}

// layouts are the zone layouts the page draws.
// maxGlyph is the most characters a piece's glyph has: an emoji with its
// variation selector or a joined pair, or a few letters.
const maxGlyph = 4

// glyphForm reports whether a piece's glyph is empty or a short mark: a few
// characters, each one drawn (or one that joins or varies an emoji), and no
// space or control among them.
func glyphForm(g string) bool {
	if !utf8.ValidString(g) || utf8.RuneCountInString(g) > maxGlyph {
		return false
	}
	for _, r := range g {
		if (!unicode.IsGraphic(r) || unicode.IsSpace(r)) && r != '\u200d' {
			return false
		}
	}
	return true
}

// pictureFile is what board art may be.
var pictureFile = regexp.MustCompile(`(?i)\.(png|jpe?g|webp|svg)$`)

var layouts = map[string]bool{"fan": true, "row": true, "stack": true, "splay": true, "grid": true}

// SuitPaint is what a suit's pips and faces are drawn in. Whether a suit is
// red or black, where the rules ask (patience's build.suit: alternate), is
// its place in suit_order (ADR 0122), not this.
type SuitPaint struct {
	Paint string `json:"paint,omitempty"`
	// Color is the old key for Paint (see OldColors).
	Color string `json:"color,omitempty"`
}

// Display is how the facts a game's positions carry are drawn. Each key is a
// tint or badge the definition's display names, with its label and text.
type Display struct {
	Tints  map[string]Mark `json:"tints,omitempty"`
	Badges map[string]Mark `json:"badges,omitempty"`
	// NoHands hides the page's generic reserve ("hand") panels.
	NoHands *bool `json:"no_hands,omitempty"`
}

// Mark is how one tint or badge is drawn.
type Mark struct {
	// Paint is what it is drawn in: a CSS color value (ADR 0154).
	Paint string `json:"paint,omitempty"`
	// Color is the old key for Paint (see OldColors).
	Color string `json:"color,omitempty"`
	// Glyph is a short text mark.
	Glyph string `json:"glyph,omitempty"`
}

// paintForm is what a paint may be: a hex value, a CSS color function or a
// CSS color keyword. (A pack's look is held to a stricter form, since its
// paint reaches a player's browser from somebody else's file.)
var paintForm = regexp.MustCompile(`^(#[0-9a-fA-F]{3,8}|[a-zA-Z]{1,30}|(rgba?|hsla?|hwb|lab|lch|oklab|oklch)\([0-9a-zA-Z., %/+-]{1,60}\))$`)

// checkPaint holds one drawn thing's paint, and its old key, to their forms.
func checkPaint(what, paint, old string, colors map[string]bool) error {
	switch {
	case paint != "" && old != "":
		return fmt.Errorf("%s says both paint and color: paint is what it is drawn in", what)
	case paint != "" && !paintForm.MatchString(paint):
		return fmt.Errorf("%s: paint %q is not a value to draw with", what, paint)
	case old != "" && colors[old]:
		return fmt.Errorf("%s: color %q is a color of the game's, which nothing here reads: say paint, with a value to draw with", what, old)
	case old != "" && !paintForm.MatchString(old):
		return fmt.Errorf("%s: color %q is not a value to draw with", what, old)
	}
	return nil
}

// OldColors lists, for a file as Load returned it, every mark, suit and card
// back that puts its paint under the old key, color, the family's and its
// variants': "display.tints.fenced", "variants.g-big.cards.back".
//
// The old key is for files written before ADR 0154: a color is a name the
// rules give a set of pieces and a value to draw with is paint, but the
// private overlay's files, and install packs built before, still say color.
// So the page reads a color there as paint where there is no paint (look.js's
// paintOf), Check takes it only as a value to draw with, and tests/look
// refuses it in the public games' files and the fixtures'. The Color fields,
// paintOf and OldColors can go once the overlay's files say paint.
func OldColors(data []byte) ([]string, error) {
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	out := f.oldColors("")
	for _, id := range slices.Sorted(maps.Keys(f.Variants)) {
		out = append(out, f.Variants[id].oldColors("variants."+id+".")...)
	}
	return out, nil
}

func (f File) oldColors(prefix string) []string {
	var out []string
	if d := f.Display; d != nil {
		for _, kind := range []struct {
			name  string
			marks map[string]Mark
		}{{"tints", d.Tints}, {"badges", d.Badges}} {
			for _, key := range slices.Sorted(maps.Keys(kind.marks)) {
				if kind.marks[key].Color != "" {
					out = append(out, prefix+"display."+kind.name+"."+key)
				}
			}
		}
	}
	if c := f.Cards; c != nil {
		if c.Back != nil && c.Back.Color != "" {
			out = append(out, prefix+"cards.back")
		}
		for _, id := range slices.Sorted(maps.Keys(c.Suits)) {
			if c.Suits[id].Color != "" {
				out = append(out, prefix+"cards.suits."+id)
			}
		}
	}
	return out
}

// Load reads the web.yaml at the root of fsys and returns it as JSON, with
// every key checked against File. A family without one gets nil.
func Load(fsys fs.FS) ([]byte, error) { return LoadFile(fsys, FileName) }

// LoadFile is Load for a look file of another name, for a folder that holds
// several games (the classics keep theirs in web/<game>.yaml).
func LoadFile(fsys fs.FS, name string) ([]byte, error) {
	if _, err := fs.Stat(fsys, name); err != nil {
		return nil, nil
	}
	return dsl.LoadAs(fsys, name, reflect.TypeFor[File]())
}

// MustLoad is Load for a file embedded in the binary: an error is a build
// mistake, so it panics.
func MustLoad(fsys fs.FS) []byte { return MustLoadFile(fsys, FileName) }

// MustLoadFile is LoadFile for a file embedded in the binary.
func MustLoadFile(fsys fs.FS, name string) []byte {
	data, err := LoadFile(fsys, name)
	if err != nil {
		panic(err)
	}
	return data
}

// Check holds the file (as Load returned it) to the definitions of the
// family's games: every seat, piece, tint, badge, zone and suit it names must
// be the game's, every variant it patches one of the family, and the preview
// made of the game's pieces in colors that are played. games maps each of
// the family's games, by id, to the game compiled.
func Check(data []byte, family string, games map[string]*catalog.CompiledGame) error {
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("look: %s: %w", family, err)
	}
	base, ok := games[family]
	if !ok {
		return fmt.Errorf("look: %s: no definition for the family", family)
	}
	if err := f.check(base); err != nil {
		return fmt.Errorf("look: %s: %w", family, err)
	}
	for _, file := range []struct{ kind, path string }{{"script", f.Script}, {"style", f.Style}} {
		if file.path == "" {
			continue
		}
		if base.Scripts == nil {
			return fmt.Errorf("look: %s: %s %q, but the module brings no scripts", family, file.kind, file.path)
		}
		if _, err := fs.Stat(base.Scripts, file.path); err != nil {
			return fmt.Errorf("look: %s: %s %q: %w", family, file.kind, file.path, err)
		}
	}
	if err := f.checkBadges(base); err != nil {
		return fmt.Errorf("look: %s: %w", family, err)
	}
	if pic := f.Picture; pic != "" {
		if !fs.ValidPath(pic) || !pictureFile.MatchString(pic) {
			return fmt.Errorf("look: %s: picture %q has to be a PNG, JPEG, WebP or SVG among the game's files", family, pic)
		}
		if base.Assets == nil {
			return fmt.Errorf("look: %s: picture %q, but the game brings no files", family, pic)
		}
		if _, err := fs.Stat(base.Assets, pic); err != nil {
			return fmt.Errorf("look: %s: picture %q: %w", family, pic, err)
		}
	}
	for id, v := range f.Variants {
		def, ok := games[id]
		if !ok {
			return fmt.Errorf("look: %s: variant %q is not a game of the family", family, id)
		}
		if len(v.Badges) > 0 {
			return fmt.Errorf("look: %s: variant %q draws badges: a badge's icon is the family's", family, id)
		}
		if v.Picture != "" {
			return fmt.Errorf("look: %s: variant %q has a picture: the picture in the list of games is the family's", family, id)
		}
		if len(v.Variants) > 0 {
			return fmt.Errorf("look: %s: variant %q has variants of its own", family, id)
		}
		if err := v.check(def); err != nil {
			return fmt.Errorf("look: %s: variant %q: %w", family, id, err)
		}
	}
	// Each game drawn as a map of areas has an outline for every position,
	// in a canvas: the family's board with the game's variant over it.
	for id, cg := range games {
		b := f.Board
		if v, ok := f.Variants[id]; ok && v.Board != nil {
			b = mergeBoard(b, v.Board)
		}
		if err := b.complete(cg); err != nil {
			if id == family {
				return fmt.Errorf("look: %s: %w", family, err)
			}
			return fmt.Errorf("look: %s: variant %q: %w", family, id, err)
		}
	}
	return nil
}

// checkBadges holds the badges' icons to the game: each is one of its badges,
// and a picture among its files.
func (f File) checkBadges(cg *catalog.CompiledGame) error {
	declared := map[string]bool{}
	for _, b := range cg.Definition.Badges {
		declared[b.ID] = true
	}
	for id, b := range f.Badges {
		if !declared[id] {
			return fmt.Errorf("badges: %q is not one of the game's badges", id)
		}
		if b.Icon == "" {
			return fmt.Errorf("badges: %q has no icon", id)
		}
		if cg.Assets == nil {
			return fmt.Errorf("badges: %q: icon %q, but the module brings no files", id, b.Icon)
		}
		if _, err := fs.Stat(cg.Assets, b.Icon); err != nil {
			return fmt.Errorf("badges: %q: icon %q: %w", id, b.Icon, err)
		}
	}
	return nil
}

// mergeBoard is variant's board over base's, as a merge patch lays it.
func mergeBoard(base, variant *Board) *Board {
	if base == nil {
		return variant
	}
	out := *base
	if variant.Style != "" {
		out.Style = variant.Style
	}
	if variant.Art != "" {
		out.Art = variant.Art
	}
	if variant.Canvas != nil {
		out.Canvas = variant.Canvas
	}
	if variant.Areas != nil {
		out.Areas = variant.Areas
	}
	if variant.Hidden != nil {
		out.Hidden = variant.Hidden
	}
	if variant.Supply != nil {
		out.Supply = variant.Supply
	}
	if variant.Stacks != "" {
		out.Stacks = variant.Stacks
	}
	if variant.Plain {
		out.Plain = true
	}
	if variant.Marked != nil {
		out.Marked = variant.Marked
	}
	return &out
}

// complete says that a board drawn as areas outlines every position of the
// game in a canvas.
func (b *Board) complete(cg *catalog.CompiledGame) error {
	if b == nil || b.Style != "areas" {
		return nil
	}
	if b.Canvas == nil {
		return fmt.Errorf("a map of areas needs a canvas")
	}
	drawn := map[string]bool{}
	for _, a := range b.Areas {
		drawn[a.ID] = true
	}
	for _, id := range cg.Board.Positions() {
		if !drawn[string(id)] {
			return fmt.Errorf("area %q has no outline", id)
		}
	}
	return nil
}

// checkApart holds the regions drawn off the board, hidden or in the supply,
// to the game: each is a region of its board, named once, and a supply row's
// piece and color are the game's.
func (b *Board) checkApart(cg *catalog.CompiledGame, colors map[string]bool) error {
	def := cg.Definition
	isRegion := func(name string) bool {
		_, ok := cg.Board.Region(name)
		return ok || def.Board.Regions[name] != nil
	}
	apart := map[string]bool{}
	once := func(region string) error {
		if !isRegion(region) {
			return fmt.Errorf("%q is not a region of the board", region)
		}
		if apart[region] {
			return fmt.Errorf("region %q is drawn off the board twice", region)
		}
		apart[region] = true
		return nil
	}
	for _, region := range b.Hidden {
		if err := once(region); err != nil {
			return fmt.Errorf("hidden: %w", err)
		}
	}
	for _, row := range b.Supply {
		if err := once(row.Region); err != nil {
			return fmt.Errorf("supply: %w", err)
		}
		if _, ok := def.Pieces[row.Piece]; !ok {
			return fmt.Errorf("supply: region %q counts %q, which is not a piece of the game's", row.Region, row.Piece)
		}
		if !colors[row.Color] {
			return fmt.Errorf("supply: region %q counts %q, which is not a color of the game's", row.Region, row.Color)
		}
	}
	return nil
}

func (f File) check(cg *catalog.CompiledGame) error {
	def := cg.Definition
	seats := map[string]bool{}
	colors := map[string]bool{}
	for _, s := range def.Seats {
		seats[strconv.Itoa(s.Seat)] = true
		for _, c := range s.Plays() {
			colors[c] = true
		}
	}
	for _, c := range def.ExtraColors {
		colors[c] = true
	}
	for key, s := range f.Seats {
		if !seats[key] {
			return fmt.Errorf("seat %q is not one of the game's", key)
		}
		for _, c := range s.Blend {
			if !colors[c] {
				return fmt.Errorf("seat %s blends %q, which nobody plays", key, c)
			}
		}
	}
	for name, p := range f.Pieces {
		if _, ok := def.Pieces[name]; !ok {
			return fmt.Errorf("piece %q is not one of the game's", name)
		}
		if !glyphForm(p.Glyph) {
			return fmt.Errorf("piece %q: glyph %q is not a short text mark: at most %d characters, none of them a space or a control", name, p.Glyph, maxGlyph)
		}
		if p.EdgePaint != "" && !paintForm.MatchString(p.EdgePaint) {
			return fmt.Errorf("piece %q: edge paint %q is not a value to draw with", name, p.EdgePaint)
		}
		if p.Holds != nil && len(p.Holds) == 0 {
			return fmt.Errorf("piece %q holds an empty list: leave holds out", name)
		}
		for _, held := range p.Holds {
			if _, ok := def.Pieces[held]; !ok {
				return fmt.Errorf("piece %q holds %q, which the game lacks", name, held)
			}
			if held == name {
				return fmt.Errorf("piece %q holds itself", name)
			}
		}
	}
	if f.Board != nil {
		// A border may be any color: a seat's (Hex's edges) or none's
		// (Brandubh's corners).
		for region := range f.Board.Borders {
			if _, ok := cg.Board.Region(region); !ok && def.Board.Regions[region] == nil {
				return fmt.Errorf("border %q is not a region of the board", region)
			}
		}
		if err := f.Board.checkApart(cg, colors); err != nil {
			return err
		}
		for _, region := range f.Board.Marked {
			if _, ok := cg.Board.Region(region); !ok && def.Board.Regions[region] == nil {
				return fmt.Errorf("marked: %q is not a region of the board", region)
			}
		}
		if len(f.Board.Marked) > 0 && !f.Board.Plain {
			return fmt.Errorf("marked squares are a plain board's: a chequered one has both paints already")
		}
		if c := f.Board.Canvas; c != nil && (c.Width <= 0 || c.Height <= 0) {
			return fmt.Errorf("the canvas needs a positive width and height")
		}
		seen := map[string]bool{}
		for _, a := range f.Board.Areas {
			if !cg.Board.HasPosition(board.PositionID(a.ID)) {
				return fmt.Errorf("area %q is not a position of the board", a.ID)
			}
			if seen[a.ID] {
				return fmt.Errorf("area %q is outlined twice", a.ID)
			}
			seen[a.ID] = true
			if len(a.Polygons) == 0 {
				return fmt.Errorf("area %q has no polygon", a.ID)
			}
			for _, poly := range a.Polygons {
				if len(poly) < 3 {
					return fmt.Errorf("area %q has a polygon with fewer than three corners", a.ID)
				}
			}
		}
		if st := f.Board.Stacks; st != "" && st != "count" {
			return fmt.Errorf("board stacks %q: a stack is drawn as a pile (leave it out) or as its count", st)
		}
		if art := f.Board.Art; art != "" {
			if !fs.ValidPath(art) || !pictureFile.MatchString(art) {
				return fmt.Errorf("board art %q has to be a PNG, JPEG, WebP or SVG among the game's files", art)
			}
			if cg.Assets == nil {
				return fmt.Errorf("board art %q, but the game brings no files", art)
			}
			if _, err := fs.Stat(cg.Assets, art); err != nil {
				return fmt.Errorf("board art %q: %w", art, err)
			}
		}
	}
	if f.Display != nil {
		var tints, badges map[string]dsl.OverlayDef
		if def.Display != nil {
			tints, badges = def.Display.Tints, def.Display.Badges
		}
		for key, m := range f.Display.Tints {
			if _, ok := tints[key]; !ok {
				return fmt.Errorf("tint %q is not in the definition's display, with its label", key)
			}
			if err := checkPaint(fmt.Sprintf("tint %q", key), m.Paint, m.Color, colors); err != nil {
				return err
			}
		}
		for key, m := range f.Display.Badges {
			if _, ok := badges[key]; !ok {
				return fmt.Errorf("badge %q is not in the definition's display, with its label", key)
			}
			if err := checkPaint(fmt.Sprintf("badge %q", key), m.Paint, m.Color, colors); err != nil {
				return err
			}
		}
	}
	if f.Cards != nil {
		if def.Cards == nil {
			return fmt.Errorf("cards are drawn, but the game has none")
		}
		for id, z := range f.Cards.Zones {
			if !slices.ContainsFunc(def.Cards.Zones, func(z dsl.ZoneDef) bool { return z.ID == id }) {
				return fmt.Errorf("zone %q is not one of the game's", id)
			}
			if z.Layout != "" && !layouts[z.Layout] {
				return fmt.Errorf("zone %q has unknown layout %q", id, z.Layout)
			}
		}
		for id, suit := range f.Cards.Suits {
			if _, ok := def.Cards.Suits[id]; !ok {
				return fmt.Errorf("suit %q is not one of the game's", id)
			}
			if err := checkPaint(fmt.Sprintf("suit %q", id), suit.Paint, suit.Color, colors); err != nil {
				return err
			}
		}
		if b := f.Cards.Back; b != nil {
			if err := checkPaint("the cards' back", b.Paint, b.Color, colors); err != nil {
				return err
			}
		}
	}
	for i, e := range f.Preview {
		if _, ok := def.Pieces[e.Piece]; !ok {
			return fmt.Errorf("preview entry %d is of piece %q, which the game lacks", i, e.Piece)
		}
		if !colors[e.Color] {
			return fmt.Errorf("preview entry %d is %q, which nobody plays", i, e.Color)
		}
	}
	return nil
}
