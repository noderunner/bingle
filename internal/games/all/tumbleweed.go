//go:build !no_tumbleweed

package all

import (
	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/games/registry"
	"github.com/noderunner/bingle/internal/games/tumbleweed"
)

func init() {
	registry.Register("tumbleweed", func() []catalog.Module { return []catalog.Module{tumbleweed.Module()} })
}
