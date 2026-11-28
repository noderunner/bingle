// Tutorials (ADR 0077): the room plays a tutorial. The learner plays their
// seat — only the move each step asks for — and the page plays the scripted
// replies for the other seats through the ordinary move endpoint.

import { h, store, toast } from "./util.js";
import { api } from "./api.js";
import { stepMoves, progress as tutorialProgress, markFinished, allowed as tutorialAllowed, pagePart, scriptedMoveGroup } from "./tutorial.js";
import { renderMarkdown } from "./markdown.js";
import { t as tr } from "./i18n.js";
import { S, code, isLive, groupMove, activeBuilder, seatName, queueKey, queuedUnits } from "./game-state.js";

// game.js hands these in each time it runs: importing it from here would run a
// second copy of the page after a soft navigation (nav.js).
let actingSeat;
let render;
let rulesetView;
let setHash;
let settle;
let viewMove;

export function initTutorial(page) {
	({ actingSeat, render, rulesetView, setHash, settle, viewMove } = page);
}

const TUTORIAL_PAUSE = 700; // ms before a scripted reply, so it can be seen

export async function loadTutorial() {
	const [family, id] = String(S.game.tutorial).split("/");
	const doc = await api.tutorial(family, id);
	S.tut = { family, ref: S.game.tutorial, doc, read: Number(store.get(tutorialReadKey(), 0)) || 0, hint: -1, pending: false, back: null };
}

/** The learner has gone back to read an earlier step: nothing can be played until they return. */
export function tutorialLookingBack() {
	return !!S.tut && S.tut.back !== null;
}

/** The step on the page: the one the learner has reached, or the earlier one they went back to. */
function tutorialViewed() {
	return tutorialLookingBack() ? S.tut.back : tutorialState().step;
}

/** Shows step i with its board as it stood. Going back changes nothing, as a move stands. */
async function tutorialGoTo(i) {
	const steps = S.tut.doc.steps || [];
	const current = i >= tutorialState().step;
	S.tut.back = current ? null : i;
	const shown = (S.tut.doc.guide || [])[i];
	const before = steps.slice(0, i).reduce((n, step) => n + stepMoves(step).length, 0);
	await viewMove(current || (shown && shown.show_state) ? null : before);
	setHash(null);
}

function tutorialReadKey() {
	return "bingle.tutorial.read." + code;
}

/** Where the learner is, from the moves this room has played. */
export function tutorialState() {
	return tutorialProgress(S.tut.doc, (S.moves || []).flatMap((m) => (m.selections || [m]).map((x) => x.notation)), S.tut.read);
}

export function tutorialStep() {
	const steps = S.tut.doc.steps || [];
	return steps[tutorialViewed()] || {};
}

/** Plays the next scripted reply, if one is due; called after every redraw. */
export function tutorialTick() {
	if (!S.tut || S.tut.pending || S.busy || !isLive() || tutorialLookingBack() || S.game.status !== "active") return;
	const p = tutorialState();
	if (p.finished) {
		markFinished(store, S.tut.ref);
		// A signed-in account keeps it too, for the marks on the lists (a guest's answer is no).
		if (!S.tut.recorded) {
			S.tut.recorded = true;
			api.tutorialDone(code).catch(() => {});
		}
		return;
	}
	if (!p.next || p.next.who !== "reply") return;
	const seat = S.game.impulse_seat;
	// A reply may be the learner's too: the page declines a reaction put to
	// them (the Unspeakable Oath after another player's action).
	if (!seat) return;
	S.tut.pending = true;
	window.setTimeout(async () => {
		try {
			await api.move(code, seatName(seat), p.next.notation);
			await settle();
		} catch (err) {
			toast(err.message || "The tutorial's reply was refused.", "error");
		} finally {
			S.tut.pending = false;
			render();
		}
	}, TUTORIAL_PAUSE);
}

/** The learner has read a step without a move of their own: on to its replies, or the next step. */
function tutorialNext() {
	const p = tutorialState();
	S.tut.read = Math.max(S.tut.read, p.step + 1);
	store.set(tutorialReadKey(), S.tut.read);
	render();
}

