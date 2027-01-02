package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/auth"
)

// openCall opens the messages with the friend handle and waits for the call's button to
// read says ("Call", or "Answer" while the friend rings).
func openCall(t *testing.T, ctx context.Context, handle, says string) {
	t.Helper()
	clickSel(t, ctx, "#open-friends")
	waitJS(t, ctx, "@"+handle+" in the list", `[...document.querySelectorAll("#friends-list .dm-person")].some(b => b.textContent.includes("@`+handle+`"))`, 20*time.Second)
	if !evalBool(t, ctx, `document.getElementById("dm-title").textContent === "With @`+handle+`"`) {
		clickSel(t, ctx, "#friends-list .dm-person")
	}
	waitJS(t, ctx, "the button "+says, `(() => { const b = document.getElementById("dm-call"); return b && !b.hidden && b.textContent === "`+says+`"; })()`, 20*time.Second)
}

// noCall checks, a second on, that the page is in no direct call and has no microphone open.
func noCall(t *testing.T, ctx context.Context) {
	t.Helper()
	evalStringAwait(t, ctx, `new Promise((ok) => setTimeout(() => ok("ok"), 1000))`)
	if evalBool(t, ctx, `micTracks.some((track) => track.readyState === "live")`) {
		t.Error("the microphone is still open")
	}
	if !evalBool(t, ctx, `document.getElementById("dm-hangup").hidden && document.getElementById("dm-mute").hidden`) {
		t.Error("the page still shows the call")
	}
	if got := evalString(t, ctx, `document.getElementById("dm-call-state").textContent`); got != "" {
		t.Errorf("the page says %q of a call that is over", got)
	}
}

// Hanging up while the browser still asks for the microphone ends the call: the microphone
// is closed as soon as it is given, however often the call wanted it, and the next call is
// one of its own (#580).
func TestWebDirectCall_HangingUpWhileTheMicrophoneIsAskedForEndsIt(t *testing.T) {
	a, baseURL := membersServer(t)
	// Each page's first microphone waits, and each says when it has made an offer.
	page := func(handle string) context.Context {
		ctx, cancel := newChromedpContextWith(t, 120*time.Second, fakeMic...)
		t.Cleanup(cancel)
		if err := runSteps(ctx, stepAddScript(holdVoice(false, true)+`(() => {
			const plainFetch = window.fetch;
			window.offers = 0;
			window.fetch = async (url, init) => {
				const answer = await plainFetch(url, init);
				if (/\/dm\/signal$/.test(String(url)) && JSON.parse(init.body).kind === "offer") window.offers++;
				return answer;
			};
		})();`)); err != nil {
			t.Fatal(err)
		}
		openAs(t, ctx, a, baseURL, handle)
		return ctx
	}
	rings, answers := page("ana"), page("bob")
	befriendInChrome(t, rings, answers, "bob")
	openCall(t, rings, "bob", "Call")
	openCall(t, answers, "ana", "Call")

	// The one with the lower address makes the offer. That one is to ring, so that the offer
	// reaches the other while the other's browser still asks for the microphone.
	friend := `document.querySelector("#friends-list .dm-person").dataset.address`
	if evalString(t, answers, friend) > evalString(t, rings, friend) {
		rings, answers = answers, rings
	}
	if err := runSteps(rings, stepEval(`letMic(); true`)); err != nil {
		t.Fatal(err)
	}
	takeUp := func() {
		t.Helper()
		clickSel(t, rings, "#dm-call")
		waitJS(t, answers, "the ringing", `document.getElementById("dm-call").textContent === "Answer"`, 20*time.Second)
		clickSel(t, answers, "#dm-call")
	}

	takeUp()
	waitJS(t, answers, "the microphone given", `micTracks.length > 0`, 10*time.Second)
	waitJS(t, rings, "the offer", `offers > 0`, 10*time.Second)
	evalStringAwait(t, answers, `new Promise((ok) => setTimeout(() => ok("ok"), 500))`) // for the offer to arrive
	if got := evalString(t, answers, `String(micAsked)`); got != "1" {
		t.Errorf("one call asked for the microphone %s times", got)
	}
	clickSel(t, answers, "#dm-hangup")
	waitJS(t, answers, "the hanging up sent", `voiceSent.includes(false)`, 5*time.Second)
	if err := runSteps(answers, stepEval(`letMic(); true`)); err != nil {
		t.Fatal(err)
	}
	noCall(t, answers)

	// The next call connects, with a microphone of its own, which closes with it.
	waitJS(t, rings, "the call over at the other end", `document.getElementById("dm-hangup").hidden`, 10*time.Second)
	takeUp()
	waitJS(t, answers, "the audio of the call", `document.querySelectorAll("#dm-audio audio[data-dm-audio]").length === 1`, 30*time.Second)
	if got := evalString(t, answers, `String(micTracks.filter((track) => track.readyState === "live").length)`); got != "1" {
		t.Errorf("%s microphones open in a call, want 1", got)
	}
	clickSel(t, answers, "#dm-hangup")
	noCall(t, answers)
}

// Hanging up before the server has answered that the call is taken up ends it too: no
// microphone is asked for.
func TestWebDirectCall_HangingUpBeforeTheAnswerIsTakenEndsIt(t *testing.T) {
	a, baseURL := membersServer(t)
	anaB, bobB := member(t, a, baseURL, "ana"), member(t, a, baseURL, "bob")
	befriend(t, anaB, bobB, "bob", "ana")
	anaB.here()
	bob := bobB.here()
	ctx, cancel := newChromedpContextWith(t, 60*time.Second, fakeMic...)
	defer cancel()
	signInChrome(t, ctx, baseURL, bobB.cookie(auth.SessionCookie))
	if err := runSteps(ctx, stepAddScript(holdVoice(true, false)), stepNavigate(baseURL+"/"), stepWaitVisible("#open-friends")); err != nil {
		t.Fatal(err)
	}
	openCall(t, ctx, "ana", "Call")
	if code := anaB.do("POST", "/api/dm/call", map[string]any{"to": bob, "join": true}, nil); code != 200 {
		t.Fatalf("Ana rings Bob: %d", code)
	}
	waitJS(t, ctx, "the button Answer", `document.getElementById("dm-call").textContent === "Answer"`, 20*time.Second)
	clickSel(t, ctx, "#dm-call")
	waitJS(t, ctx, "the answer sent", `voiceSent.length === 1`, 10*time.Second)
	clickSel(t, ctx, "#dm-hangup")
	waitJS(t, ctx, "the hanging up sent", `voiceSent.includes(false)`, 5*time.Second)
	if err := runSteps(ctx, stepEval(`letJoin(); true`)); err != nil {
		t.Fatal(err)
	}
	noCall(t, ctx)
	if got := evalString(t, ctx, `String(micAsked)`); got != "0" {
		t.Errorf("the microphone was asked for %s times for a call that was over", got)
	}
}
