package app_test

import (
	"context"
	"strconv"
	"testing"
	"time"
)

// holdVoice is a script for the page, for a game's call and a direct one. With joinHeld the
// answer to its first request to join a call waits for window.letJoin(), and with micHeld its
// first microphone waits for window.letMic(). It keeps what the page told the server of the call in
// window.voiceSent and the microphone tracks it was given in window.micTracks, and runs
// the page's heartbeat (its one timer of 15 seconds) every 200 ms.
func holdVoice(joinHeld, micHeld bool) string {
	return `(() => {
		window.voiceSent = [];
		window.micTracks = [];
		const gate = (on, name) => {
			let open = () => {};
			const wait = on ? new Promise((ok) => (open = ok)) : Promise.resolve();
			window[name] = open;
			return wait;
		};
		const join = gate(` + strconv.FormatBool(joinHeld) + `, "letJoin"), mic = gate(` + strconv.FormatBool(micHeld) + `, "letMic");
		const plainFetch = window.fetch;
		let first = true;
		window.fetch = async (url, init) => {
			if (!/\/voice$|\/dm\/call$/.test(String(url)) || !init || init.method !== "POST") return plainFetch(url, init);
			const said = JSON.parse(init.body);
			window.voiceSent.push(said.active ?? said.join);
			const answer = await plainFetch(url, init);
			if (first) {
				first = false;
				await join;
			}
			return answer;
		};
		const media = navigator.mediaDevices, plainMedia = media.getUserMedia.bind(media);
		window.micAsked = 0;
		media.getUserMedia = async (want) => {
			const ask = ++window.micAsked;
			const stream = await plainMedia(want);
			window.micTracks.push(...stream.getTracks());
			if (ask === 1) await mic;
			return stream;
		};
		const plainInterval = window.setInterval.bind(window);
		window.setInterval = (fn, ms, ...rest) => plainInterval(fn, ms === 15000 ? 200 : ms, ...rest);
	})();`
}

// outOfTheCall checks that the page and the server both say that Alice is not in the
// call, and that the page does not go on telling the server that she is.
func outOfTheCall(t *testing.T, ctx context.Context, baseURL, room string) {
	t.Helper()
	// Several heartbeats, had the join gone on and started one.
	evalStringAwait(t, ctx, `new Promise((ok) => setTimeout(() => ok("ok"), 1000))`)
	if got := evalString(t, ctx, `voiceSent.slice(voiceSent.indexOf(false)).join()`); got != "false" {
		t.Errorf("from leaving on, the page told the server %q, want only false", got)
	}
	if evalBool(t, ctx, `micTracks.some((track) => track.readyState === "live")`) {
		t.Error("the microphone is still open")
	}
	if !evalBool(t, ctx, `document.getElementById("voice-chip").hidden && !document.getElementById("voice-join").disabled && document.getElementById("voice-join").getAttribute("aria-pressed") === "false"`) {
		t.Error("the page still shows the call")
	}
	var list voicePeers
	doJSON(t, "GET", baseURL+"/api/games/"+room+"/voice", nil, &list)
	if len(list.Peers) != 0 {
		t.Errorf("server's list = %+v, want nobody", list.Peers)
	}
}

// Leaving before the server has answered the join ends the join: no heartbeat puts
// the player back in the call (#578).
func TestVoiceUI_LeavingBeforeTheJoinIsAnsweredLeaves(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	joinRoom(t, baseURL, room, "Bob")
	ctx, cancel := newChromedpContextWith(t, 60*time.Second, fakeMic...)
	defer cancel()
	if err := runSteps(ctx, stepAddScript(holdVoice(true, false))); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, ctx, baseURL, room, "tic-tac-toe", "Alice")
	waitJS(t, ctx, "the microphone in the chat", `document.getElementById("voice-join")`, 10*time.Second)
	clickSel(t, ctx, "#voice-join")
	waitJS(t, ctx, "the join sent", `voiceSent.length === 1`, 10*time.Second)
	openVoicePanel(t, ctx)
	clickSel(t, ctx, "#voice-pop-leave")
	waitJS(t, ctx, "the leave sent", `voiceSent.includes(false)`, 5*time.Second)
	if err := runSteps(ctx, stepEval(`letJoin(); true`)); err != nil {
		t.Fatal(err)
	}
	outOfTheCall(t, ctx, baseURL, room)

	// The next join is one of its own, and its heartbeat runs.
	clickSel(t, ctx, "#voice-join")
	waitJS(t, ctx, "in the call, with a heartbeat", `document.getElementById("voice-join").getAttribute("aria-pressed") === "true" && voiceSent.slice(-3).join() === "true,true,true"`, 10*time.Second)
}

// Leaving while the browser still asks for the microphone ends the join too: the
// microphone is closed as soon as it is given, and the server hears of no join.
func TestVoiceUI_LeavingWhileTheMicrophoneIsAskedForLeaves(t *testing.T) {
	baseURL := newRESTTestServer(t)
	room := newTakRoom(t, baseURL, "tic-tac-toe", "Alice")
	joinRoom(t, baseURL, room, "Bob")
	ctx, cancel := newChromedpContextWith(t, 60*time.Second, fakeMic...)
	defer cancel()
	if err := runSteps(ctx, stepAddScript(holdVoice(false, true))); err != nil {
		t.Fatal(err)
	}
	openGameAs(t, ctx, baseURL, room, "tic-tac-toe", "Alice")
	waitJS(t, ctx, "the microphone in the chat", `document.getElementById("voice-join")`, 10*time.Second)
	clickSel(t, ctx, "#voice-join")
	waitJS(t, ctx, "the microphone given", `micTracks.length === 1`, 10*time.Second)
	openVoicePanel(t, ctx)
	clickSel(t, ctx, "#voice-pop-leave")
	waitJS(t, ctx, "the leave sent", `voiceSent.includes(false)`, 5*time.Second)
	if err := runSteps(ctx, stepEval(`letMic(); true`)); err != nil {
		t.Fatal(err)
	}
	outOfTheCall(t, ctx, baseURL, room)
	if evalBool(t, ctx, `voiceSent.includes(true)`) {
		t.Error("the server was told of a join that was left before it began")
	}
}
