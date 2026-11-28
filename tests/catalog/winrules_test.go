package catalog_test

import (
	"strings"
	"testing"

	"github.com/noderunner/bingle/internal/engine/catalog"
)

const (
	gridBoard     = `{"generator": {"type":"grid","width":4,"height":4,"adjacency":"orthogonal4","labels":"algebraic"}}`
	hexBoard      = `{"generator": {"type":"hexhex","size":3}}`
	explicitBoard = `{"positions": [{"id":"p1"},{"id":"p2"}], "edges": [{"from":"p1","to":"p2"}]}`
	placeAction   = `{"id":"place","type":"place","pieces":["p"],"source":"supply"}`
	passAction    = `{"id":"pass","type":"pass"}`
)

// winDoc is a small placement game on the given board, with the given
// actions, extra top-level members and win condition.
func winDoc(board, actions, extra, win string) string {
	return `{
		"id": "w", "name": "W",
		"board": ` + board + `,
		"seats": [{"seat":1,"color":"white"},{"seat":2,"color":"black"}],
		"pieces": {"p": {"tags":["t"]}, "q": {}},
		"turn_order": {"type":"round-robin","seats":[1,2]},
		"actions": [` + actions + `],
		"win_condition": ` + win + extra + `}`
}

func winRules(rules ...string) string {
	return `{"type":"rules","rules":[` + strings.Join(rules, ",") + `]}`
}

