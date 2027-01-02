// The voice call of a direct message: one person talking to one other, audio
// only, peer to peer (WebRTC). The audio goes straight between the two
// browsers; the server only relays the small messages with which they find each
// other (POST /api/dm/signal in, the /ws-dm socket out), as a game's call does.
//
// A game's call is a mesh of seats and lives in js/voice.js; this is the
// one-to-one case, kept apart because it is addressed by person, not by seat.
// Both of them obey one rule: a person is in one call at a time, which the
// server keeps (joining a call leaves the other) and both modules honour here.
//
// The lower of the two addresses makes the offer, so the two never offer at
// once — the same trick as the higher seat offering in a game.

import { h } from "./util.js";
import { api } from "./api.js";
import { leaveVoice, inCall as inGameCall, voiceUnsupported, micStream, iceServers } from "./voice.js";
import { t } from "./i18n.js";

const C = {
	peer: "", // the address of the person we are talking to
	name: "", // what they go by
	state: "", // "", "calling", "ringing", "live"
	muted: false,
	error: "",
	attempt: 0, // counts the calls that ended: what waits for a call whose number has passed stops
	local: null, // our microphone
	pc: null,
	connecting: null, // the connection being made, a promise of it
	audio: null,
	pending: [], // ICE candidates that arrived before the description
	me: "", // our own address
};

const listeners = new Set();

export function callState() {
	return { peer: C.peer, name: C.name, state: C.state, muted: C.muted, error: C.error };
}

export function onCallChange(fn) {
	listeners.add(fn);
	return () => listeners.delete(fn);
}

function changed() {
	for (const fn of listeners) {
		try {
			fn(callState());
		} catch (err) {
			console.error("direct call listener failed:", err);
		}
	}
}

/** Says, each time it is asked, whether the call of this moment has ended since. */
function watchForEnd() {
	const mine = C.attempt;
	return () => C.attempt !== mine;
}

export function inDirectCall() {
	return C.state !== "";
}

/** Somebody is calling us: the window offers to answer. */
export function ringing(from, name) {
	if (C.state === "live" || C.state === "calling") {
		// Already busy: the window shows who else wants to talk.
		if (C.peer !== from) return;
	}
	if (C.state === "" || C.peer === from) {
		C.peer = from;
		C.name = name || C.name;
		if (C.state === "") C.state = "ringing";
		else if (C.state === "calling") start().catch(() => {});
		changed();
	}
}

/** Rings somebody (or answers them): the call is on once both have. */
export async function callPerson(address, name) {
	const why = voiceUnsupported();
	if (why) {
		C.error = why;
		changed();
		return;
	}
	const answering = C.state === "ringing" && C.peer === address;
	// One voice at a time: leave a game's call before taking this one up.
	if (inGameCall()) leaveVoice();
	C.peer = address;
	C.name = name || C.name;
	C.error = "";
	C.state = answering ? "live" : "calling";
	changed();
	const over = watchForEnd();
	try {
		await api.directCall(address, true);
	} catch (err) {
		if (over()) return;
		C.error = err.message || t("call.not_made");
		hangUp({ quiet: true });
		return;
	}
	if (answering && !over()) await start();
}

export function hangUp({ quiet = false } = {}) {
	const had = C.state !== "";
	teardown();
	if (had && !quiet) api.directCall(C.peer, false).catch(() => {});
	C.peer = "";
	C.name = "";
	C.state = "";
	changed();
}

/** The other side hung up or declined, or the server ended the call. */
export function ended(from, dropped, declined) {
	if (from && C.peer && from !== C.peer) return;
	teardown();
	C.state = "";
	C.error = dropped ? t("call.dropped") : declined ? t("call.declined") : "";
	changed();
}

export function toggleMute() {
	C.muted = !C.muted;
	applyMic();
	changed();
}

function applyMic() {
	if (!C.local) return;
	for (const track of C.local.getAudioTracks()) track.enabled = !C.muted;
}

function teardown() {
	C.attempt++;
	C.connecting = null;
	if (C.pc) {
		try {
			C.pc.close();
		} catch (_) {
			/* already closed */
		}
	}
	C.pc = null;
	if (C.audio) {
		C.audio.srcObject = null;
		C.audio.remove();
	}
	C.audio = null;
	if (C.local) for (const t of C.local.getTracks()) t.stop();
	C.local = null;
	C.pending = [];
	C.muted = false;
}

