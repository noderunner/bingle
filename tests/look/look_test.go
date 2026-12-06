// Package look_test holds every shipped game's web.yaml (ADR 0124) to its
// definitions, and checks look.Check itself on small files.
package look_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/internal/web/look"
	"github.com/noderunner/bingle/tests/testdata"
)

// families registers every shipped module and returns, for each family whose
// module brings a look, the look and its games' definitions.
type family struct {
	web   []byte
	games map[string]*catalog.CompiledGame
}

func families(t *testing.T) map[string]family {
	t.Helper()
	out := map[string]family{}
	for _, m := range app.BuiltinModules() {
		if m.Web == nil {
			continue
		}
		// The module's games alone: its own and its variants.
		cat := catalog.NewCatalog()
		if err := cat.RegisterModule(m); err != nil {
			t.Fatalf("RegisterModule(%s): %v", m.ID, err)
		}
		f := family{m.Web, map[string]*catalog.CompiledGame{}}
		for _, cg := range cat.List() {
			f.games[cg.Definition.ID] = cg
		}
		out[m.ID] = f
	}
	return out
}

// Every shipped look names only its own games' seats, pieces, tints, badges,
// zones, suits and variants, and previews only pieces in played colors.
func TestEveryLookFitsItsGame(t *testing.T) {
	fams := families(t)
	for _, id := range []string{"solitaire", "bowling-solitaire", "blooms", "tak-5x5", "fendo", "fist", "chess", "meridians", "courtfall-1.0.0", "mycelium-1.0.0",
		"gomoku", "hex-11", "draughts", "breakthrough", "othello", "go-9x9", "yavalath", "havannah-8", "amazons", "ataxx", "pente", "brandubh"} {
		if _, ok := fams[id]; !ok {
			t.Errorf("%s brings no look", id)
		}
	}
	for id, f := range fams {
		if len(f.games) == 0 {
			t.Errorf("%s: no game of the family", id)
		}
		if err := look.Check(f.web, id, f.games); err != nil {
			t.Error(err)
		}
		if f.games[id] != nil && f.games[id].Private {
			continue
		}
		var raw struct {
			Preview json.RawMessage `json:"preview"`
		}
		if err := json.Unmarshal(f.web, &raw); err != nil || len(raw.Preview) > 0 {
			t.Errorf("%s: the look has a preview, which is the definition's own (ADR 0164): %v", id, err)
		}
	}
}

