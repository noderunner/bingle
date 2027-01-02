package app_test

import (
	"encoding/json"
	"net/url"
	"slices"
	"testing"
)

// A legal selection says which stones it would capture, so a client can show
// them before the move is confirmed, and a played move lists what it took
// (#269): on Go, black's a8 takes the white stone in the a9 corner.
func TestREST_SelectionsAndMovesListWhatTheyCapture(t *testing.T) {
	base := newRESTTestServer(t)
	ana, bob := newGuestKey(t, base), newGuestKey(t, base)
	var created createGameResponse
	if code := doJSONAs(t, ana, "POST", base+"/api/games", map[string]any{"game_def_id": "go-9x9", "player_name": "Ana"}, &created); code != 200 || created.Seat != 1 {
		t.Fatalf("create: %d %+v", code, created)
	}
	game := base + "/api/games/" + created.RoomCode
	if code := doJSONAs(t, bob, "POST", game+"/join", map[string]any{"player_name": "Bob"}, nil); code != 200 {
		t.Fatalf("join: %d", code)
	}
	play := func(key, name, notation string) {
		t.Helper()
		var out map[string]any
		if code := doJSONAs(t, key, "POST", game+"/moves", map[string]any{"player_name": name, "notation": notation}, &out); code != 200 {
			t.Fatalf("%s plays %s: %d %v", name, notation, code, out)
		}
	}
	type option struct {
		Notation string   `json:"notation"`
		Captures []string `json:"captures"`
	}
	find := func(opts []option, notation string) option {
		t.Helper()
		for _, o := range opts {
			if o.Notation == notation {
				return o
			}
		}
		t.Fatalf("%s is not among the options", notation)
		return option{}
	}
	play(ana, "Ana", "b9")
	play(bob, "Bob", "a9")

	var sel struct {
		Options []option `json:"options"`
	}
	if code := doJSONAs(t, ana, "GET", game+"/selections", nil, &sel); code != 200 {
		t.Fatalf("selections: %d", code)
	}
	if o := find(sel.Options, "a8"); !slices.Equal(o.Captures, []string{"a9"}) {
		t.Errorf("a8 would capture %v, want [a9]", o.Captures)
	}
	if o := find(sel.Options, "e5"); o.Captures != nil {
		t.Errorf("e5 would capture %v, want nothing", o.Captures)
	}
	var sim struct {
		Legal []option `json:"legal_moves"`
	}
	if code := doJSONAs(t, ana, "POST", game+"/simulate", map[string]any{"moves": []string{"c9", "pass"}}, &sim); code != 200 {
		t.Fatalf("simulate: %d", code)
	}
	if o := find(sim.Legal, "a8"); !slices.Equal(o.Captures, []string{"a9"}) {
		t.Errorf("simulated, a8 would capture %v, want [a9]", o.Captures)
	}

	play(ana, "Ana", "a8")
	var moves []struct {
		Notation string   `json:"notation"`
		Captured *string  `json:"captured"`
		Captures []string `json:"captures"`
	}
	if code := doJSONAs(t, ana, "GET", game+"/moves", nil, &moves); code != 200 || len(moves) != 3 {
		t.Fatalf("moves: %d, %d of them", code, len(moves))
	}
	last := moves[2]
	if last.Captured == nil || *last.Captured != "a9" || !slices.Equal(last.Captures, []string{"a9"}) {
		t.Errorf("a8 is recorded as capturing %v / %v, want a9 / [a9]", last.Captured, last.Captures)
	}
	if moves[0].Captures != nil {
		t.Errorf("b9 is recorded as capturing %v", moves[0].Captures)
	}
}

// A legal selection says which pieces it would turn over and the color each
// turns to (#293): Othello's opening d3 converts the white disc on d4 to
// black, and simulate's legal moves say the same.
func TestREST_SelectionsListWhatTheyConvert(t *testing.T) {
	base := newRESTTestServer(t)
	ana, bob := newGuestKey(t, base), newGuestKey(t, base)
	var created createGameResponse
	if code := doJSONAs(t, ana, "POST", base+"/api/games", map[string]any{"game_def_id": "othello", "player_name": "Ana"}, &created); code != 200 || created.Seat != 1 {
		t.Fatalf("create: %d %+v", code, created)
	}
	game := base + "/api/games/" + created.RoomCode
	if code := doJSONAs(t, bob, "POST", game+"/join", map[string]any{"player_name": "Bob"}, nil); code != 200 {
		t.Fatalf("join: %d", code)
	}
	type option struct {
		Notation   string            `json:"notation"`
		Captures   []string          `json:"captures"`
		Converts   []string          `json:"converts"`
		ConvertsTo map[string]string `json:"converts_to"`
	}
	find := func(opts []option, notation string) option {
		t.Helper()
		for _, o := range opts {
			if o.Notation == notation {
				return o
			}
		}
		t.Fatalf("%s is not among the options", notation)
		return option{}
	}
	var sel struct {
		Options []option `json:"options"`
	}
	if code := doJSONAs(t, ana, "GET", game+"/selections", nil, &sel); code != 200 {
		t.Fatalf("selections: %d", code)
	}
	if o := find(sel.Options, "d3"); !slices.Equal(o.Converts, []string{"d4"}) || o.ConvertsTo["d4"] != "black" || len(o.ConvertsTo) != 1 || o.Captures != nil {
		t.Errorf("d3 would convert %v to %v and capture %v, want [d4] to black and nothing", o.Converts, o.ConvertsTo, o.Captures)
	}
	if o := find(sel.Options, "c4"); o.ConvertsTo["d4"] != "black" {
		t.Errorf("c4 would turn d4 to %v, want black", o.ConvertsTo)
	}
	var sim struct {
		Legal []option `json:"legal_moves"`
	}
	if code := doJSONAs(t, ana, "POST", game+"/simulate", map[string]any{"moves": []string{"d3"}}, &sim); code != 200 {
		t.Fatalf("simulate: %d", code)
	}
	// After d3, white's c3 outflanks d4 (now black) along the diagonal to e5.
	if o := find(sim.Legal, "c3"); !slices.Equal(o.Converts, []string{"d4"}) || o.ConvertsTo["d4"] != "white" {
		t.Errorf("simulated, c3 would convert %v to %v, want [d4] to white", o.Converts, o.ConvertsTo)
	}
}

