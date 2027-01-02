// What one selections query costs (ADR 0114, ADR 0142): the whole request, and
// the parts of it, on the positions of a few games. Run with
//
//	go test ./tests/selections -run xxx -bench . -benchmem
//
// A benchmark is named for its game, its position and its part:
//
//	query     GET /api/games/{code}/selections, through the router and the database
//	load      reading the stored position
//	legal     state.NextSelections: the legal selections
//	notation  each option's notation and gestures
//	captures  state.SelectionEffects of each option: what it takes, turns over or puts down
//	position  state.Public and its encoding
//	preview   the query after the first option is selected (?made=): where that ends the impulse,
//	          what a page asks before Submit, and else the listing of what may follow
//
// What query takes beyond its parts is the router, the database and the
// encoding of the answer. options counts the options listed, effects those that
// take or turn over a piece, and bytes the length of the answer.
//
// The pack is the Draughts fixture as a module (ADR 0147), built with Go and,
// where there is one (testdata.TinyGo), with TinyGo; draughts is the same game
// declared.
package selections_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/internal/config"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/tests/testdata"
)

// benchGame is a game to measure, with the selections played to reach its
// midgame and late positions (to the end of the impulse that reaches them).
type benchGame struct {
	name, id  string
	mid, late int
	// pack is the toolchain of the Draughts pack's rules, for the pack.
	pack string
}

var benchGames = []benchGame{
	{name: "go-9x9", id: "go-9x9", mid: 30, late: 55},
	{name: "go-19x19", id: "go-19x19", mid: 120, late: 250},
	{name: "hex-11", id: "hex-11", mid: 40, late: 70},
	{name: "hex-19", id: "hex-19", mid: 120, late: 220},
	{name: "chess", id: "chess", mid: 30, late: 80},
	{name: "draughts", id: "draughts", mid: 20, late: 50},
	{name: "othello", id: "othello", mid: 24, late: 48},
	{name: "tumbleweed", id: "tumbleweed", mid: 20, late: 40},
	{name: "fendo", id: "fendo", mid: 12, late: 24},
	{name: "pack-draughts-go", id: testdata.DraughtsPackID, mid: 20, late: 50, pack: "go"},
	{name: "pack-draughts-tinygo", id: testdata.DraughtsPackID, mid: 20, late: 50, pack: "tinygo"},
}

func BenchmarkSelections(b *testing.B) {
	for _, g := range benchGames {
		b.Run(g.name, func(b *testing.B) {
			a := newApp(b, g.pack)
			compiled, ok := a.Catalog().Get(g.id)
			if !ok {
				b.Fatalf("no game %q", g.id)
			}
			for _, at := range []struct {
				name       string
				selections int
			}{{"opening", 0}, {"midgame", g.mid}, {"late", g.late}} {
				b.Run(at.name, func(b *testing.B) {
					benchPosition(b, a, compiled, playTo(b, compiled, at.selections))
				})
			}
		})
	}
}

// newApp returns a server with its own database, and the Draughts pack built
// with toolchain ("" for no pack).
func newApp(b *testing.B, toolchain string) *app.App {
	b.Helper()
	cfg := config.Config{DBPath: filepath.Join(b.TempDir(), "bench.db")}
	if toolchain != "" {
		if toolchain == "tinygo" {
			if _, ok := testdata.TinyGo(); !ok {
				b.Skip("no TinyGo: set BINGLE_TINYGO or put tinygo on the PATH")
			}
		}
		packs, dir := testdata.DraughtsPack(b)
		if toolchain == "tinygo" {
			wasm := testdata.BuildWasmTinyGo(b, testdata.DraughtsWasm)
			if err := os.WriteFile(filepath.Join(dir, "rules.wasm"), wasm, 0o644); err != nil {
				b.Fatal(err)
			}
		}
		cfg.Packs = packs
	}
	a, err := app.New(cfg, app.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = a.Close() })
	return a
}

// position is a position reached by random play, and the impulses that reach it.
type position struct {
	state    *state.BoardState
	seat     int
	impulses []impulse
}

type impulse struct {
	seat     int
	notation string
}