// Check catches what a look gets wrong.
func TestCheckCatchesAMistake(t *testing.T) {
	cat := catalog.NewCatalog()
	src := `{"id":"g","name":"G","board":{"generator":{"type":"grid","width":3,"height":3,"adjacency":"orthogonal4"}},
		"seats":[{"seat":1,"color":"red"},{"seat":2,"color":"blue"}],"pieces":{"stone":{"movement":{}},"hoop":{"movement":{}}},
		"turn_order":{"type":"round-robin","seats":[1,2]},"actions":[{"id":"place","type":"place","pieces":["stone"]}],
		"win_condition":{"type":"none"},"display":{"tints":{"hot":{"label":"Hot"}}},
		"variants":[{"id":"g-big","patch":{"board":{"generator":{"width":5,"height":5}}}}]}`
	files := fstest.MapFS{"art/board.webp": {Data: []byte("RIFF")}, "art/big.svg": {Data: []byte("<svg/>")}, "notes.txt": {Data: []byte("x")}}
	if err := cat.RegisterModule(catalog.Module{ID: "g", Definition: []byte(src), Assets: files}); err != nil {
		t.Fatal(err)
	}
	games := map[string]*catalog.CompiledGame{}
	for _, id := range []string{"g", "g-big"} {
		cg, ok := cat.Get(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		games[id] = cg
	}
	for file, want := range map[string]string{
		`{"seats":{"1":{"blend":["red","blue"]}},"pieces":{"stone":{"shape":"ring"}},"display":{"tints":{"hot":{"paint":"#f00"}}},"variants":{"g-big":{"board":{"style":"points"}}}}`: "",
		`{"pieces":{"hoop":{"shape":"ring","holds":["stone"]}}}`: "",
		// A piece may print a short glyph and edge its outline in a paint.
		`{"pieces":{"stone":{"shape":"hex","glyph":"🐝","edge_paint":"#e0a800"}}}`: "",
		`{"pieces":{"stone":{"glyph":"🕷️"}}}`:                                     "",
		`{"pieces":{"stone":{"glyph":"ab cd"}}}`:                                  "not a short text mark",
		`{"pieces":{"stone":{"glyph":"abcde"}}}`:                                  "not a short text mark",
		`{"pieces":{"stone":{"glyph":"a\nb"}}}`:                                   "not a short text mark",
		`{"pieces":{"stone":{"edge_paint":"url(x)"}}}`:                            "edge paint",
		`{"variants":{"g-big":{"pieces":{"stone":{"edge_paint":"red;x"}}}}}`:      `variant "g-big": piece "stone": edge paint`,
		// A mark's paint is a value to draw with (ADR 0154).
		`{"display":{"tints":{"hot":{"paint":"rgb(255 0 0 / 50%)"}}}}`:         "",
		`{"display":{"tints":{"hot":{"paint":"url(https://example.com/x)"}}}}`: "not a value to draw with",
		`{"display":{"tints":{"hot":{"paint":"red; background: blue"}}}}`:      "not a value to draw with",
		// The old key for it, color, is no key: a color is a name.
		`{"display":{"tints":{"hot":{"color":"#f00"}}}}`:                        `unknown field "color"`,
		`{"variants":{"g-big":{"display":{"tints":{"hot":{"color":"#f00"}}}}}}`: `unknown field "color"`,
		`{"display":{"badges":{"hot":{"color":"red"}}}}`:                        `unknown field "color"`,
		`{"board":{"borders":{"top":"red"}}}`:                                   "",
		// A stack drawn as its count, or as a pile.
		`{"board":{"stacks":"count"}}`:         "",
		`{"board":{"stacks":"tower"}}`:         "board stacks",
		`{"board":{"borders":{"moat":"red"}}}`: `border "moat"`,
		// A plain grid, and the squares it marks in its other paint.
		`{"board":{"plain":true}}`:                                            "",
		`{"board":{"plain":true,"marked":["top"]}}`:                           "",
		`{"variants":{"g-big":{"board":{"plain":true,"marked":["bottom"]}}}}`: "",
		`{"board":{"plain":true,"marked":["moat"]}}`:                          `marked: "moat" is not a region`,
		`{"board":{"marked":["top"]}}`:                                        "marked squares are a plain board's",
		// Regions drawn off the board: left out, or counted in the supply card.
		`{"board":{"hidden":["top"],"supply":[{"region":"bottom","piece":"stone","color":"red"}]}}`:    "",
		`{"variants":{"g-big":{"board":{"supply":[{"region":"top","piece":"hoop","color":"blue"}]}}}}`: "",
		`{"board":{"hidden":["moat"]}}`:                                                          `hidden: "moat" is not a region`,
		`{"board":{"supply":[{"region":"moat","piece":"stone","color":"red"}]}}`:                 `supply: "moat" is not a region`,
		`{"board":{"hidden":["top"],"supply":[{"region":"top","piece":"stone","color":"red"}]}}`: `region "top" is drawn off the board twice`,
		`{"board":{"supply":[{"region":"top","piece":"pawn","color":"red"}]}}`:                   `counts "pawn", which is not a piece`,
		`{"board":{"supply":[{"region":"top","piece":"stone","color":"pink"}]}}`:                 `counts "pink", which is not a color`,
		`{"variants":{"g-big":{"board":{"hidden":["moat"]}}}}`:                                   `variant "g-big": hidden: "moat"`,
		`{"seats":{"3":{}}}`:                       `seat "3"`,
		`{"seats":{"1":{"blend":["green"]}}}`:      `"green", which nobody plays`,
		`{"pieces":{"pawn":{}}}`:                   `piece "pawn"`,
		`{"pieces":{"stone":{"holds":["pawn"]}}}`:  `holds "pawn", which the game lacks`,
		`{"pieces":{"stone":{"holds":["stone"]}}}`: "holds itself",
		`{"pieces":{"stone":{"holds":[]}}}`:        "holds an empty list",
		`{"display":{"tints":{"cold":{}}}}`:        `tint "cold"`,
		`{"display":{"badges":{"hot":{}}}}`:        `badge "hot"`,
		`{"cards":{}}`:                             "the game has none",
		// Where a piece's card opens, and the view's counters the page leaves out.
		`{"display":{"piece_cards":["supply","hand"],"hide_counters":["steps"]}}`: "",
		`{"display":{"piece_cards":["tray"]}}`:                                    `piece_cards: "tray"`,
		`{"display":{"hide_counters":[""]}}`:                                      "a counter with no id",
		`{"preview":[{"position":"a1","piece":"pawn","color":"red"}]}`:            `piece "pawn"`,
		`{"preview":[{"position":"a1","piece":"stone","color":"pink"}]}`:          `"pink"`,
		`{"variants":{"h":{}}}`:                                                   `variant "h"`,
		`{"variants":{"g-big":{"variants":{}}}}`:                                  "", // an empty map is no variants
		`{"variants":{"g-big":{"pieces":{"pawn":{}}}}}`:                           `variant "g-big": piece "pawn"`,
		`{"script":"page.js"}`:                                                    `script "page.js", but the module brings no scripts`,
		`{"style":"page.css"}`:                                                    `style "page.css", but the module brings no scripts`,
		// A picture of the board, for the game's page script: the game's own file.
		`{"board":{"art":"art/board.webp"},"variants":{"g-big":{"board":{"art":"art/big.svg"}}}}`: "",
		`{"board":{"art":"art/none.png"}}`:                        `board art "art/none.png"`,
		`{"variants":{"g-big":{"board":{"art":"art/none.png"}}}}`: `variant "g-big": board art "art/none.png"`,
		`{"board":{"art":"notes.txt"}}`:                           "has to be a PNG, JPEG, WebP or SVG",
		`{"board":{"art":"../art/board.webp"}}`:                   "has to be a PNG, JPEG, WebP or SVG",
		`{"board":{"art":"https://example.com/board.png"}}`:       "has to be a PNG, JPEG, WebP or SVG",
	} {
		err := look.Check([]byte(file), "g", games)
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", file, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%s: got %v, want an error with %s", file, err, want)
		}
	}
}