async function tutorialRestart() {
	const [family, id] = S.tut.ref.split("/");
	try {
		const res = await api.startTutorial({ game_def_id: family, tutorial: id, player_name: ownerName() });
		location.assign(`/game/${res.room_code}`);
	} catch (err) {
		toast(err.message, "error");
	}
}

/** Plays on from here, as an ordinary game against a bot. */
async function tutorialFinishAgainstBot() {
	const learner = S.tut.doc.seat || 1;
	try {
		const res = await api.createGame({
			game_def_id: S.game.game_def_id,
			player_name: ownerName(),
			seat: learner,
			opponent: "tactical",
			start_state: S.state,
			start_seat: S.game.impulse_seat,
		});
		location.assign(`/game/${res.room_code}`);
	} catch (err) {
		toast(err.message, "error");
	}
}

/** The learner's own name, without a seat's alias. */
function ownerName() {
	return String(S.me.name || "").split(" · ")[0];
}

export function tutorialCard() {
	const t = S.tut.doc;
	const p = tutorialState();
	const steps = t.steps || [];
	const viewed = tutorialViewed();
	const lookingBack = tutorialLookingBack();
	const step = steps[viewed] || {};
	const card = h("div", { class: "card tutorial-card", id: "tutorial" });
	card.append(
		h(
			"div",
			{ class: "tutorial-head" },
			h("strong", { class: "tutorial-title" }, t.title),
			step.name && !p.offScript ? h("span", { class: "tutorial-sep", "aria-hidden": "true" }, "·") : null,
			step.name && !p.offScript ? h("span", { class: "tutorial-lesson", id: "tutorial-lesson" }, step.name) : null
		)
	);
	if (p.offScript) {
		card.append(
			h("p", { id: "tutorial-off" }, tr("tutorial.off_script")),
			h(
				"div",
				{ class: "tutorial-actions" },
				h("button", { type: "button", id: "tutorial-restart", onclick: tutorialRestart }, tr("tutorial.restart")),
				S.game.status === "active" ? h("button", { type: "button", class: "secondary", id: "tutorial-bot", onclick: tutorialFinishAgainstBot }, tr("tutorial.keep_playing")) : null
			)
		);
		return card;
	}
	const base = `/api/game-defs/${encodeURIComponent(S.tut.family)}/assets/`;
	card.append(h("div", { class: "tutorial-text", id: "tutorial-text" }, renderMarkdown(step.text || "", { assetBase: base }).node));
	const actions = h("div", { class: "tutorial-actions" });
	// Forward is Next on a lesson to read, and on one gone back to; a lesson
	// that asks for a move goes on when it is made.
	let forward = null;
	if (lookingBack) {
		forward = () => tutorialGoTo(viewed + 1);
	} else if (p.finished) {
		card.append(h("p", { class: "tutorial-done", id: "tutorial-done" }, tr("tutorial.complete")));
		if (t.next) actions.append(h("button", { type: "button", id: "tutorial-next-tutorial", onclick: tutorialStartNext }, tr("tutorial.start_next")));
		actions.append(h("a", { class: "button secondary", id: "tutorial-return", href: tutorialsHref() }, tr("tutorial.return")));
	} else if (p.needsNext) {
		forward = tutorialNext;
		// A step to read may ask a question, and keep its answer here.
		if (step.hint) actions.append(tutorialHint(step, p.step));
	} else if (p.next && p.next.who === "learner") {
		if (step.hint) actions.append(tutorialHint(step, p.step));
	} else if (p.next) {
		actions.append(h("p", { class: "muted small", id: "tutorial-wait" }, tr("tutorial.opponent_moving")));
	}
	// Keep Playing is the tutorial's to offer (Step.keep_playing): from that lesson on.
	const keep = !lookingBack && S.game.status === "active" && steps.slice(0, viewed + 1).some((s) => s.keep_playing);
	if (keep) actions.prepend(h("button", { type: "button", id: "tutorial-bot", class: p.finished ? "" : "secondary", onclick: tutorialFinishAgainstBot }, tr("tutorial.keep_playing")));
	if (actions.childNodes.length) card.append(actions);
	card.append(tutorialFooter(steps.length, viewed, p.finished && !lookingBack, forward));
	return card;
}

