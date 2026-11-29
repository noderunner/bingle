package app_test

// The interface says no more than it must (CLAUDE.md, "Keep the interface
// terse"): the tabs, a game's setup and the direct messages carry no
// explanatory lines.

import (
	"testing"
	"time"
)

func TestWebTerse_TabsAndSetupHaveNoExplanatoryLines(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepNavigate(baseURL+"/")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the gallery", `document.querySelector("#game-gallery .game-card")`, 15*time.Second)
	if got := evalString(t, ctx, `document.querySelector("#gallery-view > p") ? "line" : "none"`); got != "none" {
		t.Error("the Games tab has a line above the gallery")
	}

	for _, tab := range []struct{ id, ready string }{
		{"ratings", `document.getElementById("leaderboard-pick")`},
		{"tournaments", `document.getElementById("tournament-list")`},
	} {
		clickSel(t, ctx, "#tab-"+tab.id)
		waitJS(t, ctx, "the "+tab.id+" tab", tab.ready, 10*time.Second)
		if n := evalInt(t, ctx, `document.querySelectorAll("#panel-`+tab.id+` > p.muted").length`); n != 0 {
			t.Errorf("the %s tab has %d explanatory lines", tab.id, n)
		}
	}
	clickSel(t, ctx, "#tab-puzzles")
	if n := evalInt(t, ctx, `document.querySelectorAll("#panel-puzzles > p").length`); n != 0 {
		t.Errorf("the Puzzles tab has %d lines above its list", n)
	}

	clickSel(t, ctx, "#tab-games")
	clickSel(t, ctx, "#game-gallery .game-card")
	waitJS(t, ctx, "the setup", `!document.getElementById("game-setup").hidden && document.querySelectorAll("#opponent-choices .opponent-choice").length > 1`, 15*time.Second)
	if evalBool(t, ctx, `document.getElementById("game-blurb") !== null`) {
		t.Error("the setup still has the description under the picture")
	}
	if n := evalInt(t, ctx, `document.querySelectorAll("#opponent-choices .opponent-choice .muted").length`); n != 0 {
		t.Errorf("%d opponents have a description", n)
	}
	if n := evalInt(t, ctx, `[...document.querySelectorAll("#create-game-form .field > span.muted")].filter(s => s.id !== "schedule-tz").length`); n != 0 {
		t.Errorf("%d setup options have a line under them", n)
	}
}

func TestWebTerse_DirectMessagesOpenOnTheLatestConversation(t *testing.T) {
	a, baseURL := membersServer(t)
	ana, cancelA := newChromedpContext(t, 90*time.Second)
	defer cancelA()
	bo, cancelB := newChromedpContext(t, 90*time.Second)
	defer cancelB()
	openAs(t, ana, a, baseURL, "ana")
	openAs(t, bo, a, baseURL, "bob")

	// With no friends and nothing said, the chat area is blank.
	clickSel(t, ana, "#open-friends")
	waitJS(t, ana, "the window", `document.getElementById("dm-title") !== null`, 10*time.Second)
	if !evalBool(t, ana, `document.getElementById("dm-title").hidden && document.getElementById("dm-title").textContent === "" && document.getElementById("dm-log").children.length === 0`) {
		t.Error("the chat area has a title or a prompt with no conversation")
	}
	if n := evalInt(t, ana, `document.querySelectorAll("#friends-list li").length`); n != 0 {
		t.Errorf("%d lines in an empty list of friends", n)
	}

	befriendInChrome(t, ana, bo, "bob")
	waitJS(t, ana, "Bo in the list", `[...document.querySelectorAll("#friends-list .dm-person")].some(b => b.textContent.includes("@bob"))`, 20*time.Second)
	clickSel(t, ana, `#friends-list .dm-person`)
	waitJS(t, ana, "the correspondence", `document.getElementById("dm-title").textContent === "With @bob" && !document.getElementById("dm-input").disabled`, 10*time.Second)
	if err := runSteps(ana, stepEval(`(function () {
		document.getElementById("dm-input").value = "Fancy a game?";
		document.getElementById("dm-send").click();
		return true;
	})()`)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ana, "the message", `[...document.querySelectorAll("#dm-log .chat-line")].some(li => li.textContent.includes("Fancy a game?"))`, 10*time.Second)

	// A page loaded again opens the window on that conversation.
	if err := runSteps(ana, stepReload(), stepWaitVisible("#open-friends")); err != nil {
		t.Fatal(err)
	}
	clickSel(t, ana, "#open-friends")
	waitJS(t, ana, "the latest conversation", `document.getElementById("dm-title").textContent === "With @bob" && [...document.querySelectorAll("#dm-log .chat-line")].some(li => li.textContent.includes("Fancy a game?"))`, 15*time.Second)
}