// A rim is a line along the outer edge of a board of hexagons: it names regions of the
// board and colors of the game, takes no region that is filled as well, and is refused
// on a board of squares. A variant keeps the family's.
func TestCheckHoldsARim(t *testing.T) {
	cat := catalog.NewCatalog()
	hexSrc := `{"id":"h","name":"H","board":{"generator":{"type":"hex","width":5,"height":5}},
		"seats":[{"seat":1,"color":"red"},{"seat":2,"color":"blue"}],"pieces":{"stone":{"movement":{}}},
		"turn_order":{"type":"round-robin","seats":[1,2]},"actions":[{"id":"place","type":"place","pieces":["stone"]}],
		"win_condition":{"type":"none"},"variants":[{"id":"h-big","patch":{"board":{"generator":{"width":7,"height":7}}}}]}`
	if err := cat.RegisterModule(catalog.Module{ID: "h", Definition: []byte(hexSrc)}); err != nil {
		t.Fatal(err)
	}
	games := map[string]*catalog.CompiledGame{}
	for _, id := range []string{"h", "h-big"} {
		cg, ok := cat.Get(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		games[id] = cg
	}
	for file, want := range map[string]string{
		`{"board":{"rim":{"top":"red"}}}`:                             "",
		`{"board":{"rim":{"top":"red"},"borders":{"bottom":"blue"}}}`: "",
		`{"variants":{"h-big":{"board":{"rim":{"top":"blue"}}}}}`:     "",
		`{"board":{"rim":{"moat":"red"}}}`:                            `rim "moat" is not a region`,
		`{"board":{"rim":{"top":"pink"}}}`:                            `which is not a color of the game's`,
		`{"board":{"rim":{"top":"red"},"borders":{"top":"red"}}}`:     "both borders and rim",
		`{"variants":{"h-big":{"board":{"rim":{"top":"pink"}}}}}`:     `variant "h-big"`,
	} {
		if err := look.Check([]byte(file), "h", games); (want == "") != (err == nil) || (want != "" && !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: got %v, want %q", file, err, want)
		}
	}
}

// A board of squares has no rim to draw.
func TestCheckRefusesARimOnSquares(t *testing.T) {
	cat := catalog.NewCatalog()
	src := `{"id":"g","name":"G","board":{"generator":{"type":"grid","width":3,"height":3,"adjacency":"orthogonal4"}},
		"seats":[{"seat":1,"color":"red"},{"seat":2,"color":"blue"}],"pieces":{"stone":{"movement":{}}},
		"turn_order":{"type":"round-robin","seats":[1,2]},"actions":[{"id":"place","type":"place","pieces":["stone"]}],
		"win_condition":{"type":"none"}}`
	if err := cat.RegisterModule(catalog.Module{ID: "g", Definition: []byte(src)}); err != nil {
		t.Fatal(err)
	}
	cg, _ := cat.Get("g")
	err := look.Check([]byte(`{"board":{"rim":{"top":"red"}}}`), "g", map[string]*catalog.CompiledGame{"g": cg})
	if err == nil || !strings.Contains(err.Error(), "hexagons only") {
		t.Errorf("got %v, want a refusal: hexagons only", err)
	}
}

// A map of areas is the look's: an outline for every position, in a canvas,
// each variant with its own.
func TestCheckCatchesAnAreaMap(t *testing.T) {
	cat := catalog.NewCatalog()
	src := `{"id":"m","name":"M","board":{"positions":[{"id":"a","name":"A","tags":["land"]},{"id":"b"}],"edges":[{"from":"a","to":"b"}]},
		"seats":[{"seat":1,"color":"red"},{"seat":2,"color":"blue"}],"pieces":{"stone":{"movement":{}}},
		"turn_order":{"type":"round-robin","seats":[1,2]},"actions":[{"id":"place","type":"place","pieces":["stone"]}],
		"win_condition":{"type":"none"},
		"variants":[{"id":"m-3","patch":{"board":{"positions":[{"id":"a"},{"id":"b"},{"id":"c"}],"edges":[{"from":"a","to":"b"},{"from":"b","to":"c"}]}}}]}`
	if err := cat.RegisterModule(catalog.Module{ID: "m", Definition: []byte(src)}); err != nil {
		t.Fatal(err)
	}
	games := map[string]*catalog.CompiledGame{}
	for _, id := range []string{"m", "m-3"} {
		cg, ok := cat.Get(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		games[id] = cg
	}
	const sq = `[[[0,0],[1,0],[1,1],[0,1]]]`
	two := `[{"id":"a","polygons":` + sq + `,"anchor":[0.5,0.5]},{"id":"b","polygons":` + sq + `}]`
	three := `[{"id":"a","polygons":` + sq + `},{"id":"b","polygons":` + sq + `},{"id":"c","polygons":` + sq + `}]`
	for file, want := range map[string]string{
		`{"board":{"style":"areas","canvas":{"width":2,"height":1},"areas":` + two + `},"variants":{"m-3":{"board":{"areas":` + three + `}}}}`: "",
		// The family's outlines do not draw the variant's third area.
		`{"board":{"style":"areas","canvas":{"width":2,"height":1},"areas":` + two + `}}`:                      `variant "m-3": area "c" has no outline`,
		`{"board":{"style":"areas","areas":` + two + `},"variants":{"m-3":{"board":{"areas":` + three + `}}}}`: "needs a canvas",
		`{"board":{"style":"areas","canvas":{"width":0,"height":1},"areas":` + two + `}}`:                      "positive width and height",
		`{"board":{"areas":[{"id":"z","polygons":` + sq + `}]}}`:                                               `area "z" is not a position`,
		`{"board":{"areas":[{"id":"a","polygons":[]}]}}`:                                                       `area "a" has no polygon`,
		`{"board":{"areas":[{"id":"a","polygons":[[[0,0],[1,1]]]}]}}`:                                          "fewer than three corners",
		`{"board":{"areas":[{"id":"a","polygons":` + sq + `},{"id":"a","polygons":` + sq + `}]}}`:              `area "a" is outlined twice`,
		// Outlines with no areas style are only checked, not required.
		`{"board":{"areas":[{"id":"a","polygons":` + sq + `}]}}`: "",
		// The page script's data is the script's own.
		`{"data":{"fill":{"a":"#123456"}}}`: "",
	} {
		err := look.Check([]byte(file), "m", games)
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", file, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%s: got %v, want an error with %s", file, err, want)
		}
	}
	// A definition cannot outline its areas any more.
	bad := strings.Replace(src, `{"id":"b"}]`, `{"id":"b","polygons":[[[0,0],[1,0],[1,1]]]}]`, 1)
	if _, err := dsl.Parse([]byte(bad)); err == nil {
		t.Error("a definition with an outline was accepted")
	}
}