function audioHost() {
	let host = document.getElementById("dm-audio");
	if (!host) {
		host = h("div", { id: "dm-audio", "data-persist": "1", hidden: true });
		document.body.append(host);
	}
	return host;
}

/**
 * The connection of this call, or null if the call ended before it was made. Our own start
 * and the other side's offer both ask for it, and the microphone is asked for once.
 */
async function connection() {
	if (C.pc) return C.pc;
	const making = (C.connecting = C.connecting || connect());
	try {
		return await making;
	} finally {
		if (C.connecting === making) C.connecting = null;
	}
}

async function connect() {
	const over = watchForEnd();
	const mic = await micStream();
	if (over()) {
		for (const track of mic.getTracks()) track.stop();
		return null;
	}
	C.local = mic;
	applyMic();
	const ice = await iceServers();
	if (over()) return null; // teardown has closed the microphone
	const pc = new RTCPeerConnection({ iceServers: ice });
	C.pc = pc;
	for (const track of C.local.getTracks()) pc.addTrack(track, C.local);
	pc.onicecandidate = (ev) => {
		if (ev.candidate) signal("ice", ev.candidate.toJSON());
	};
	pc.ontrack = (ev) => {
		const stream = ev.streams[0] || new MediaStream([ev.track]);
		if (!C.audio) {
			C.audio = h("audio", { autoplay: true, playsinline: true, "data-dm-audio": "1" });
			audioHost().append(C.audio);
		}
		C.audio.srcObject = stream;
		C.audio.play().catch(() => {});
	};
	pc.onconnectionstatechange = () => {
		if (C.pc !== pc) return;
		if (pc.connectionState === "connected") C.state = "live";
		if (pc.connectionState === "failed") C.error = t("call.not_connected");
		changed();
	};
	return pc;
}

function weOffer() {
	return C.me && C.peer && C.me < C.peer;
}

async function start() {
	C.state = "live";
	changed();
	const over = watchForEnd();
	try {
		const pc = await connection();
		if (over() || !weOffer()) return; // the other side offers; we answer
		const offer = await pc.createOffer();
		await pc.setLocalDescription(offer);
		if (over()) return;
		await signal("offer", { type: pc.localDescription.type, sdp: pc.localDescription.sdp });
	} catch (err) {
		if (over()) return;
		C.error = err && err.message ? err.message : t("call.no_mic");
		changed();
	}
}

function signal(kind, data) {
	return api.directSignal(C.peer, kind, data).catch(() => {});
}

/** A WebRTC message from the other side (the "dm-rtc" event of /ws-dm). */
export async function directSignal(sig) {
	if (!sig || !C.peer || sig.from !== C.peer) return;
	const over = watchForEnd();
	try {
		switch (sig.kind) {
			case "offer": {
				const pc = await connection();
				if (over()) return;
				await pc.setRemoteDescription(sig.data);
				await drain();
				const answer = await pc.createAnswer();
				await pc.setLocalDescription(answer);
				if (over()) return;
				await signal("answer", { type: pc.localDescription.type, sdp: pc.localDescription.sdp });
				if (over()) return;
				C.state = "live";
				changed();
				break;
			}
			case "answer":
				if (C.pc) {
					await C.pc.setRemoteDescription(sig.data);
					await drain();
				}
				break;
			case "ice": {
				const c = new RTCIceCandidate(sig.data);
				if (C.pc && C.pc.remoteDescription) await C.pc.addIceCandidate(c);
				else C.pending.push(c);
				break;
			}
			case "retry":
				if (weOffer()) await start();
				break;
		}
	} catch (err) {
		if (!over()) console.warn("direct call:", err.message);
	}
}

async function drain() {
	const queued = C.pending;
	C.pending = [];
	const pc = C.pc; // gone from C if the call ends meanwhile
	for (const c of queued) {
		try {
			await pc.addIceCandidate(c);
		} catch (_) {
			/* a stale candidate */
		}
	}
}

/** The address of this browser, learnt from the socket. */
export function setMyAddress(address) {
	C.me = address || C.me;
}