// Pack authors and tests match on these texts, so each refusal of a win
// condition is pinned word for word, as is which check decides when a
// rule breaks several.
func TestRegister_RefusesBadWinRulesWithTheirOwnWords(t *testing.T) {
	g := func(win string) string { return winDoc(gridBoard, placeAction, "", win) }
	h := func(win string) string { return winDoc(hexBoard, placeAction, "", win) }
	tooManyOf := `"left"` + strings.Repeat(`,"right"`, 32)
	cases := []struct {
		name, doc, want string
	}{
		{"none takes no rules", g(`{"type":"none","rules":[{"type":"line","length":3}]}`),
			`catalog: win_condition.type "none" does not take rules`},
		{"callback takes no rules", g(`{"type":"callback","rules":[{"type":"line","length":3}]}`),
			`catalog: win_condition.type "callback" does not take rules`},
		{"rules needs a rule", g(`{"type":"rules"}`),
			`catalog: win_condition.type "rules" needs at least one rule`},
		{"unknown seat", g(winRules(`{"type":"line","length":3,"seat":9}`)),
			`catalog: win rule 0 references unknown seat 9`},
		{"unknown result", g(winRules(`{"type":"line","length":3}`, `{"type":"line","length":3,"result":"tie"}`)),
			`catalog: win rule 1 has unknown result "tie" (use "win" or "lose")`},
		{"result on an end rule", g(winRules(`{"type":"end","when":["board-full"],"result":"lose","decide":{"type":"draw"}}`)),
			`catalog: win rule 0: "result" does not apply to end rules (use decide)`},
		{"ring on a grid", g(winRules(`{"type":"ring"}`)),
			`catalog: win rule 0 (ring) requires a hex board`},
		{"ring unknown tag", h(winRules(`{"type":"ring","tag":"ghost"}`)),
			`catalog: win rule 0 references tag "ghost" that no piece carries`},
		{"ring unknown piece", h(winRules(`{"type":"ring","piece":"ghost"}`)),
			`catalog: win rule 0 references unknown piece "ghost"`},
		{"connect of and regions", g(winRules(`{"type":"connect","of":["left","right"],"touch":2,"regions":[["top","bottom"]]}`)),
			`catalog: win rule 0 (connect) uses either regions or of/touch, not both`},
		{"connect of too many", g(winRules(`{"type":"connect","of":[` + tooManyOf + `],"touch":2}`)),
			`catalog: win rule 0 (connect) lists too many regions (at most 32)`},
		{"connect touch too high", g(winRules(`{"type":"connect","of":["left","right"],"touch":3}`)),
			`catalog: win rule 0 (connect) needs 2 <= touch <= 2 (the number of listed regions)`},
		{"connect touch too low", g(winRules(`{"type":"connect","of":["left","right","top"],"touch":1}`)),
			`catalog: win rule 0 (connect) needs 2 <= touch <= 3 (the number of listed regions)`},
		{"connect of unknown region", g(winRules(`{"type":"connect","of":["left","moon"],"touch":2}`)),
			`catalog: win rule 0 references unknown region "moon"`},
		{"connect of unknown tag", g(winRules(`{"type":"connect","of":["left","right"],"touch":2,"tag":"ghost"}`)),
			`catalog: win rule 0 references tag "ghost" that no piece carries`},
		{"connect without regions", g(winRules(`{"type":"connect"}`)),
			`catalog: win rule 0 (connect) needs regions`},
		{"connect regions not pairs", g(winRules(`{"type":"connect","regions":[["left","right","top"]]}`)),
			`catalog: win rule 0 (connect) region groups must be pairs`},
		{"connect regions unknown region", g(winRules(`{"type":"connect","regions":[["left","nowhere"]]}`)),
			`catalog: win rule 0 references unknown region "nowhere"`},
		{"connect regions unknown piece", g(winRules(`{"type":"connect","regions":[["left","right"]],"piece":"ghost"}`)),
			`catalog: win rule 0 references unknown piece "ghost"`},
		{"line on a graph", winDoc(explicitBoard, placeAction, "", winRules(`{"type":"line","length":3}`)),
			`catalog: win rule 0 (line) requires a grid or hex board`},
		{"line too short", g(winRules(`{"type":"line","length":1}`)),
			`catalog: win rule 0 (line) needs length >= 2`},
		{"line unknown tag", g(winRules(`{"type":"line","length":3,"tag":"ghost"}`)),
			`catalog: win rule 0 references tag "ghost" that no piece carries`},
		{"absent unknown piece", g(winRules(`{"type":"absent","piece":"ghost","seat":1}`)),
			`catalog: win rule 0 (absent) references unknown piece "ghost"`},
		{"absent without a seat", g(winRules(`{"type":"absent","piece":"p"}`)),
			`catalog: win rule 0 (absent) needs the seat that wins`},
		{"absent of an unknown seat", g(winRules(`{"type":"absent","piece":"p","seat":1,"of_seat":9}`)),
			`catalog: win rule 0 (absent) counts the pieces of unknown seat 9`},
		{"pool unknown pool", g(winRules(`{"type":"pool","pool":"ghost","at_least":3}`)),
			`catalog: win rule 0 references unknown pool "ghost"`},
		{"pool without a threshold", winDoc(gridBoard, placeAction, `, "reserves": {"p": 3}`, winRules(`{"type":"pool","pool":"p"}`)),
			`catalog: win rule 0 (pool) needs at_least >= 1`},
		{"reach unknown region", g(winRules(`{"type":"reach","region":"nowhere"}`)),
			`catalog: win rule 0 references unknown region "nowhere"`},
		{"reach unknown tag", g(winRules(`{"type":"reach","region":"top","tag":"ghost"}`)),
			`catalog: win rule 0 references tag "ghost" that no piece carries`},
		{"end without a trigger", g(winRules(`{"type":"end","decide":{"type":"draw"}}`)),
			`catalog: win rule 0 (end) needs a "when" trigger`},
		{"ply-limit without plies", g(winRules(`{"type":"end","when":["ply-limit"],"decide":{"type":"draw"}}`)),
			`catalog: win rule 0 (ply-limit) needs plies >= 1`},
		{"passes without a count", winDoc(gridBoard, placeAction+","+passAction, "", winRules(`{"type":"end","when":["passes"],"decide":{"type":"draw"}}`)),
			`catalog: win rule 0 (passes) needs count >= 1`},
		{"passes without a pass action", g(winRules(`{"type":"end","when":["passes"],"count":2,"decide":{"type":"draw"}}`)),
			`catalog: win rule 0 uses the passes trigger but the game has no pass action`},
		{"end unknown trigger", g(winRules(`{"type":"end","when":["board-full","sunrise"],"decide":{"type":"draw"}}`)),
			`catalog: win rule 0 has unknown trigger "sunrise"`},
		{"end without decide", g(winRules(`{"type":"end","when":["board-full"]}`)),
			`catalog: win rule 0 (end) needs "decide"`},
		{"komi key not a seat number", g(winRules(`{"type":"end","when":["board-full"],"decide":{"type":"score","komi":{"white":6.5}}}`)),
			`catalog: win rule 0 komi key "white" is not a seat number`},
		{"komi unknown seat", g(winRules(`{"type":"end","when":["board-full"],"decide":{"type":"score","komi":{"9":6.5}}}`)),
			`catalog: win rule 0 komi references unknown seat 9`},
		{"most unknown tag", g(winRules(`{"type":"end","when":["board-full"],"decide":{"type":"most","tag":"ghost"}}`)),
			`catalog: win rule 0 references tag "ghost" that no piece carries`},
		{"most unknown piece", g(winRules(`{"type":"end","when":["board-full"],"decide":{"type":"most","piece":"ghost"}}`)),
			`catalog: win rule 0 references unknown piece "ghost"`},
		{"most unknown pool", g(winRules(`{"type":"end","when":["board-full"],"decide":{"type":"most","pool":"ghost"}}`)),
			`catalog: win rule 0 decides by unknown pool "ghost"`},
		{"most by pool and pieces", winDoc(gridBoard, placeAction, `, "reserves": {"p": 3}`, winRules(`{"type":"end","when":["board-full"],"decide":{"type":"most","pool":"p","piece":"p"}}`)),
			`catalog: win rule 0 decides by a pool and by pieces at once`},
		{"unknown decide type", g(winRules(`{"type":"end","when":["board-full"],"decide":{"type":"coin"}}`)),
			`catalog: win rule 0 has unknown decide type "coin"`},
		{"unknown rule type", g(winRules(`{"type":"teleport"}`)),
			`catalog: win rule 0 has unknown type "teleport"`},

		{"seat before result", g(winRules(`{"type":"line","length":3,"seat":9,"result":"tie"}`)),
			`catalog: win rule 0 references unknown seat 9`},
		{"result before type", g(winRules(`{"type":"teleport","result":"tie"}`)),
			`catalog: win rule 0 has unknown result "tie" (use "win" or "lose")`},
		{"tag before piece", g(winRules(`{"type":"line","length":3,"tag":"ghost","piece":"ghost"}`)),
			`catalog: win rule 0 references tag "ghost" that no piece carries`},
		{"the first bad rule", h(winRules(`{"type":"line","length":3}`, `{"type":"line","length":1}`, `{"type":"teleport"}`)),
			`catalog: win rule 1 (line) needs length >= 2`},
		{"touch before regions", g(winRules(`{"type":"connect","of":["left","moon"],"touch":5}`)),
			`catalog: win rule 0 (connect) needs 2 <= touch <= 2 (the number of listed regions)`},
		{"trigger before decide", g(winRules(`{"type":"end","when":["sunrise"]}`)),
			`catalog: win rule 0 has unknown trigger "sunrise"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := catalog.NewCatalog().Register("w", []byte(tc.doc), nil)
			if err == nil {
				t.Fatalf("Register accepted it; want %q", tc.want)
			}
			if got := err.Error(); got != tc.want {
				t.Errorf("error\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// What the catalog leaves to a ruleset, and a type it does not know, it
// takes as it is: an unknown type is refused when a move is applied.
func TestRegister_LeavesOtherWinConditionsAlone(t *testing.T) {
	for _, win := range []string{
		`{"type":"ruleset","rules":[{"type":"teleport"}]}`,
		`{"type":"sudden-death","rules":[{"type":"teleport"}]}`,
		`{"type":"none"}`,
		winRules(`{"type":"line","length":3}`, `{"type":"end","when":["board-full"],"decide":{"type":"score","komi":{"2":6.5}}}`),
	} {
		if err := catalog.NewCatalog().Register("w", []byte(winDoc(gridBoard, placeAction, "", win)), nil); err != nil {
			t.Errorf("%s: %v", win, err)
		}
	}
}
