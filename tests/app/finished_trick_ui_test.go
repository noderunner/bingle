package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

// trickState is what the public position of a game of the Tricks fixture says of its tricks.
type trickState struct {
	ImpulseSeat int `json:"impulse_seat"`
	State       struct {
		Ext struct {
			Trump string `json:"trump"`
			Plays []struct {
				Seat int    `json:"seat"`
				Card string `json:"card"`
			} `json:"plays"`
			View struct {
				Table []struct {
					ID    string `json:"id"`
					Cards []struct {
						ID string `json:"id"`
					} `json:"cards"`
					From    string `json:"from"`
					TakenBy int    `json:"taken_by"`
				} `json:"table"`
			} `json:"view"`
		} `json:"ext"`
	} `json:"state"`
}

func readTricks(t *testing.T, baseURL, room string) trickState {
	t.Helper()
	var st trickState
	if code := doJSON(t, "GET", baseURL+"/api/games/"+room+"/state", nil, &st); code != 200 {
		t.Fatalf("state: %d", code)
	}
	return st
}

// lastTrick is the finished trick of the position: its cards, joined, and who took it.
func lastTrick(t *testing.T, st trickState) (string, string) {
	t.Helper()
	for _, z := range st.State.Ext.View.Table {
		if z.ID == "last" {
			if z.From != "trick" || z.TakenBy < 1 {
				t.Fatalf("the last trick comes from %q, taken by seat %d", z.From, z.TakenBy)
			}
			var ids []string
			for _, c := range z.Cards {
				ids = append(ids, c.ID)
			}
			return strings.Join(ids, ","), trickSeats[z.TakenBy-1]
		}
	}
	t.Fatal("no last trick")
	return "", ""
}

var trickSeats = []string{"North", "East", "South", "West"}

// trickPlayers gives the name of each seat's player.
func trickPlayers(t *testing.T, baseURL, room string) map[int]string {
	t.Helper()
	var g struct {
		Seats []struct {
			Seat int    `json:"seat"`
			Name string `json:"name"`
		} `json:"seats"`
	}
	doJSON(t, "GET", baseURL+"/api/games/"+room, nil, &g)
	names := map[int]string{}
	for _, s := range g.Seats {
		names[s.Seat] = s.Name
	}
	return names
}

// playCards plays the first legal card of whoever is on impulse, n times over, and waits
// until the page has every move.
func playCards(t *testing.T, ctx context.Context, baseURL, room string, n int) {
	t.Helper()
	names := trickPlayers(t, baseURL, room)
	for range n {
		seat := readTricks(t, baseURL, room).ImpulseSeat
		if code, out := moveNotation(t, baseURL, room, names[seat], firstCard(t, baseURL, room)); code != 200 {
			t.Fatalf("%s's card: %d %v", names[seat], code, out)
		}
	}
	waitTaken(t, ctx, baseURL, room)
	settlePace(t, ctx)
}

// waitTaken waits until the page has every selection played.
func waitTaken(t *testing.T, ctx context.Context, baseURL, room string) {
	t.Helper()
	var moves []struct {
		Selections []json.RawMessage `json:"selections"`
	}
	doJSON(t, "GET", baseURL+"/api/games/"+room+"/moves", nil, &moves)
	rows := 0
	for _, m := range moves {
		rows += max(1, len(m.Selections))
	}
	waitJS(t, ctx, "every card taken", fmt.Sprintf(`window.bingleTest.taken() === %d`, rows), 10*time.Second)
}

func firstCard(t *testing.T, baseURL, room string) string {
	t.Helper()
	var legal struct {
		Options []struct {
			Notation string `json:"notation"`
		} `json:"options"`
	}
	doJSON(t, "GET", baseURL+"/api/games/"+room+"/selections", nil, &legal)
	if len(legal.Options) == 0 {
		t.Fatal("no card to play")
	}
	return legal.Options[0].Notation
}