// A legal selection says which pieces arrive by it (#575): the stone of a Go
// placement, and an empty list for a pass, which brings nothing. It says
// nothing in a game that keeps secrets.
func TestREST_SelectionsListWhatTheyPut(t *testing.T) {
	base := newRESTTestServer(t)
	ana := newGuestKey(t, base)
	options := func(def string) map[string]json.RawMessage {
		t.Helper()
		var created createGameResponse
		if code := doJSONAs(t, ana, "POST", base+"/api/games", map[string]any{"game_def_id": def, "player_name": "Ana"}, &created); code != 200 {
			t.Fatalf("create %s: %d", def, code)
		}
		game := base + "/api/games/" + created.RoomCode
		if def != "solitaire" {
			if code := doJSONAs(t, newGuestKey(t, base), "POST", game+"/join", map[string]any{"player_name": "Bob"}, nil); code != 200 {
				t.Fatalf("join: %d", code)
			}
		}
		var sel struct {
			Options []struct {
				Notation string          `json:"notation"`
				Puts     json.RawMessage `json:"puts"`
			} `json:"options"`
		}
		if code := doJSONAs(t, ana, "GET", game+"/selections", nil, &sel); code != 200 || len(sel.Options) == 0 {
			t.Fatalf("selections of %s: %d, %d of them", def, code, len(sel.Options))
		}
		out := map[string]json.RawMessage{}
		for _, o := range sel.Options {
			out[o.Notation] = o.Puts
		}
		return out
	}
	stones := options("go-9x9")
	if got := string(stones["e5"]); got != `[{"at":"e5","piece":"stone","color":"black"}]` {
		t.Errorf("e5 puts %s", got)
	}
	if got := string(stones["pass"]); got != `[]` {
		t.Errorf("a pass puts %q, want an empty list", got)
	}
	for notation, puts := range options("solitaire") {
		if puts != nil {
			t.Errorf("solitaire's %s says what it puts: %s", notation, puts)
		}
	}
}

// The selections query for a whole move sends the position after it where the
// game hides nothing and the move rolls and draws nothing (#447), as the asking
// seat sees it, view included; none where it keeps a secret or draws.
func TestREST_SelectionsOfAWholeMoveCarryThePositionAfterIt(t *testing.T) {
	base := newRESTTestServer(t)
	ana, bob := newGuestKey(t, base), newGuestKey(t, base)
	type sels struct {
		Options []struct {
			Notation string `json:"notation"`
		} `json:"options"`
		Complete bool `json:"complete"`
		State    *struct {
			Cells map[string]json.RawMessage `json:"cells"`
			Ext   struct {
				View json.RawMessage `json:"view"`
			} `json:"ext"`
		} `json:"state"`
	}
	start := func(key, def string, two bool) string {
		t.Helper()
		var created createGameResponse
		if code := doJSONAs(t, key, "POST", base+"/api/games", map[string]any{"game_def_id": def, "player_name": "Ana"}, &created); code != 200 {
			t.Fatalf("create %s: %d", def, code)
		}
		game := base + "/api/games/" + created.RoomCode
		if two {
			if code := doJSONAs(t, bob, "POST", game+"/join", map[string]any{"player_name": "Bob"}, nil); code != 200 {
				t.Fatalf("join: %d", code)
			}
		}
		return game
	}
	ask := func(key, game, made string) sels {
		t.Helper()
		var out sels
		if code := doJSONAs(t, key, "GET", game+"/selections?made="+url.QueryEscape(made), nil, &out); code != 200 {
			t.Fatalf("selections %q: %d", made, code)
		}
		return out
	}

	// A game that hides nothing: Go's stone is a whole move, and its position has the stone.
	game := start(ana, "go-9x9", true)
	out := ask(ana, game, "e5")
	if !out.Complete || out.State == nil || out.State.Cells["e5"] == nil {
		t.Errorf("go e5: complete %v, state %+v, want the position with the stone", out.Complete, out.State)
	}

	// Fendo and Meridians attach a view: the position sent is the public copy, with it.
	for _, def := range []string{"fendo", "meridians"} {
		game := start(ana, def, true)
		first := ask(ana, game, "")
		if len(first.Options) == 0 {
			t.Fatalf("%s: no options", def)
		}
		var found bool
		for _, o := range first.Options {
			out := ask(ana, game, o.Notation)
			if !out.Complete {
				continue
			}
			found = true
			if out.State == nil || len(out.State.Ext.View) == 0 {
				t.Errorf("%s %s: a whole move carries no position with its view: %+v", def, o.Notation, out.State)
			}
			break
		}
		if !found {
			t.Errorf("%s: no first option is a whole move; the case was not tried", def)
		}
	}

	// A game with a stock: a draw is a whole move and carries no position.
	game = start(ana, "solitaire", false)
	var draws int
	for _, o := range ask(ana, game, "").Options {
		out := ask(ana, game, o.Notation)
		if out.Complete {
			draws++
			if out.State != nil {
				t.Errorf("solitaire %s: a whole move carries the position", o.Notation)
			}
		}
	}
	if draws == 0 {
		t.Error("solitaire: no first selection is a whole move; the case was not tried")
	}
}
