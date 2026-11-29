//go:build !no_dicechess

package all

import (
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/games/dicechess"
	"github.com/noderunner/bingle/internal/games/registry"
)

func init() {
	registry.Register("dicechess", func() []catalog.Module { return []catalog.Module{dicechess.Module()} })
}