func settlePace(t *testing.T, ctx context.Context) {
	t.Helper()
	evalStringAwait(t, ctx, `window.bingleTest.pace.settled().then(() => "ok")`)
}

func advancePace(t *testing.T, ctx context.Context, ms int) {
	t.Helper()
	evalString(t, ctx, fmt.Sprintf(`window.bingleTest.clock.advance(%d); "ok"`, ms))
	settlePace(t, ctx)
}

// countFetches counts the requests a page has under way.
const countFetches = `
	window.fetching = 0;
	const plainFetch = window.fetch;
	window.fetch = (...args) => { window.fetching++; return plainFetch(...args).finally(() => window.fetching--); };`

// settled waits until the page has drawn what it has to: nothing it asked the server for is
// under way (the page must have countFetches), and its document has stood still for a moment.
// A page that never stands still is looked at after five seconds all the same.
func settled(t *testing.T, ctx context.Context) {
	t.Helper()
	evalStringAwait(t, ctx, `(async () => {
		const began = performance.now();
		let changed = began;
		const watch = new MutationObserver(() => (changed = performance.now()));
		watch.observe(document, { subtree: true, childList: true, characterData: true, attributes: true });
		while (performance.now() - began < 5000 && (window.fetching || performance.now() - changed < 80)) await new Promise((ok) => setTimeout(ok, 10));
		watch.disconnect();
		return "ok";
	})()`)
}

// waitLive waits until the page's socket has said who is connected, and for the load that
// may follow it, which would hold nothing.
func waitLive(t *testing.T, ctx context.Context) {
	t.Helper()
	waitJS(t, ctx, "the live page", `document.querySelector(".seat-strip.disconnected") !== null`, 15*time.Second)
	evalStringAwait(t, ctx, `(async () => {
		for (let quiet = 0; quiet < 15; quiet = window.fetching ? 0 : quiet + 1) await new Promise((ok) => setTimeout(ok, 20));
		return "ok";
	})()`)
}

// shownTrick is what the middle of the table shows: "<cards of the trick>|<who is marked>|
// <captions>|<rows of the last trick>".
func shownTrick(t *testing.T, ctx context.Context) string {
	t.Helper()
	return evalString(t, ctx, `(() => {
		const z = document.querySelector('#card-table .ct-center .zone[data-zone="trick"]');
		const cards = z ? [...z.querySelectorAll(".pcard.face")].map((c) => c.dataset.card).join() : "none";
		const took = z ? [...z.querySelectorAll(".pc-slot.took")].map((c) => c.querySelector(".pc-caption").title + " " + c.querySelector(".pc-star").getAttribute("aria-label")).join() : "";
		return [cards, took, z ? z.querySelectorAll(".pc-caption").length : 0, document.querySelectorAll('#card-table .zone-last').length].join("|");
	})()`)
}

func heldTrick(t *testing.T, st trickState) string {
	t.Helper()
	cards, taker := lastTrick(t, st)
	return cards + "|" + taker + " " + taker + " took the trick|4|0"
}

func wantTrick(t *testing.T, ctx context.Context, what, want string) {
	t.Helper()
	if got := shownTrick(t, ctx); got != want {
		t.Errorf("%s: the table shows %q, want %q", what, got, want)
	}
}

