// Analysis: explore variations from any position without touching the game.
// The server's simulate endpoint applies the variation and hands back the
// legal moves of the resulting position, so analysis uses the same
// click-by-click move builder as real play.

import { h, rememberGame, lastName, toast } from "./util.js";
import { api } from "./api.js";
import { MoveBuilder } from "./builder.js";
import { navigate } from "./nav.js";
import { t as tr } from "./i18n.js";
import { S, code, isLive } from "./game-state.js";

// game.js hands these in each time it runs: importing it from here would run a
// second copy of the page after a soft navigation (nav.js).
let render;
let seatLabel;

export function initAnalysis(page) {
	({ render, seatLabel } = page);
}

export async function startAnalysis() {
	S.analysis = { base: isLive() ? null : S.viewSeq, moves: [], sim: null, builder: new MoveBuilder([]) };
	S.preview = null;
	await runAnalysis();
}

async function runAnalysis() {
	const a = S.analysis;
	if (!a) return;
	try {
		const sim = await api.simulate(code, a.moves, a.base === null ? undefined : a.base);
		if (S.analysis !== a) return;
		a.sim = sim;
		a.builder = new MoveBuilder(sim.legal_moves || []);
		a.builder.autoAdvance();
	} catch (err) {
		toast(a.moves.length ? err.message : tr("game.nothing_to_analyze"), "error");
		if (a.moves.length) {
			a.moves.pop();
			return runAnalysis();
		}
		S.analysis = null;
	}
	render();
}

export async function analysisPlay(notation) {
	if (!S.analysis) return;
	S.analysis.moves.push(notation);
	await runAnalysis();
}

export async function analysisBack() {
	if (!S.analysis || !S.analysis.moves.length) return;
	S.analysis.moves.pop();
	await runAnalysis();
}

export function exitAnalysis() {
	S.analysis = null;
	render();
}

