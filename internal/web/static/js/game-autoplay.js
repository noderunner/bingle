// The Auto-Play Timeout: a person's option, in the options window. When it is
// their turn to act and they have not for the time they chose, a tactical bot
// plays the turn for them. The moves are marked "auto-play" in the Moves and
// History tabs.

import { h, toast } from "./util.js";
import { ApiError } from "./api.js";
import { t as tr } from "./i18n.js";
import { S, api, code, inAnalysis } from "./game-state.js";
import { helpButton, helpModal, joinList } from "./game-help.js";

// What the section did since game.js last ran. A soft navigation runs game.js
// again but not this module, so initAutoPlay makes it anew, and a save still on
// its way keeps the one it began with. Until a save has been answered, a refresh
// of the setting cannot know of the choice, so its answer is set aside.
let run = null;
let optionsWindow = null;
let isActive = null;
let formatClock = null;

export function initAutoPlay(deps) {
	run = {
		builtFor: "", // the seat the section was built for
		epoch: 0, // moves on whenever the player changes the setting
		saves: 0, // the saves on their way to the server
		reload: false, // an answer was set aside for a save in flight
		queue: Promise.resolve(),
	};
	({ optionsWindow, isActive, formatClock } = deps);
}

const AUTOPLAY_DEFAULT = 24 * 60 * 60;
const AUTOPLAY_MIN = 60;
const AUTOPLAY_MAX = 365 * 24 * 60 * 60;

/** Seconds as {days, hours, minutes}. */
function splitTimeout(secs) {
	const s = Math.max(0, Math.round(secs));
	return { days: Math.floor(s / 86400), hours: Math.floor((s % 86400) / 3600), minutes: Math.floor((s % 3600) / 60) };
}

function timeoutText(secs) {
	const t = splitTimeout(secs);
	const parts = [];
	if (t.days) parts.push(tr("time.days", { n: t.days }));
	if (t.hours) parts.push(tr("time.hours", { n: t.hours }));
	if (t.minutes) parts.push(tr("time.minutes", { n: t.minutes }));
	return parts.length ? joinList(parts) : tr("autoplay.no_time");
}

/** Loads this player's Auto-Play Timeout (people only: bots and spectators have none). */
export async function loadAutoPlay() {
	// In a rated game every move is the player's own.
	if (!S.me.seat || !S.me.name || S.mine.length > 1 || !S.game || S.game.status === "waiting" || S.game.rated || S.game.tournament) {
		S.autoPlayTimeout = null;
		updateAutoPlay();
		return;
	}
	const mine = run;
	const epoch = mine.epoch;
	// A choice made while this answer was on its way is newer than it, and so
	// is one still on its way to the server, which the answer cannot know of.
	const current = () => epoch === mine.epoch && mine.saves === 0;
	let answered = false;
	try {
		const res = await api.autoplay(code, S.me.name);
		answered = current();
		if (answered) S.autoPlayTimeout = res;
	} catch (err) {
		answered = current();
		if (answered && err instanceof ApiError && err.status >= 400 && err.status < 500) S.autoPlayTimeout = null;
	}
	if (!answered) {
		if (mine.saves > 0) mine.reload = true;
		else return loadAutoPlay();
	}
	updateAutoPlay();
}

function autoplayState(a) {
	if (!a.enabled) return tr("autoplay.off");
	const wait = timeoutText(a.timeout_seconds);
	if (a.deadline && isActive() && S.game.impulse_seat === S.me.seat) {
		const at = new Date(a.deadline);
		const left = at.getTime() - (Date.now() + S.skewMs);
		return left > 0 ? tr("autoplay.on_in", { time: formatClock(left) }) : tr("autoplay.on_now");
	}
	return tr("autoplay.on_wait", { wait });
}

function showAutoPlayHelp() {
	helpModal("autoplay-help-dialog", tr("autoplay.title"), [
		tr("autoplay.help_1"),
		[
			tr("autoplay.help_2"),
			tr("autoplay.help_3"),
			tr("autoplay.help_4"),
			tr("autoplay.help_5"),
			tr("autoplay.help_6"),
		],
		tr("autoplay.help_7"),
	]);
}

