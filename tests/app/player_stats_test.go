package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/internal/auth"
)

// councilOver has @ana claim North in a game of Council and resign, has it read for her statistics, and returns its
// room. The others take the seats body leaves open, in turn.
func councilOver(t *testing.T, a *app.App, ana *browser, body map[string]any, others ...*browser) string {
	t.Helper()
	body["game_def_id"], body["player_name"], body["seat"] = "test-council", "ana", 1
	var created struct {
		createGameResponse
		SeatCode string `json:"seat_code"`
	}
	if code := ana.do("POST", "/api/games", body, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	for i, b := range others {
		name := []string{"bob", "cara", "dan"}[i]
		if code := b.do("POST", "/api/games/"+created.RoomCode+"/join", map[string]any{"player_name": name, "seat_code": created.SeatCode}, nil); code != 200 {
			t.Fatalf("%s joins: %d", name, code)
		}
	}
	if code := ana.do("POST", "/api/games/"+created.RoomCode+"/moves", map[string]any{"player_name": "ana", "notation": "claim@north"}, nil); code != 200 {
		t.Fatalf("claim: %d", code)
	}
	if code := ana.do("POST", "/api/games/"+created.RoomCode+"/resign", map[string]any{"player_name": "ana"}, nil); code != 200 {
		t.Fatalf("resign: %d", code)
	}
	a.Manager().RecordSummaries(context.Background())
	return created.RoomCode
}

// Anybody may read a player's statistics, a guest too; only the player is told
// where the games are, and nobody who the others were (ADR 0188).
func TestPlayerStats_ThroughTheAPI(t *testing.T) {
	a, base := membersServer(t)
	ana, bob, cara, dan := member(t, a, base, "ana"), member(t, a, base, "bob"), member(t, a, base, "cara"), member(t, a, base, "dan")
	room := councilOver(t, a, ana, map[string]any{"invite_only": true}, bob, cara, dan)

	read := func(b *browser, path string, want int) string {
		t.Helper()
		var raw json.RawMessage
		if code := b.do("GET", path, nil, &raw); code != want {
			t.Fatalf("%s: %d, want %d: %s", path, code, want, raw)
		}
		return string(raw)
	}
	report := "/api/players/ana/stats?game_def_id=test-council"
	if got := read(ana, report, 200); !strings.Contains(got, room) || !strings.Contains(got, `"claims":1`) {
		t.Errorf("her own: %s", got)
	}
	for who, b := range map[string]*browser{"@bob": bob, "a guest": newBrowser(t, base)} {
		got := read(b, report, 200)
		if !strings.Contains(got, `"claims":1`) || !strings.Contains(got, `"games":1`) {
			t.Errorf("%s reads %s", who, got)
		}
		for _, private := range []string{room, "bob", "cara", "dan"} {
			if strings.Contains(got, private) {
				t.Errorf("%s is told %q: %s", who, private, got)
			}
		}
	}
	if got := read(bob, "/api/players/ana/stats", 200); !strings.Contains(got, `"game_def_id":"test-council"`) || strings.Contains(got, `"report"`) {
		t.Errorf("the games there are statistics of: %s", got)
	}
	read(bob, "/api/players/nobody/stats", 404)
	read(bob, "/api/players/ana/stats?game_def_id=hex-11", 404)
	read(bob, "/api/players/ana/stats?game_def_id=nothing", 404)
	read(bob, report+"&opponents=bob", 400)
}

// A signed-in player has a Player Stats tab in the setup of a game that has
// them, a guest has none, and the report is on the player's page for anybody.
func TestWebPlayerStats_TheTabAndThePlayersPage(t *testing.T) {
	a, base := membersServer(t)
	anaB := member(t, a, base, "ana")
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	guest, cancelGuest := newChromedpContext(t, 120*time.Second)
	defer cancelGuest()
	signInChrome(t, ctx, base, anaB.cookie(auth.SessionCookie))
	const (
		offered = `!document.getElementById("setup-tab-stats").hidden`
		text    = `document.getElementById("setup-stats").textContent`
		facts   = `document.querySelector("#setup-stats .player-stats-figures")`
	)
	open := func(ctx context.Context, url string) {
		t.Helper()
		if err := runSteps(ctx, stepViewport(1200, 900), stepNavigate(base+url)); err != nil {
			t.Fatal(err)
		}
	}
	open(ctx, "/?game=test-council")
	waitJS(t, ctx, "the tab", offered, 20*time.Second)
	clickSel(t, ctx, "#setup-tab-stats")
	waitJS(t, ctx, "the line for no games", text+`.includes("No finished games of this one yet.") && !`+facts+` && document.querySelector("#setup-stats .player-stats-filters").hidden`, 10*time.Second)

	room := councilOver(t, a, anaB, map[string]any{"seat_bots": map[string]string{"2": "random", "3": "random", "4": "random"}})
	clickSel(t, ctx, "#setup-tab-new")
	clickSel(t, ctx, "#setup-tab-stats")
	waitJS(t, ctx, "the report", facts, 10*time.Second)
	if !evalBool(t, ctx, `document.querySelector("#setup-stats a[href='/game/`+room+`']") !== null`) {
		t.Error("her own report does not lead to the game")
	}
	// The chart of her factions has a table behind it, and the bot is named.
	if !evalBool(t, ctx, `(() => {
		const chart = document.querySelector("#setup-stats .player-stats-bars").closest(".player-stats-chart");
		return chart.firstElementChild.getAttribute("aria-hidden") === "true" && chart.querySelector("details th[scope=row]").textContent === "Crow";
	})()`) {
		t.Error("the favorite factions have no table")
	}
	// A chart of lines leaves out the round that few games reached, and its table does not.
	if got, want := evalString(t, ctx, `(() => {
		const chart = document.querySelector("#setup-stats svg.chart").closest(".player-stats-chart");
		const row = (tr) => [...tr.children].map((x) => x.textContent).join(" ");
		return [chart.firstElementChild.getAttribute("aria-hidden"), chart.querySelector(".legend").textContent, chart.querySelectorAll("circle").length, ...[...chart.querySelectorAll("tr")].map(row)].join("|");
	})()`), "true|MadeLost|3|Round Made Made · Games Lost Lost · Games|1 1 14 0 1|2 3 2 – 0|3 10 1 – 0"; got != want {
		t.Errorf("the lines: %s, want %s", got, want)
	}
	if !evalBool(t, ctx, text+`.includes("Random")`) {
		t.Error("the bot is not named")
	}
	pick := func(name, value string) {
		t.Helper()
		if !evalBool(t, ctx, `(() => { const s = document.querySelector("#setup-stats select[name=`+name+`]"); s.value = "`+value+`"; s.dispatchEvent(new Event("change")); return s.value === "`+value+`"; })()`) {
			t.Fatalf("%s cannot be %s", name, value)
		}
	}
	pick("opponents", "people")
	waitJS(t, ctx, "no game against people", text+`.includes("No finished games match.")`, 10*time.Second)
	pick("opponents", "bots")
	pick("faction", "crow")
	waitJS(t, ctx, "the game as the Crow against bots", facts, 10*time.Second)

	// Another game of the page's has none.
	open(ctx, "/?game=hex-11")
	waitJS(t, ctx, "Hex", `document.getElementById("setup-title").textContent.includes("Hex")`, 20*time.Second)
	settled(t, ctx)
	if evalBool(t, ctx, offered) {
		t.Error("the tab is offered for a game without statistics")
	}

	open(guest, "/?game=test-council")
	waitJS(t, guest, "Council", `document.getElementById("setup-title").textContent.includes("Council")`, 20*time.Second)
	settled(t, guest)
	if evalBool(t, guest, offered) {
		t.Error("the tab is offered to a guest")
	}
	// On a phone, in the pseudo-locale: nothing is wider than the screen, and every word is the catalog's.
	if err := runSteps(guest, stepMobileViewport(390, 844), stepEval(`document.cookie = "bingle_lang=en-XA; path=/"; true`), stepNavigate(base+"/players/ana")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, guest, "the report on her page", `document.querySelector("#player-stats .player-stats-figures")`, 20*time.Second)
	if evalBool(t, guest, `document.querySelector("#player-stats a") !== null`) {
		t.Error("a guest is led to her game")
	}
	if evalBool(t, guest, `document.documentElement.scrollWidth > document.documentElement.clientWidth`) {
		t.Error("the page is wider than a phone")
	}
	learnContent(t, guest)
	if got := evalString(t, guest, plainEnglish+`("#player-stats-box")`); got != "" {
		t.Errorf("not translated: %s", got)
	}
}
