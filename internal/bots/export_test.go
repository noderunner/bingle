package bots

import (
	"context"

	"github.com/noderunner/bingle/internal/engine/catalog"
)

// SearchProbe watches a minimax search node by node (#480).
type SearchProbe = searchProbe

// SetSearchProbe gives each minimax search from now on the probe newProbe
// makes for it (nil: none). Set it before searching, never during.
func SetSearchProbe(newProbe func(ctx context.Context, game *catalog.CompiledGame) SearchProbe) {
	newSearchProbe = newProbe
}
