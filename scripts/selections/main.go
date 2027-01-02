// Command selections plays random games and writes down which kinds of
// selection each game offered, for a client's test that every one of them can
// be drawn: bingle-3d reads the file against its looks.
//
//	go run ./scripts/selections -o played.json                 # every game
//	go run ./scripts/selections amazons tak-5x5 > played.json  # these alone
//
// A game is named by its id, and one with setup options by the id, an equals
// sign and the options as JSON ('courtfall={"standard-arena":true}'). -tags
// private of go run adds a private build's games. The same seed and build write
// the same file.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand"
	"os"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/version"
)

// Played is the file: what each game offered, by the game's id.
type Played struct {
	Engine string          `json:"engine"`
	Games  map[string]Game `json:"games"`
}

// Game is one game's kinds of piece and the distinct selections it offered.
type Game struct {
	Pieces     []string `json:"pieces"`
	Selections []Offer  `json:"selections"`
}

// Offer is a selection without its places: two that differ only in where
// they are made are one.
type Offer struct {
	Action string `json:"action,omitempty"`
	Piece  string `json:"piece,omitempty"`
	From   bool   `json:"from,omitempty"`
	To     bool   `json:"to,omitempty"`
	// Choices are the values of its gestures that choose no position.
	Choices []string `json:"choices,omitempty"`
	// Puts are the kinds of piece that arrived by it (state.Effects.Puts), at
	// any of the places looked at: empty when nothing did, and absent when the
	// server says it of none of them.
	Puts []string `json:"puts,omitzero"`
}

// looks is how many places of a selection are looked at for what arrives by it.
const looks = 40

func (o Offer) key() string {
	return fmt.Sprintf("%s|%s|%t|%t|%s", o.Action, o.Piece, o.To, o.From, strings.Join(o.Choices, "|"))
}

func main() {
	games := flag.Int("games", 20, "random games of each game")
	plies := flag.Int("plies", 400, "impulses of a random game, at the most")
	seed := flag.Int64("seed", 1, "seed of the random games")
	out := flag.String("o", "", "the file to write, in place of standard output")
	flag.Parse()

	w := io.Writer(os.Stdout)
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			log.Fatal(err)
		}
		defer func() {
			if err := f.Close(); err != nil {
				log.Fatal(err)
			}
		}()
		w = f
	}
	played, err := play(flag.Args(), *games, *plies, *seed)
	if err != nil {
		log.Fatal(err)
	}
	if err := write(w, played); err != nil {
		log.Fatal(err)
	}
}

// play plays the games named, or every game there is, several at once.
func play(ids []string, games, plies int, seed int64) (Played, error) {
	cat := catalog.NewCatalog()
	for _, m := range app.BuiltinModules() {
		if err := cat.RegisterModule(m); err != nil {
			return Played{}, err
		}
	}
	var chosen []*catalog.CompiledGame
	for _, id := range ids {
		g, err := find(cat, id)
		if err != nil {
			return Played{}, err
		}
		chosen = append(chosen, g)
	}
	if len(ids) == 0 {
		chosen = cat.List()
	}

	played := Played{Engine: version.Engine, Games: map[string]Game{}}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
	)
	turns := make(chan struct{}, runtime.GOMAXPROCS(0))
	for _, g := range chosen {
		wg.Add(1)
		turns <- struct{}{}
		go func() {
			defer func() { <-turns; wg.Done() }()
			game, err := offered(g, games, plies, seed)
			mu.Lock()
			defer mu.Unlock()
			if err != nil && first == nil {
				first = err
			}
			played.Games[g.Definition.ID] = game
		}()
	}
	wg.Wait()
	return played, first
}

