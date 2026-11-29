// Package tumbleweed ships Tumbleweed (Mike Zapawa, 2020), with the designer's
// leave: a placement game on a hexagon of hexes where a new stack is as high
// as the stacks of its colour that see its hex, and takes any lower stack it
// lands on. The player who holds more of the board when neither will play on
// wins.
//
// The rules are a Go state.Ruleset (line of sight, heights that depend on it,
// and the score are none of them expressible in the JSON DSL), as Little
// Golem plays them; tumbleweed.yaml describes the board, the two seats, the
// neutral colour and the one kind of token. There are no secrets and no
// chance.
package tumbleweed

import (
	"embed"
	"io/fs"
	"sync"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/web/look"
)

//go:embed tumbleweed.yaml web.yaml
var definitionFS embed.FS

// definition is the definition as JSON, converted once.
var definition = sync.OnceValue(func() []byte { return dsl.MustLoad(definitionFS, "tumbleweed.yaml") })

//go:embed guide
var guideFS embed.FS

// Module returns Tumbleweed's catalog.Module.
func Module() catalog.Module {
	sub, err := fs.Sub(guideFS, "guide")
	if err != nil {
		panic(err)
	}
	return catalog.Module{ID: "tumbleweed", Definition: definition(), Rules: New(), Assets: sub, Web: look.MustLoad(definitionFS)}
}