/** The lesson footer: back, a dot for each lesson with this one lit, and forward. */
function tutorialFooter(count, viewed, finished, forward) {
	const last = viewed === count - 1;
	const dots = h("div", { class: "tutorial-dots", id: "tutorial-count", "data-lesson": String(viewed + 1), "data-finished": finished ? "true" : "false" });
	dots.append(h("span", { class: "sr-only" }, tr("tutorial.lesson_of", { n: viewed + 1, count })));
	for (let i = 0; i < count; i++) dots.append(h("i", { class: i === viewed ? "on" : i < viewed ? "past" : "", "aria-hidden": "true" }));
	const arrow = (id, label, glyph, onclick) =>
		h("button", { type: "button", class: "icon-button tutorial-arrow", id, "aria-label": label, title: label, disabled: !onclick, onclick: onclick || null }, glyph);
	return h(
		"div",
		{ class: "tutorial-footer" },
		arrow("tutorial-back", tr("tour.back"), "‹", viewed > 0 ? () => tutorialGoTo(viewed - 1) : null),
		dots,
		arrow("tutorial-next", last && forward && !tutorialLookingBack() ? tr("tutorial.finish") : tr("tour.next"), "›", forward)
	);
}

/** The list of tutorials this one came from: the game's own, in its setup. */
function tutorialsHref() {
	return `/?game=${encodeURIComponent(S.game.game_def_id)}&tab=tutorials`;
}

/** Starts the tutorial after this one in its series. */
async function tutorialStartNext() {
	try {
		const res = await api.startTutorial({ game_def_id: S.tut.family, tutorial: S.tut.doc.next.id, player_name: ownerName() });
		location.assign(`/game/${res.room_code}`);
	} catch (err) {
		toast(err.message, "error");
	}
}

/** A step's hint, or the button that shows it. */
function tutorialHint(step, index) {
	if (S.tut.hint === index) return h("p", { class: "tutorial-hint", id: "tutorial-hint" }, step.hint);
	return h("button", { type: "button", class: "secondary", id: "tutorial-show-hint", onclick: () => ((S.tut.hint = index), render()) }, tr("tutorial.need_hint"));
}

/** The position the current step shows instead of the game's (Step.show), or null. */
export function tutorialShown() {
	if (!S.tut || !isLive()) return null;
	const g = (S.tut.doc.guide || [])[tutorialViewed()];
	return g && g.show_state ? g.show_state : null;
}

/** The selections of the move the learner is asked for now, or null. */
export function tutorialExpected() {
	if (tutorialLookingBack()) return null;
	const p = tutorialState();
	if (!p.next || p.next.who !== "learner") return null;
	const g = (S.tut.doc.guide || [])[p.step];
	return g && g.play_gestures ? g.play_gestures[p.next.index] || null : null;
}

/** Whether the learner may make this selection now: only the one the step points at. */
export function tutorialAllows(kind, value) {
	return tutorialAllowed(tutorialExpected(), activeBuilder().gestures, kind, value);
}

/** Whether a run of selections (a token click stands for several) is the one the step points at. */
export function tutorialAllowsPath(path) {
	const expected = tutorialExpected();
	const done = activeBuilder().gestures.length;
	if (!expected) return false;
	return path.every((st, i) => {
		const want = expected[done + i];
		return !!want && want.kind === st.kind && String(want.value) === String(st.value);
	});
}

/** Whether Back only undoes what the learner has chosen and not sent. */
export function tutorialCanUndo() {
	return !!S.passAsked || !!S.moveQueue || activeBuilder().manualGestures().length > 0;
}

