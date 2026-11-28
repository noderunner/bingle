// The reactions dock of the options window and the page's reaction settings
// behind it (ADRs 0027, 0033 and 0052).
//
// Reactions are abilities used on another
// player's turn: each time one is available the game asks its owner, which
// holds the table up. So the answer "no" is given for the player by default,
// and the player chooses the occasions on which they want to be asked instead
// — when they are targeted, after any other player's action, or after chosen
// players' actions — and must be able to change that at any time, above all
// while other players are acting and the game flies by.
//
// The page is rebuilt on every move, which would swallow a click that
// straddles one. So the control lives in the options window, outside the
// rebuilt area, is built once and only updated in place, and what the player
// chose is shown at once, before the server has answered. Until it has, a
// refresh of the settings cannot know of the choice, so its answer is set aside.

import { h, toast } from "./util.js";
import { ApiError } from "./api.js";
import { t as tr } from "./i18n.js";
import { S, api, code, page, inAnalysis, isRuleset, seatName } from "./game-state.js";
import { helpButton, helpModal, joinList } from "./game-help.js";

// What the page did with the settings since game.js last ran. A soft
// navigation runs game.js again but not this module, so initReactions makes it
// anew, and a save still on its way keeps the one it began with.
let run = null;
let optionsWindow = null;
let keyOf = null;
let refreshGame = null;
let render = null;
let seatLabel = null;

export function initReactions(deps) {
	run = {
		sig: "", // the structure the dock was built for
		epoch: 0, // moves on whenever the player changes the choice
		saves: 0, // the saves on their way to the server
		reload: false, // an answer was set aside for a save in flight
		queue: Promise.resolve(),
	};
	({ optionsWindow, keyOf, refreshGame, render, seatLabel } = deps);
}

/** The reactions of this player's faction and when they want to be asked. */
export async function loadReactions() {
	// (Playing several seats oneself, there is nobody to pass for: the question
	// is simply asked of each seat in turn.)
	if (!isRuleset() || !S.me.seat || !S.me.name || S.game.status === "waiting" || S.mine.length > 1) {
		S.reactions = null;
		updateReactionDock();
		return;
	}
	const mine = run;
	const epoch = mine.epoch;
	// A choice made while this answer was on its way is newer than it, and so
	// is one still on its way to the server, which the answer cannot know of.
	const current = () => epoch === mine.epoch && mine.saves === 0;
	let answered = false;
	try {
		const res = await api.reactions(code, S.me.name);
		answered = current();
		// A fixed choice (a tutorial's room, whose script answers every
		// reaction) offers no settings and no shortcuts under the question.
		if (answered) S.reactions = res.fixed ? null : res;
	} catch (err) {
		answered = current();
		// A hiccup keeps what the page knows; a refusal means there is nothing to set.
		if (answered && err instanceof ApiError && err.status >= 400 && err.status < 500) S.reactions = null;
	}
	// An answer set aside may also have carried news of the game (a reaction
	// now pending), and the game may wait for this player without another
	// move to bring it: ask again once the choice is safely saved.
	if (!answered) {
		if (mine.saves > 0) mine.reload = true;
		else return loadReactions();
	}
	updateReactionDock();
}

/** "Black Goat" for an open seat, "Black Goat (Bex)" for a named one. */
function otherLabel(o) {
	const faction = o.label || tr("game.seat_n", { n: o.seat });
	// A bot is named after its faction already.
	return o.name && !o.name.startsWith(faction) ? `${faction} (${o.name})` : o.name || faction;
}

/** The choice in force for one reaction: its own, else the general one. */
function choiceFor(r, id) {
	const c = r.choices && r.choices[id];
	return c || { targeted: !!r.targeted, ask_all: !!r.ask_all, ask_seats: r.ask_seats || [] };
}

/** What the current choice for one reaction means, in a sentence. */
function askSentence(r, ability) {
	const c = choiceFor(r, ability.id);
	const picked = new Set(c.ask_seats || []);
	const who = (r.others || []).filter((o) => picked.has(o.seat)).map(otherLabel);
	const when = [];
	if (c.targeted) when.push(tr("react.when_targeted"));
	if (who.length) when.push(tr("react.when_acts", { who: joinList(who) }));
	let s;
	if (c.ask_all) s = tr("react.asked_all");
	else if (when.length) s = tr("react.asked_when", { when: joinList(when) });
	else s = tr("react.never");
	return s;
}