// The test fixtures' looks fit their games too: Council's map of areas.
func TestEveryFixtureLookFitsItsGame(t *testing.T) {
	for _, m := range testdata.Fixtures() {
		if m.Web == nil {
			continue
		}
		cat := catalog.NewCatalog()
		if err := cat.RegisterModule(m); err != nil {
			t.Fatalf("RegisterModule(%s): %v", m.ID, err)
		}
		games := map[string]*catalog.CompiledGame{}
		for _, cg := range cat.List() {
			games[cg.Definition.ID] = cg
		}
		if err := look.Check(m.Web, m.ID, games); err != nil {
			t.Error(err)
		}
	}
}

// Load reads web.yaml as JSON and refuses a key the file does not have, such
// as a rule; a folder without one has no look.
func TestLoadChecksEveryKey(t *testing.T) {
	if data, err := look.Load(fstest.MapFS{}); err != nil || data != nil {
		t.Errorf("no file: %s %v", data, err)
	}
	good := fstest.MapFS{look.FileName: {Data: []byte("seats:\n  1: {blend: [red, yellow]}\nvariants:\n  g-big: {board: {style: points}}\n")}}
	if data, err := look.Load(good); err != nil || !strings.Contains(string(data), `"blend":["red","yellow"]`) {
		t.Errorf("a good file: %s %v", data, err)
	}
	for _, bad := range []string{"pieces:\n  stone: {movement: {}}\n", "turn_order: {}\n", "variants:\n  g-big: {rules: []}\n"} {
		if _, err := look.Load(fstest.MapFS{look.FileName: {Data: []byte(bad)}}); err == nil {
			t.Errorf("%q: loaded", bad)
		}
	}
}

