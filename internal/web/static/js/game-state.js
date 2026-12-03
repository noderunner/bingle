// The state of the game page, which its modules share. A soft navigation
// (nav.js) runs game.js again but not the modules it imports, so game.js
// starts the state anew each time it runs.
//
// The page's modules make their requests through the api here, not api.js's:
// it is bound to the page (nav.js's boundToPage), so an answer that comes
// after the player has gone to another page reaches no code of the page left,
// which would otherwise write it into the state of the next game.

import { api as sharedApi } from "./api.js";
import { boundToPage } from "./nav.js";
import { store } from "./util.js";
import { MoveBuilder } from "./builder.js";

export let code = null;
export let S = null;
export let api = null;

export function startState() {
	code = document.body.dataset.roomCode;
	api = boundToPage(sharedApi);
	S = {
		connected: null, // the seats that show as connected; null until the socket says
		code,
		info: null,
		game: null,
		state: null, // full position document of the live position
		moves: [],
		viewSeq: null, // null = live; otherwise the move number being viewed (a move is one impulse)
		rows: 0, // the selections in S.moves, which move events count
		taken: 0, // the move events taken, shown or waiting to be (game-pace.js)
		takenPly: 0, // the ply the last of them leaves the game at
		takenState: null, // the position of the last of them
		viewCache: new Map(),
		hold: null, // {state, zones, ms, timer}: a finished trick still drawn where it was played
		again: null, // {from, list, k, state, queue, timer}: the moves since the viewer's last turn, shown again over the live position
		legal: [],
		builder: new MoveBuilder([]),
		moveQueue: null, // {units: Map("area|piece" -> count)}: the units of a Move, from any areas, on their way to one destination
		passAsked: false, // Pass was pressed, and the card asks whether to give up the Power left
		passConfirmed: false,
		moveGroup: null, // {count, seq}: how many steps the last destination sent, and where that left the move list
		preview: null, // {notation, cells} for a complete, not-yet-submitted move
		previewToken: 0,
		me: { name: null, seat: 0 },
		// The seats this browser plays: one, or — in a game against oneself —
		// several, each named "<name> · <faction>". `me` follows the one to move.
		mine: [],
		homeSeat: 0, // the first of them: the viewpoint of the page
		flipped: false,
		flippedByUser: false,
		busy: false,
		skewMs: 0, // server clock minus local clock, for countdowns
		analysis: null, // {base, moves: [notation], sim, builder} while exploring variations
		hint: null, // {notation, gestures, bot, key}: a bot's suggestion for the position shown
		hintBusy: false,
		conn: "connecting",
		finalMove: null, // the selection that would complete the move: it waits for Submit
		pending: null, // the pending move (ADR 0114): { ply, groups: [[notation, …], …], state, legal }; nothing of it is sent yet
		confirmResign: false,
		settings: {
			confirm: store.get("bingle.confirm", true),
			coords: store.get("bingle.coords", true),
			hints: store.get("bingle.hints", true),
			lastMove: store.get("bingle.lastMove", true),
			animate: store.get("bingle.animate", true),
			// How fast moves that arrive together are shown (game-pace.js): off, fast, normal or slow.
			movePace: store.get("bingle.movePace", "normal"),
			battleAnim: store.get("bingle.battleAnim", true),
			board: store.get("bingle.board", "wood"),
			// Size of the big piece buttons in the player panes (a multiplier).
			tileScale: Number(store.get("bingle.tileScale", 1)) || 1,
			// Which layers of an area map are drawn: its names and its units, and the
			// layers its page script adds (mapLayers), each remembered by id.
			names: store.get("bingle.layer.names", true),
			units: store.get("bingle.layer.units", true),
		},
		lastPiece: null, // piece type most recently placed (quick placement)
		inspect: null, // square under the pointer, for the stack inspector
		unitInfo: null, // {pos, piece, color}: the unit whose card is open (area maps)
		autoplay: null, // interval handle while history auto-play runs
		fatal: null,
		retired: null, // {name, moves}: a game the server no longer offers, shown as a record
		tut: null, // {family, ref, doc, read, hint (the step whose hint shows), pending}: the tutorial this room plays (ADR 0077)
		spectating: !!store.get("bingle.watch." + code, false),
		bots: null, // built-in bots, fetched when a waiting table could use one
		reactions: null, // {abilities, targeted, ask_all, ask_seats, others, pending}: this player's reaction settings
		nextGame: null, // the room of the player's next game of a real-time tournament
		autoPlayTimeout: null, // {enabled, timeout_seconds, deadline}: this player's Auto-Play Timeout
		factions: null, // the factions an open seat can be given in the lobby ([] when the game has none)
		lobbyBusy: false,
	};
}

export function isLive() {
	return S.viewSeq === null;
}

// The game's own page script (ADR 0124) draws the parts of a ruleset's view that
// only it knows (counters, marks, unit cards).
export const page = () => (S.info && S.info.page) || {};

// A game whose impulse gathers units from any areas into one destination (ADR 0100)
// says how through its page script's groupMove; elsewhere a unit moves alone.
export const groupMove = () => page().groupMove || null;

export function inAnalysis() {
	return S.analysis !== null;
}

export function activeBuilder() {
	return inAnalysis() ? S.analysis.builder : S.builder;
}

/**
 * Whether the server describes the game with a view (state.ext.view): a Go ruleset,
 * or a declared game of patience, which sends the view its ruleset did (ADR 0122).
 */
export function isRuleset() {
	return !!S.info && (S.info.engine === "ruleset" || !!S.info.view);
}

export function seatInfo(seat) {
	return (S.game.seats || []).find((s) => s.seat === seat) || null;
}

export function seatName(seat) {
	const si = seatInfo(seat);
	if (si && si.name) return si.name;
	return null;
}

export function queueKey(from, piece) {
	return `${from}|${piece}`;
}

/** One entry per unit: {from, piece}. */
export function queuedUnits() {
	return [...S.moveQueue.units.entries()].flatMap(([key, n]) => {
		const i = key.indexOf("|");
		return Array(n).fill({ from: key.slice(0, i), piece: key.slice(i + 1) });
	});
}