/** The units the step asks the learner to move together next (see scriptedMoveGroup). */
export function tutorialMoveGroup() {
	const p = tutorialState();
	const gm = groupMove();
	if (!gm || tutorialLookingBack() || !p.next || p.next.who !== "learner") return [];
	return scriptedMoveGroup((S.tut.doc.steps || [])[p.step] || {}, p.next.index, (notation) => gm.step(notation, rulesetView() || {}));
}

/** Whether the step wants one more of this unit from this area, among those gathered already. */
export function tutorialWantsUnit(pos, piece) {
	const wanted = tutorialMoveGroup().filter((m) => m.from === pos && m.piece === piece);
	return wanted.length > ((S.moveQueue && S.moveQueue.units.get(queueKey(pos, piece))) || 0);
}

/** The queue can go here: it holds every unit the step moves together, and this is where they go. */
export function tutorialQueueGoesTo(pos) {
	const group = tutorialMoveGroup();
	return !!group.length && group[0].to === pos && queuedUnits().length === group.length;
}

/**
 * Picks out the parts of the page the step names (ADR 0111). On coming to a step
 * it also opens what they lie in, once: the learner may then look elsewhere.
 */
export function tutorialSpotlight() {
	for (const el of document.querySelectorAll(".tutorial-spot")) el.classList.remove("tutorial-spot");
	const viewed = tutorialViewed();
	const parts = (tutorialStep().spotlight || []).map((part) => pagePart(part, S.tut.doc.seat || 1)).filter(Boolean);
	if (S.tut.spotlit !== viewed) {
		S.tut.spotlit = viewed;
		S.tut.spotScroll = true;
		const pane = parts.find((part) => part.pane);
		const opened = parts.find((part) => part.openSeat);
		const tab = pane ? pane.pane : S.railTab;
		const details = opened ? `seat-${opened.openSeat}` : S.expanded;
		if (tab !== S.railTab || details !== S.expanded) {
			S.railTab = tab;
			S.expanded = details;
			render();
			return; // the redraw comes back here, to a page with those parts on it
		}
	}
	const spots = parts.flatMap((part) => [...document.querySelectorAll(part.selector)]);
	for (const el of spots) el.classList.add("tutorial-spot");
	if (S.tut.spotScroll && spots.length) tutorialShowPart(spots[spots.length - 1]);
	S.tut.spotScroll = false;
}

/** Brings a picked-out part into view, in the column below the step's card, which stays where it is. */
function tutorialShowPart(el) {
	const rail = el.closest(".play-rail");
	if (!rail) {
		el.scrollIntoView({ block: "nearest" });
		return;
	}
	const card = rail.querySelector("#tutorial");
	const top = rail.getBoundingClientRect().top + (card ? card.offsetHeight + 8 : 0);
	const box = el.getBoundingClientRect();
	const bottom = rail.getBoundingClientRect().bottom;
	if (box.top < top || box.bottom > bottom) rail.scrollTop += box.top - top;
}

/**
 * The page's own controls stay where they always are; in a tutorial the one
 * the step points at is picked out and the others are made inert.
 */
export function tutorialMarkControls() {
	if (!S.tut) return;
	// While the page is busy a click is not taken (actingSeat): nothing is picked out until it is.
	const asking = !!tutorialExpected() && !!actingSeat();
	// Taking back a step of the turn would leave the script: a choice not yet made can still be undone.
	const back = document.getElementById("back");
	if (back && !tutorialCanUndo()) {
		back.disabled = true;
		back.classList.add("tutorial-inert");
	}
	for (const el of document.querySelectorAll("button[data-action], button[data-piece], button[data-count]")) {
		if (el.closest("#tutorial, #rules-dialog, .options-window")) continue;
		const [kind, value] = el.dataset.action ? ["action", el.dataset.action] : el.dataset.piece ? ["piece", el.dataset.piece] : ["count", el.dataset.count];
		const on = asking && tutorialAllows(kind, value);
		el.classList.toggle("tutorial-target", on);
		if (!on) {
			el.disabled = true;
			el.classList.add("tutorial-inert");
		}
	}
}