// A zone's layout is the look's, and one the page does not draw is caught.
func TestCheckCatchesAZoneLayout(t *testing.T) {
	f := families(t)["solitaire"]
	if err := look.Check([]byte(`{"cards":{"zones":{"waste":{"layout":"fan"}}}}`), "solitaire", f.games); err != nil {
		t.Error(err)
	}
	if err := look.Check([]byte(`{"cards":{"zones":{"waste":{"layout":"heap"}}}}`), "solitaire", f.games); err == nil || !strings.Contains(err.Error(), `unknown layout "heap"`) {
		t.Errorf("a bad layout: %v", err)
	}
	if err := look.Check([]byte(`{"cards":{"zones":{"pocket":{}}}}`), "solitaire", f.games); err == nil {
		t.Error("a zone the game lacks was accepted")
	}
}

// A suit and the cards' back are painted like a mark: paint, a value to draw
// with. The old key color (before ADR 0154) is refused for a mark, a suit and
// the back, whether the file is a built-in game's or a pack's.
func TestCheckHoldsCardPaint(t *testing.T) {
	f := families(t)["solitaire"]
	for file, want := range map[string]string{
		`{"cards":{"back":{"paint":"#2f6f5e"},"suits":{"hearts":{"paint":"#c62f2f"}}}}`: "",
		`{"cards":{"back":{"color":"#2f6f5e"}}}`:                                        `unknown field "color"`,
		`{"cards":{"suits":{"hearts":{"color":"#c62f2f"}}}}`:                            `unknown field "color"`,
		`{"display":{"tints":{"last":{"color":"#f00"}}}}`:                               `unknown field "color"`,
		`{"display":{"badges":{"x":{"color":"#f00"}}}}`:                                 `unknown field "color"`,
		`{"cards":{"back":{"paint":"url(x)"}}}`:                                         "the cards' back: paint",
	} {
		err := look.Check([]byte(file), "solitaire", f.games)
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", file, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%s: got %v, want an error with %s", file, err, want)
		}
	}
	// A pack's web.yaml built before ADR 0154 is refused when it is loaded.
	for _, old := range []string{"display:\n  tints:\n    hot: {color: '#f00'}\n", "cards:\n  back: {color: '#123'}\n", "cards:\n  suits:\n    hearts: {color: '#c00'}\n"} {
		if _, err := look.Load(fstest.MapFS{look.FileName: {Data: []byte(old)}}); err == nil {
			t.Errorf("%q: loaded", old)
		}
	}
}