// playTo plays at least n selections at random from a fixed seed, to the end of
// an impulse. It passes, swaps and ends the game only if it must not, so that
// the position is one the game goes on from.
func playTo(b *testing.B, game *catalog.CompiledGame, n int) position {
	b.Helper()
	rng := rand.New(rand.NewSource(1))
	st, err := state.InitialStateSeeded(game, 1)
	if err != nil {
		b.Fatal(err)
	}
	out := position{state: st, seat: state.StartSeat(game, st)}
	var open state.Move
	for made := 0; made < n || len(open) > 0; made++ {
		legal := state.LegalSelections(game, out.state, out.seat)
		played := false
		for _, i := range rng.Perm(len(legal)) {
			mv := legal[i]
			if mv.Action == catalog.ActionPass || mv.Action == catalog.ActionSwap {
				continue
			}
			res, err := state.Apply(game, out.state, out.seat, mv)
			if err != nil {
				b.Fatal(err)
			}
			if res.GameEnded {
				continue
			}
			open = append(open, mv)
			if state.ImpulseEnds(game, out.state, out.seat, mv, res) {
				out.impulses = append(out.impulses, impulse{out.seat, state.FormatImpulse(game, open)})
				open = nil
			}
			out.state, out.seat, played = res.NewState, res.NextImpulseSeat, true
			break
		}
		if !played {
			b.Fatalf("%s: no selection to go on with after %d of %d", game.Definition.ID, made, n)
		}
	}
	return out
}

// request sends one request through the server's router and returns the answer.
func request(b *testing.B, a *app.App, method, target string, body any) []byte {
	b.Helper()
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			b.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	a.Router().ServeHTTP(w, httptest.NewRequest(method, target, bytes.NewReader(raw)))
	if w.Code != http.StatusOK {
		b.Fatalf("%s %s = %d (%s)", method, target, w.Code, w.Body)
	}
	return w.Body.Bytes()
}

// room makes a game on the server and plays it to the position.
func room(b *testing.B, a *app.App, game *catalog.CompiledGame, pos position) string {
	b.Helper()
	var created struct {
		RoomCode string `json:"room_code"`
	}
	raw := request(b, a, http.MethodPost, "/api/games", map[string]any{"game_def_id": game.Definition.ID, "player_name": "Ana"})
	if err := json.Unmarshal(raw, &created); err != nil {
		b.Fatal(err)
	}
	request(b, a, http.MethodPost, "/api/games/"+created.RoomCode+"/join", map[string]any{"player_name": "Bo", "role": "player"})
	names := map[int]string{1: "Ana", 2: "Bo"}
	for _, im := range pos.impulses {
		request(b, a, http.MethodPost, "/api/games/"+created.RoomCode+"/moves",
			map[string]any{"player_name": names[im.seat], "notation": im.notation})
	}
	return created.RoomCode
}

func benchPosition(b *testing.B, a *app.App, game *catalog.CompiledGame, pos position) {
	b.Helper()
	target := "/api/games/" + room(b, a, game, pos) + "/selections"

	next, err := state.NextSelections(game, pos.state, pos.seat, nil)
	if err != nil {
		b.Fatal(err)
	}
	var answer struct {
		Seat    int `json:"seat"`
		Options []struct {
			Notation string   `json:"notation"`
			Captures []string `json:"captures"`
			Converts []string `json:"converts"`
		} `json:"options"`
	}
	body := request(b, a, http.MethodGet, target, nil)
	if err := json.Unmarshal(body, &answer); err != nil {
		b.Fatal(err)
	}
	// The parts are measured on the position the server answers for.
	if answer.Seat != pos.seat || len(answer.Options) != len(next.Options) {
		b.Fatalf("the server lists %d options for seat %d, the engine %d for seat %d",
			len(answer.Options), answer.Seat, len(next.Options), pos.seat)
	}
	effects := 0
	for i, o := range answer.Options {
		if o.Notation != state.FormatMove(game, next.Options[i]) {
			b.Fatalf("option %d is %q on the server and not in the engine", i, o.Notation)
		}
		if len(o.Captures)+len(o.Converts) > 0 {
			effects++
		}
	}

	b.Run("query", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			request(b, a, http.MethodGet, target, nil)
		}
		b.ReportMetric(float64(len(next.Options)), "options")
		b.ReportMetric(float64(effects), "effects")
		b.ReportMetric(float64(len(body)), "bytes")
	})
	doc, err := pos.state.MarshalJSON()
	if err != nil {
		b.Fatal(err)
	}
	b.Run("load", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := state.NewBoardState().UnmarshalJSON(doc); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("legal", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := state.NextSelections(game, pos.state, pos.seat, nil); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("notation", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for _, mv := range next.Options {
				_, _ = state.FormatMove(game, mv), state.Gestures(game, mv)
			}
		}
	})
	b.Run("captures", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for _, mv := range next.Options {
				state.SelectionEffects(game, pos.state, pos.seat, mv)
			}
		}
	})
	b.Run("position", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := state.Public(game, pos.state, pos.seat).MarshalJSON(); err != nil {
				b.Fatal(err)
			}
		}
	})
	if len(next.Options) > 0 {
		preview := target + "?made=" + url.QueryEscape(state.FormatMove(game, next.Options[0]))
		b.Run("preview", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				request(b, a, http.MethodGet, preview, nil)
			}
		})
	}
}
