//go:build ignore

// Command botreport says what each built-in bot's search does in a game, and
// what of it is out of line (internal/botreport, ADR 0183): the look before a
// batch. It takes about two minutes of one CPU.
//
//	go run scripts/botreport/main.go meridians
//	go run scripts/botreport/main.go -json -seed 7 hex-11 > hex.json
//	go run scripts/botreport/main.go -packs DIR pack-my-game-1.0.0
//
// Flags come before the game's id. -packs loads install packs as the server
// does (BINGLE_PACKS), and -tags private of go run adds a private build's games.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"os"
	"os/signal"

	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/internal/botreport"
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/wasmrules"
	"github.com/noderunner/bingle/internal/pack"
)

func main() {
	var (
		seed   = flag.Int64("seed", 1, "seed of the games and the searches")
		asJSON = flag.Bool("json", false, "print the report as JSON")
		cpus   = flag.Int("cpus", 1, "searches at once")
		deep   = flag.Bool("deep", false, "steadiness at 16 times the playouts too")
		packs  = flag.String("packs", "", "directory of install packs to load")
		iters  = flag.Int("iterations", 0, "playouts of an MCTS decision, in place of its second, so that every number but the times repeats")
	)
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: botreport [flags] GAME")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, flag.Arg(0), *packs, *asJSON, botreport.Options{
		Seed: *seed, Workers: *cpus, Deep: *deep, Iterations: *iters,
		Progress: func(stage string) { fmt.Fprintf(os.Stderr, "measuring %s\n", stage) },
	}); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, id, packs string, asJSON bool, o botreport.Options) error {
	cat := catalog.NewCatalog()
	for _, m := range app.BuiltinModules() {
		if err := cat.RegisterModule(m); err != nil {
			return err
		}
	}
	if packs != "" {
		logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
		rt, err := wasmrules.New(ctx, wasmrules.Options{Log: logger})
		if err != nil {
			return err
		}
		defer func() { _ = rt.Close(context.Background()) }()
		loaded, err := pack.Load(ctx, rt, packs, logger)
		if err != nil {
			return err
		}
		for _, p := range loaded {
			if err := cat.RegisterModule(p.Module); err != nil {
				return err
			}
		}
	}
	game, ok := cat.Get(id)
	if !ok {
		return fmt.Errorf("no game %q", id)
	}
	r, err := botreport.Make(ctx, game, o)
	if err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	}
	return r.Text(os.Stdout)
}
