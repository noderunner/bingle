package state_test

import (
	"testing"

	"github.com/noderunner/bingle/internal/engine/catalog"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/games/solitaire"
	"github.com/noderunner/bingle/internal/games/tak"
)

const (
	notationBoard = `{"generator": {"type":"grid","width":4,"height":4,"adjacency":"orthogonal8","labels":"algebraic"}}`
	notationPlace = `{"id":"place","type":"place","pieces":["p"],"source":"supply"}`
	notationMove  = `{"id":"move","type":"slide","pieces":["p"]}`
	notationSlide = `{"id":"move","type":"slide","pieces":["p"],"then":{"type":"shoot","piece":"q"}}`
	notationCards = `{"decks":{"move":{"extra":[{"id":"ox","label":"ox","moves":[[0,1]]},{"id":"eel","label":"eel","moves":[[0,1]]}]}},
		"zones":[{"id":"deck","scope":"table","visibility":"all"},{"id":"hand","scope":"seat","visibility":"all"},{"id":"side","scope":"table","visibility":"all"}]}`
	notationCardMove = `{"id":"move","type":"card-move","hand":"hand","pieces":["p"],"pass_on":"side","stuck":"spend"}`
)

// notationDoc is a small game on a 4x4 grid with the given actions and
// extra top-level members.
func notationDoc(actions, extra string) string {
	return `{
		"id": "n", "name": "N",
		"board": ` + notationBoard + `,
		"seats": [{"seat":1,"color":"white","forward":"N"},{"seat":2,"color":"black","forward":"S"}],
		"pieces": {"p": {}, "q": {}},
		"setup": [{"position":"a1","piece":"p","color":"white"},{"position":"d4","piece":"p","color":"black"}],
		"turn_order": {"type":"round-robin","seats":[1,2]},
		"actions": [` + actions + `],
		"win_condition": {"type":"none"}` + extra + `}`
}

func notationGame(t *testing.T, doc string) *catalog.CompiledGame {
	t.Helper()
	cat := catalog.NewCatalog()
	if err := cat.Register("n", []byte(doc), nil); err != nil {
		t.Fatalf("Register: %v", err)
	}
	g, _ := cat.Get("n")
	return g
}

func moduleGame(t *testing.T, mod catalog.Module, id string) *catalog.CompiledGame {
	t.Helper()
	cat := catalog.NewCatalog()
	if err := cat.RegisterModule(mod); err != nil {
		t.Fatalf("RegisterModule(%s): %v", mod.ID, err)
	}
	g, ok := cat.Get(id)
	if !ok {
		t.Fatalf("no game %q", id)
	}
	return g
}

// Notation is stored in every record and sent by every client, bot and
// tutorial, so each refusal of ParseMove is pinned word for word, as is which
// form decides when a text could be read as several.
func TestParseMove_RefusesWithItsOwnWords(t *testing.T) {
	place := notationGame(t, notationDoc(notationPlace, ""))
	move := notationGame(t, notationDoc(notationMove, ""))
	slide := notationGame(t, notationDoc(notationSlide, ""))
	cards := notationGame(t, notationDoc(notationCardMove, `, "cards": `+notationCards+`,
		"deal": [{"shuffle":"deck"},{"from":"deck","to":"hand","each":1,"face":"up"}]`))
	ptn := moduleGame(t, tak.Module(), "tak-5x5")
	patience := moduleGame(t, solitaire.Module(), "solitaire")

	cases := []struct {
		name string
		game *catalog.CompiledGame
		text string
		want string
	}{
		{"empty", place, "", `state: empty move`},
		{"only annotation marks", place, "  !?'* ", `state: empty move`},
		{"patience before the words", patience, "swap", `state: cannot read "swap" as a move (from-to, draw, recycle, deal or finish)`},
		{"no swap", place, "SWAP", `state: this game has no swap action`},
		{"no done", place, "Done", `state: this game's turn is one selection: there is nothing to end with done`},
		{"no pass", place, "pass", `state: this game has no pass action`},
		{"the words before PTN", ptn, "pass", `state: this game has no pass action`},
		{"PTN unknown square", ptn, "f6", `state: unknown square "f6"`},
		{"PTN unknown piece code", ptn, "Xa1", `state: unknown piece code "X" in "Xa1"`},
		{"PTN bad carry count", ptn, "0a1+", `state: bad carry count in "0a1+"`},
		{"PTN off the board", ptn, "a5+", `state: move "a5+" runs off the board`},
		{"card move without to", cards, " ox:a1 ", `state: cannot read " ox:a1 " as a card move (card:from-to)`},
		{"card move off the board", cards, "ox:a1-z9", `state: cannot read "ox:a1-z9" as a card move (card:from-to)`},
		{"placement on no square", place, "p@z9", `state: unknown position "z9"`},
		{"placement: the square before the action", move, "p@z9", `state: unknown position "z9"`},
		{"placement without a place action", move, "p@a1", `state: game has no place action`},
		{"slide and aim", slide, "a1-z9/b2!", `state: cannot parse slide "a1-z9/b2!" (expected from-to/aim)`},
		{"slide and aim before stack", slide, "a1-b1/2", `state: cannot parse slide "a1-b1/2" (expected from-to/aim)`},
		{"stack from no square", place, "z9/2>a2", `state: unknown position "z9"`},
		{"stack count", place, "a1/x>a2", `state: bad stack move "a1/x>a2": count "x"`},
		{"stack onto no square", place, "a1/2>z9:1", `state: unknown position "z9"`},
		{"stack drop", place, "a1/2>a2:y", `state: bad stack move "a1/2>a2:y": drop "y"`},
		{"stack without a stack action", place, "a1/2>a2:2", `state: game has no move-stack action`},
		{"jump without a jump action", move, "a1xb2", `state: cannot parse move "a1xb2" in this game's notation`},
		{"nothing", move, " a1-z9 ", `state: cannot parse move " a1-z9 " in this game's notation`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mv, err := state.ParseMove(c.game, c.text)
			if err == nil {
				t.Fatalf("ParseMove(%q) = %+v, want error %q", c.text, mv, c.want)
			}
			if err.Error() != c.want {
				t.Errorf("ParseMove(%q) error\n got %q\nwant %q", c.text, err.Error(), c.want)
			}
		})
	}
}