// The line of ADR 0124, held: no definition of a shipped game says how it
// looks, the private games' included (ADR 0127). A piece type's own color
// stays, since the rules read it (ADR 0117). Most of a look cannot be written
// in a definition at all (ADR 0166: the loader refuses a seat's blend, a
// board's borders, the legend's no_hands, colors and glyphs, and the cards'
// colors and back), and neither can a zone's layout or an area's outline.
// What is left is a board's style and a piece's shape, which a game with no
// look of its own (a test fixture, a pack) is drawn by.
func TestNoDefinitionCarriesItsLook(t *testing.T) {
	for _, m := range app.BuiltinModules() {
		cat := catalog.NewCatalog()
		if err := cat.RegisterModule(m); err != nil {
			t.Fatalf("RegisterModule(%s): %v", m.ID, err)
		}
		for _, cg := range cat.List() {
			def, id := cg.Definition, cg.Definition.ID
			if def.Board.Style != "" {
				t.Errorf("%s: the definition draws the board (style %q)", id, def.Board.Style)
			}
			for name, p := range def.Pieces {
				if p.Shape != "" {
					t.Errorf("%s: piece %s has shape %q", id, name, p.Shape)
				}
			}
		}
	}
}

// A definition that names an appearance field the format dropped (ADR 0166)
// fails to load, saying which field, as any unknown field does.
func TestADefinitionCannotSayHowItLooks(t *testing.T) {
	base := map[string]any{"id": "looks", "name": "Looks",
		"board":         map[string]any{"generator": map[string]any{"type": "grid", "width": 3, "height": 3, "adjacency": "orthogonal4"}},
		"seats":         []any{map[string]any{"seat": 1, "color": "black"}, map[string]any{"seat": 2, "color": "white"}},
		"pieces":        map[string]any{"stone": map[string]any{}},
		"turn_order":    map[string]any{"type": "round-robin", "seats": []any{1, 2}},
		"actions":       []any{map[string]any{"id": "place", "type": "place", "source": "supply"}},
		"win_condition": map[string]any{"type": "none"}}
	for field, change := range map[string]func(d map[string]any){
		"blend":    func(d map[string]any) { d["seats"].([]any)[0].(map[string]any)["blend"] = []any{"black", "blue"} },
		"borders":  func(d map[string]any) { d["board"].(map[string]any)["borders"] = map[string]any{"top": "black"} },
		"no_hands": func(d map[string]any) { d["display"] = map[string]any{"no_hands": true} },
		"color": func(d map[string]any) {
			d["display"] = map[string]any{"tints": map[string]any{"hot": map[string]any{"label": "Hot", "color": "#f00"}}}
		},
		"glyph": func(d map[string]any) {
			d["display"] = map[string]any{"badges": map[string]any{"x": map[string]any{"label": "X", "glyph": "x"}}}
		},
		"back": func(d map[string]any) {
			d["cards"] = map[string]any{"decks": map[string]any{}, "back": map[string]any{"color": "#123"}}
		},
	} {
		d := map[string]any{}
		for k, v := range base {
			d[k] = v
		}
		raw, _ := json.Marshal(d)
		_ = json.Unmarshal(raw, &d) // a deep copy to change
		change(d)
		raw, _ = json.Marshal(d)
		err := catalog.NewCatalog().RegisterModule(catalog.Module{ID: "looks", Definition: raw})
		if err == nil || !strings.Contains(err.Error(), `unknown field "`+field+`"`) {
			t.Errorf("%s: %v, want the unknown-field error", field, err)
		}
	}
}