// parseMoveText pulls move notation out of pasted text: it drops move
// numbers ("12."), results (1-0, R-0, F-0, 1/2-1/2), {comments}, quoted PTN
// headers ([Size "5"]) and trailing annotations (!, ?, ').
function parseMoveText(text) {
	const cleaned = String(text || "")
		.replace(/\{[^}]*\}/g, " ")
		.replace(/^\s*\[[^\]]*\]\s*$/gm, " ")
		.replace(/\([^)]*\)/g, " ");
	const out = [];
	for (const raw of cleaned.split(/[\s,]+/)) {
		let tok = raw.trim();
		if (!tok) continue;
		tok = tok.replace(/^\d+\.+/, ""); // "12.c3" -> "c3"
		if (!tok || /^\d+\.?$/.test(tok)) continue; // bare move numbers
		if (/^(1-0|0-1|1\/2-1\/2|[RF0]-[RF0]|\*)$/.test(tok)) continue; // results
		tok = tok.replace(/[!?']+$/, "");
		if (tok) out.push(tok);
	}
	return out;
}

// importMoves loads a pasted move list into the analysis board, keeping the
// longest legal prefix when a move does not fit.
async function importMoves(text) {
	const a = S.analysis;
	if (!a) return { applied: 0, total: 0 };
	const tokens = parseMoveText(text);
	if (!tokens.length) return { applied: 0, total: 0 };
	const ok = async (n) => {
		try {
			await api.simulate(code, tokens.slice(0, n), a.base === null ? undefined : a.base);
			return true;
		} catch (_) {
			return false;
		}
	};
	// Prefix validity is monotonic, so binary-search the longest valid one.
	let lo = 0;
	let hi = tokens.length;
	if (await ok(hi)) lo = hi;
	else {
		hi -= 1;
		while (lo < hi) {
			const mid = Math.ceil((lo + hi) / 2);
			if (await ok(mid)) lo = mid;
			else hi = mid - 1;
		}
	}
	a.moves = tokens.slice(0, lo);
	await runAnalysis();
	return { applied: lo, total: tokens.length };
}

function importDialog() {
	const dlg = h("dialog", { id: "import-dialog" });
	const area = h("textarea", { id: "import-text", rows: "6", placeholder: "1. a5 e1  2. c3 c4 …", spellcheck: "false" });
	const msg = h("p", { class: "small muted", id: "import-msg" });
	const load = h(
		"button",
		{
			class: "primary",
			id: "import-load",
			onclick: async () => {
				load.disabled = true;
				try {
					const r = await importMoves(area.value);
					if (r.total === 0) msg.textContent = tr("game.no_moves_found");
					else if (r.applied < r.total) msg.textContent = tr("game.loaded_some", { applied: r.applied, total: r.total, next: r.applied + 1 });
					else {
						dlg.close();
						toast(tr("game.loaded", { n: r.applied }));
					}
				} finally {
					load.disabled = false;
				}
			},
		},
		tr("game.load")
	);
	dlg.append(
		h("h2", {}, tr("game.import_title")),
		h("p", { class: "muted" }, tr("game.import_help")),
		area,
		msg,
		h("div", { class: "row" }, load, h("button", { onclick: () => dlg.close() }, tr("common.cancel")))
	);
	dlg.addEventListener("close", () => dlg.remove());
	return dlg;
}

export function showImport() {
	const old = document.getElementById("import-dialog");
	if (old) old.remove();
	const dlg = importDialog();
	document.body.append(dlg);
	if (typeof dlg.showModal === "function") dlg.showModal();
	else dlg.setAttribute("open", "");
	const area = dlg.querySelector("textarea");
	if (area) area.focus();
}

// playFromHere starts a new game from the analysis position: against a bot
// or a friend, from either seat. The new game remembers its start position,
// so undo, history and export all begin there.
export async function playFromHere() {
	const a = S.analysis;
	if (!a || !a.sim || a.sim.game_ended) return;
	let bots = [];
	try {
		bots = await api.bots();
	} catch (_) {
		bots = [];
	}
	const dlg = h("dialog", { id: "from-here-dialog" });
	dlg.append(h("h2", {}, tr("game.from_here_title")));
	dlg.append(h("p", { class: "muted" }, tr("game.moves_first", { seat: seatLabel(a.sim.impulse_seat) })));

	const opp = h("select", { id: "fh-opponent" }, h("option", { value: "" }, tr("game.a_friend")));
	for (const b of bots) opp.append(h("option", { value: b.id }, b.label || b.id));
	if (bots.length) opp.value = bots.find((b) => b.id === "tactical") ? "tactical" : bots[0].id;

	const seatSel = h("select", { id: "fh-seat" });
	for (const sd of S.info.seats) seatSel.append(h("option", { value: String(sd.seat) }, sd.label));
	seatSel.value = String(a.sim.impulse_seat);

	const nameInput = h("input", { id: "fh-name", type: "text", maxlength: "40", value: S.me.name || lastName() || "" });
	const err = h("p", { class: "error small", id: "fh-error" });
	const start = h(
		"button",
		{
			class: "primary",
			id: "fh-start",
			onclick: async () => {
				const name = nameInput.value.trim();
				if (!name) {
					err.textContent = tr("game.enter_name");
					return;
				}
				start.disabled = true;
				try {
					const res = await api.createGame({
						game_def_id: S.game.game_def_id,
						player_name: name,
						opponent: opp.value || undefined,
						seat: Number(seatSel.value),
						start_state: a.sim.state,
						start_seat: a.sim.impulse_seat,
						card_set: S.game.card_set || undefined,
					});
					rememberGame(res.room_code, S.game.game_def_id, name);
					navigate("/game/" + res.room_code);
				} catch (e) {
					start.disabled = false;
					err.textContent = e.message;
				}
			},
		},
		tr("game.start")
	);
	dlg.append(
		h("label", {}, tr("game.opponent"), opp),
		h("label", {}, tr("game.you_play"), seatSel),
		h("label", {}, tr("game.your_name"), nameInput),
		err,
		h("div", { class: "row" }, start, h("button", { onclick: () => dlg.close() }, tr("common.cancel")))
	);
	dlg.addEventListener("close", () => dlg.remove());
	document.body.append(dlg);
	if (typeof dlg.showModal === "function") dlg.showModal();
	else dlg.setAttribute("open", "");
}