// A finished trick stays where it was played, with who took it, until the next move is
// shown, a gap has passed or a click, as a spectator sees it; it is not held on a load,
// nor at "At once" (ADR 0182).
func TestWebFinishedTrick_StaysUntilTheNextMove(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room := tricksTable(t, baseURL, "test-tricks", 4)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepAddScript(paceScript("normal")+countFetches)); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, ctx, baseURL, room, "test-tricks", "Zed")
	waitLive(t, ctx)

	// The trick and the lead of the next: each card in turn, the trick whole for a gap.
	playCards(t, ctx, baseURL, room, 4)
	first := readTricks(t, baseURL, room)
	playCards(t, ctx, baseURL, room, 1)
	for evalInt(t, ctx, `window.bingleTest.pace.waiting()`) > 1 {
		advancePace(t, ctx, 800)
	}
	wantTrick(t, ctx, "the first trick", heldTrick(t, first))
	advancePace(t, ctx, 799)
	wantTrick(t, ctx, "799 ms later", heldTrick(t, first))
	advancePace(t, ctx, 1)
	lead := readTricks(t, baseURL, room).State.Ext.Plays
	if len(lead) != 1 {
		t.Fatalf("%d cards led", len(lead))
	}
	wantTrick(t, ctx, "the next lead", lead[0].Card+"||1|1")

	// Nothing behind it: held for the gap.
	advancePace(t, ctx, 5000)
	playCards(t, ctx, baseURL, room, 3)
	for evalInt(t, ctx, `window.bingleTest.pace.waiting()`) > 0 {
		advancePace(t, ctx, 800)
	}
	second := heldTrick(t, readTricks(t, baseURL, room))
	wantTrick(t, ctx, "the second trick", second)
	advancePace(t, ctx, 799)
	wantTrick(t, ctx, "the second trick, 799 ms later", second)
	advancePace(t, ctx, 1)
	wantTrick(t, ctx, "the second trick, a gap later", "||0|1")

	// A click ends it, and a load holds nothing.
	for _, how := range []string{"click", "load"} {
		advancePace(t, ctx, 5000)
		playCards(t, ctx, baseURL, room, 4)
		for evalInt(t, ctx, `window.bingleTest.pace.waiting()`) > 0 {
			advancePace(t, ctx, 800)
		}
		wantTrick(t, ctx, "before the "+how, heldTrick(t, readTricks(t, baseURL, room)))
		if how == "click" {
			clickSel(t, ctx, `#card-table .ct-center`)
		} else {
			openGameAs(t, ctx, baseURL, room, "test-tricks", "Zed")
		}
		wantTrick(t, ctx, "after the "+how, "||0|1")
	}

	off, cancelOff := newChromedpContext(t, 120*time.Second)
	defer cancelOff()
	if err := runSteps(off, stepAddScript(paceScript("off")+countFetches)); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, off, baseURL, room, "test-tricks", "Zed")
	waitLive(t, off)
	playCards(t, off, baseURL, room, 4)
	wantTrick(t, off, "at once", "||0|1")
}

// trickOneShort plays a new game of four people until the last card of a trick, followed by
// another, can be played so that the one who plays it takes the trick (lastTakes), or
// another does. It gives the room, the taker and that card.
func trickOneShort(t *testing.T, baseURL string, lastTakes bool) (string, int, string) {
	t.Helper()
	for range 10 {
		var created createGameResponse
		if code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": "test-tricks", "player_name": "Ann"}, &created); code != 200 {
			t.Fatalf("create: %d", code)
		}
		room := created.RoomCode
		for _, name := range []string{"Bob", "Cyd", "Dee"} {
			if code := doJSON(t, "POST", baseURL+"/api/games/"+room+"/join", map[string]any{"player_name": name}, nil); code != 200 {
				t.Fatalf("join: %d", code)
			}
		}
		taker, card := 0, ""
		fourths := 0
		playUntil(t, baseURL, room, func(moves []string) bool {
			if strings.HasPrefix(moves[0], "cross:") {
				return false
			}
			st := readTricks(t, baseURL, room)
			plays := st.State.Ext.Plays
			if len(plays) != 3 {
				return false
			}
			fourths++
			if fourths == 8 {
				return true // the hands' last trick: nobody leads after it
			}
			for _, m := range moves {
				who := takerOf(t, st, m)
				if (who == st.ImpulseSeat) == lastTakes {
					taker, card = who, m
					return true
				}
			}
			return false
		})
		if card != "" {
			return room, taker, card
		}
	}
	t.Fatal("no such trick in ten games")
	return "", 0, ""
}

