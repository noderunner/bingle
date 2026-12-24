package app_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/auth"
)

// The home page is a fun fact over one tabbed card; the games, joining and
// the profile live behind the icons of the top bar.
func TestHomePage_IsTabbedAndTidy(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	if err := runSteps(ctx,
		stepNavigate(baseURL+"/"),
		stepWaitVisible(`.game-card[data-family="tak-5x5"]`),
	); err != nil {
		t.Fatal(err)
	}
	// What moved away.
	for _, gone := range []string{".hero", "#botwatch-card", "#import-card", "#my-games-card", "#puzzles-card", "main #join-game-form", ".tagline"} {
		if evalBool(t, ctx, fmt.Sprintf(`!!document.querySelector(%q)`, gone)) {
			t.Errorf("%s is still on the home page", gone)
		}
	}
	// The fun fact, in italics.
	if got := evalString(t, ctx, `document.getElementById("fun-fact").textContent`); len(got) < 40 {
		t.Errorf("fun fact = %q, want a sentence", got)
	}
	if got := evalString(t, ctx, `getComputedStyle(document.getElementById("fun-fact")).fontStyle`); got != "italic" {
		t.Errorf("fun fact font-style = %q, want italic", got)
	}
	// The tabs of the page itself, Games first. (The windows of the top bar
	// have tabs of their own, in their own tablists.)
	if got := evalString(t, ctx, `[...document.getElementById("tab-games").parentElement.querySelectorAll('[role="tab"]')].map((x) => x.firstChild.textContent.trim()).join("|")`); got != "Games|Puzzles|Analysis|Ratings|Tournaments|Global Chat" {
		t.Errorf("tabs = %q", got)
	}
	if !evalBool(t, ctx, `document.getElementById("tab-games").getAttribute("aria-selected") === "true" && document.getElementById("panel-puzzles").hidden`) {
		t.Error("the Games tab should be showing")
	}
	// The icons of the top bar.
	for _, id := range []string{"open-active-games", "open-join", "open-profile"} {
		if !evalBool(t, ctx, fmt.Sprintf(`!!document.getElementById(%q)`, id)) {
			t.Errorf("the top bar has no #%s", id)
		}
	}
	// No floating zoom/reset buttons on the previews of the maps.
	waitJS(t, ctx, "map preview", `document.querySelector('.game-card[data-family="test-council"] .game-card-preview svg')`, 20*time.Second)
	if n := evalInt(t, ctx, `document.querySelectorAll(".map-zoom").length`); n != 0 {
		t.Errorf("%d zoom button groups on the home page, want none", n)
	}
	// Tabs switch (with the keyboard too).
	clickSel(t, ctx, "#tab-puzzles")
	waitJS(t, ctx, "puzzles panel", `!document.getElementById("panel-puzzles").hidden && document.getElementById("panel-games").hidden`, 5*time.Second)
	clickSel(t, ctx, "#tab-chat")
	waitJS(t, ctx, "chat panel", `!document.getElementById("panel-chat").hidden && document.getElementById("global-chat-input")`, 5*time.Second)
}

// Picking a game shows its setup in the same tab; "All games" goes back.
func TestHomePage_SetupAppearsAfterPickingAGame(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 40*time.Second)
	defer cancel()
	if err := runSteps(ctx,
		stepNavigate(baseURL+"/"),
		stepWaitVisible(`.game-card[data-family="hex-11"]`),
	); err != nil {
		t.Fatal(err)
	}
	if !evalBool(t, ctx, `document.getElementById("game-setup").hidden`) {
		t.Fatal("the setup shows before a game is picked")
	}
	clickSel(t, ctx, `.game-card[data-family="hex-11"]`)
	waitJS(t, ctx, "setup", `!document.getElementById("game-setup").hidden && document.getElementById("gallery-view").hidden`, 5*time.Second)
	waitJS(t, ctx, "title and preview", `document.getElementById("setup-title").textContent.indexOf("Hex") === 0 && document.querySelector("#setup-preview svg")`, 10*time.Second)
	// The page's own tabs are away meanwhile; the setup's stay.
	shows := func(id string) bool {
		return evalBool(t, ctx, fmt.Sprintf(`document.getElementById(%q).checkVisibility()`, id))
	}
	if shows("home-tabs") || !shows("setup-tab-new") {
		t.Error("the setup should show its own tabs and not the page's")
	}
	clickSel(t, ctx, "#setup-back")
	waitJS(t, ctx, "gallery", `document.getElementById("game-setup").hidden && !document.getElementById("gallery-view").hidden`, 5*time.Second)
	if !shows("home-tabs") {
		t.Error("the page's tabs did not come back with the gallery")
	}
	// A link to a game and to another tab shows that tab, so the tabs are there to leave it by.
	if err := runSteps(ctx, stepNavigate(baseURL+"/?game=hex-11#puzzles"), stepWaitVisible("#panel-puzzles")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the setup behind it", `!document.getElementById("game-setup").hidden`, 5*time.Second)
	if !shows("home-tabs") {
		t.Error("the page's tabs are away while another tab shows")
	}
	clickSel(t, ctx, "#tab-games")
	if shows("home-tabs") {
		t.Error("the page's tabs show over the setup")
	}
}