// find is the game an argument names, made with its setup options if it has any.
func find(cat *catalog.Catalog, arg string) (*catalog.CompiledGame, error) {
	id, doc, optioned := strings.Cut(arg, "=")
	if optioned {
		var options map[string]any
		if err := json.Unmarshal([]byte(doc), &options); err != nil {
			return nil, fmt.Errorf("%s: its options: %w", id, err)
		}
		made, err := cat.Derive(id, options)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		id = made
	}
	g, ok := cat.Get(id)
	if !ok {
		return nil, fmt.Errorf("no game %q", id)
	}
	return g, nil
}

// offered plays one game at random and returns what it offered on the way.
func offered(g *catalog.CompiledGame, games, plies int, seed int64) (Game, error) {
	rng := rand.New(rand.NewSource(seed))
	seen := map[string]Offer{}
	looked := map[string]int{}
	for i := range games {
		// What is dealt or rolled is seeded too, each game's by another seed.
		st, err := state.InitialStateSeeded(g, uint64(seed)*1000003+uint64(i)+1)
		if err != nil {
			return Game{}, fmt.Errorf("%s: its start: %w", g.Definition.ID, err)
		}
		seat := state.StartSeat(g, st)
		for range plies {
			legal := state.LegalSelections(g, st, seat)
			if len(legal) == 0 {
				break
			}
			for _, mv := range legal {
				o := offer(g, mv)
				key := o.key()
				was, ok := seen[key]
				if ok {
					o = was
				}
				if looked[key] < looks {
					looked[key]++
					o.add(state.SelectionEffects(g, st, seat, mv).Puts)
				}
				seen[key] = o
			}
			mv := legal[rng.Intn(len(legal))]
			res, err := state.Apply(g, st, seat, mv)
			if err != nil {
				return Game{}, fmt.Errorf("%s: %s: %w", g.Definition.ID, state.FormatMove(g, mv), err)
			}
			if res.GameEnded {
				break
			}
			st, seat = res.NewState, res.NextImpulseSeat
		}
	}
	out := Game{Pieces: []string{}, Selections: []Offer{}}
	for id := range g.Definition.Pieces {
		out.Pieces = append(out.Pieces, id)
	}
	slices.Sort(out.Pieces)
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		out.Selections = append(out.Selections, seen[key])
	}
	return out, nil
}

func offer(g *catalog.CompiledGame, mv state.Selection) Offer {
	o := Offer{Action: mv.Action, Piece: mv.Piece, From: mv.From != "", To: mv.To != ""}
	for _, gesture := range state.Gestures(g, mv) {
		// A count says how many, never what.
		if gesture.Kind != state.GesturePos && gesture.Kind != state.GestureCount {
			o.Choices = append(o.Choices, gesture.Value)
		}
	}
	return o
}

// add notes what arrives by the selection at one more place.
func (o *Offer) add(puts []state.Arrival) {
	if puts == nil {
		return
	}
	kinds := append([]string{}, o.Puts...)
	for _, a := range puts {
		kinds = append(kinds, a.Piece)
	}
	slices.Sort(kinds)
	o.Puts = slices.Compact(kinds)
}

// write writes the file with a line for each selection, so that a change of it
// reads as what changed.
func write(w io.Writer, played Played) error {
	ids := make([]string, 0, len(played.Games))
	for id := range played.Games {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var b strings.Builder
	line := func(v any) string {
		doc, err := json.Marshal(v)
		if err != nil {
			panic(err) // strings, lists of them and booleans alone
		}
		return string(doc)
	}
	fmt.Fprintf(&b, "{\n  \"engine\": %s,\n  \"games\": {", line(played.Engine))
	for i, id := range ids {
		game := played.Games[id]
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "\n    %s: {\n      \"pieces\": %s,\n      \"selections\": [", line(id), line(game.Pieces))
		for j, o := range game.Selections {
			if j > 0 {
				b.WriteByte(',')
			}
			b.WriteString("\n        " + line(o))
		}
		b.WriteString("\n      ]\n    }")
	}
	b.WriteString("\n  }\n}\n")
	_, err := io.WriteString(w, b.String())
	return err
}