/** The Auto-Play Timeout section of the options window, built once and updated in place. */
export function updateAutoPlay() {
	const optionsWin = optionsWindow();
	if (!optionsWin) return;
	const host = optionsWin.section("autoplay");
	const a = S.autoPlayTimeout;
	const show = !!a && !!S.game && S.game.status === "active" && !!S.me.seat && !inAnalysis();
	optionsWin.hide("autoplay", !show);
	if (!show) {
		if (host.firstChild) {
			host.textContent = "";
			run.builtFor = "";
		}
		return;
	}
	if (run.builtFor !== String(a.seat) || !host.firstChild) {
		buildAutoPlay(host);
		run.builtFor = String(a.seat);
	}
	const on = host.querySelector("#autoplay-on");
	if (on) on.checked = !!a.enabled;
	// The numbers follow the saved value, unless the player is in the middle
	// of changing them (every move redraws this).
	if (!host.dataset.dirty) setAutoPlayFields(host, a.timeout_seconds || AUTOPLAY_DEFAULT);
	const save = host.querySelector("#autoplay-save");
	if (save) save.disabled = !host.dataset.dirty;
	const state = host.querySelector("#autoplay-state");
	if (state) state.textContent = autoplayState(a);
	host.classList.toggle("on", !!a.enabled);
}

function setAutoPlayFields(host, secs) {
	const t = splitTimeout(secs);
	for (const [id, v] of [["days", t.days], ["hours", t.hours], ["minutes", t.minutes]]) {
		const el = host.querySelector(`#autoplay-${id}`);
		if (el) el.value = String(v);
	}
}

function buildAutoPlay(host) {
	host.textContent = "";
	delete host.dataset.dirty;
	const on = h("input", { type: "checkbox", id: "autoplay-on", role: "switch" });
	on.addEventListener("change", () => saveAutoPlay({ enabled: on.checked }));
	const head = h(
		"div",
		{ class: "ask-row" },
		h("label", { class: "check", title: tr("autoplay.on_title") }, on, h("span", {}, tr("autoplay.on"))),
		helpButton("autoplay-help", tr("autoplay.how"), showAutoPlayHelp)
	);
	const read = () => {
		const num = (id) => Math.max(0, Math.floor(Number(host.querySelector(`#autoplay-${id}`).value) || 0));
		return num("days") * 86400 + num("hours") * 3600 + num("minutes") * 60;
	};
	const commit = () => {
		const secs = read();
		if (secs < AUTOPLAY_MIN || secs > AUTOPLAY_MAX) {
			toast(secs < AUTOPLAY_MIN ? tr("autoplay.min") : tr("autoplay.max"), "error");
			return;
		}
		delete host.dataset.dirty;
		saveAutoPlay({ timeout_seconds: secs });
	};
	const field = (id, label, max) => {
		const input = h("input", { type: "number", id: `autoplay-${id}`, min: "0", max: String(max), step: "1", inputmode: "numeric", "aria-label": label });
		input.addEventListener("input", () => {
			host.dataset.dirty = "1";
			const save = host.querySelector("#autoplay-save");
			if (save) save.disabled = false;
		});
		input.addEventListener("keydown", (ev) => {
			if (ev.key === "Enter") {
				ev.preventDefault();
				commit();
			}
		});
		return h("label", { class: "autoplay-field" }, input, h("span", {}, label));
	};
	const save = h("button", { type: "button", class: "small", id: "autoplay-save", disabled: true, title: tr("autoplay.use_time") }, tr("autoplay.set"));
	save.addEventListener("click", commit);
	const row = h(
		"div",
		{ class: "autoplay-timeout", role: "group", "aria-label": tr("autoplay.timeout") },
		field("days", tr("autoplay.days"), 365),
		field("hours", tr("autoplay.hours"), 23),
		field("minutes", tr("autoplay.minutes"), 59),
		save
	);
	host.append(head, row, h("p", { class: "dock-state small", id: "autoplay-state", "aria-live": "polite" }));
}

/** Saves the Auto-Play Timeout; the page shows the choice at once. */
function saveAutoPlay(patch) {
	if (!S.autoPlayTimeout) return Promise.resolve();
	const mine = run;
	mine.epoch++;
	S.autoPlayTimeout = { ...S.autoPlayTimeout, ...patch };
	updateAutoPlay();
	mine.saves++;
	mine.queue = mine.queue.then(async () => {
		try {
			const res = await api.setAutoplay(code, S.me.name, patch);
			mine.epoch++;
			// Another save is already on the page: its answer decides.
			if (mine.saves === 1) S.autoPlayTimeout = res;
		} catch (err) {
			mine.epoch++;
			toast((err && err.message) || tr("notify.not_saved"), "error");
			if (mine.saves === 1) {
				// Fall back to what the server holds.
				try {
					const epoch = mine.epoch;
					const res = await api.autoplay(code, S.me.name);
					if (epoch === mine.epoch) S.autoPlayTimeout = res;
				} catch (_) {
					/* the next move brings it up to date */
				}
			}
		} finally {
			mine.saves--;
			updateAutoPlay();
			if (mine.saves === 0 && mine.reload) {
				mine.reload = false;
				loadAutoPlay();
			}
		}
	});
	return mine.queue;
}