// A badge's icon is one of the game's badges, a picture among its files, and
// the family's alone.
func TestCheckHoldsBadgeIcons(t *testing.T) {
	def := `{"id": "icons", "name": "Icons",
	  "board": {"generator": {"type": "grid", "width": 3, "height": 3, "adjacency": "orthogonal4", "labels": "algebraic"}},
	  "seats": [{"seat": 1, "color": "black"}, {"seat": 2, "color": "white"}],
	  "pieces": {"stone": {}}, "turn_order": {"type": "round-robin", "seats": [1, 2]},
	  "actions": [{"id": "place", "type": "place", "source": "supply"}],
	  "badges": [{"id": "won", "name": "Won", "description": "Win.", "when": "end", "won": true}],
	  "win_condition": {"type": "none"}}`
	cat := catalog.NewCatalog()
	if err := cat.RegisterModule(catalog.Module{ID: "icons", Definition: []byte(def), Assets: fstest.MapFS{"won.svg": {Data: []byte("<svg/>")}}}); err != nil {
		t.Fatal(err)
	}
	cg, _ := cat.Get("icons")
	games := map[string]*catalog.CompiledGame{"icons": cg}
	if err := look.Check([]byte(`{"badges": {"won": {"icon": "won.svg"}}}`), "icons", games); err != nil {
		t.Errorf("a good icon: %v", err)
	}
	for _, c := range []struct{ web, want string }{
		{`{"badges": {"lost": {"icon": "won.svg"}}}`, "not one of the game's badges"},
		{`{"badges": {"won": {"icon": "nowhere.svg"}}}`, "nowhere.svg"},
		{`{"badges": {"won": {}}}`, "has no icon"},
	} {
		if err := look.Check([]byte(c.web), "icons", games); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error saying %q", c.web, err, c.want)
		}
	}
}

// The picture in the list of games is a picture among the game's files, and
// the family's alone.
func TestCheckHoldsTheListPicture(t *testing.T) {
	def := `{"id": "pics", "name": "Pictures",
	  "board": {"generator": {"type": "grid", "width": 3, "height": 3, "adjacency": "orthogonal4", "labels": "algebraic"}},
	  "seats": [{"seat": 1, "color": "black"}, {"seat": 2, "color": "white"}],
	  "pieces": {"stone": {}}, "turn_order": {"type": "round-robin", "seats": [1, 2]},
	  "actions": [{"id": "place", "type": "place", "source": "supply"}],
	  "variants": [{"id": "pics-big", "name": "Bigger", "board": {"generator": {"type": "grid", "width": 4, "height": 4, "adjacency": "orthogonal4", "labels": "algebraic"}}}],
	  "win_condition": {"type": "none"}}`
	cat := catalog.NewCatalog()
	files := fstest.MapFS{"list.png": {Data: []byte("\x89PNG")}, "rules.md": {Data: []byte("# Rules")}}
	if err := cat.RegisterModule(catalog.Module{ID: "pics", Definition: []byte(def), Assets: files}); err != nil {
		t.Fatal(err)
	}
	games := map[string]*catalog.CompiledGame{}
	for _, id := range []string{"pics", "pics-big"} {
		cg, ok := cat.Get(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		games[id] = cg
	}
	if err := look.Check([]byte(`{"picture": "list.png"}`), "pics", games); err != nil {
		t.Errorf("a good picture: %v", err)
	}
	for _, c := range []struct{ web, want string }{
		{`{"picture": "nowhere.png"}`, "nowhere.png"},
		{`{"picture": "rules.md"}`, "has to be a PNG"},
		{`{"picture": "../list.png"}`, "has to be a PNG"},
		{`{"variants": {"pics-big": {"picture": "list.png"}}}`, "the family's"},
	} {
		if err := look.Check([]byte(c.web), "pics", games); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error saying %q", c.web, err, c.want)
		}
	}
}