// takerOf is who takes the trick if card is the last one played to it.
func takerOf(t *testing.T, st trickState, card string) int {
	t.Helper()
	plays := st.State.Ext.Plays
	led, _, _ := strings.Cut(plays[0].Card, "-")
	taker, best := 0, -1
	rank := func(card string, seat int) {
		suit, value, _ := strings.Cut(card, "-")
		v, err := strconv.Atoi(value)
		if err != nil {
			t.Fatalf("the card %q: %v", card, err)
		}
		if suit == st.State.Ext.Trump {
			v += 100
		} else if suit != led {
			return
		}
		if v > best {
			taker, best = seat, v
		}
	}
	for _, p := range plays {
		rank(p.Card, p.Seat)
	}
	rank(card, st.ImpulseSeat)
	return taker
}

// openTricksAt opens the game as a seat's player, at the pace Normal on a hand clock.
func openTricksAt(t *testing.T, ctx context.Context, baseURL, room string, seat int) {
	t.Helper()
	if err := runSteps(ctx, stepAddScript(paceScript("normal")+countFetches)); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, ctx, baseURL, room, "test-tricks", trickPlayers(t, baseURL, room)[seat])
	waitLive(t, ctx)
}

// leadThroughHold clicks a card of the player's hand, which plays it and ends the hold.
func leadThroughHold(t *testing.T, ctx context.Context) {
	t.Helper()
	card := evalString(t, ctx, `document.querySelector("#card-table .pc-btn.playable").dataset.card`)
	clickSel(t, ctx, `#card-table .pc-btn.playable`)
	waitJS(t, ctx, "the card led", fmt.Sprintf(`[...document.querySelectorAll('#card-table .zone[data-zone="trick"] .pcard.face')].map((c) => c.dataset.card).join() === %q`, card), 10*time.Second)
	wantTrick(t, ctx, "the lead", card+"||1|1")
}

// The player who takes a trick with a card played before the last sees it held, and a click
// on a card of their hand leads it and ends the hold.
func TestWebFinishedTrick_TheTakerLeadsThroughIt(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room, taker, card := trickOneShort(t, baseURL, false)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	openTricksAt(t, ctx, baseURL, room, taker)
	names := trickPlayers(t, baseURL, room)
	if code, out := moveNotation(t, baseURL, room, names[readTricks(t, baseURL, room).ImpulseSeat], card); code != 200 {
		t.Fatalf("the last card: %d %v", code, out)
	}
	waitTaken(t, ctx, baseURL, room)
	waitJS(t, ctx, "a card to lead", `document.querySelector("#card-table .pc-btn.playable") !== null`, 10*time.Second)
	wantTrick(t, ctx, "the trick taken", heldTrick(t, readTricks(t, baseURL, room)))
	leadThroughHold(t, ctx)
}

// The player whose own last card takes the trick leads in the same impulse: the trick is
// held while that move is pending, and ends as any hold does.
func TestWebFinishedTrick_OnesOwnLastCard(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room, taker, card := trickOneShort(t, baseURL, true)
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	openTricksAt(t, ctx, baseURL, room, taker)
	before := readTricks(t, baseURL, room)
	var ids []string
	for _, p := range before.State.Ext.Plays {
		ids = append(ids, p.Card)
	}
	label := trickSeats[taker-1]
	held := strings.Join(append(ids, card), ",") + "|" + label + " " + label + " took the trick|4|0"
	own := fmt.Sprintf(`#card-table .pc-btn.playable[data-type="%s"]`, card)
	waitJS(t, ctx, "the last card to play", fmt.Sprintf(`document.querySelector(%q) !== null`, own), 10*time.Second)
	clickSel(t, ctx, own)
	waitJS(t, ctx, "the last card played", `document.querySelector("#card-table .pc-slot.took") !== null && document.querySelector("#card-table .pc-btn.playable") !== null`, 10*time.Second)
	wantTrick(t, ctx, "one's own last card", held)
	advancePace(t, ctx, 799)
	wantTrick(t, ctx, "799 ms later", held)
	advancePace(t, ctx, 1)
	wantTrick(t, ctx, "a gap later", "||0|1")
	leadThroughHold(t, ctx)
}