// A different fun fact turns up now and then when the page is loaded again.
func TestHomePage_FunFactVariesOnReload(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		if err := runSteps(ctx, stepNavigate(baseURL+"/"), stepWaitVisible("#fun-fact")); err != nil {
			t.Fatal(err)
		}
		waitJS(t, ctx, "fact", `document.getElementById("fun-fact").textContent.length > 20`, 5*time.Second)
		seen[evalString(t, ctx, `document.getElementById("fun-fact").textContent`)] = true
	}
	if len(seen) < 2 {
		t.Errorf("8 loads showed %d distinct fun facts, want a random one each time", len(seen))
	}
}

// The active-games window lists the games not finished; finished ones are on
// the profile page, where the settings are kept too.
func TestHomePage_ActiveGamesAndProfile(t *testing.T) {
	baseURL := newRESTTestServer(t)
	live := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	joinRoom(t, baseURL, live, "Bob")
	done := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	joinRoom(t, baseURL, done, "Bob")
	if code := doJSON(t, "POST", baseURL+"/api/games/"+done+"/resign", map[string]any{"player_name": "Bob"}, nil); code != 200 {
		t.Fatalf("resign: %d", code)
	}
	games, _ := json.Marshal([]map[string]any{
		{"code": live, "def": "tic-tac-toe", "name": "Alice", "ts": time.Now().UnixMilli()},
		{"code": done, "def": "tic-tac-toe", "name": "Alice", "ts": time.Now().UnixMilli() - 1000},
	})
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	if err := runSteps(ctx,
		stepNavigate(baseURL+"/healthz"),
		stepEval(fmt.Sprintf(`localStorage.setItem("bingle.games", %q); localStorage.setItem("bingle.name", JSON.stringify("Alice")); true`, games)),
		stepNavigate(baseURL+"/"),
	); err != nil {
		t.Fatal(err)
	}
	// One game waits for Alice: the badge says 1 (the finished game is not counted).
	waitJS(t, ctx, "badge", `(function(){ const b = document.getElementById("active-badge"); return b && !b.hidden && b.textContent === "1"; })()`, 10*time.Second)
	clickSel(t, ctx, "#open-active-games")
	waitJS(t, ctx, "list", `document.querySelectorAll("#active-games-dialog[open] #my-games li").length === 1`, 10*time.Second)
	if got := evalString(t, ctx, `document.querySelector("#my-games li").getAttribute("data-code")`); got != live {
		t.Errorf("active game = %q, want %q", got, live)
	}

	// The profile page: finished games ...
	if err := runSteps(ctx, stepNavigate(baseURL+"/profile"), stepWaitVisible("#profile-form")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "finished list", `document.querySelectorAll("#finished-games li").length === 1`, 10*time.Second)
	if got := evalString(t, ctx, `document.querySelector("#finished-games li").getAttribute("data-code")`); got != done {
		t.Errorf("finished game = %q, want %q", got, done)
	}
	if got := evalString(t, ctx, `document.getElementById("profile_name").value`); got != "Alice" {
		t.Errorf("profile name = %q, want Alice", got)
	}
	// ... and settings that stay.
	evalString(t, ctx, `(function(){
		document.getElementById("profile_name").value = "Alicia";
		document.getElementById("profile_email").value = "alicia@example.com";
		document.getElementById("profile_notify").checked = true;
		return "ok";
	})()`)
	clickSel(t, ctx, "#profile-save")
	waitJS(t, ctx, "saved", `document.getElementById("profile-status").textContent === "Saved."`, 5*time.Second)
	if err := runSteps(ctx, stepNavigate(baseURL+"/profile"), stepWaitVisible("#profile-form")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the settings after a reload", `[document.getElementById("profile_name").value, document.getElementById("profile_email").value, document.getElementById("profile_notify").checked].join("|") === "Alicia|alicia@example.com|true"`, 10*time.Second)
	// Joining a game asks no name: it uses this one.
	if err := runSteps(ctx, stepNavigate(baseURL+"/"), stepWaitVisible("#open-join")); err != nil {
		t.Fatal(err)
	}
	clickSel(t, ctx, "#open-join")
	waitJS(t, ctx, "the Join Game window", `document.getElementById("room_code") !== null`, 5*time.Second)
	if evalBool(t, ctx, `document.getElementById("join_player_name") !== null`) {
		t.Error("the Join Game window asks for a name")
	}
	if got := evalString(t, ctx, `localStorage.getItem("bingle.name")`); !strings.Contains(got, "Alicia") {
		t.Errorf("the name to join under is %q", got)
	}
	// A bad address is not saved.
	if err := runSteps(ctx, stepNavigate(baseURL+"/profile"), stepWaitVisible("#profile-form")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the address kept", `document.getElementById("profile_email").value !== ""`, 10*time.Second)
	evalString(t, ctx, `document.getElementById("profile_email").value = "not-an-address"; "ok"`)
	clickSel(t, ctx, "#profile-save")
	waitJS(t, ctx, "rejected", `document.getElementById("profile-status").textContent.indexOf("email") >= 0`, 5*time.Second)
}

// Joining through the dialog of the top bar puts the player in the game.
func TestHomePage_JoinDialogJoinsAGame(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	ctx, cancel := newChromedpContext(t, 40*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepNavigate(baseURL+"/"), stepWaitVisible("#open-join")); err != nil {
		t.Fatal(err)
	}
	clickSel(t, ctx, "#open-join")
	if err := runSteps(ctx,
		stepWaitVisible("#room_code"),
		stepSendKeys("#room_code", strings.ToLower(room)),
	); err != nil {
		t.Fatal(err)
	}
	evalBool(t, ctx, `(localStorage.setItem("bingle.name", JSON.stringify("Bob")), true)`)
	clickSel(t, ctx, `#join-game-form button[type="submit"]`)
	waitJS(t, ctx, "game page", `location.pathname === "/game/`+room+`"`, 15*time.Second)
	var game struct {
		Seats []struct {
			Name string `json:"name"`
		} `json:"seats"`
	}
	doJSON(t, "GET", baseURL+"/api/games/"+room, nil, &game)
	if len(game.Seats) != 2 || game.Seats[1].Name != "Bob" {
		t.Errorf("seats = %+v, want Bob in seat 2", game.Seats)
	}
}

// The global chat (ADR 0073): accounts write, under their handles; everyone
// reads it, live.
func TestGlobalChat_RESTAndLive(t *testing.T) {
	a, baseURL := membersServer(t)
	ann, cy := member(t, a, baseURL, "ann"), member(t, a, baseURL, "cyd")

	var out map[string]any
	if code := ann.do("POST", "/api/chat", map[string]any{"player_name": "Ann", "text": "   "}, &out); code != 400 {
		t.Errorf("an empty message: status %d, want 400", code)
	}
	if code := newBrowser(t, baseURL).do("POST", "/api/chat", map[string]any{"player_name": "Gus", "text": "hi"}, &out); code != 403 {
		t.Errorf("a guest writes: status %d, want 403", code)
	}
	var first struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Text string `json:"text"`
	}
	// The name is the account's handle, whatever was typed.
	if code := ann.do("POST", "/api/chat", map[string]any{"player_name": "Somebody Else", "text": "hello  all"}, &first); code != 200 || first.ID == 0 || first.Text != "hello  all" || first.Name != "@ann" {
		t.Fatalf("say: %d %+v", code, first)
	}
	var log []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Text string `json:"text"`
	}
	if code := doJSON(t, "GET", baseURL+"/api/chat", nil, &log); code != 200 || len(log) != 1 || log[0].Name != "@ann" {
		t.Fatalf("log: %d %+v", code, log)
	}
	if code := doJSON(t, "GET", baseURL+"/api/chat?after="+fmt.Sprint(first.ID), nil, &log); code != 200 || len(log) != 0 {
		t.Errorf("log after the last message: %d %+v", code, log)
	}

	// A guest's page shows the room and says writing is for accounts.
	guestCtx, cancelG := newChromedpContext(t, 60*time.Second)
	defer cancelG()
	if err := runSteps(guestCtx, stepNavigate(baseURL+"/#chat"), stepWaitVisible("#global-chat-input")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, guestCtx, "a guest reads but does not write", `document.querySelector("#global-chat-log .chat-line .chat-text") && document.getElementById("global-chat-input").disabled`, 10*time.Second)

	// An account's page writes.
	dee := member(t, a, baseURL, "dee")
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	signInChrome(t, ctx, baseURL, dee.cookie(auth.SessionCookie))
	if err := runSteps(ctx, stepNavigate(baseURL+"/#chat"), stepWaitVisible("#global-chat-input")); err != nil {
		t.Fatal(err)
	}
	// The history is there ...
	waitJS(t, ctx, "history", `document.querySelector("#global-chat-log .chat-line .chat-text").textContent === "hello  all"`, 10*time.Second)
	waitJS(t, ctx, "the handle as the name", `document.getElementById("global-chat-name").value === "@dee" && !document.getElementById("global-chat-input").disabled`, 10*time.Second)
	// ... a message from somebody else arrives by itself ...
	time.Sleep(500 * time.Millisecond) // let the live feed connect
	if code := cy.do("POST", "/api/chat", map[string]any{"player_name": "Cy", "text": "pushed"}, &out); code != 200 {
		t.Fatalf("say: %d", code)
	}
	waitJS(t, ctx, "live line", `[...document.querySelectorAll("#global-chat-log .chat-text")].some((e) => e.textContent === "pushed")`, 10*time.Second)
	// ... and the page can write too.
	if err := runSteps(ctx, stepSendKeys("#global-chat-input", "from the page")); err != nil {
		t.Fatal(err)
	}
	clickSel(t, ctx, "#global-chat-send")
	waitJS(t, ctx, "own line", `[...document.querySelectorAll("#global-chat-log .chat-line")].some((e) => e.textContent.indexOf("@dee") === 0 && e.textContent.indexOf("from the page") > 0)`, 10*time.Second)
	doJSON(t, "GET", baseURL+"/api/chat", nil, &log)
	if len(log) != 3 || log[2].Text != "from the page" {
		t.Errorf("stored log = %+v", log)
	}
}