// A game that starts empty says what a sample of it in play looks like, and
// the API sends it (ADR 0164): the page and every other client draw from it.
func TestGameInfoSendsEachGamesPreview(t *testing.T) {
	cat := catalog.NewCatalog()
	for _, m := range app.BuiltinModules() {
		if err := cat.RegisterModule(m); err != nil {
			t.Fatalf("RegisterModule(%s): %v", m.ID, err)
		}
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	mgr := session.NewManager(st, cat)
	for _, id := range []string{"go-9x9", "go-13x13", "go-19x19", "gomoku", "pente", "hex-11", "havannah-8", "yavalath",
		"tak-5x5", "tak-6x6", "blooms", "meridians", "courtfall-1.0.0", "mycelium-1.0.0"} {
		info, err := mgr.GameInfo(id)
		if err != nil {
			t.Errorf("%s: %v", id, err)
			continue
		}
		if len(info.Start.Cells) == 0 && len(info.Preview) == 0 {
			t.Errorf("%s starts empty and sends no preview", id)
		}
	}
	for _, cg := range cat.List() {
		onBoard := false // a smaller variant may lack every square of the sample
		for _, e := range cg.Definition.Preview {
			onBoard = onBoard || cg.Board.HasPosition(board.PositionID(e.Position))
		}
		if !onBoard {
			continue
		}
		if info, err := mgr.GameInfo(cg.Definition.ID); err != nil || len(info.Preview) == 0 {
			t.Errorf("%s has a preview the API does not send: %v", cg.Definition.ID, err)
		}
	}
}

// What the API sends of a game's look is what it sent before the definition
// format dropped its appearance fields (ADR 0166): a board's style and a
// piece's shape from the definition, where a game without a look of its own
// is drawn by them, and the legend's and cards' copies with nothing more in
// them than before, until the API's next major version.
func TestGameInfoSendsWhatItSentBeforeTheDefinitionLostItsLook(t *testing.T) {
	cat := catalog.NewCatalog()
	for _, m := range append(app.BuiltinModules(), testdata.Fixtures()...) {
		if err := cat.RegisterModule(m); err != nil {
			t.Fatalf("RegisterModule(%s): %v", m.ID, err)
		}
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	mgr := session.NewManager(st, cat)
	part := func(id string, pick func(session.GameInfo) any) string {
		info, err := mgr.GameInfo(id)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		b, err := json.Marshal(pick(info))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, c := range []struct {
		id, what string
		pick     func(session.GameInfo) any
		want     string
	}{
		{"test-freeplay", "board style", func(i session.GameInfo) any { return i.Board.Style }, `"points"`},
		{"test-freeplay", "seats", func(i session.GameInfo) any { return i.Seats }, `[{"seat":1,"color":"black","label":"Black"},{"seat":2,"color":"white","label":"White"}]`},
		{"tic-tac-toe", "board style", func(i session.GameInfo) any { return i.Board.Style }, `"squares"`},
		{"tic-tac-toe", "piece shape", func(i session.GameInfo) any { return i.Pieces[0].Shape }, `"cross"`},
		{"chess", "piece shape", func(i session.GameInfo) any { return i.Pieces[0].Shape }, `"disc"`},
		{"chess", "borders", func(i session.GameInfo) any { return i.Board.Borders }, `null`},
		{"spider-2", "cards' back and suits", func(i session.GameInfo) any { return []any{i.Cards.Back, i.Cards.Suits} },
			`[{},{"hearts":{"label":"Hearts","symbol":"♥"},"spades":{"label":"Spades","symbol":"♠"}}]`},
	} {
		if got := part(c.id, c.pick); got != c.want {
			t.Errorf("%s's %s: %s, want %s", c.id, c.what, got, c.want)
		}
	}
	// A legend sends a mark's label and text, and nothing of how it is drawn.
	for _, id := range []string{"meridians", "chess", "courtfall-1.0.0"} {
		var display struct {
			Tints, Badges map[string]map[string]any
			NoHands       *bool `json:"no_hands"`
		}
		if err := json.Unmarshal([]byte(part(id, func(i session.GameInfo) any { return i.Display })), &display); err != nil {
			t.Fatal(err)
		}
		if display.NoHands != nil || len(display.Tints)+len(display.Badges) == 0 {
			t.Errorf("%s's display: no_hands %v, %d marks", id, display.NoHands, len(display.Tints)+len(display.Badges))
		}
		for _, marks := range []map[string]map[string]any{display.Tints, display.Badges} {
			for key, m := range marks {
				for field := range m {
					if field != "label" && field != "text" {
						t.Errorf("%s's mark %s sends %s", id, key, field)
					}
				}
			}
		}
	}
}