/** The explanation behind the "?" of "When I'm targeted": the game's own words, when its page script has them. */
function showTargetedHelp() {
	const words = page().reactionHelp
		? page().reactionHelp()
		: [
				tr("react.help_1"),
				tr("react.help_2"),
				tr("react.help_3"),
		  ];
	helpModal("ask-targeted-dialog", tr("react.targeted"), words);
}

/**
 * Shows, hides or refreshes the reactions section of the options window for the
 * current game and settings. It is built once and updated in place: a click on
 * it is never lost to a redraw of the page.
 */
export function updateReactionDock() {
	const optionsWin = optionsWindow();
	if (!optionsWin) return;
	const host = optionsWin.section("reactions");
	const r = S.reactions;
	const show = !!r && !!r.abilities && r.abilities.length > 0 && !!S.game && S.game.status === "active" && !!S.me.seat && !inAnalysis();
	optionsWin.hide("reactions", !show);
	if (!show) {
		if (host.firstChild) {
			host.textContent = "";
			run.sig = "";
		}
		return;
	}
	// Rebuilt only when what it shows changes shape (a new ability, a new name).
	const sig = JSON.stringify([r.abilities.map((a) => [a.id, a.name, !!a.held]), (r.others || []).map((o) => [o.seat, o.label, o.name, o.color])]);
	if (sig !== run.sig || !host.firstChild) {
		buildReactionDock(host, r);
		run.sig = sig;
	}
	syncReactionDock(host, r);
}

function buildReactionDock(host, r) {
	host.textContent = "";
	host.classList.toggle("unearned", !r.abilities.some((a) => a.held));
	host.append(
		h(
			"p",
			{ class: "small muted dock-intro" },
			tr("react.intro")
		)
	);
	for (const a of r.abilities) host.append(buildAbilityChoice(a, r));
}

/** The boxes for one reaction: when targeted, after any action, after chosen players' actions. */
function buildAbilityChoice(a, r) {
	const id = a.id;
	const box = h("div", { class: "reaction-ability", "data-ability": id });
	box.append(
		h(
			"div",
			{ class: "dock-name", title: a.text },
			h("strong", {}, a.name),
			a.held ? null : h("span", { class: "muted small" }, tr("react.not_earned"))
		)
	);

	// When an action is aimed at the player.
	const targeted = h("input", { type: "checkbox", id: `ask-${id}-targeted` });
	targeted.addEventListener("change", () => saveReactions({ targeted: targeted.checked }, id));
	box.append(
		h(
			"div",
			{ class: "ask-row" },
			h("label", { class: "check", title: tr("react.targeted_title", { ability: a.name }) }, targeted, h("span", {}, tr("react.targeted"))),
			helpButton(`ask-${id}-help`, tr("react.targeted_what"), showTargetedHelp)
		)
	);

	// After any other player's action.
	const everyone = h("input", { type: "checkbox", id: `ask-${id}-all` });
	everyone.addEventListener("change", () => saveReactions({ ask_all: everyone.checked }, id));
	box.append(
		h(
			"div",
			{ class: "ask-row" },
			h("label", { class: "check", title: tr("react.all_title", { ability: a.name }) }, everyone, h("span", {}, tr("react.all")))
		)
	);

	// Or only after some of the players.
	const details = h("details", { class: "reactions", id: `reactions-${id}` });
	details.append(h("summary", {}, tr("react.chosen")));
	const list = h("div", { class: "auto-pass-list" });
	for (const o of r.others || []) {
		const input = h("input", { type: "checkbox", id: `ask-${id}-seat-${o.seat}` });
		input.addEventListener("change", () => {
			const next = new Set(choiceFor(S.reactions, id).ask_seats || []);
			if (input.checked) next.add(o.seat);
			else next.delete(o.seat);
			saveReactions({ ask_seats: [...next] }, id);
		});
		list.append(
			h(
				"label",
				{ class: "check auto-pass-option" },
				input,
				o.color ? keyOf(o.seat, o.color) : null,
				h("span", {}, otherLabel(o))
			)
		);
	}
	details.append(list);
	box.append(details, h("span", { class: "dock-state small", id: `ask-${id}-state`, "aria-live": "polite" }));
	return box;
}

