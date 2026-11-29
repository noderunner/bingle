// Package dicechess ships Grand Dice Chess, by Vadrya Pokshtya (2022), with
// the designer's permission: chess's pieces on a 12×12 board, four kings a
// side, and four dice a turn that say which kinds of piece may move. There is
// no check: the side that takes all four of the other's kings wins.
//
// The rules are a Go state.Ruleset (dice, and moves for each of them, are not
// things the DSL says); grand-dice-chess.yaml describes the board, the seats
// and the pieces. The dice come from a generator kept in the position, hidden
// from every view and thrown when a turn ends, so Legal and Apply stay pure
// (ADR 0170).
package dicechess

import (
	"embed"
	"io/fs"
	"sync"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/dsl"
	"github.com/noderunner/bingle/internal/web/look"
)

//go:embed grand-dice-chess.yaml web.yaml
var definitionFS embed.FS

// definition is the definition as JSON, converted once.
var definition = sync.OnceValue(func() []byte { return dsl.MustLoad(definitionFS, "grand-dice-chess.yaml") })

//go:embed guide
var guideFS embed.FS

// Module returns Grand Dice Chess's catalog.Module.
func Module() catalog.Module {
	sub, err := fs.Sub(guideFS, "guide")
	if err != nil {
		panic(err)
	}
	return catalog.Module{ID: "grand-dice-chess", Definition: definition(), Rules: New(), Assets: sub, Web: look.MustLoad(definitionFS)}
}
