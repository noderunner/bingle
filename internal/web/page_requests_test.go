package web

import (
	"io/fs"
	"path"
	"regexp"
	"testing"
)

// importsSharedAPI finds an import of api.js's api itself (as opposed to
// ApiError or gameTitle from the same module).
var importsSharedAPI = regexp.MustCompile(`import\s*\{[^}]*\bapi\b[^}]*\}\s*from\s*"\./api\.js"`)

// The game page's modules make their requests through game-state.js's api,
// which is bound to the page (nav.js's boundToPage): a module of the page
// that took api.js's own would let an answer for a game the player has left
// land in the next game's state during a call. Only game-state.js, which
// binds it, takes api.js's.
func TestGamePageModules_RequestThroughThePageBoundAPI(t *testing.T) {
	names, err := fs.Glob(staticFS, "static/js/game*.js")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) < 2 {
		t.Fatalf("found the game page's modules %v", names)
	}
	for _, name := range names {
		src, err := staticFS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		base := path.Base(name)
		got := importsSharedAPI.Match(src)
		if base == "game-state.js" {
			if !got {
				t.Errorf("%s does not bind api.js's api to the page", base)
			}
			continue
		}
		if got {
			t.Errorf("%s imports api from api.js: take it from game-state.js, which binds it to the page", base)
		}
	}
}