// A line said after the page has read the chat's history but before its live
// feed is up is still counted: the page reads what it missed once the feed
// opens (#542). The page's socket is held back until the line is said.
func TestGlobalChat_ALineSaidBeforeTheFeedIsUpIsCounted(t *testing.T) {
	a, baseURL := membersServer(t)
	bo := member(t, a, baseURL, "bob")
	ctx, cancel := newChromedpContext(t, 40*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepAddScript(`(() => {
		const Real = window.WebSocket;
		const held = [];
		window.openChatFeed = () => { for (const open of held.splice(0)) open(); };
		window.WebSocket = function (url, protocols) {
			if (!String(url).endsWith("/ws-chat")) return new Real(url, protocols);
			const feed = Object.assign(new EventTarget(), { readyState: 0, send() {}, close() {} });
			held.push(() => {
				const ws = new Real(url, protocols);
				ws.onopen = (e) => feed.onopen && feed.onopen(e);
				ws.onmessage = (e) => feed.onmessage && feed.onmessage(e);
				ws.onclose = (e) => feed.onclose && feed.onclose(e);
				feed.close = () => ws.close();
			});
			return feed;
		};
		Object.assign(window.WebSocket, { CONNECTING: 0, OPEN: 1, CLOSING: 2, CLOSED: 3 });
	})()`), stepNavigate(baseURL+"/")); err != nil {
		t.Fatal(err)
	}
	waitScripts(t, ctx)
	waitJS(t, ctx, "the history read", `performance.getEntriesByType("resource").some((e) => e.name.includes("/api/chat?"))`, 10*time.Second)
	if code := bo.do("POST", "/api/chat", map[string]any{"player_name": "Bo", "text": "Anybody for Hex?"}, nil); code != 200 {
		t.Fatalf("Bo says something: %d", code)
	}
	evalBool(t, ctx, `(window.openChatFeed(), true)`)
	waitJS(t, ctx, "the badge", `!document.getElementById("chat-tab-badge").hidden && document.getElementById("chat-tab-badge").textContent === "1"`, 10*time.Second)
}

// Messages that come in while another tab shows are counted on the chat tab.
func TestGlobalChat_UnreadCountOnTheTab(t *testing.T) {
	a, baseURL := membersServer(t)
	cy := member(t, a, baseURL, "cyd")
	ctx, cancel := newChromedpContext(t, 40*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepNavigate(baseURL+"/")); err != nil {
		t.Fatal(err)
	}
	waitScripts(t, ctx)
	time.Sleep(600 * time.Millisecond)
	cy.do("POST", "/api/chat", map[string]any{"player_name": "Cy", "text": "psst"}, nil)
	waitJS(t, ctx, "unread", `(function(){ const b = document.getElementById("chat-tab-badge"); return !b.hidden && b.textContent === "1"; })()`, 10*time.Second)
	clickSel(t, ctx, "#tab-chat")
	waitJS(t, ctx, "read", `document.getElementById("chat-tab-badge").hidden`, 5*time.Second)
}