function syncReactionDock(host, r) {
	for (const a of r.abilities) {
		const id = a.id;
		const c = choiceFor(r, id);
		const picked = new Set(c.ask_seats || []);
		const targeted = host.querySelector(`#ask-${id}-targeted`);
		if (targeted) targeted.checked = !!c.targeted;
		const everyone = host.querySelector(`#ask-${id}-all`);
		if (everyone) everyone.checked = !!c.ask_all;
		for (const o of r.others || []) {
			const box = host.querySelector(`#ask-${id}-seat-${o.seat}`);
			if (!box) continue;
			box.checked = !!c.ask_all || picked.has(o.seat);
			box.disabled = !!c.ask_all;
		}
		// Amber when the player is never asked: a reaction cannot be used then.
		const section = host.querySelector(`.reaction-ability[data-ability="${id}"]`);
		if (section) section.classList.toggle("never-asked", !c.targeted && !c.ask_all && picked.size === 0);
		const state = host.querySelector(`#ask-${id}-state`);
		if (state) state.textContent = askSentence(r, a);
	}
}

/**
 * The player's choice of when to be asked about one reaction (id). The page
 * shows it at once; the requests go to the server one after the other, so the
 * last click wins, and an answer to an older question never puts an older
 * choice back.
 */
function saveReactions(patch, id) {
	if (!S.reactions) return Promise.resolve();
	const mine = run;
	const body = { ...patch, ability: id };
	if (body.ask_seats) body.ask_seats = [...new Set(body.ask_seats)].sort((a, b) => a - b);
	mine.epoch++;
	const choices = { ...(S.reactions.choices || {}) };
	choices[id] = { ...choiceFor(S.reactions, id), ...patch };
	if (body.ask_seats) choices[id].ask_seats = body.ask_seats;
	S.reactions = { ...S.reactions, choices };
	updateReactionDock();
	mine.saves++;
	mine.queue = mine.queue.then(async () => {
		try {
			const res = await api.setReactions(code, S.me.name, body);
			mine.epoch++;
			// Another click is already on the page: its answer decides.
			if (mine.saves === 1) S.reactions = res;
		} catch (err) {
			mine.epoch++;
			toast((err && err.message) || tr("notify.not_saved"), "error");
			if (mine.saves === 1) {
				// Fall back to what the server holds.
				try {
					const epoch = mine.epoch;
					const res = await api.reactions(code, S.me.name);
					if (epoch === mine.epoch) S.reactions = res;
				} catch (_) {
					/* the next move brings it up to date */
				}
			}
		} finally {
			mine.saves--;
			updateReactionDock();
			if (mine.saves === 0 && mine.reload) {
				mine.reload = false;
				loadReactions();
			}
		}
	});
	return mine.queue;
}

/**
 * Under the question of a reaction: stop being asked — for the reasons that
 * made the game ask. It is the choice of the options window for that reaction,
 * made where the question is; the window now open is passed when nothing else
 * asks for it.
 */
export function askShortcuts(rx) {
	const rxs = S.reactions;
	const ability = (rxs.abilities || []).find((a) => a.name.toLowerCase() === String(rx.ability).toLowerCase());
	if (!ability) return null;
	const id = ability.id;
	const c = choiceFor(rxs, id);
	const trigger = seatName(rx.trigger) || seatLabel(rx.trigger);
	const buttons = [];
	const stop = (shortcut, text, title, patch) =>
		buttons.push(
			h(
				"button",
				{
					type: "button",
					class: "small",
					id: shortcut,
					title,
					onclick: async () => {
						await saveReactions(patch(), id);
						try {
							await refreshGame();
						} catch (_) {
							/* the next move event brings the table up to date */
						}
						render();
					},
				},
				text
			)
		);
	if (rx.targeted && c.targeted) {
		stop("ask-stop-targeted", tr("react.stop_targeted"), tr("react.stop_targeted_title", { ability: rx.ability }), () => ({ targeted: false }));
	}
	if (rx.trigger && (c.ask_seats || []).includes(rx.trigger)) {
		stop("ask-stop-trigger", tr("react.stop_trigger", { who: trigger }), tr("react.stop_trigger_title", { ability: rx.ability, who: trigger }), () => ({
			ask_seats: (choiceFor(S.reactions, id).ask_seats || []).filter((s) => s !== rx.trigger),
		}));
	}
	if (c.ask_all) {
		stop("ask-stop-all", tr("react.stop_all"), tr("react.stop_all_title", { ability: rx.ability }), () => ({ ask_all: false }));
	}
	if (!buttons.length) return null;
	return h("span", { class: "auto-pass-shortcuts small", id: "ask-shortcuts" }, h("span", { class: "muted" }, tr("react.stop_asked", { ability: rx.ability })), ...buttons);
}
