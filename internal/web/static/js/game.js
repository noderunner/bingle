// The game page's controller. See docs/ui.md for the interaction model.

import { FAIR_PLAY, ratingText } from "./ratings.js";
import { h, s, clear, store, rememberGame, nameFor, lastName, ago, titleCase, toast, setTurnBadge, reconnectDelay, brandName, gameEnding, gameDrawn } from "./util.js";
import { ApiError, gameTitle } from "./api.js";
import { MoveBuilder } from "./builder.js";
import { renderBoard, pieceIcon, describeStack, isNested, hasHexStyles, defaultHexStyle } from "./render.js";
import { classWord, colorClass, colorPaint, paintWord, seatKey, useColors } from "./paint.js";
import { showRules as openRules } from "./rules.js";
import { keepChatFocus, loadChat, receiveChat, receiveTranslation, chatCard, chatSeen, chatUnread } from "./chat.js";
import { handleBadge } from "./friend-badge.js";
import { voiceControls, voiceEvent, voiceResync } from "./voice.js";
import { installNav, navigate } from "./nav.js";
import { installTopbar } from "./topbar.js";
import { notifyHidden, notifyOn, setNotify } from "./browser-notify.js";
import { mountGameNotify, applyProfileDefault } from "./notify-ui.js";
import { LAYOUTS, isMobileLayout, isLandscape, layoutChoice, setLayoutChoice, mobileShell, onScreenChange } from "./mobile.js";
import { keepJoinFields, lobbyCard, seatCodeInput } from "./lobby.js";
import { hoverCard, hideHoverCard, restCards } from "./tooltip.js";
import { createOptionsWindow } from "./options.js";
import { cameTogether, cardTable, choiceGrid, choiceIcon, hideCardZoom, redrawCenter } from "./cards.js";
import { solitaireTable } from "./solitaire.js";
import { rulesIcon, replayIcon } from "./ui-icons.js";
import { statIcon as plainStatIcon } from "./stat-icons.js";
import { themesFor, themeById } from "./themes.js";
import { useCardSet } from "./card-sets.js";
import { clientLink } from "./client-setup.js";
import { isExpected } from "./tutorial.js";
import { t as tr, lang, tParts } from "./i18n.js";
import { S, api, code, startState, isLive, page, groupMove, inAnalysis, activeBuilder, isRuleset, seatInfo, seatName, queueKey, queuedUnits } from "./game-state.js";
import { initAutoPlay, loadAutoPlay, updateAutoPlay } from "./game-autoplay.js";
import { initReactions, loadReactions, updateReactionDock, askShortcuts } from "./game-reactions.js";
import { initAnalysis, startAnalysis, analysisPlay, analysisBack, exitAnalysis, showImport, playFromHere } from "./game-analysis.js";
import { initKeyboard } from "./game-keyboard.js";
import { makeQueue, realClock, handClock, PACES, CAP_MS, TIMED_CAP_MS } from "./game-pace.js";
import { supplyCard, supplyRows, supplyName, colorCounter } from "./game-supply.js";
import {
	initTutorial,
	loadTutorial,
	tutorialAllows,
	tutorialAllowsPath,
	tutorialCanUndo,
	tutorialCard,
	tutorialExpected,
	tutorialLookingBack,
	tutorialMarkControls,
	tutorialMoveGroup,
	tutorialQueueGoesTo,
	tutorialShown,
	tutorialSpotlight,
	tutorialState,
	tutorialStep,
	tutorialTick,
	tutorialWantsUnit,
} from "./game-tutorial.js";

installNav();

const root = document.getElementById("game-root");
startState();
initAnalysis({ render, seatLabel });
initTutorial({ actingSeat, render, rulesetView, setHash, settle, viewMove });
initReactions({ keyOf, optionsWindow: () => optionsWin, refreshGame, render, seatLabel });
initAutoPlay({ optionsWindow: () => optionsWin, isActive, formatClock });

// Moves that arrive together are shown one at a time (game-pace.js, ADR 0178). A test may
// set window.bingleTest = {handClock: true} before the page runs, to move the clock itself.
const paceClock = window.bingleTest && window.bingleTest.handClock ? handClock() : realClock;
if (paceClock !== realClock) window.bingleTest.clock = paceClock;
const pace = makeQueue({
	clock: paceClock,
	show: showMove,
	gaps: paceGaps,
	cap: () => (isTimed() ? TIMED_CAP_MS : CAP_MS),
	// Behind a seat's own view, a selection inside another's impulse cannot be read on its
	// own (`at_ply` counts impulses): it is shown with the impulse's end.
	join: (a, b) => ownView() && !a.ends_impulse && b.ply === a.ply,
});
if (window.bingleTest) Object.assign(window.bingleTest, { pace, shown: () => S.rows, taken: () => S.taken });

function paceGaps() {
	const gaps = PACES[S.settings.movePace];
	if (!gaps || document.hidden || S.tut || !isLive() || inAnalysis() || !S.info || !S.game) return null;
	// A game for one seat, a game against oneself, and a table of bots alone (which the
	// server paces itself).
	if (S.info.seats.length < 2 || S.mine.length > 1) return null;
	const seats = S.game.seats || [];
	if (seats.length && seats.every((s) => s.bot)) return null;
	return gaps;
}

function isTimed() {
	return !!S.game && (S.game.move_time_seconds > 0 || !!S.game.clock || !!S.game.real_time);
}

function ownView() {
	return isRuleset() && !!S.me.seat && !!S.me.name;
}

/** Resolves once every move still waiting is shown. */
function catchUp() {
	return pace.flush();
}

// A finished trick stays where it was played (ADR 0182) until the next move is shown, or
// for the gap between two impulses when nothing waits. What a load shows holds nothing:
// the hold is of one position.
function holdTrick(before, last) {
	endHold();
	const gaps = paceGaps();
	const zones = gaps ? cameTogether(viewOf(before), viewOf(S.state)) : [];
	if (zones.length) S.hold = { state: S.state, zones, ms: last ? gaps[0] : null, timer: null };
}

function trickHeld() {
	return S.hold && S.hold.state === S.state && isLive() && !inAnalysis() ? S.hold : null;
}

/** The player's hand stays as it is: they may be choosing a card. */
function endHold() {
	const hold = S.hold;
	if (!hold) return;
	const drawn = trickHeld();
	if (hold.timer !== null) paceClock.cancel(hold.timer);
	S.hold = null;
	const center = drawn && document.querySelector("#card-table .ct-center");
	if (center) S.ctPrev = redrawCenter(center, cardContext(rulesetView()));
}

// Show again (docs/ui.md): the position at the end of the viewer's last full turn, then the one
// after each move the others played since, at the pace the player chose (*Normal* at *At once*)
// and with no cap, since the player asked for it. It is drawn over the live position and changes
// nothing of the game: S.moves, S.state and the clocks stay as they are, and nothing is offered
// to play. A click or a key, a move shown, a load or the history ends it.
async function startAgain() {
	if (S.again) return endAgain();
	const { from, list } = sinceMoves();
	if (!list.length) return;
	endHold();
	const run = { from, list, k: 0, state: null, queue: null, timer: null, positions: new Map() };
	S.again = run;
	const read = (at) => {
		if (!run.positions.has(at)) run.positions.set(at, api.state(code, at, S.me.name).then((r) => r.state));
		return run.positions.get(at);
	};
	run.read = read;
	try {
		run.state = await read(from);
	} catch (_) {
		if (S.again === run) S.again = null;
		return;
	}
	if (S.again !== run) return;
	const gaps = () => PACES[S.settings.movePace] || PACES.normal;
	run.queue = makeQueue({ clock: paceClock, show: (group, { current }) => showAgain(run, group[0], current), gaps, cap: () => Infinity });
	if (window.bingleTest) window.bingleTest.again = run;
	// The first frame is the start, shown at once; each move comes an impulse's gap after the one before.
	run.queue.push({ ply: from, k: 0, at: from });
	list.forEach((m, i) => run.queue.push({ ply: m.index + 1, k: i + 1, at: m.index + 1 }));
}

async function showAgain(run, item, current) {
	try {
		const state = await run.read(item.at);
		if (!current() || S.again !== run) return;
		run.state = state;
		run.k = item.k;
	} catch (_) {
		return; // a position that cannot be read is skipped
	}
	const next = run.list[item.k];
	if (next) run.read(next.index + 1).catch(() => {});
	// The page is drawn anew: the button keeps the focus it had.
	const focused = document.activeElement && document.activeElement.id === "show-again";
	render();
	if (focused) document.getElementById("show-again")?.focus();
	// After the last frame the board goes back to the game, an impulse's gap later.
	if (item.k === run.list.length) run.timer = paceClock.after(gapsOf()[0], () => endAgain());
}

function gapsOf() {
	return PACES[S.settings.movePace] || PACES.normal;
}

/** `draw` is false for a caller that draws next anyway. */
function endAgain(draw = true) {
	const run = S.again;
	if (!run) return false;
	S.again = null;
	if (run.queue) run.queue.clear();
	if (run.timer !== null) paceClock.cancel(run.timer);
	if (draw) render();
	return true;
}

let ws = null;
let wsRetry = 0;
let wsStopped = false;
let titleBase = brandName();
let confirmTimer = null;
let mapFit = null; // the observer that keeps what is above and below a map as wide as the map
let mapOverlay = null; // a card laid over the map (a unit's), put back each time the map is drawn

async function boot() {
	initOptions();
	// The title and the icon of the tab are this game's.
	installTopbar({ manageTitle: false });
	try {
		S.game = await api.game(code);
		if (S.game.retired) {
			// The server no longer offers this game: what was played is a record.
			S.retired = { name: S.game.game_name || S.game.game_def_id, moves: (await api.moves(code)) || [] };
			titleBase = S.retired.name;
			render();
			return;
		}
		S.info = await api.gameDef(S.game.game_def_id);
		useColors(S.info);
		if (S.game.tutorial) await loadTutorial();
	} catch (err) {
		S.fatal = err instanceof ApiError && err.status === 404 ? tr("game.no_room", { code }) : String(err.message || err);
		render();
		return;
	}
	titleBase = gameTitle(S.info);
	noteServerTime(S.game.server_time);
	resolveIdentity();
	await Promise.all([loadPosition(), loadChat(code)]);
	if (S.me.seat && !S.flippedByUser) S.flipped = defaultFlipped();
	// Back in the browser's tab, a message is read only if the chat is what is showing.
	document.addEventListener("visibilitychange", () => {
		if (!document.hidden && chatOnScreen()) chatSeen();
		paintMobileBadges();
	});
	onScreenChange(() => {
		render();
		// Back upright, the log is where the player left it: show what is new.
		if (S.mPage === "log" && !isLandscape()) showLogEnd();
	});
	connect();
	render();
	try {
		// The page lays out differently on wide screens: redraw across the line.
		window.matchMedia("(min-width: 1500px)").addEventListener("change", () => render());
	} catch (_) {
		/* old browsers keep the layout they opened with */
	}
	const wanted = /^#move=(\d+)$/.exec(location.hash || "");
	if (wanted && Number(wanted[1]) < S.moves.length) viewMove(Number(wanted[1]));
	window.setInterval(() => {
		const el = document.getElementById("last-move-age");
		if (el) el.textContent = lastMoveAgeText();
	}, 30000);
	clockTimer = window.setInterval(tickClocks, 1000);
	window.setInterval(checkInSync, SYNC_CHECK_MS);
}

const SYNC_CHECK_MS = 20000;

/**
 * A burst of bot moves can outrun the page, which then waits on a seat that has long
 * since played: after a silence it asks whether the game moved on without it.
 */
async function checkInSync() {
	if (!S.game || S.game.status !== "active" || !isLive() || inAnalysis() || S.busy || isMyImpulse()) return;
	if (Date.now() - (S.lastHeard || 0) < SYNC_CHECK_MS) return;
	try {
		const g = await api.game(code);
		S.lastHeard = Date.now();
		// The seat to play is what a missed event leaves wrong, and what leaves a page waiting.
		if (g.impulse_seat !== S.game.impulse_seat || g.status !== S.game.status) {
			await refreshGame();
			render();
		}
	} catch (_) {
		/* the next check tries again */
	}
}

function resolveIdentity() {
	// The seat the server says is this browser's, for when the browser has no name for
	// the game: a phone that adopted the guest key of the laptop that took the seat.
	const yours = (S.game.seats || []).find((s) => s.yours && !s.bot);
	const name = nameFor(code) || (yours ? yours.name : null);
	S.me = { name: null, seat: 0 };
	S.mine = [];
	S.homeSeat = 0;
	S.notYours = null;
	if (!name) return;
	const lower = name.toLowerCase();
	const seats = S.game.seats || [];
	let seat = seats.find((s) => s.name && s.name.toLowerCase() === lower);
	// A name is not a seat: one that an account or a guest holds is this browser's only
	// when the server says so.
	if (seat && (seat.handle || seat.guest) && !seat.yours) {
		S.notYours = seat.name;
		seat = null;
	}
	if (seat) {
		// The seats played besides one's own in a game against oneself are named
		// after their player: "Alice · White".
		S.mine = seats
			.filter((s) => s.name && (s.seat === seat.seat || (s.name.toLowerCase().startsWith(lower + " · ") && (s.yours || !(s.handle || s.guest)))))
			.map((s) => ({ seat: s.seat, name: s.name }));
		S.homeSeat = seat.seat;
		S.me = { name: seat.name, seat: seat.seat };
		// In a tutorial the learner plays their own seat; the page plays the others.
		if (S.tut) {
			const learner = S.tut.doc.seat || 1;
			// The learner's seat is not always the first one of theirs the server lists.
			const own = S.mine.find((m) => m.seat === learner) || seats.filter((s) => s.seat === learner && s.yours && !s.bot).map((s) => ({ seat: s.seat, name: s.name }))[0];
			if (own) {
				S.mine = [own];
				S.me = { name: own.name, seat: own.seat };
				S.homeSeat = own.seat;
			}
		}
		syncMe();
		if (!S.flippedByUser) S.flipped = defaultFlipped();
	}
}

function syncMe() {
	if (S.mine.length < 2 || !S.game) return;
	const onMove = isActive() ? S.mine.find((m) => m.seat === S.game.impulse_seat) : null;
	const cur = onMove || S.mine.find((m) => m.seat === S.me.seat) || S.mine[0];
	S.me = { name: cur.name, seat: cur.seat };
}

function isMine(seat) {
	return S.mine.some((m) => m.seat === seat);
}

function defaultFlipped() {
	// Put the viewer's home side at the bottom of the board. "Home" is where
	// their pieces start; games that start from an empty board (Go, Tak,
	// Hex, ...) have no home side, so the board is left as drawn.
	const b = S.info.board;
	if (b.kind !== "grid" || !S.me.seat) return false;
	const color = colorOf(S.me.seat);
	const ys = new Map(b.positions.map((p) => [p.id, p.y]));
	let sum = 0;
	let n = 0;
	for (const [pos, stack] of Object.entries((S.info.start && S.info.start.cells) || {})) {
		if (stack.length && stack[stack.length - 1].color === color && ys.has(pos)) {
			sum += ys.get(pos);
			n++;
		}
	}
	if (n === 0) return false;
	return sum / n < (b.height - 1) / 2;
}

async function loadPosition() {
	endAgain(false);
	const taken = S.taken;
	const [st, mv] = await Promise.all([api.state(code, null, S.me.name), api.moves(code)]);
	const rows = mv.reduce((n, m) => n + (m.selections ? m.selections.length : 1), 0);
	const after = pace.drop((item) => item.seq > rows);
	const follows = after.length > 0 && after[0].seq === rows + 1;
	// A move that came while this was read, and waits no longer, may be newer than it. It
	// brought its position with it: the page keeps what it shows.
	if (S.taken > taken && !follows && (rows < S.taken || st.ply < S.takenPly)) {
		await Promise.all([loadLegal(), loadReactions(), loadAutoPlay()]);
		return;
	}
	S.state = st.state;
	S.moves = mv;
	S.rows = rows;
	S.game.status = st.status;
	S.game.impulse_seat = st.impulse_seat;
	S.game.move_seq = st.move_seq;
	S.game.ply = st.ply || 0;
	S.game.winner_seat = st.winner_seat;
	S.game.drawn_seats = st.drawn_seats || [];
	S.game.all_lost = !!st.all_lost;
	S.game.end_reason = st.end_reason;
	S.game.end_detail = st.end_detail;
	S.viewCache.clear();
	if (S.viewSeq !== null && S.viewSeq >= S.moves.length) S.viewSeq = null;
	// What this load shows does not wait to be shown again. What came while it was read
	// is shown now if it follows on; anything else is dropped (an undo's).
	S.taken = S.rows;
	S.takenPly = S.game.ply;
	S.takenState = S.state;
	if (follows) {
		const l = after[after.length - 1];
		S.taken = l.seq;
		S.takenPly = l.ends_impulse ? l.ply : l.ply - 1;
		S.takenState = l.state;
		pace.flush();
	} else {
		pace.clear();
	}
	await Promise.all([loadLegal(), loadReactions(), loadAutoPlay()]);
}

async function refreshGame() {
	// The game as the server sends it has no ply: the one shown stays until the
	// position is loaded, or every move would count as part of an open turn.
	const g = await api.game(code);
	if (S.game) g.ply = S.game.ply;
	S.game = g;
	// Another faction was given to an open seat in the lobby: the game is another
	// definition now, with other names and colors.
	if (S.info && S.game.game_def_id !== S.info.id) {
		S.info = await api.gameDef(S.game.game_def_id);
		useColors(S.info);
		titleBase = gameTitle(S.info);
	}
	noteServerTime(S.game.server_time);
	resolveIdentity();
	await loadPosition();
}

/** Actions that stay a click even when nothing else is left to choose. */
function manualActions() {
	const rv = rulesetView() || {};
	return [...(rv.panel_actions || []), ...(page().manualActions ? page().manualActions(rv) : [])];
}

/** The same position loaded again keeps the builder's gestures. */
function builderSpot() {
	return `${S.rows}:${S.game.impulse_seat}:${pendingSelections().length}`;
}

/**
 * The options shown stay until the new ones come, since nothing is drawn in between: a
 * gesture made meanwhile on the same position stands, and one on a position since left goes.
 */
async function loadLegal() {
	S.passAsked = false;
	S.preview = null;
	let legal = [];
	if (isMyImpulse() && (await resumePending())) {
		legal = S.legal; // the pending move's position and options are in place
	} else if (isMyImpulse()) {
		try {
			const res = await api.selections(code, "");
			legal = res.options || [];
		} catch (_) {
			legal = [];
		}
	}
	const kept = S.builder && S.builderSpot === builderSpot() ? S.builder.manualGestures() : [];
	S.legal = legal;
	resetBuilder(kept);
}

function resetBuilder(kept = []) {
	MoveBuilder.manual = manualActions();
	S.builder = new MoveBuilder(S.legal);
	S.builderSpot = builderSpot();
	// The position moved on under a queue: keep it only if it can still be played.
	if (S.moveQueue && !queuedUnits().every((u) => unitCost(queueMoves(), u.piece, u.from) !== null)) S.moveQueue = null;
	S.builder.autoAdvance();
	for (const g of kept) {
		if (!S.builder.options().some((o) => o.kind === g.kind && String(o.value) === String(g.value))) break;
		S.builder.push(g.kind, g.value);
		S.builder.autoAdvance();
	}
}

// The pending move (ADR 0114): the selections of this impulse made so far. They stay
// in the page, which shows the position after them, until they end the impulse; then
// the move goes to the server whole. Back takes selections off it without asking the
// server. A game for one seat may stop after any selection, and a tutorial's script
// counts them, so those send each selection as it is made.

const SELECTION_SEPARATOR = "; ";

function wholeImpulses() {
	return !playingAlone() && !S.tut;
}

function pendingKey() {
	return `bingle.pending.${code}.${S.me.seat}`;
}

function pendingNotation(groups) {
	return groups.flat().join(SELECTION_SEPARATOR);
}

function pendingSelections() {
	return S.pending ? S.pending.groups.flat() : [];
}

/** `view` is the selections query's answer at this position. */
function holdPending(groups, ply, view) {
	S.pending = { ply, groups, state: view.state, legal: view.options || [] };
	S.state = S.pending.state;
	S.legal = S.pending.legal;
	S.viewCache.clear();
	store.set(pendingKey(), { ply, groups });
	resetBuilder();
}

function dropPending() {
	if (!S.pending && store.get(pendingKey()) === null) return;
	S.pending = null;
	try {
		window.localStorage.removeItem(pendingKey());
	} catch (_) {
		/* storage unavailable: there is nothing kept to forget */
	}
}

/**
 * Puts back the pending move if it was made at this ply; one kept from before a reload
 * is asked about again. False when there is none.
 */
async function resumePending() {
	if (!wholeImpulses()) return false;
	if (S.pending && S.pending.ply === S.game.ply) {
		S.state = S.pending.state;
		S.legal = S.pending.legal;
		S.viewCache.clear();
		return true;
	}
	const kept = S.pending || store.get(pendingKey());
	if (!kept || kept.ply !== S.game.ply || !Array.isArray(kept.groups) || !kept.groups.length) {
		dropPending();
		return false;
	}
	try {
		const view = await api.selections(code, pendingNotation(kept.groups), kept.ply);
		if (!view.complete && view.state) {
			holdPending(kept.groups, kept.ply, view);
			return true;
		}
	} catch (_) {
		/* the game moved on, or the move no longer reads: start it again */
	}
	dropPending();
	return false;
}

/** Adds to the pending move, sent once they end the impulse, or sends one call each. */
async function playSelections(notations) {
	const oneByOne = !wholeImpulses();
	let sent = 0;
	S.busy = true;
	render();
	try {
		if (oneByOne) {
			for (const notation of notations) {
				await api.move(code, S.me.name, notation);
				sent++;
			}
		} else {
			const groups = [...(S.pending ? S.pending.groups : []), notations];
			const ply = S.game.ply;
			const view = await api.selections(code, pendingNotation(groups), ply);
			if (!view.complete) {
				const before = S.state;
				holdPending(groups, ply, view);
				holdTrick(before, true);
				return;
			}
			await api.move(code, S.me.name, pendingNotation(groups), ply);
			dropPending();
		}
		await settleOwnMove();
	} catch (err) {
		toast(err.message || tr("game.move_rejected"), "error");
		// The game moved on under the pending move (a timeout, a resignation): it is gone.
		if (err instanceof ApiError && err.status === 409) dropPending();
		await settle().catch(() => {});
	} finally {
		// The units of one destination went together, and come back together.
		if (oneByOne) S.moveGroup = sent ? { count: sent, seq: S.moves.length } : null;
		S.busy = false;
		S.preview = null;
		render();
	}
}

/** The server never had the pending move. */
async function backSelection() {
	const { ply, groups } = S.pending;
	const rest = groups.slice(0, -1);
	S.busy = true;
	render();
	try {
		if (rest.length) {
			holdPending(rest, ply, await api.selections(code, pendingNotation(rest), ply));
		} else {
			dropPending();
			await loadPosition();
		}
	} catch (err) {
		toast(err.message, "error");
		dropPending();
		await settle().catch(() => {});
	} finally {
		S.busy = false;
		render();
	}
}

function noteServerTime(iso) {
	const t = Date.parse(iso || "");
	if (!Number.isNaN(t)) S.skewMs = t - Date.now();
}

function msLeft() {
	const g = S.game;
	if (!g || g.status !== "active" || !g.impulse_deadline) return null;
	const deadline = Date.parse(g.impulse_deadline);
	if (Number.isNaN(deadline)) return null;
	return deadline - (Date.now() + S.skewMs);
}

function formatClock(ms) {
	if (ms <= 0) return "0:00";
	const total = Math.ceil(ms / 1000);
	const d = Math.floor(total / 86400);
	const h = Math.floor((total % 86400) / 3600);
	const m = Math.floor((total % 3600) / 60);
	const sec = total % 60;
	if (d > 0) return `${d}d ${h}h`;
	if (h > 0) return `${h}:${String(m).padStart(2, "0")}:${String(sec).padStart(2, "0")}`;
	return `${m}:${String(sec).padStart(2, "0")}`;
}

let clockTimer = null;
let expiryRefreshed = false;

function gameClock() {
	const c = S.game && S.game.clock;
	return c && Array.isArray(c.seats) && c.seats.length ? c : null;
}

/** The seat whose clock runs counts down to the turn's deadline; the others hold what they had. */
function seatMsLeft(seat) {
	const c = gameClock();
	if (!c) return null;
	const own = c.seats.find((s) => s.seat === seat);
	if (!own) return null;
	if (c.running === seat) {
		const live = msLeft();
		if (live !== null) return live;
	}
	return own.seconds_left * 1000;
}

function tickClocks() {
	const left = msLeft();
	for (const el of document.querySelectorAll("[data-clock]")) {
		// data-clock is a seat number for a game clock, "turn" for the
		// allowance of the turn in progress.
		const seat = Number(el.dataset.clock);
		const ms = seat ? seatMsLeft(seat) : left;
		if (ms === null) {
			el.textContent = "";
			continue;
		}
		el.textContent = "⏱ " + formatClock(ms);
		el.classList.toggle("low", ms < 60000);
		el.classList.toggle("running", !seat || (gameClock() || {}).running === seat);
	}
	if (left !== null && left <= 0 && !expiryRefreshed) {
		// The server ends the game on its next look at it; ask it to look.
		expiryRefreshed = true;
		refreshGame()
			.then(() => {
				expiryRefreshed = false;
				render();
			})
			.catch(() => {
				expiryRefreshed = false;
			});
	}
}

function seatDef(seat) {
	return S.info.seats.find((s) => s.seat === seat) || null;
}

function isActive() {
	return S.game && S.game.status === "active";
}

function isMyImpulse() {
	return isActive() && S.me.seat !== 0 && S.game.impulse_seat === S.me.seat;
}

/** A map of areas has one way up and no board theme. */
function isAreaMap() {
	return !!S.info && !!S.info.board && S.info.board.style === "areas";
}

const ask = (name, fallback) => (...args) => (page()[name] ? page()[name](...args) : fallback);
const statIcon = (kind, label, px) => (page().statIcon && gameDrawn(page().statIcon(kind, label, px))) || plainStatIcon(kind, label, px);
const spellMark = ask("spellMark", null);
const enterBlock = ask("enterBlock", null);
const bookRequirements = ask("bookRequirements", []);
const abilitiesBlock = ask("abilitiesBlock", null);
const unitText = ask("unitText", null);
const neutralTip = ask("neutralTip", null);
// A unit that holds a place is its type with a prefix the game's notation gives it,
// which its page script names.
const heldPrefix = () => page().heldPrefix || "";
const isHeld = (piece) => !!heldPrefix() && String(piece).startsWith(heldPrefix());
const heldPiece = (type) => heldPrefix() + type;
const hasEmergence = ask("hasEmergence", false);

function actingSeat() {
	if (tutorialLookingBack()) return 0;
	if (inAnalysis()) {
		const sim = S.analysis.sim;
		return sim && !sim.game_ended && sim.impulse_seat ? sim.impulse_seat : 0;
	}
	return isLive() && isMyImpulse() && !S.busy && !S.again ? S.me.seat : 0;
}

function seatLabel(seat) {
	const d = seatDef(seat);
	return d ? d.label : tr("game.seat_n", { n: seat });
}

/** `stop` writes each color's paint. */
function seatGradient(seat, stop = (paint) => paint) {
	const blend = (seatDef(seat) || {}).blend;
	return blend && blend.length === 2 ? `linear-gradient(90deg, ${stop(colorPaint(blend[0]))}, ${stop(colorPaint(blend[1]))})` : null;
}

/** Mixed with the text color, so that yellow or black can be read on any theme. */
function seatWord(seat) {
	const gradient = seatGradient(seat, (paint) => `color-mix(in srgb, ${paint} 72%, var(--text))`);
	return h("span", { class: "seat-word", style: gradient ? `background-image: ${gradient}` : null }, seatLabel(seat));
}

/** The players' names are marked as theirs, which no language translates. */
function withSeatWords(text) {
	const seats = S.info.seats.filter((s) => seatGradient(s.seat));
	const people = [...new Set((S.game.seats || []).map((s) => s.name).filter(Boolean))].sort((a, b) => b.length - a.length);
	if (!seats.length && !people.length) return [text];
	const word = (w) => `(?<![\\p{L}\\p{N}])${escapeRegExp(w)}(?![\\p{L}\\p{N}])`;
	const names = new RegExp(`(${[...seats.map((s) => s.label), ...people].map(word).join("|")})`, "u");
	return String(text)
		.split(names)
		.map((part, i) => {
			if (i % 2 === 0) return part;
			const seat = seats.find((s) => s.label === part);
			return seat ? seatWord(seat.seat) : h("bdi", { translate: "no" }, part);
		});
}

/** A seat a bot took over was somebody's until then. */
function seatNameAt(seat, seq) {
	const was = (seatInfo(seat) || {}).replaced;
	return was && seq && seq <= was.move_seq ? was.name : seatName(seat);
}

function displayName(seat) {
	return seatName(seat) || tr("game.open");
}

function colorOf(seat) {
	const d = seatDef(seat);
	return d ? d.color : "white";
}

function openingActive() {
	const op = S.info.opening;
	return !!op && currentState().ply < op.plies && (isLive() || inAnalysis());
}

function placementColor() {
	// During an "opponent" opening the stone placed takes the opposing color.
	const seat = actingSeat() || S.me.seat;
	if (openingActive() && S.info.opening.owner === "opponent") {
		const other = S.info.seats.find((s) => s.seat !== seat);
		if (other) return other.color;
	}
	return seat ? colorOf(seat) : "white";
}

function currentCells() {
	const shown = tutorialShown();
	if (shown) return shown.cells || {};
	if (inAnalysis() && S.analysis.sim) return movedSoFar(S.analysis.sim.state.cells);
	if (!isLive()) {
		const v = S.viewCache.get(S.viewSeq);
		return v ? v.cells : {};
	}
	if (S.again && S.again.state) return S.again.state.cells || {};
	if (S.preview) return S.preview.cells;
	if (S.moveQueue && S.state) return withoutQueued(S.state.cells);
	return S.state ? movedSoFar(S.state.cells) : {};
}

/**
 * While a declared game's move is half made and only its aim is left (an Amazon's
 * arrow), the piece stands where it went. Not for a ruleset, whose aim may mean
 * something else.
 */
function movedSoFar(cells) {
	if (isRuleset() || !actingSeat()) return cells;
	const b = activeBuilder();
	const moves = b.gestures.length ? b.candidates() : [];
	const { from, to } = moves[0] || {};
	if (!from || !to || from === to || !moves.every((m) => m.from === from && m.to === to && m.aim)) return cells;
	if (!b.gestures.some((g) => g.kind === "pos" && g.value === to)) return cells;
	const stack = [...(cells[from] || [])];
	const piece = stack.pop();
	if (!piece) return cells;
	return { ...cells, [from]: stack, [to]: [...(cells[to] || []), piece] };
}

/** Queued units are shown in the impulse card instead of on the board. */
function withoutQueued(cells) {
	const color = colorOf(S.game.impulse_seat);
	const out = { ...cells };
	for (const { from, piece } of queuedUnits()) {
		const stack = [...(out[from] || [])];
		const [kind, whose] = namedPiece(piece);
		const i = stack.findLastIndex((pc) => pc.piece === plainPiece(kind) && pc.color === (whose || color));
		if (i >= 0) stack.splice(i, 1);
		out[from] = stack;
	}
	return out;
}

function shownHolders() {
	const holders = (rulesetView() || {}).holders || null;
	const q = S.moveQueue;
	if (!holders || !q) return holders;
	const rest = { ...holders };
	for (const { from, piece } of queuedUnits()) if (piece === heldPiece(holders[from])) delete rest[from];
	return rest;
}

function currentState() {
	const shown = tutorialShown();
	if (shown) return shown;
	if (inAnalysis() && S.analysis.sim) return S.analysis.sim.state;
	if (S.again && S.again.state && isLive()) return S.again.state;
	if (!isLive()) return S.viewCache.get(S.viewSeq) || { cells: {}, reserves: {}, ply: 0 };
	return S.state || { cells: {}, reserves: {}, ply: 0 };
}

function squaresOf(m) {
	// A move of several selections marks the squares of each of them.
	const out = [];
	for (const x of m.selections || [m]) {
		if (x.from) out.push(x.from);
		if (x.path && x.path.length) out.push(...x.path);
		else if (x.to) out.push(x.to);
		if (x.aim) out.push(x.aim);
	}
	return [...new Set(out)];
}

/** Where a piece left in a move: its selections' origins, but for a square it only passed through (a step that lands where the next starts). */
function originsOf(m) {
	const each = m.selections || [m];
	const landed = new Set(each.flatMap((x) => (x.path && x.path.length ? x.path : [x.to])).filter(Boolean));
	return [...new Set(each.map((x) => x.from).filter((at) => at && !landed.has(at)))];
}

/**
 * The last move to tint (docs/ui.md): the one shown last, or while show again runs the one it has
 * just shown (none at its start). At a table of three or more it is the last that was played on
 * the board (a pass, a card or an answer to a reaction leaves the move before it tinted; while
 * show again runs, back to where it started), tinted in the paint of the seat that played it,
 * darker where a piece left (`from`) than where it went.
 */
function lastMoveTint() {
	if (inAnalysis() || !S.settings.lastMove) return null;
	const byPaint = S.info.seats.length >= 3;
	let upTo = isLive() ? S.moves.length : S.viewSeq;
	let floor = 0;
	if (S.again && isLive()) {
		const shown = S.again.list[S.again.k - 1];
		if (!shown) return null;
		upTo = shown.index + 1;
		floor = S.again.from;
	}
	let m = upTo > 0 ? S.moves[upTo - 1] : null;
	for (let i = upTo - 1; byPaint && i >= floor; i--) {
		m = S.moves[i];
		if (m && squaresOf(m).length) break;
	}
	if (!m || !squaresOf(m).length) return null;
	const paint = byPaint && !!m.seat;
	return { squares: squaresOf(m), from: paint ? originsOf(m) : [], color: paint ? colorOf(m.seat) : null };
}

// What the others played since the viewer's last full turn, which show again shows (docs/ui.md). A turn of the
// viewer's own is a move they chose that did not answer a reaction: a move made for them
// (auto, auto_play) is not one, and neither is an answer to a reaction (`reaction`, which the
// server works out from the position before the move).
function ownFullTurn(m) {
	return isMine(m.seat) && !m.auto && !m.auto_play && !m.reaction;
}

/** Whether this page offers to show the moves since the viewer's own again: a seated player at a table of three or more, in the live game. */
function sinceOn() {
	return !!S.info && !!S.game && S.me.seat !== 0 && S.mine.length === 1 && S.info.seats.length >= 3 && isLive() && !inAnalysis() && !S.tut;
}

/**
 * The other seats' moves after the viewer's last full turn, in the order played, and the
 * move count that turn leaves the game at (`from`). None when the viewer has not been at the table.
 */
function sinceMoves() {
	if (!sinceOn()) return { from: 0, list: [] };
	let from = 0;
	for (let i = S.moves.length - 1; i >= 0; i--) {
		if (ownFullTurn(S.moves[i])) {
			from = i + 1;
			break;
		}
	}
	const list = [];
	for (let i = from; i < S.moves.length; i++) {
		const m = S.moves[i];
		if (!isMine(m.seat)) list.push({ index: i, seat: m.seat });
	}
	return { from, list };
}

function lastMoveAgeText() {
	const m = S.moves[S.moves.length - 1];
	return m && m.created_at ? ago(m.created_at) : "";
}

function scores() {
	const st = currentState();
	return (S.info.scores || []).map((sc) => {
		const per = {};
		for (const sd of S.info.seats) per[sd.seat] = 0;
		for (const stack of Object.values(st.cells || {})) {
			if (!stack.length) continue;
			const top = stack[stack.length - 1];
			const def = S.info.pieces.find((p) => p.type === top.piece);
			const matches = (!sc.piece || top.piece === sc.piece) && (!sc.tag || (def && (def.tags || []).includes(sc.tag)));
			if (!matches) continue;
			const seat = S.info.seats.find((s) => s.color === top.color);
			if (seat) per[seat.seat]++;
		}
		return { label: sc.label, per };
	});
}

// Ruleset games: the server derives a view of every position and sends it as
// state.ext.view. An install pack's rules publish one too (ADR 0147); the page
// otherwise draws a pack's game as a declared one.

/** With one seat there is no turn to hand on, so a move never waits for Submit. */
function playingAlone() {
	return !!S.info && S.info.seats.length === 1;
}

function viewOf(st) {
	return (st && st.ext && st.ext.view) || null;
}

function rulesetView() {
	return viewOf(currentState());
}

function seatView(seat) {
	const view = rulesetView();
	return (view && view.seats && view.seats[String(seat)]) || null;
}

/** The server works these out (ADR 0116). */
function declaredTints() {
	if (isRuleset()) return null;
	const st = currentState();
	return (st && st.ext && st.ext.tints) || null;
}

function rulesetEvents() {
	if (!isRuleset()) return [];
	const st = currentState();
	return (st && st.ext && st.ext.events) || [];
}

/**
 * A ruleset's impulses may be several selections, as may those of a declared game that
 * offers done (ADR 0115). They are built into a pending move until the server says the
 * impulse is complete.
 */
function severalSelections() {
	return isRuleset() || (S.info.actions || []).some((a) => a.id === "done");
}

/** The last word the piece names share ("Red stone", "Blue stone": stone). */
function pieceNoun() {
	const words = (S.info.pieces || []).map((p) => (p.label || "").trim().split(/\s+/).pop().toLowerCase());
	return words.length && words.every((w) => w && w === words[0]) ? words[0] : tr("game.piece");
}

function pieceWord() {
	const rv = rulesetView();
	if (rv) return rv.piece_action || "";
	if (!(S.info.display && S.info.display.no_hands)) return "";
	const place = (S.info.actions || []).find((a) => a.type === "place" && a.label && (a.pieces || []).length > 1);
	return place ? place.label : "";
}

/**
 * Whether the finished move waits for Submit. A move stands once played, so one that
 * cannot be taken back is looked at first (the player can turn this off). Where a turn
 * has several steps the server says which those are.
 */
function needsConfirm() {
	if (!S.settings.confirm || S.tut || playingAlone()) return false;
	if (!severalSelections()) return true;
	const done = activeBuilder().complete();
	return !!done && done.notation === S.finalMove;
}

function actionDef(id) {
	return (S.info.actions || []).find((a) => a.id === id) || null;
}

function countLabel(b) {
	const labels = S.info.count_labels || {};
	const last = [...b.gestures].reverse().find((st) => st.kind === "action");
	if (last && labels[last.value]) return labels[last.value];
	return isRuleset() ? labels[""] || tr("game.choose") : tr("game.pick_up");
}

function afterBuilderChange() {
	MoveBuilder.manual = manualActions();
	const b = activeBuilder();
	b.autoAdvance();
	S.preview = null;
	const done = b.complete();
	if (inAnalysis()) {
		if (done && b.finished()) {
			analysisPlay(done.notation);
			return;
		}
		render();
		return;
	}
	S.finalMove = null;
	if (done && b.finished() && severalSelections() && S.settings.confirm && !S.tut && !playingAlone() && !clickedAButton(b)) {
		askIfFinal(done.notation);
		return;
	}
	if (done && b.finished() && !needsConfirm()) {
		submitMove();
		return;
	}
	render();
	if (done && needsConfirm()) requestPreview(done.notation);
}

/** Pressing a button is the decision: End turn is a Submit. */
function clickedAButton(b) {
	const manual = b.manualGestures();
	return manual.length > 0 && manual[manual.length - 1].kind === "action";
}

/** A selection that leaves the impulse open joins the pending move; one that would end it waits for Submit. */
async function askIfFinal(notation) {
	const token = ++S.previewToken;
	const groups = [...(S.pending ? S.pending.groups : []), [notation]];
	const ply = S.game.ply;
	let view = null;
	try {
		view = await api.selections(code, pendingNotation(groups), ply);
	} catch (_) {
		/* the move itself will get the answer that matters */
	}
	if (token !== S.previewToken) return;
	const done = activeBuilder().complete();
	if (!done || done.notation !== notation) return;
	if (view && !view.complete) {
		holdPending(groups, ply, view);
		render();
		return;
	}
	S.finalMove = notation;
	showPreview(notation, view);
}

/** The selections query sends no state where it could show a roll or a draw. */
function showPreview(notation, view) {
	if (view && view.complete && view.state) S.preview = { notation, cells: view.state.cells };
	render();
}

async function requestPreview(notation) {
	const token = ++S.previewToken;
	const groups = [...(S.pending ? S.pending.groups : []), [notation]];
	try {
		const view = await api.selections(code, pendingNotation(groups), S.game.ply);
		if (token !== S.previewToken) return;
		const complete = S.builder.complete();
		if (!complete || complete.notation !== notation) return;
		showPreview(notation, view);
	} catch (_) {
		/* the preview is a nicety; submitting still works */
	}
}

function onCell(pos, ev) {
	if (!actingSeat()) return;
	if (S.moveQueue) {
		if (queueDestinations().has(pos)) sendMoveQueue(pos);
		return;
	}
	const b = activeBuilder();
	// A tutorial takes only the selection its step points at.
	if (S.tut && !tutorialAllows("pos", pos)) return;
	if (!b.nextPositions().has(pos)) {
		// Quick placement: an empty square clicked with nothing selected places a piece
		// at once. Where the pieces are buttons with a word, one is chosen first.
		const kinds = isRuleset() || pieceWord() ? null : b.quickPlacements().get(pos);
		if (!kinds || !kinds.length) return;
		let pick;
		if (ev && ev.shiftKey && kinds.length > 1) pick = kinds[1];
		else if (ev && (ev.ctrlKey || ev.altKey || ev.metaKey) && kinds.length > 2) pick = kinds[2];
		else if (S.lastPiece && kinds.includes(S.lastPiece)) pick = S.lastPiece;
		else pick = kinds[0];
		S.lastPiece = pick;
		b.push("piece", pick);
		b.push("pos", pos);
		afterBuilderChange();
		return;
	}
	b.push("pos", pos);
	afterBuilderChange();
}

function choosePiece(piece) {
	if (!actingSeat()) return;
	if (S.tut && !tutorialAllows("piece", piece)) return;
	const b = activeBuilder();
	if (!b.nextPieces().has(piece)) return;
	S.lastPiece = piece;
	b.push("piece", piece);
	afterBuilderChange();
}

/** The game asks before a Pass gives up something the seat still has to spend. */
function passCostsPower(id) {
	return id === "pass" && !inAnalysis() && !S.tut && !!seatGlyph(actingSeat()) && powerOf(actingSeat()) > 0;
}

function chooseAction(id) {
	if (!actingSeat()) return;
	if (S.tut && !tutorialAllows("action", id)) return;
	const b = activeBuilder();
	if (!b.nextActions().includes(id)) return;
	if (passCostsPower(id) && !S.passConfirmed) {
		S.passAsked = true;
		render();
		return;
	}
	S.passConfirmed = false;
	S.passAsked = false;
	b.push("action", id);
	afterBuilderChange();
}

function chooseCount(n) {
	if (S.tut && !tutorialAllows("count", n)) return;
	if (!actingSeat()) return;
	activeBuilder().push("count", n);
	afterBuilderChange();
}

// Tokens on area maps: clicking one stands for the piece (and area) steps of the move
// being built. The game's page script names the actions such a click may go through
// (`tokenActions.through`: an action whose next step is the unit) and those that name
// only the unit's area (`tokenActions.inArea`: action -> unit type), which a click on
// that kind of unit chooses there when nothing else claims it.
const tokenActions = () => page().tokenActions || {};

function trialBuilder(b, extra) {
	const t = new MoveBuilder(b.moves);
	t.gestures = [...b.gestures, ...extra];
	return t;
}

/** Null when a click on this token stands for no steps. */
function tokenSteps(b, pos, piece) {
	const queue = [[]];
	for (let guard = 0; queue.length && guard < 40; guard++) {
		const path = queue.shift();
		const hasPos = path.some((st) => st.kind === "pos");
		const opts = trialBuilder(b, path).options();
		for (const o of opts) {
			if (o.kind === "piece" && o.value === piece) {
				const p = [...path, { kind: "piece", value: piece }];
				const areas = hasPos ? [] : trialBuilder(b, p).options().filter((x) => x.kind === "pos");
				if (areas.some((x) => x.value === pos)) p.push({ kind: "pos", value: pos });
				// The area after such an action's unit is where it stands: this one is not meant.
				else if (areas.length && [...b.gestures, ...path].some((st) => st.kind === "action" && (tokenActions().through || []).includes(st.value))) continue;
				return p;
			}
			if (o.kind === "pos" && o.value === pos && !hasPos) queue.push([...path, { kind: "pos", value: pos }]);
			if (o.kind === "action" && (tokenActions().through || []).includes(o.value) && !path.some((st) => st.kind === "action")) {
				queue.push([...path, { kind: "action", value: o.value }]);
			}
		}
	}
	for (const o of trialBuilder(b, []).options()) {
		if (o.kind !== "action" || (tokenActions().inArea || {})[o.value] !== piece) continue;
		const path = [{ kind: "action", value: o.value }];
		if (trialBuilder(b, path).options().some((x) => x.kind === "pos" && x.value === pos)) return [...path, { kind: "pos", value: pos }];
	}
	return null;
}

// The queue of a group move, in a game whose page script has a groupMove: units are
// gathered from any areas and sent when their destination is clicked, one selection
// each. Nothing reaches the server until then. The page script reads the game's
// notation and view: which selections move a unit, what each costs, how many units of
// a kind may go, and what a group pays together.

/** Each is {piece, from, to, cost, notation}. */
function queueMoves() {
	const gm = groupMove();
	const rv = rulesetView() || {};
	if (!gm || !isMyImpulse() || !gm.gathers(rv)) return [];
	const out = [];
	for (const m of activeBuilder().moves) {
		const st = gm.step(m.notation || "", rv);
		if (st) out.push({ ...st, notation: m.notation });
	}
	return out;
}

const stepCost = (mv) => mv.cost;

function queueOrigins() {
	return S.moveQueue ? [...new Set(queuedUnits().map((u) => u.from))] : [];
}

/** The cheapest, as the destination is not known yet. */
function unitCost(moves, piece, from) {
	const costs = moves.filter((m) => m.piece === piece && m.from === from).map(stepCost);
	return costs.length ? Math.min(...costs) : null;
}

/** What the queue costs at least: units may cost less together than each alone, and where they go is not known yet. */
function queueCost() {
	const totals = [...queueTotals().values()];
	return totals.length ? Math.min(...totals) : 0;
}

function counterOf(seat, id) {
	const counters = ((((rulesetView() || {}).seats || {})[String(seat)] || {}).counters || []);
	return counters.find((c) => c.id === id) || { id, label: id, value: 0 };
}

function powerOf(seat) {
	return counterOf(seat, "power").value;
}

const groupPurse = () => counterOf(S.game.impulse_seat, groupMove().counter);

/** What the queued units cost together, by each area that all of them can reach. `extra` is a {from, piece} to try with them. */
function queueTotals(extra = null) {
	const moves = queueMoves();
	const units = S.moveQueue ? queuedUnits() : [];
	if (extra) units.push(extra);
	const out = new Map();
	if (!units.length) return out;
	const places = new Set(moves.filter((m) => m.from === units[0].from && m.piece === units[0].piece).map((m) => m.to));
	for (const to of places) {
		const steps = units.map((u) => moves.find((m) => m.piece === u.piece && m.from === u.from && m.to === to));
		if (steps.includes(undefined)) continue;
		// Whether the units may go together at all is the game's to say, as is the price.
		const total = groupMove().total(steps);
		if (total !== null) out.set(to, total);
	}
	return out;
}

/** The areas every queued unit can reach and the seat can pay to send them to. */
function queueDestinations(extra = null) {
	const purse = groupPurse().value;
	return new Set([...queueTotals(extra)].filter(([, total]) => total <= purse).map(([to]) => to));
}

function queueTakes(pos, piece) {
	if (S.busy || activeBuilder().manualGestures().length) return false;
	const moves = queueMoves();
	const cost = unitCost(moves, piece, pos);
	if (cost === null) return false;
	const q = S.moveQueue;
	if (S.tut && !tutorialWantsUnit(pos, piece)) return false;
	if (!q) return cost <= groupPurse().value;
	// Units may come from different areas, as long as some area is still in reach of them all.
	const have = q.units.get(queueKey(pos, piece)) || 0;
	const room = groupMove().room(rulesetView() || {}, piece, pos);
	if (have >= room) return false;
	return queueDestinations({ from: pos, piece }).size > 0;
}

function addToQueue(pos, piece) {
	if (!S.moveQueue) S.moveQueue = { units: new Map() };
	const key = queueKey(pos, piece);
	S.moveQueue.units.set(key, (S.moveQueue.units.get(key) || 0) + 1);
	render();
}

function removeFromQueue(key) {
	const q = S.moveQueue;
	if (!q || S.busy) return;
	const left = (q.units.get(key) || 0) - 1;
	if (left > 0) q.units.set(key, left);
	else q.units.delete(key);
	if (!q.units.size) S.moveQueue = null;
	render();
}

/** The units beside a Gate go before the one on it. */
async function sendMoveQueue(to) {
	const moves = queueMoves();
	const units = queuedUnits().sort((a, b) => Number(isHeld(a.piece)) - Number(isHeld(b.piece)));
	let notations = units.map((u) => moves.find((m) => m.piece === u.piece && m.from === u.from && m.to === to)?.notation).filter(Boolean);
	// The script has its own order for the units the learner gathered in theirs.
	if (S.tut) notations = tutorialMoveGroup().map((m) => m.notation);
	if (S.tut && !isExpected(tutorialState().next, notations[0])) {
		S.tut.hint = tutorialState().step;
		S.moveQueue = null;
		render();
		return;
	}
	S.moveQueue = null;
	// One selection per unit, taken back together.
	await playSelections(notations);
}

/** A click on a unit here takes it out of the queue. */
function moveQueueDisplay() {
	const q = S.moveQueue;
	const seat = S.game.impulse_seat;
	const wrap = h("span", { class: "move-queue", id: "move-queue" });
	for (const [key, n] of q.units) {
		const i = key.indexOf("|");
		const from = key.slice(0, i);
		const piece = key.slice(i + 1);
		const look = pieceLook(piece);
		const what = tr("game.unit_from", { unit: look.label, area: areaName(from) });
		const icon = h(
			"button",
			{ class: "queue-unit" + (look.onGate ? " on-gate" : ""), "data-piece": piece, "data-from": from, title: tr("game.take_out", { what }), "aria-label": tr("game.take_out", { what }), onclick: () => removeFromQueue(key) },
			pieceIcon(look.shape, look.color || colorOf(seat), 30)
		);
		if (n > 1) icon.append(h("span", { class: "queue-count" }, String(n)));
		wrap.append(icon);
	}
	const purse = groupPurse();
	wrap.append(h("span", { class: "queue-cost", id: "move-queue-cost", title: tr("game.move_cost") }, statIcon(purse.id, purse.label || purse.id, 16), String(queueCost())));
	return wrap;
}

/** [kind, color] of a piece as a move names it: another seat's may say whose ("kind@color"). */
function namedPiece(piece) {
	const [kind, color = ""] = String(piece).split("@");
	return [kind, color];
}

/** What the moves call this token: its kind, or "kind@color" where they name another seat's piece so. */
function tokenName(piece, color) {
	if (color === colorOf(actingSeat())) return piece;
	const theirs = `${piece}@${color}`;
	return activeBuilder().moves.some((m) => (m.gestures || []).some((g) => g.kind === "piece" && g.value === theirs)) ? theirs : piece;
}

function tokenOk(pos, piece, color) {
	const acting = actingSeat();
	if (!acting || inAnalysis()) return false;
	const mine = colorOf(acting);
	const name = tokenName(piece, color);
	const named = name !== piece;
	if ((color === mine || named) && queueMoves().length && (S.moveQueue || queueTakes(pos, name))) return queueTakes(pos, name);
	if (S.moveQueue) return false;
	if (color !== mine && !named) {
		// Another seat's unit may be chosen only when the rules say so, and never
		// when we have the same kind here.
		const stack = currentCells()[pos] || [];
		if (stack.some((pc) => pc.piece === piece && pc.color === mine)) return false;
	}
	const path = tokenSteps(activeBuilder(), pos, name);
	// A tutorial takes only the token its step points at.
	if (path && S.tut) return tutorialAllowsPath(path);
	return path !== null;
}

function plainPiece(piece) {
	return isHeld(piece) ? String(piece).slice(heldPrefix().length) : piece;
}

function pieceLook(piece) {
	const onGate = isHeld(piece);
	const [kind, whose] = namedPiece(plainPiece(piece));
	const def = S.info.pieces.find((p) => p.type === kind);
	const owner = whose ? S.info.seats.find((s) => s.color === whose) : null;
	const label = (def ? def.label : kind) + (owner ? ` (${seatLabel(owner.seat)})` : "");
	const held = onGate ? (page().heldLabel ? page().heldLabel(label) : tr("game.holding_place", { unit: label })) : label;
	return { label: held, shape: def ? def.shape : "disc", color: (def && def.color) || whose, onGate };
}

/** A unit's card is laid over the corner farthest from the click: "nw", "ne", "sw" or "se". */
function farCorner(ev) {
	const board = document.getElementById("board");
	const tok = ev && ev.target && ev.target.getBoundingClientRect ? ev.target : null;
	if (!board || !tok) return "se";
	const b = board.getBoundingClientRect();
	const t = tok.getBoundingClientRect();
	const x = (t.left + t.width / 2 - b.left) / (b.width || 1);
	const y = (t.top + t.height / 2 - b.top) / (b.height || 1);
	return (y < 0.5 ? "s" : "n") + (x < 0.5 ? "e" : "w");
}

function onToken(pos, piece, color, ev) {
	// A unit that holds a place shows the card of its kind.
	const kind = plainPiece(piece);
	const onGate = kind !== piece;
	const same = !!S.unitInfo && S.unitInfo.pos === pos && S.unitInfo.piece === kind && S.unitInfo.color === color && !!S.unitInfo.onGate === onGate;
	const corner = farCorner(ev);
	if (tokenOk(pos, piece, color)) {
		// A unit that is a legal choice is picked up, and its card opens too.
		S.unitInfo = { pos, piece: kind, color, onGate, corner };
		const name = tokenName(piece, color);
		if ((color === colorOf(actingSeat()) || name !== piece) && queueTakes(pos, name)) {
			addToQueue(pos, name);
			return;
		}
		const b = activeBuilder();
		for (const st of tokenSteps(b, pos, name)) b.push(st.kind, st.value);
		afterBuilderChange();
		return;
	}
	// Any other unit just shows its card (a second click closes it).
	S.unitInfo = same ? null : { pos, piece: kind, color, onGate, corner };
	render();
}

function closeUnitInfo() {
	if (!S.unitInfo) return;
	S.unitInfo = null;
	render();
}

function resetMove() {
	S.passAsked = false;
	S.moveQueue = null;
	const b = activeBuilder();
	b.reset();
	b.autoAdvance();
	S.preview = null;
	S.previewToken++;
	render();
}

function goBack() {
	if (S.tut && !tutorialCanUndo()) return;
	if (S.passAsked) {
		S.passAsked = false;
		render();
		return;
	}
	if (S.moveQueue) {
		S.moveQueue = null;
		render();
		return;
	}
	const b = activeBuilder();
	if (!b.manualGestures().length) {
		if (S.pending && !S.busy) backSelection();
		else if (canUndo() && !S.busy) backStep();
		return;
	}
	b.pop();
	// Step back past any forced choices as well.
	while (b.gestures.length > 0 && b.options().length === 1 && b.options()[0].kind !== "pos") {
		b.pop();
	}
	b.autoAdvance();
	S.preview = null;
	S.previewToken++;
	render();
}

async function submitMove() {
	const mv = S.builder.complete();
	if (!mv || S.busy) return;
	if (S.tut && !isExpected(tutorialState().next, mv.notation)) {
		S.tut.hint = tutorialState().step;
		S.builder.reset();
		render();
		return;
	}
	await playSelections([mv.notation]);
}

// WebSocket events for our own action's change are harmless: they are applied idempotently.
async function settle() {
	await refreshGame();
	notifyIfMyImpulse(false);
}

/**
 * The replies of bots that answered at once came as events before the answer to our
 * move, and wait their turn to be shown. So only clocks, seats and deadline are read
 * here. If the events fall short of the server, they are waited for a moment before
 * the game is loaded as settle() does.
 */
async function settleOwnMove() {
	if (!paceGaps()) return settle();
	const g = await api.game(code);
	const shown = ["status", "impulse_seat", "ply", "move_seq", "winner_seat", "drawn_seats", "all_lost", "end_reason", "end_detail"];
	const kept = Object.fromEntries(shown.map((k) => [k, S.game[k]]));
	S.game = { ...g, ...kept };
	noteServerTime(g.server_time);
	for (let waited = 0; S.takenPly < (g.move_seq || 0) && waited < 2000; waited += 50) await new Promise((ok) => setTimeout(ok, 50));
	if (S.takenPly < (g.move_seq || 0)) return settle();
	notifyIfMyImpulse(false);
}

async function backStep() {
	S.busy = true;
	render();
	try {
		// Selections sent together come back together.
		const group = S.moveGroup && S.moveGroup.seq === S.moves.length ? S.moveGroup.count : 1;
		S.moveGroup = null;
		for (let i = 0; i < group; i++) await api.undo(code, S.me.name);
		S.viewSeq = null;
		await settle();
	} catch (err) {
		toast(err.message, "error");
	} finally {
		S.busy = false;
		render();
	}
}

async function doResign() {
	if (!S.confirmResign) {
		S.confirmResign = true;
		clearTimeout(confirmTimer);
		confirmTimer = setTimeout(() => {
			S.confirmResign = false;
			render();
		}, 4000);
		render();
		return;
	}
	S.confirmResign = false;
	S.busy = true;
	render();
	try {
		await api.resign(code, S.me.name);
		await settle();
	} catch (err) {
		toast(err.message, "error");
	} finally {
		S.busy = false;
		render();
	}
}

async function doDraw(action) {
	if (S.busy) return;
	S.busy = true;
	render();
	try {
		await api.draw(code, S.me.name, action);
		await settle();
		if (action === "accept") toast(tr("game.draw_agreed"));
	} catch (err) {
		toast(err.message, "error");
	} finally {
		S.busy = false;
		render();
	}
}

/**
 * A real-time game waiting too long on someone. The element is always there, empty when
 * there is nothing to say, so that a warning can be painted in without a re-render.
 */
function slowTurnBanner() {
	const wait = S.game.real_time && S.game.real_time.wait;
	const stage = wait && S.game.status === "active" && isLive() ? wait.stage : 0;
	if (!stage || (stage === 1 && !isMine(wait.seat))) return h("div", { id: "slow-turn", hidden: true });
	const who = seatName(wait.seat) || seatLabel(wait.seat);
	if (isMine(wait.seat)) {
		const text = stage === 1 ? tr("game.table_waiting") : tr("game.table_waited");
		return h("div", { class: "notice attention", id: "slow-turn" }, text);
	}
	if (!S.me.seat) return h("div", { class: "notice", id: "slow-turn" }, tr("game.taking_long", { who }));
	return h(
		"div",
		{ class: "notice attention", id: "slow-turn" },
		h("span", {}, tr("game.taking_long_bot", { who })),
		h("button", { id: "slow-turn-bot", onclick: askBotToPlay }, tr("game.let_bot_play"))
	);
}

function firstMoveBanner() {
	const first = S.game.real_time && S.game.real_time.first_move;
	if (!first || !isMine(first.seat) || !isLive()) return null;
	const by = new Date(first.by).toLocaleTimeString(lang, { hour: "2-digit", minute: "2-digit", second: "2-digit" });
	return h("div", { class: "notice attention", id: "first-move" }, tr("game.first_move_by", { time: by }));
}

function nextGameBanner() {
	if (!S.nextGame) return null;
	return h("div", { class: "notice attention", id: "next-game" }, h("span", {}, tr("game.next_started") + " "), h("a", { class: "button primary", href: `/game/${encodeURIComponent(S.nextGame)}` }, tr("game.go_to_it")));
}

function showNextGame(room) {
	S.nextGame = room;
	const old = document.getElementById("next-game");
	if (old) old.remove();
	const place = document.getElementById("slow-turn");
	if (place) place.before(nextGameBanner());
}

function connectedOthers(seat) {
	const person = (name) => name.split(" · ")[0].toLowerCase();
	const target = person(seatName(seat) || "");
	const people = new Set();
	for (const s of S.game.seats || []) {
		if (s.name && !s.bot && S.connected && S.connected.has(s.seat) && person(s.name) !== target) people.add(person(s.name));
	}
	return people.size;
}

/** The server has the last word. */
function canVoteKick(seat) {
	const g = S.game;
	const si = seatInfo(seat);
	if (!g.real_time || g.rated || g.tournament || g.status !== "active" || !isLive()) return false;
	if (!S.me.seat || !si || !si.name || si.bot || isMine(seat)) return false;
	if ((g.real_time.kick_votes || []).some((v) => v.seat === seat)) return false;
	return connectedOthers(seat) >= 2;
}

/** Always there, so that a vote can be painted in without a re-render. */
function kickVoteBanner() {
	const votes = (S.game.real_time && S.game.real_time.kick_votes) || [];
	const box = h("div", { id: "kick-vote", hidden: !votes.length || S.game.status !== "active" || !isLive() });
	for (const v of votes) {
		const who = seatName(v.seat) || seatLabel(v.seat);
		const count = tr("game.votes_count", { votes: v.votes, needed: v.needed });
		const voted = (v.voters || []).some((seat) => isMine(seat));
		if (isMine(v.seat)) box.append(h("div", { class: "notice attention" }, tr("game.vote_on_you", { count })));
		else if (!S.me.seat || voted) box.append(h("div", { class: "notice" }, tr("game.vote_on", { who, count })));
		else {
			box.append(
				h(
					"div",
					{ class: "notice attention" },
					h("span", {}, tr("game.vote_on_for_good", { who, count }) + " "),
					h("button", { class: "kick-vote-yes", onclick: () => voteKick(v.seat) }, tr("game.vote_replace"))
				)
			);
		}
	}
	return box;
}

function paintKickVotes() {
	const old = document.getElementById("kick-vote");
	if (old) old.replaceWith(kickVoteBanner());
	paintConnections();
}

function confirmKick(seat) {
	const who = seatName(seat) || seatLabel(seat);
	if (window.confirm(tr("game.confirm_kick", { who }))) voteKick(seat);
}

async function voteKick(seat) {
	try {
		await api.voteKick(code, S.me.name, seat);
	} catch (err) {
		toast(err instanceof ApiError ? err.message : tr("game.could_not_vote"), "error");
	}
}

function paintSlowTurn() {
	const old = document.getElementById("slow-turn");
	if (old) old.replaceWith(slowTurnBanner());
}

async function askBotToPlay() {
	try {
		await api.autoPlayImpulse(code, S.me.name);
	} catch (err) {
		toast(err instanceof ApiError ? err.message : tr("game.could_not_bot"), "error");
	}
}

function drawOfferBanner() {
	const g = S.game;
	if (g.status !== "active" || g.draw_offer_seat === null || g.draw_offer_seat === undefined) return null;
	const offerer = g.draw_offer_seat;
	const who = seatName(offerer) || seatLabel(offerer);
	if (!S.me.seat) return h("div", { class: "notice", id: "draw-banner" }, tr("game.has_offered_draw", { who }));
	if (offerer === S.me.seat) {
		return h(
			"div",
			{ class: "notice", id: "draw-banner" },
			h("span", {}, tr("game.you_offered_draw")),
			h("button", { id: "draw-cancel", class: "ghost", onclick: () => doDraw("cancel") }, tr("game.withdraw"))
		);
	}
	return h(
		"div",
		{ class: "notice attention", id: "draw-banner" },
		h("span", {}, tr("game.offers_draw", { who })),
		h("span", { class: "move-actions" },
			h("button", { id: "draw-accept", class: "primary", onclick: () => doDraw("accept") }, tr("game.accept")),
			h("button", { id: "draw-decline", onclick: () => doDraw("decline") }, tr("game.decline"))
		)
	);
}

// A hint for another position than the one on screen disappears.
function positionKey() {
	const a = S.analysis;
	return [S.moves.length, S.viewSeq, a ? `${a.base}:${a.moves.join(",")}` : ""].join("|");
}

// As the server rules it: hints only where they cannot be used against a person.
function canHint() {
	if (!S.me.seat || !S.me.name) return false;
	if (S.game.status === "waiting") return false;
	if (S.game.status === "finished") return !isLive() || inAnalysis();
	return (S.game.seats || []).every((x) => x.seat === S.me.seat || x.bot);
}

async function askHint() {
	if (S.hintBusy || !canHint()) return;
	S.hintBusy = true;
	render();
	try {
		let atSeq;
		let moves = [];
		if (inAnalysis()) {
			atSeq = S.analysis.base === null ? undefined : S.analysis.base;
			moves = S.analysis.moves;
		} else if (!isLive()) {
			atSeq = S.viewSeq;
		}
		const h = await api.hint(code, S.me.name, atSeq, moves);
		S.hint = {
			notation: h.notation,
			gestures: h.gestures || [],
			bot: h.bot,
			winRate: typeof h.win_rate === "number" ? h.win_rate : null,
			alternatives: h.alternatives || [],
			seat: h.impulse_seat,
			key: positionKey(),
		};
	} catch (err) {
		toast(err.message, "error");
	} finally {
		S.hintBusy = false;
		render();
	}
}

function hintBanner() {
	const hint = S.hint;
	if (!hint || hint.key !== positionKey()) return null;
	const useIt = () => {
		const b = activeBuilder();
		if (!actingSeat()) {
			S.hint = null;
			render();
			return;
		}
		b.reset();
		for (const st of hint.gestures) b.push(st.kind, st.value);
		S.hint = null;
		afterBuilderChange();
	};
	const label = { mcts: "MCTS", minimax: "Minimax", tactical: "Tactical", random: "Random" }[hint.bot] || hint.bot;
	return h(
		"div",
		{ class: "notice", id: "hint-banner" },
		h(
			"span",
			{},
			tr("game.suggested", { bot: label }) + " ",
			h("strong", { id: "hint-move" }, hint.notation),
			hint.winRate === null ? null : h("span", { class: "muted", id: "hint-eval" }, " — " + tr("game.win_chance", { pct: Math.round(hint.winRate * 100), seat: seatLabel(hint.seat) })),
			hint.alternatives.length > 1
				? h(
						"span",
						{ class: "small muted", id: "hint-alternatives" },
						" · " + tr("game.also", { moves: hint.alternatives.slice(1).map((a) => `${a.notation} (${Math.round(a.win_rate * 100)}%)`).join(", ") })
				  )
				: null
		),
		h(
			"span",
			{ class: "move-actions" },
			actingSeat() ? h("button", { id: "hint-use", class: "primary", onclick: useIt }, tr("game.use_it")) : null,
			h("button", { id: "hint-dismiss", class: "ghost", onclick: () => { S.hint = null; render(); } }, tr("game.dismiss"))
		)
	);
}

function hintSquares() {
	const h = S.hint;
	if (!h || h.key !== positionKey()) return [];
	return h.gestures.filter((st) => st.kind === "pos").map((st) => st.value);
}

/**
 * How many moves at the end of the list are selections of an impulse not yet over,
 * which the move list leaves out until it is (ADR 0114). Only a tutorial, which sends
 * each selection as it is made, or a game stored before moves were sent whole has any.
 * In a game for one seat they are the moves since the last one that showed a card,
 * which Back takes back one at a time.
 */
function openSteps() {
	if (!isActive()) return 0;
	if (!playingAlone()) {
		let n = 0;
		while (n < S.moves.length && (S.moves[S.moves.length - 1 - n].ply || 0) > (S.game.ply || 0)) n++;
		return n;
	}
	const seat = S.game.impulse_seat;
	let n = 0;
	for (let i = S.moves.length - 1; i >= 0; i--) {
		const m = S.moves[i];
		if (m.auto) {
			n++;
			continue;
		}
		// A card turned up has counted: it cannot come back, and the player has to see it to go on.
		if (m.seat !== seat || m.notation === "swap" || m.locked) break;
		n++;
	}
	// Reactions passed after the last step alone are not a step of this turn.
	let auto = 0;
	while (auto < S.moves.length && S.moves[S.moves.length - 1 - auto].auto) auto++;
	return n === auto ? 0 : n;
}

/** Games for one seat only (POST …/undo). */
function canUndo() {
	return playingAlone() && !tutorialLookingBack() && !!S.me.seat && S.game.impulse_seat === S.me.seat && openSteps() > 0;
}

function setHash(seq) {
	try {
		const url = seq === null ? location.pathname + location.search : `${location.pathname}${location.search}#move=${seq}`;
		history.replaceState(null, "", url);
	} catch (_) {
		/* sharing a position is a convenience only */
	}
}

function stopAutoplay() {
	if (S.autoplay) {
		clearInterval(S.autoplay);
		S.autoplay = null;
	}
}

function toggleAutoplay() {
	if (S.autoplay) {
		stopAutoplay();
		render();
		return;
	}
	if (isLive()) viewMove(0);
	S.autoplay = setInterval(() => {
		const cur = isLive() ? S.moves.length : S.viewSeq;
		if (cur >= S.moves.length) {
			stopAutoplay();
			render();
			return;
		}
		viewMove(cur + 1 >= S.moves.length ? null : cur + 1);
	}, 900);
	render();
}

async function viewMove(seq) {
	// The history lists every move: those waiting to be shown are shown first.
	if (seq !== null) await catchUp();
	endHold();
	endAgain(false);
	const total = S.moves.length;
	if (seq === null || seq >= total) {
		S.viewSeq = null;
		S.replayed = null;
		S.battleWatch = null;
		S.battleKey = null;
		if (battleView().close) battleView().close();
		setHash(null);
		render();
		return;
	}
	seq = Math.max(0, seq);
	if (!S.viewCache.has(seq)) {
		try {
			const st = await api.state(code, seq, S.me.name);
			S.viewCache.set(seq, st.state);
		} catch (err) {
			toast(err.message, "error");
			return;
		}
	}
	S.viewSeq = seq;
	S.preview = null;
	setHash(seq);
	render();
	replayBattleAt(seq).catch(() => {});
}

/** Analysis starts from the position the game is at: what waits is shown first. */
async function analyzeHere() {
	await catchUp();
	endHold();
	endAgain(false);
	return startAnalysis();
}

/** Leaves the focus on Next. */
async function jumpToMove(seq) {
	stopAutoplay();
	S.railTab = "history";
	await viewMove(seq);
	requestAnimationFrame(() => document.getElementById("hist-next")?.focus());
}

function stepHistory(delta) {
	stopAutoplay();
	const total = S.moves.length;
	const cur = isLive() ? total : S.viewSeq;
	const next = Math.min(total, Math.max(0, cur + delta));
	viewMove(next >= total ? null : next);
}

function connect() {
	if (wsStopped) return;
	const proto = location.protocol === "https:" ? "wss://" : "ws://";
	const asPlayer = S.me.name && S.me.seat;
	const name = asPlayer ? S.me.name : "spectator-" + Math.random().toString(36).slice(2, 8);
	const role = asPlayer ? "player" : "spectator";
	const sock = new WebSocket(`${proto}${location.host}/ws/${encodeURIComponent(code)}?name=${encodeURIComponent(name)}&role=${role}`);
	ws = sock;
	sock.addEventListener("open", () => {
		if (ws !== sock) return;
		S.conn = "online";
		wsRetry = 0;
		updateConn();
		voiceResync(code);
	});
	sock.addEventListener("message", (ev) => {
		if (ws !== sock) return;
		let env;
		try {
			env = JSON.parse(ev.data);
		} catch (_) {
			return;
		}
		onEvent(env);
	});
	sock.addEventListener("close", () => {
		// A socket replaced by restartSocket must not trigger a reconnect.
		if (ws !== sock) return;
		S.conn = "offline";
		updateConn();
		if (wsStopped) return;
		wsRetry = Math.min(wsRetry + 1, 6);
		setTimeout(async () => {
			try {
				await refreshGame();
				render();
			} catch (_) {
				/* try again on the next reconnect */
			}
			connect();
		}, reconnectDelay(wsRetry, !!(S.game && S.game.real_time)));
	});
}

function updateConn() {
	const el = document.getElementById("conn-badge");
	if (el) {
		el.textContent = S.conn === "online" ? "live" : S.conn === "offline" ? "reconnecting…" : "connecting…";
		el.className = "badge " + (S.conn === "online" ? "online" : "waiting");
	}
}

/** A move event holds one selection: it joins the move of its ply, or starts one (ADR 0114). */
function addSelection(sel) {
	S.rows++;
	const last = S.moves[S.moves.length - 1];
	if (last && last.ply === sel.ply) {
		const sels = [...(last.selections || [last]), sel];
		S.moves[S.moves.length - 1] = { ...sel, reaction: !!last.reaction || !!sel.reaction, seq: last.seq, notation: sels.map((x) => x.notation).join("; "), selections: sels, created_at: last.created_at };
		return;
	}
	S.moves.push({ ...sel, seq: sel.ply });
}

/**
 * The clocks, deadline and server time are applied at once, whatever the board shows;
 * the position waits for the pace (showMove).
 */
async function receiveMove(d) {
	if (d.seq <= S.taken && S.state) return; // already taken (our own move's echo)
	if (d.seq !== S.taken + 1 || !S.state) {
		await refreshGame();
		notifyIfMyImpulse(true);
		render();
		return;
	}
	S.taken = d.seq;
	S.takenPly = d.ends_impulse ? d.ply : d.ply - 1;
	S.game.impulse_deadline = d.impulse_deadline || "";
	S.game.clock = d.clock || null;
	S.game.draw_offer_seat = null; // any move withdraws an offer
	if (S.game.real_time) S.game.real_time.wait = null; // and a move restarts the wait
	noteServerTime(d.server_time);
	// The broadcast position is the public one: a player's own secrets come from their
	// own view of the position after the move, read as it arrives. A selection inside an
	// impulse is read live when shown (`at_ply` counts impulses).
	const item = { ...d, holds: cameTogether(viewOf(S.takenState), viewOf(d.state)).length > 0 };
	S.takenState = d.state;
	if (ownView() && d.ends_impulse) item.own = api.state(code, d.ply, S.me.name).catch(() => null);
	// The player's own move is shown at once, with whatever waits ahead of it.
	const own = isMine(d.seat) && !d.auto && !d.auto_play;
	await pace.push(item, { now: own });
}

async function showMove(group, { last, current }) {
	if (group[0].seq !== S.rows + 1) return; // a load has shown it already
	endAgain(false);
	for (const d of group) {
		addSelection({
			seat: d.seat,
			color: d.color,
			from: d.from,
			to: d.to,
			captured: d.captured,
			action: d.action,
			piece: d.piece,
			count: d.count,
			path: d.path,
			drops: d.drops,
			aim: d.aim,
			notation: d.notation,
			auto: !!d.auto,
			auto_play: !!d.auto_play,
			reaction: !!d.reaction,
			locked: !!d.locked,
			ply: d.ply,
			created_at: new Date().toISOString(),
		});
	}
	const d = group[group.length - 1];
	const before = S.state;
	S.state = d.state;
	// In a game against oneself the seat that acts changes with the turn.
	S.game.impulse_seat = d.impulse_seat;
	S.game.status = d.status;
	syncMe();
	if (ownView()) {
		try {
			const own = d.own ? await d.own : await api.state(code, null, S.me.name);
			// A load meanwhile has shown where the game is: this is no longer to be drawn.
			if (!current() || S.rows !== d.seq) return;
			if (own && own.state && own.ply === (d.ends_impulse ? d.ply : d.ply - 1)) S.state = own.state;
		} catch (_) {
			/* the public position is still right; only private details are missing */
		}
	}
	S.game.status = d.status;
	S.game.impulse_seat = d.impulse_seat;
	S.game.ply = d.ends_impulse ? d.ply : d.ply - 1;
	S.game.move_seq = S.game.ply;
	S.game.winner_seat = d.winner_seat;
	S.game.drawn_seats = d.drawn_seats || [];
	S.game.all_lost = !!d.all_lost;
	S.game.end_reason = d.end_reason;
	S.game.end_detail = d.end_detail;
	if (S.game.real_time && S.game.real_time.first_move) await refreshGame(); // the other player's deadline starts
	S.viewCache.clear();
	holdTrick(before, last);
	// What the server waits for now is asked once the last move waiting is shown; until
	// then nothing is offered on a position that is not the game's.
	if (last) {
		await Promise.all([loadLegal(), loadReactions(), loadAutoPlay()]);
	} else {
		S.legal = [];
		resetBuilder();
	}
	if (!d.game_ended && d.ends_impulse && d.impulse_seat === d.seat && S.info.seats.length > 1 && !isRuleset()) {
		// The next seat had no legal move and was skipped. (A ruleset's
		// turn is a run of decisions by the same seat: nothing to say.)
		const other = S.info.seats.find((x) => x.seat !== d.seat);
		if (other) toast(tr("game.passes", { who: seatName(other.seat) || seatLabel(other.seat) }));
	}
	notifyIfMyImpulse(true);
	render();
}

async function onEvent(env) {
	if (!env || !S.info) return;
	S.lastHeard = Date.now();
	// Voice chat's events (who is in the call, and the messages for our seat).
	if (voiceEvent(env, code)) return;
	if (env.type === "move") {
		await receiveMove(env.data || {});
	} else if (env.type === "joined") {
		S.connected = new Set((env.data && env.data.connected) || []);
		paintConnections();
		// A move played between loading the game and this socket's subscribing
		// came as no event: the game is loaded again.
		if (env.data && env.data.move_seq > S.takenPly) {
			await refreshGame();
			render();
		}
	} else if (env.type === "connection") {
		const d = env.data || {};
		if (!S.connected) return;
		if (d.connected) S.connected.add(d.seat);
		else S.connected.delete(d.seat);
		paintConnections();
	} else if (env.type === "next_game") {
		const d = env.data || {};
		if (S.me.name && String(d.player || "").toLowerCase() === S.me.name.toLowerCase() && d.room_code !== code) showNextGame(d.room_code);
	} else if (env.type === "kick_vote") {
		if (!S.game.real_time) return;
		S.game.real_time.kick_votes = (env.data && env.data.votes) || [];
		paintKickVotes();
	} else if (env.type === "seat_replaced") {
		const d = env.data || {};
		const mine = isMine(d.seat);
		const why = d.reason === "timeout" ? "time" : "vote";
		toast(mine ? tr(`game.bot_took_yours_${why}`) : tr(`game.bot_took_${why}`, { name: d.name }), mine ? "error" : undefined);
		await refreshGame();
		render();
	} else if (env.type === "slow_turn") {
		if (!S.game.real_time) return;
		const d = env.data || {};
		S.game.real_time.wait = { seat: d.seat, stage: d.stage };
		paintSlowTurn();
		if (isMine(d.seat)) {
			toast(d.stage >= 2 ? tr("game.table_can_bot") : tr("game.table_waiting"));
			lastNotifiedSeq = -1;
			notifyIfMyImpulse(true);
		}
	} else if (env.type === "chat") {
		const line = env.data || {};
		receiveChat(line, { mine: !!S.me.name && String(line.name || "").toLowerCase() === S.me.name.toLowerCase(), seen: chatOnScreen() });
		paintMobileBadges();
	} else if (env.type === "chat_translation") {
		receiveTranslation(env.data);
	} else if (env.type === "state") {
		if (env.data && env.data.reason === "draw-offer") toast(tr("game.draw_offered"));
		pace.clear(); // the game changed under what waits (an undo): it is loaded as it is
		await refreshGame();
		if (env.data && env.data.reason === "undo") S.viewSeq = null;
		notifyIfMyImpulse(true);
		render();
	}
}

let lastNotifiedSeq = -1;

function notifyIfMyImpulse(fromEvent) {
	if (!isMyImpulse()) return;
	updateTitle();
	if (!fromEvent || lastNotifiedSeq === S.moves.length) return;
	lastNotifiedSeq = S.moves.length;
	notifyHidden(tr("game.your_turn"), { body: tr("game.notify_body", { game: S.info.name, code }), tag: "bingle-" + code });
}

function updateTitle() {
	document.title = (isMyImpulse() ? "● " + tr("game.your_turn") + " — " : "") + titleBase + " · " + code;
	setTurnBadge(isMyImpulse());
}

document.addEventListener("visibilitychange", updateTitle);

// A hidden page shows what waits (the browser slows its timers): the turn's notice is not held up.
document.addEventListener("visibilitychange", () => {
	if (!document.hidden) return;
	catchUp();
	endHold();
});

// While moves wait, a click on the board or the cards, or a key outside a text field,
// only shows them all: a square chosen on a position about to change could mean another
// selection on the next. They end a finished trick's hold too; a click on a card that can
// be played also plays it, since the position is the game's.
function showTheRest(ev) {
	const again = !!S.again;
	const holding = !pace.waiting();
	if (!again && holding && !trickHeld()) return;
	const card = ev.target && ev.target.closest && ev.target.closest("#card-table .pc-btn.playable");
	if (ev.type === "keydown") {
		const t = ev.target;
		if (ev.ctrlKey || ev.metaKey || ev.altKey || (t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)))) return;
	} else if (!(ev.target && ev.target.closest && ev.target.closest("#board, .card-table"))) {
		return;
	}
	if (again) {
		ev.preventDefault();
		ev.stopPropagation();
		return endAgain();
	}
	if (holding && card) {
		// Enter and Space come as a click too.
		if (ev.type === "click") return endHold();
		if (ev.key === "Enter" || ev.key === " ") return;
	}
	ev.preventDefault();
	ev.stopPropagation();
	if (holding) endHold();
	else catchUp();
}
document.addEventListener("click", showTheRest, true);
document.addEventListener("keydown", showTheRest, true);

// The stack inspector spells out what is on a square, since lower pieces are hidden.

function onHover(pos) {
	S.inspect = pos;
	updateInspector();
}

function areaName(id) {
	const a = ((S.info.board && S.info.board.areas) || []).find((x) => x.id === id);
	return a ? a.name : id;
}

function inspectorText() {
	if (!S.inspect) return "";
	const stack = currentCells()[S.inspect] || [];
	const v = rulesetView();
	if (v) {
		const parts = [];
		if (v.notes && v.notes[S.inspect]) parts.push(v.notes[S.inspect]);
		const tint = tintWords(S.inspect);
		if (tint) parts.push(tint);
		return parts.length ? `${areaName(S.inspect)}: ${parts.join(" — ")}` : "";
	}
	if (!stack.length) return "";
	const label = (pc) => {
		const def = S.info.pieces.find((p) => p.type === pc.piece);
		return `${pc.color} ${def ? def.label.toLowerCase() : pc.piece}`;
	};
	if (stack.length === 1) return `${S.inspect}: ${label(stack[0])}`;
	if (isNested(S.info, stack)) return `${S.inspect}: ${tr("board.held", { outer: label(stack[0]), inner: label(stack[1]) })}`;
	return tr("game.stack", { at: S.inspect, n: stack.length, stack: stack.map(label).join(" › ") });
}

function updateInspector() {
	const el = document.getElementById("inspector");
	if (el) el.textContent = inspectorText();
}

/** A choice this game does not offer is not applied. */
function boardTheme() {
	const want = S.settings.board || "wood";
	if (themeById(want) && !themesFor(S.info).length) return "wood";
	return want;
}

function applyTheme() {
	document.documentElement.dataset.board = boardTheme();
	// Ambient motion of the themes (bubbles, neon, rays) follows the animation setting.
	document.documentElement.dataset.ambient = S.settings.animate !== false ? "on" : "off";
	document.documentElement.style.setProperty("--tile-scale", String(S.settings.tileScale || 1));
}

function render() {
	const putBack = keepJoinFields();
	drawPage();
	putBack();
}

function drawPage() {
	mapOverlay = null;
	useCardSet(S.game ? S.game.card_set : "");
	// Typing a chat message on a phone: the keyboard stays up. The page is
	// redrawn when the field is left.
	const typing = document.activeElement;
	if (document.body.classList.contains("m-mode") && typing && typing.id === "chat-input") {
		if (!S.mDeferred) typing.addEventListener("blur", () => { S.mDeferred = false; render(); }, { once: true });
		S.mDeferred = true;
		return;
	}
	rememberMobileScroll();
	rememberRailScroll();
	rememberBoardScroll();
	if (S.tut)
		queueMicrotask(() => {
			tutorialMarkControls();
			tutorialSpotlight();
			tutorialTick();
		});
	// Taking the field off the page blurs it, which would lose the player's place in it.
	const stillTyping = typing && typing.id === "chat-input";
	clear(root);
	if (stillTyping) keepChatFocus();
	document.body.classList.remove("m-mode", "m-landscape", "fit-screen");
	hideHoverCard();
	hideCardZoom();
	updateTitle();
	applyTheme();
	initOptions();
	refreshOptions();

	if (S.retired) {
		root.append(retiredRecord());
		return;
	}
	if (S.fatal) {
		root.append(h("div", { class: "card", id: "board-error" }, h("h2", {}, tr("game.cant_open")), h("p", {}, tr("game.failed_load", { error: S.fatal })), h("a", { class: "button", href: "/" }, tr("game.back_to_lobby"))));
		return;
	}
	if (!S.info || !S.game) {
		root.append(h("p", { class: "muted" }, tr("common.loading")));
		return;
	}

	const seats = S.info.seats;
	syncMe();
	const bottomSeat = S.homeSeat || S.me.seat || seats[0].seat;
	const many = seats.length > 2;
	const areas = S.info.board.style === "areas";
	document.body.classList.toggle("wide-game", areas);
	// Three or more seats: their panels live beside the map, so the scores,
	// cards and counters are in view without scrolling.
	let seatStack = null;
	if (many) {
		seatStack = h("div", { class: "seat-stack", id: "seat-stack" });
		for (const seat of cardOrder(bottomSeat)) seatStack.append(seatStrip(seat));
	}

	// A game that has not started shows its lobby instead of an empty board.
	const lobby = inLobby();
	if (areas && !lobby) queueMicrotask(syncBattleTheatre);
	if (areas && !lobby && isMobileLayout()) {
		renderMobile(seats, bottomSeat);
		return;
	}
	if (S.info.cards && !lobby && isMobileLayout() && rulesetView()) {
		renderMobileCards(seats, bottomSeat);
		return;
	}
	if (!lobby) {
		renderFitted(seats, bottomSeat, seatStack);
		return;
	}
	const side = h("aside", { class: "side-panel" }, chatCard({ code, me: S.me, voice: voiceControls({ code, me: S.me, seats: S.game.seats }) }), debugPanel());
	chatSeen();
	root.append(h("div", { class: "game-layout lobby-layout" }, h("div", { class: "board-column" }, statusBar(), lobbyCard(lobbyContext())), side));
}


// The fitted layout: the page is exactly as tall as the window and never scrolls; the
// play area fills the left and the cards beside it scroll on their own (ADR 0092).

/** A board too big for its room scrolls, and must keep the player's place in it. */
function rememberBoardScroll() {
	const b = document.getElementById("board");
	if (b && (b.scrollWidth > b.clientWidth || b.scrollHeight > b.clientHeight)) S.boardScroll = { left: b.scrollLeft, top: b.scrollTop };
}

/** The page is rebuilt on every move: the cards must stay where the player scrolled them. */
function rememberRailScroll() {
	const rail = document.getElementById("play-rail");
	if (rail) S.railScroll = rail.scrollTop;
}

function onImpulse() {
	return isLive() && !inAnalysis() && isActive() && !tutorialLookingBack() && !tutorialShown();
}

function impulseTitle() {
	const seat = S.game.impulse_seat;
	const name = seatName(seat);
	if (!name) return seatLabel(seat);
	return S.mine.length > 1 ? `${name} (${seatLabel(seat)})` : name;
}

function impulseHeading() {
	const seat = S.game.impulse_seat;
	const glyph = seatGlyph(seat);
	// A player's name is theirs, in every language.
	const own = seatName(seat) ? "no" : null;
	const again = againButton();
	if (!glyph) return h("h3", { id: "impulse-title", class: "impulse-seat", translate: own }, keyOf(seat), impulseTitle(), again);
	return h("h3", { id: "impulse-title", class: "impulse-seat", style: `color: ${seatInk(seat)}`, translate: own }, glyph, impulseTitle(), again);
}

/** One icon, no words: shows the moves since the viewer's last once more. Only when there are some. */
function againButton() {
	if (!sinceMoves().list.length) return null;
	const words = tr("game.show_again");
	return h("button", { type: "button", id: "show-again", class: "ghost icon-only again-btn", "aria-label": words, title: words, "aria-pressed": String(!!S.again), translate: "no", onclick: startAgain }, replayIcon(16));
}

function cellWord() {
	const { style, kind } = S.info.board;
	return style === "areas" ? "area" : style === "points" ? "point" : kind === "hex" ? "hex" : "square";
}

/** For a game whose every move places the one piece it has (a pass or a swap aside). */
function placeOnlyImpulse() {
	const acts = (S.info.actions || []).filter((a) => a.type !== "pass" && a.type !== "swap");
	if (!acts.length || acts.some((a) => a.type !== "place")) return null;
	const kinds = [...new Set(acts.flatMap((a) => a.pieces || []))];
	if (kinds.length !== 1) return null;
	const def = S.info.pieces.find((p) => p.type === kinds[0]);
	const name = String((def && def.label) || kinds[0]).toLowerCase();
	return tr(/^[aeiou]/.test(name) ? "game.place_an" : "game.place_a", { piece: name });
}

function genericImpulse() {
	const placing = placeOnlyImpulse();
	if (placing) return placing;
	const acts = (S.info.actions || []).map((a) => a.label).filter(Boolean);
	if (!acts.length) return tr("game.choose_move");
	const text = new Intl.ListFormat(lang, { type: "disjunction" }).format(acts.map((label, i) => (i ? label.toLowerCase() : label)));
	return tr("game.actions_or", { actions: text });
}

function rulesetStepImpulse(b, rv) {
	const opts = b.options();
	if (!opts.length) return needsConfirm() ? tr("game.check_preview") : tr("game.submitting");
	const manual = b.manualGestures();
	const last = manual[manual.length - 1];
	const lastAction = [...manual].reverse().find((st) => st.kind === "action");
	const def = lastAction ? actionDef(lastAction.value) : null;
	if (def && def.impulse && last === lastAction) return def.impulse;
	const kinds = new Set(opts.map((o) => o.kind));
	const choice = kinds.has("count")
		? countLabel(b)
		: kinds.has("piece") && !kinds.has("pos")
		? tr("game.choose_unit")
		: kinds.has("pos") && !kinds.has("piece")
		? tr(`game.choose_${cellWord()}`)
		: tr("game.choose_option");
	return def && def.label ? tr("game.action_choice", { action: def.label, choice: choice.charAt(0).toLocaleLowerCase(lang) + choice.slice(1) }) : choice;
}

function genericActingImpulse(b) {
	const opts = b.options();
	const hasPiece = opts.some((o) => o.kind === "piece");
	const hasPos = opts.some((o) => o.kind === "pos");
	if (b.manualGestures().length) {
		if (opts.some((o) => o.kind === "count")) return tr("game.choose_count");
		if (b.complete()) return opts.length ? tr("game.submit_or_drop") : needsConfirm() ? tr("game.check_preview") : tr("game.submitting");
		const picked = b.pickedCount();
		if (picked) {
			const left = picked - [...b.dropCounts().values()].reduce((a, c) => a + c, 0);
			return tr("game.drop_rest", { n: left });
		}
		return hasPos ? tr("game.choose_highlighted_square") : tr("game.continue_move");
	}
	if (openingActive() && S.info.opening.owner === "opponent") return tr("game.opening_flat");
	const placeOnly = placeOnlyImpulse();
	if (placeOnly) return placeOnly;
	// A forced piece choice was taken automatically: the squares on offer are places to put it.
	const placing = hasPos && !hasPiece && b.gestures.length > 0 && b.gestures[0].kind === "piece";
	const points = S.info.board.style === "points";
	const orAction = opts.some((o) => o.kind === "action") ? "_or_action" : "";
	if (hasPiece && hasPos) return tr("game.place_or_move_stack");
	if (hasPiece && pieceWord()) return tr(`game.choose_to_place${orAction}`, { piece: pieceNoun() });
	if (hasPiece && b.quickPlacements().size > 0) return tr(`game.${points ? "choose_intersection" : "choose_empty"}${orAction}`);
	if (hasPiece) return tr("game.choose_from_hand");
	if (placing) return points ? tr("game.choose_intersection") : tr("game.choose_empty");
	if (hasPos) return tr("game.choose_to_move");
	return orAction ? tr("game.choose_action") : tr("game.no_moves");
}

/**
 * What the seat on impulse is asked to choose. Everyone is shown the same words, from
 * the position. A choice made and not sent is a further step, which only the choosing
 * browser knows of, so only it shows it (ADR 0099).
 */
function impulseText() {
	const rv = rulesetView();
	const said = rv && (rv.impulse || rv.prompt);
	if (!isMyImpulse()) return said || genericImpulse();
	if (S.passAsked) return page().passWarning ? page().passWarning(powerOf(S.game.impulse_seat)) : tr("game.pass_gives_up", { power: powerOf(S.game.impulse_seat) });
	if (S.moveQueue) {
		const from = new Intl.ListFormat(lang).format(queueOrigins().map(areaName));
		return page().queueReady ? page().queueReady(from) : tr("game.pieces_ready", { areas: from });
	}
	const b = activeBuilder();
	// A pack's view says what is asked, as a ruleset's does, until a choice is under way.
	if (!isRuleset()) return said && !b.manualGestures().length ? said : genericActingImpulse(b);
	return b.manualGestures().length ? rulesetStepImpulse(b, rv) : said || genericActingImpulse(b);
}

/**
 * `note` is what the bar says on other pages when it has something to tell or a button
 * to press: a result, history, analysis, a wait.
 */
function impulseCard(note, choices = []) {
	// Not actingSeat(): that lapses while a step is being sent, and the card would jump.
	const acting = inAnalysis() ? !!actingSeat() : isLive() && isMyImpulse() && !tutorialLookingBack();
	const bar = moveBar();
	const g = S.game;
	// The note may say it already.
	if (note && !inAnalysis()) bar.querySelector(":scope > .hint")?.remove();
	const impulse = onImpulse();
	const text = bar.textContent.trim();
	if (!acting && !impulse && !text && !note && !choices.length) return null;
	const title = inAnalysis() ? tr("game.analysis") : !isLive() ? (S.viewSeq === null ? tr("game.history") : tr("game.history_at", { seq: S.viewSeq })) : g.status === "finished" ? tr("game.game_over") : g.status === "waiting" ? tr("game.waiting") : tr("game.actions");
	const card = h("section", { class: "card impulse-card" + (acting ? " acting" : ""), id: "impulse-card", "aria-label": tr("game.impulse") });
	card.append(impulse ? impulseHeading() : h("h3", { id: "impulse-title" }, title));
	if (impulse) card.append(h("p", { class: "impulse-text", id: "impulse-text" }, impulseText()));
	if (note) {
		card.classList.toggle("over", note.over);
		card.classList.toggle("history", note.history);
		// A move of the history is told as the History tab tells it; the plain words stay for a screen reader.
		const story = !isLive() && !inAnalysis() && S.viewSeq !== null ? moveStory(S.viewSeq) : null;
		if (story) note.words.classList.add("sr-only");
		card.append(note.words);
		if (story) card.append(story);
	}
	if (bar.childNodes.length) card.append(bar);
	card.append(...choices);
	if (note && note.buttons.length) card.append(h("div", { class: "note-buttons" }, ...note.buttons));
	return card;
}

/**
 * A map short of height is drawn narrower than its column. The round bar above and the
 * cards under it are made as wide as it is drawn (--map-width), so their edges meet.
 * --map-height is for a card laid over one of its corners.
 */
function fitToMap(wrap, boardHost, aspect) {
	if (mapFit) mapFit.disconnect();
	mapFit = null;
	if (!wrap || !aspect || typeof ResizeObserver === "undefined") return;
	const fit = () => {
		const w = Math.round(Math.min(boardHost.clientWidth, boardHost.clientHeight * aspect));
		const was = parseFloat(wrap.style.getPropertyValue("--map-width")) || 0;
		if (w > 0 && Math.abs(w - was) > 1) wrap.style.setProperty("--map-width", `${w}px`);
		const hgt = Math.round(Math.min(boardHost.clientHeight, boardHost.clientWidth / aspect));
		if (hgt > 0) wrap.style.setProperty("--map-height", `${hgt}px`);
	};
	mapFit = new ResizeObserver(fit);
	mapFit.observe(boardHost);
	fit();
}

function renderFitted(seats, bottomSeat, seatStack) {
	document.body.classList.add("fit-screen");
	const areas = S.info.board.style === "areas";
	const boardless = S.info.board.style === "none";
	const boardHost = h("div", { id: "board" });
	const wrap = h("div", { class: "board-wrap" });
	const round = roundBar();
	if (round) wrap.append(round);
	wrap.append(boardHost);
	for (const panel of cardPanels()) wrap.append(panel);
	wrap.append(h("div", { class: "inspector small muted", id: "inspector", "aria-live": "off" }, inspectorText()));
	// A map leaves height under it, where the battle is shown. The card of the unit last
	// clicked is laid over the map.
	let unitCard = null;
	if (areas) {
		const under = h("div", { class: "map-under", id: "map-under" });
		for (const part of [battlePanel(), exchangePanel()]) if (part) under.append(part);
		wrap.append(under);
		unitCard = unitInfoCard({ brief: true });
		if (unitCard) {
			unitCard.classList.add("map-overlay");
			unitCard.dataset.corner = (S.unitInfo && S.unitInfo.corner) || "se";
			// A click on the card is not a click on the map.
			unitCard.addEventListener("click", (ev) => ev.stopPropagation());
		}
		// A click elsewhere on the map closes the unit's card (a unit's click stops at the unit).
		boardHost.addEventListener("click", closeUnitInfo);
	}
	const main = h("div", { class: "board-column" }, wrap);

	// The play area comes first: the cards take what room it leaves them.
	const screen = h("div", { class: "game-layout play-screen" + (areas ? " areas" : "") + (boardless ? " boardless" : "") }, main);
	root.append(screen);
	mapOverlay = unitCard;
	drawBoard(boardHost);
	// The board's column is as wide as the board can be drawn: the cards have what is left, up to a limit.
	const view = boardHost.querySelector("svg")?.viewBox.baseVal;
	const canvas = S.info.board.canvas;
	if (areas && canvas) screen.style.setProperty("--board-aspect", (canvas.width + 16) / (canvas.height + 16));
	// A board that grows with the game (Hive) keeps one shape, or the columns would move at each turn.
	else if (S.info.board.style === "free") screen.style.setProperty("--board-aspect", 1.25);
	else if (view && view.height) screen.style.setProperty("--board-aspect", view.width / view.height);
	// The least a hex board is drawn at (render.js): the layout gives it that much where it can.
	for (const name of ["--board-min-width", "--board-min-height"]) screen.style.setProperty(name, boardHost.style.getPropertyValue(name) || "0px");
	fitToMap(areas ? wrap : null, boardHost, areas && canvas ? (canvas.width + 16) / (canvas.height + 16) : 0);
	const history = historyCard();

	// No bar on this page: what it would say goes in the cards. While the game goes on they
	// say whose turn it is, and its words are only for a screen reader.
	const bar = statusBar();
	const quiet = !inAnalysis() && (tutorialLookingBack() || (isLive() && isActive()));
	const words = bar.querySelector("#status-message");
	const note = quiet
		? null
		: { words, over: bar.classList.contains("over"), history: bar.classList.contains("history"), buttons: [...bar.querySelectorAll(":scope > button, :scope > a.button")] };
	if (quiet) words.classList.add("sr-only");

	const players = seatStack || h("section", { class: "card players-card", id: "players-card", "aria-label": tr("game.players") });
	if (!seatStack) {
		for (const ts of seats.filter((s) => s.seat !== bottomSeat)) players.append(seatStrip(ts.seat));
		players.append(seatStrip(bottomSeat));
	}
	const badges = bar.querySelectorAll("#rated-badge, #real-time-badge, #tournament-badge, #rating-note, #seed-badge, #conn-badge");
	players.append(h("div", { class: "table-badges" }, ...badges));

	// What the player chooses from goes with the actions, and is pinned with them.
	const choices = [players.querySelector(`#seat-${S.me.seat} .hand`), cardsPanel()];
	if (!areas) choices.push(dicePanel(), exchangePanel());

	// The first in the column is what asks for the player's attention.
	const first = [];
	if (S.tut) first.push(tutorialCard());
	first.push(kickVoteBanner(), slowTurnBanner(), nextGameBanner(), firstMoveBanner(), drawOfferBanner(), hintBanner());
	if (!S.me.seat && !S.spectating) first.push(identityGate());
	first.push(impulseCard(note, choices.filter(Boolean)));
	const talk = !S.tut ? [chatCard({ code, me: S.me, voice: voiceControls({ code, me: S.me, seats: S.game.seats }) })] : [];

	const rail = h("aside", { class: "side-panel play-rail", id: "play-rail" }, ...first.filter(Boolean));
	if (areas) {
		// More than a column can show at once: the seats, the table talk and the history take turns.
		const panes = [{ id: "seats", label: (seats.length > 2 && page().seatsName) || tr("game.players"), nodes: [players, supplyPanel(), neutralCard()] }];
		if (talk.length) panes.push({ id: "talk", label: tr("game.chat"), nodes: talk });
		panes.push({ id: "history", label: tr("game.history"), nodes: [history] });
		rail.append(...railTabs(panes));
	} else {
		rail.append(players, ...[supplyPanel(), ...(seatStack ? [neutralCard()] : [])].filter(Boolean), ...talk, history);
		if (talk.length) chatSeen();
	}
	rail.append(debugPanel());
	if (quiet) rail.append(words);
	screen.append(rail);
	rail.scrollTop = S.railScroll || 0;
	// At first the middle of a board that scrolls is shown.
	boardHost.scrollLeft = S.boardScroll ? S.boardScroll.left : (boardHost.scrollWidth - boardHost.clientWidth) / 2;
	boardHost.scrollTop = S.boardScroll ? S.boardScroll.top : (boardHost.scrollHeight - boardHost.clientHeight) / 2;
}

/**
 * For a game whose look draws supply regions (game-supply.js): during a move, a row it
 * may start from is clickable on that region's cell.
 */
function supplyPanel() {
	// What a ruleset's view says its supply holds (a bag) is rows of the card too.
	const held = (rulesetView() || {}).supply || [];
	const card = supplyPieceCard;
	if (!supplyRows(S.info).length) return supplyCard(S.info, currentCells(), { held, card, draw: page().heldSupply });
	const acting = actingSeat();
	if (!acting || S.moveQueue) return supplyCard(S.info, currentCells(), { held, card });
	const b = activeBuilder();
	let offered = b.nextPositions();
	if (S.tut) offered = new Set([...offered].filter((pos) => tutorialAllows("pos", pos)));
	const chosen = new Set(b.gestures.filter((st) => st.kind === "pos").map((st) => st.value));
	return supplyCard(S.info, currentCells(), { offered, chosen, held, card, choose: (pos) => onCell(pos) });
}

/** All panes stay on the page, so a message typed in one is kept. */
function railTabs(panes) {
	const saved = S.railTab || store.get("bingle.railTab", panes[0].id);
	const current = panes.some((p) => p.id === saved) ? saved : panes[0].id;
	const tabs = h("div", { class: "card-tabs rail-tabs", role: "tablist", "aria-label": tr("game.cards") });
	const out = [tabs];
	for (const pane of panes) {
		const on = pane.id === current;
		const label = [pane.label];
		if (pane.id === "talk") label.push(h("span", { class: "badge chat-unread", id: "rail-chat-unread", hidden: on || !chatUnread() }, String(chatUnread())));
		tabs.append(
			h(
				"button",
				{
					type: "button",
					class: "card-tab" + (on ? " active" : ""),
					id: `rail-tab-${pane.id}`,
					role: "tab",
					"aria-selected": on ? "true" : "false",
					onclick: () => {
						S.railTab = pane.id;
						store.set("bingle.railTab", pane.id);
						render();
						if (pane.id === "history") showLogEnd();
					},
				},
				...label
			)
		);
		out.push(h("div", { class: "rail-pane", id: `rail-pane-${pane.id}`, role: "tabpanel", hidden: !on }, ...pane.nodes.filter(Boolean)));
	}
	if (current === "talk") chatSeen();
	return out;
}

// The phone layout: the same pieces as the desktop page, as full-screen views swiped
// between under a slim top bar.

/** For a piece of page that appears twice. */
function withoutIds(el) {
	if (!el) return el;
	el.removeAttribute("id");
	for (const n of el.querySelectorAll("[id]")) n.removeAttribute("id");
	return el;
}

function rememberMobileScroll() {
	const pages = document.querySelectorAll("#m-track .m-page");
	if (!pages.length) return;
	S.mScroll = S.mScroll || {};
	for (const p of pages) S.mScroll[p.dataset.page] = p.scrollTop;
}

/** The chat's card stays on the page while another tab or view is up. */
function chatOnScreen() {
	if (document.hidden) return false;
	// A phone on its side shows the map alone.
	if (isMobileLayout()) return S.mPage === "chat" && !isLandscape();
	const pane = document.getElementById("rail-pane-talk");
	return !pane || !pane.hidden;
}

/** Without a redraw. */
function paintMobileBadges() {
	const railBadge = document.getElementById("rail-chat-unread");
	if (railBadge) {
		railBadge.textContent = String(chatUnread());
		railBadge.hidden = !chatUnread() || !document.getElementById("rail-pane-talk").hidden;
	}
	const nav = document.getElementById("m-nav");
	if (!nav) return;
	const chatItem = nav.querySelector('[data-group="chat"]');
	if (chatItem) {
		const n = S.mPage === "chat" ? 0 : chatUnread();
		let badge = chatItem.querySelector(".m-nav-badge");
		if (n && !badge) {
			badge = h("span", { class: "m-nav-badge" });
			chatItem.append(badge);
		}
		if (badge) {
			badge.textContent = String(n);
			badge.hidden = n === 0;
		}
	}
}

function renderMobile(seats, bottomSeat) {
	document.body.classList.add("m-mode");
	const myImpulse = isLive() && S.game.status === "active" && isMyImpulse();
	if (isLandscape()) {
		renderMobileMap(myImpulse);
		return;
	}

	// Upright, the phone has the cards; the map is on its side.
	const actions = h("div", { class: "m-stack" }, statusBar());
	if (S.tut) actions.append(tutorialCard());
	for (const banner of [kickVoteBanner(), slowTurnBanner(), nextGameBanner(), firstMoveBanner(), drawOfferBanner(), hintBanner()]) if (banner) actions.append(banner);
	if (!S.me.seat && !S.spectating) {
		const gate = identityGate();
		if (gate) actions.append(gate);
	}
	if (onImpulse()) actions.append(impulseHeading(), h("p", { class: "impulse-text", id: "impulse-text" }, impulseText()));
	const dice = dicePanel();
	if (dice) actions.append(dice);
	actions.append(moveBar());
	for (const part of [unitInfoCard(), battlePanel(), exchangePanel()]) if (part) actions.append(part);

	const round = h("div", { class: "m-stack" }, h("h2", {}, tr("game.round")));
	const rb = roundBar();
	if (rb) round.append(rb);

	const neutral = neutralCard();
	if (neutral) round.append(neutral);

	const pages = [
		{ id: "actions", label: tr("game.actions"), group: "actions", node: actions },
		{ id: "round", label: tr("game.round"), group: "round", node: round },
	];
	const chips = { seats: [] };
	for (const seat of cardOrder(bottomSeat)) {
		const id = `seat-${seat}`;
		pages.push({ id, label: seatLabel(seat) || tr("game.seat_n", { n: seat }), group: "seats", node: h("div", { class: "m-stack" }, seatStrip(seat)) });
		chips.seats.push({ page: id, label: seatLabel(seat) || tr("game.seat_n", { n: seat }), color: colorOf(seat), seat: seatDef(seat) });
	}
	pages.push({ id: "log", label: tr("game.history"), group: "log", node: h("div", { class: "m-stack" }, historyCard()) });
	if (!S.tut) pages.push({ id: "chat", label: tr("game.chat"), group: "chat", node: h("div", { class: "m-stack" }, chatCard({ code, me: S.me, voice: voiceControls({ code, me: S.me, seats: S.game.seats }) })) });

	const unread = S.mPage === "chat" ? 0 : chatUnread();
	const shell = mobileShell({
		pages,
		chips,
		groups: [
			{ id: "actions", label: tr("game.actions"), icon: "⚡", pulse: myImpulse && S.mPage !== "actions" },
			{ id: "round", label: tr("game.round"), icon: "⏳" },
			{ id: "seats", label: page().seatsName || tr("game.players"), icon: "👥" },
			{ id: "log", label: tr("game.history"), icon: "📜" },
			{ id: "chat", label: tr("game.chat"), icon: "💬", badge: unread || 0 },
		],
		current: S.mPage || "actions",
		onChange: (id) => {
			S.mPage = id;
			if (id === "chat") chatSeen();
			if (id === "log") showLogEnd();
			paintMobileBadges();
		},
	});
	root.append(shell.node);
	shell.restore();
	if (S.mScroll) {
		for (const p of shell.node.querySelectorAll(".m-page")) {
			if (S.mScroll[p.dataset.page]) p.scrollTop = S.mScroll[p.dataset.page];
		}
	}
	if (S.mPage === "chat") chatSeen();
	paintMobileBadges();
	mobileHintOnce();
	buzzOnMyImpulse(myImpulse);
}

/** A phone on its side is all map. */
function renderMobileMap(myImpulse) {
	document.body.classList.add("m-landscape");
	const boardHost = h("div", { id: "board" });
	const page = h("div", { class: "m-map-page m-landscape-map" }, h("div", { class: "m-board-box" }, boardHost));
	// The map cannot say whose turn it is, or that the next choice is a button.
	if (myImpulse) {
		const onMap = activeBuilder().options().some((o) => o.kind === "pos");
		page.append(h("div", { class: "m-turn-note", id: "m-turn-note", role: "status" }, onMap ? tr("game.your_turn") : tr("game.your_turn_upright")));
	}
	// The dice say which pieces may move: the map alone cannot.
	const dice = dicePanel();
	if (dice) page.append(h("div", { class: "m-dice" }, dice));
	root.append(page);
	drawBoard(boardHost);
	mobileHintOnce();
	buzzOnMyImpulse(myImpulse);
}

function mobileHintOnce() {
	if (store.get("bingle.mobileHint2", false)) return;
	store.set("bingle.mobileHint2", true);
	toast(tr("game.phone_hint"));
}

function buzzOnMyImpulse(myImpulse) {
	if (!myImpulse || S.mBuzzed === S.moves.length) return;
	S.mBuzzed = S.moves.length;
	if (navigator.vibrate && document.visibilityState === "visible") navigator.vibrate(60);
}

function renderMobileCards(seats, bottomSeat) {
	document.body.classList.add("m-mode");
	const myImpulse = isLive() && S.game.status === "active" && isMyImpulse();
	const v = rulesetView();
	const ctx = cardContext(v);

	const play = h("div", { class: "m-map-page m-cards-page" });
	play.append(statusBar());
	if (S.tut) play.append(tutorialCard());
	for (const banner of [kickVoteBanner(), slowTurnBanner(), nextGameBanner(), firstMoveBanner(), drawOfferBanner(), hintBanner()]) if (banner) play.append(banner);
	if (!S.me.seat && !S.spectating) {
		const gate = identityGate();
		if (gate) play.append(gate);
	}
	if (onImpulse()) play.append(impulseHeading(), h("p", { class: "impulse-text", id: "impulse-text" }, impulseText()));
	play.append(moveBar());
	const table = drawCardTable(ctx);
	S.ctPrev = table.state;
	play.append(table.node);

	const pages = [{ id: "play", label: tr("game.play"), group: "play", node: play }];
	if (v.grid) {
		// The boxes are pictures: a legend says what each line is for (a phone has no hover text).
		const legend = h("dl", { class: "cg-legend small" });
		for (const line of v.grid.lines) {
			legend.append(h("dt", {}, choiceIcon(line.icon, ctx, 22), h("strong", {}, line.label)), h("dd", { class: "muted" }, line.hint));
		}
		const terms = h("div", { class: "m-stack" }, h("h2", {}, tr("game.terms")), termsBoard(v, ctx), h("p", { class: "small muted" }, tr("game.terms_legend")), legend);
		pages.push({ id: "terms", label: tr("game.terms"), group: "terms", node: terms });
	}
	const players = h("div", { class: "m-stack" }, h("h2", {}, tr("game.players")));
	for (const seat of seatsFrom(bottomSeat)) players.append(seatStrip(seat));
	pages.push({ id: "players", label: tr("game.players"), group: "players", node: players });
	pages.push({ id: "log", label: tr("game.history"), group: "log", node: h("div", { class: "m-stack" }, historyCard()) });
	if (!S.tut) pages.push({ id: "chat", label: tr("game.chat"), group: "chat", node: h("div", { class: "m-stack" }, chatCard({ code, me: S.me, voice: voiceControls({ code, me: S.me, seats: S.game.seats }) })) });

	const unread = S.mPage === "chat" ? 0 : chatUnread();
	const shell = mobileShell({
		pages,
		groups: [
			{ id: "play", label: tr("game.play"), icon: "🃏", pulse: myImpulse && S.mPage !== "play" },
			...(v.grid ? [{ id: "terms", label: tr("game.terms"), icon: "📋" }] : []),
			{ id: "players", label: tr("game.players"), icon: "👥" },
			{ id: "log", label: tr("game.history"), icon: "📜" },
			{ id: "chat", label: tr("game.chat"), icon: "💬", badge: unread || 0 },
		],
		current: S.mPage || "play",
		onChange: (id) => {
			S.mPage = id;
			if (id === "chat") chatSeen();
			if (id === "log") showLogEnd();
			paintMobileBadges();
		},
	});
	root.append(shell.node);
	shell.restore();
	if (S.mScroll) {
		for (const p of shell.node.querySelectorAll(".m-page")) {
			if (S.mScroll[p.dataset.page]) p.scrollTop = S.mScroll[p.dataset.page];
		}
	}
	if (S.mPage === "chat") chatSeen();
	paintMobileBadges();
	// Buzz once as the turn comes.
	if (myImpulse && S.mBuzzed !== S.moves.length) {
		S.mBuzzed = S.moves.length;
		if (navigator.vibrate && document.visibilityState === "visible") navigator.vibrate(60);
	}
}

// The translucent preview on hover, or null when clicks do not place pieces.
function ghostPiece() {
	if (!actingSeat()) return null;
	const b = activeBuilder();
	let piece = null;
	if (b.gestures.length > 0 && b.gestures[0].kind === "piece") {
		piece = b.gestures[0].value;
	} else if (!pieceWord()) {
		const quick = b.quickPlacements();
		if (quick.size) {
			const kinds = quick.values().next().value || [];
			piece = S.lastPiece && kinds.includes(S.lastPiece) ? S.lastPiece : kinds[0];
		}
	}
	const def = piece && S.info.pieces.find((p) => p.type === piece);
	// A piece type that is its own color (Blooms' stones) is drawn in it.
	return def ? { shape: def.shape, color: def.color || placementColor() } : null;
}

function inLobby() {
	return !!S.game && S.game.status === "waiting" && isLive() && !inAnalysis() && (S.game.lobby || S.info.seats.length > 2);
}

/** From the setup options of the game this one was made from; none where seats have no faction to choose. */
async function loadFactions() {
	S.factions = [];
	try {
		const base = String(S.info.id).split("~")[0];
		const info = base === S.info.id ? S.info : await api.gameDef(base);
		const choice = ((info && info.options) || []).find((o) => o.kind === "seat-choice");
		S.factions = choice ? choice.choices : [];
	} catch (_) {
		S.factions = [];
	}
	render();
}

/** Narrowed when more factions were chosen at setup than there are seats, and to those this table was set up to have. */
function tableFactions() {
	const params = S.info.params || {};
	const pool = params.faction_pool || [];
	return (S.factions || []).filter((c) => (!pool.length || pool.includes(c.id)) && (!c.needs || params[c.needs] === true));
}

function lobbyContext() {
	const done = async (fn) => {
		if (S.lobbyBusy) return;
		S.lobbyBusy = true;
		render();
		try {
			await fn();
		} catch (err) {
			toast(err.message || tr("common.not_done"), "error");
		} finally {
			S.lobbyBusy = false;
			try {
				await refreshGame();
			} catch (_) {
				/* the next event brings the table up to date */
			}
			render();
		}
	};
	if (!S.bots) {
		api.bots()
			.then((list) => {
				S.bots = list;
				render();
			})
			.catch(() => {
				S.bots = [];
			});
	}
	if (!S.factions) loadFactions();
	return {
		code,
		info: S.info,
		game: S.game,
		me: S.me,
		bots: S.bots || [],
		factions: tableFactions(),
		seatGlyph,
		inviteURL: S.game.invite_url || location.origin + "/game/" + code,
		lastName: lastName(),
		busy: S.lobbyBusy,
		actions: {
			copy: async (field, copied = "game.link_copied") => {
				const link = field.value;
				try {
					await navigator.clipboard.writeText(link);
					toast(tr(copied));
				} catch (_) {
					field.select();
					document.execCommand && document.execCommand("copy");
					toast(tr("game.link_selected"));
				}
			},
			take: (seat, name, seatCode) =>
				done(async () => {
					await api.join(code, name, "player", seat, seatCode);
					rememberGame(code, S.game.game_def_id, name);
					resolveIdentity();
					restartSocket();
				}),
			moveTo: (seat) => done(() => api.chooseSeat(code, S.me.name, seat)),
			setFaction: (seat, faction) => done(() => api.setSeatFaction(code, S.me.name, seat, faction)),
			addBot: (kind, seat) => done(() => api.addBot(code, S.me.name, kind, seat)),
			remove: (seat) => done(() => api.removeSeat(code, S.me.name, seat)),
			release: (seat) => done(() => api.releaseSeat(code, S.me.name, seat)),
			vote: (slot, on) => done(() => api.voteSlot(code, slot, on)),
			decide: () => done(() => api.decideSchedule(code)),
			offerTimes: (body) => done(() => api.offerSlots(code, body)),
			cancelSchedule: () => done(() => api.cancelSchedule(code)),
			leave: () =>
				done(async () => {
					await api.leave(code, S.me.name);
					S.me = { name: null, seat: 0 };
				}),
			start: () => done(() => api.start(code, S.me.name)),
			fillBots: (kind) =>
				done(async () => {
					for (const sd of S.info.seats) {
						const si = seatInfo(sd.seat);
						if (!si || !si.name) await api.addBot(code, S.me.name, kind, sd.seat);
					}
				}),
		},
	};
}

function drawBoard(host) {
	// A card game has no board: its cards are drawn by cardPanels.
	if (S.info.board.style === "none") {
		host.hidden = true;
		return;
	}
	const acting = actingSeat();
	const interactive = acting !== 0;
	const b = activeBuilder();
	const last = S.preview ? null : lastMoveTint();
	// On an area map its game draws, units are picked by clicking their tokens: areas
	// are not targets until a choice is under way. Without the game's script there are
	// no tokens, and areas are targets at once.
	const tokensFirst = S.info.board.style === "areas" && !!(S.info.page && S.info.page.renderAreaMap) && b.gestures.length === 0;
	let targets = S.moveQueue && interactive ? queueDestinations() : interactive && !tokensFirst ? b.nextPositions() : new Set();
	// In a tutorial only the square the step points at can be clicked.
	if (S.tut) targets = new Set([...targets].filter((pos) => (S.moveQueue ? tutorialQueueGoesTo(pos) : tutorialAllows("pos", pos))));
	const svg = renderBoard(
		host,
		S.info,
		{
			cells: currentCells(),
			flipped: S.flipped,
			lastMove: last ? last.squares : [],
			lastMoveFrom: last ? last.from : [],
			lastMoveColor: last ? last.color : null,
			hint: S.tut ? tutorialStep().highlight || [] : hintSquares(),
			arrows: S.tut && (tutorialStep().arrow || []).length === 2 ? [tutorialStep().arrow] : null,
			illegal: !!S.tut && !!tutorialStep().illegal,
			ghost: ghostPiece(),
			// Every square chosen so far: the origin, then each landing/drop.
			selected: !interactive ? null : S.moveQueue ? queueOrigins() : b.gestures.filter((st) => st.kind === "pos").map((st) => st.value),
			targets,
			quick: interactive && !isRuleset() && !S.tut && !pieceWord() ? new Set(b.quickPlacements().keys()) : null,
			pathCounts: interactive ? b.dropCounts() : new Map(),
			interactive,
			showCoords: S.settings.coords,
			hexStyle: hexStyle(),
			tints: (rulesetView() || {}).tints || declaredTints(),
			badges: (rulesetView() || {}).badges || null,
			walls: (rulesetView() || {}).walls || null,
			holders: shownHolders(),
			layers: mapLayersShown(),
			legend: isRuleset() || declaredTints() ? S.info.display || null : null,
			tokenOk: interactive ? tokenOk : null,
			enhanced: enhancedUnits(),
			inspect: S.unitInfo,
			navigable: true,
			// The first frame of show again is where the game was: pieces do not slide back to it.
			animate: S.settings.animate && S.info.board.style !== "areas" && !(S.again && S.again.k === 0),
			// When most of the board is clickable (placing anywhere on an
			// open board) marking every square is noise: rely on hover.
			quietTargets: !S.settings.hints || targets.size > S.info.board.positions.length * 0.4,
		},
		{ onCell, onHover, onToken, hasCard: (pos) => cardOnSquare(pos) !== null }
	);
	// After the board is drawn: the focus a redraw puts back opens no card.
	if (svg && piecesHaveCards() && cardsAt("board") && S.info.board.style !== "areas") {
		const at = (cell) => cell.getAttribute("data-position");
		restCards(svg, ".cell", (cell) => squareCard(at(cell)), at);
	}
	if (mapOverlay && host.id === "board" && !host.contains(mapOverlay)) host.append(mapOverlay);
}

function statusBar() {
	const cls = ["status-bar"];
	let msg = "";
	// The seat the words are about, whose key goes before them.
	let about = 0;
	const g = S.game;
	const badges = [];

	if (tutorialLookingBack()) {
		cls.push("history");
		msg = tr("game.tutorial_earlier");
	} else if (inAnalysis()) {
		cls.push("history");
		const a = S.analysis;
		const sim = a.sim;
		if (!sim) msg = tr("game.analysis_loading");
		else if (sim.game_ended) {
			msg = sim.winner_seat ? tr("game.analysis_ends_win", { seat: seatLabel(sim.winner_seat) }) : tr("game.analysis_ends_draw");
			about = sim.winner_seat || 0;
		} else {
			msg = tr(a.base === null ? "game.analysis_now" : "game.analysis_after", { n: a.base, seat: seatLabel(sim.impulse_seat) });
			about = sim.impulse_seat || 0;
		}
	} else if (!isLive()) {
		cls.push("history");
		const seq = S.viewSeq;
		const rec = seq > 0 ? S.moves[seq - 1] : null;
		// The words the History tab has for this move, where it has any.
		const told = rulesetLog().filter((e) => e.ply === seq).flatMap((e) => e.lines || []).filter((line) => !/^—.*—$/.test(line));
		msg = seq === 0 ? tr("game.viewing_start") : told.length ? tr("game.move_told", { n: seq, words: told.join(" ") }) : rec ? tr("game.viewing_after_notation", { n: seq, move: rec.notation }) : tr("game.viewing_after", { n: seq });
	} else if (tutorialShown()) {
		// A picture, not the room's game: nobody's turn, and no result.
		cls.push("history");
		msg = tr("game.example_position");
	} else if (g.status === "waiting") {
		msg = inLobby()
			? tr("game.waiting_lobby")
			: tr("game.waiting_opponent");
	} else if (g.status === "finished") {
		cls.push("over");
		msg = resultMessage();
		if (!(S.me.seat && g.winner_seat === S.me.seat) && !playingAlone()) about = g.winner_seat || 0;
	} else if (isMyImpulse()) {
		cls.push("your-impulse");
		msg = tr("game.your_turn_text", { text: impulseText() });
	} else if (S.me.seat) {
		const si = seatInfo(g.impulse_seat);
		const who = seatName(g.impulse_seat) || seatLabel(g.impulse_seat);
		msg = tr(si && si.bot ? "game.thinking" : "game.waiting_for", { who, text: impulseText() });
		about = g.impulse_seat;
	} else {
		msg = tr("game.seat_text", { seat: seatLabel(g.impulse_seat), name: displayName(g.impulse_seat), text: impulseText() });
		about = g.impulse_seat;
	}

	const bar = h("div", { class: cls.join(" ") });
	bar.append(h("div", { class: "message", id: "status-message", "aria-live": "polite" }, about && seatDef(about) ? keyOf(about, colorOf(about), { cls: "swatch status-key" }) : null, ...withSeatWords(msg)));
	if (isLive() && !inAnalysis() && g.status === "active" && !tutorialShown() && !tutorialLookingBack()) {
		if (isMyImpulse()) badges.push(h("span", { class: "badge turn" }, tr("game.your_turn")));
		{
			const rv = rulesetView();
			badges.push(
				h(
					"span",
					{ class: "badge ply" },
					rv && rv.round ? tr("game.round_n", { n: rv.round }) : isRuleset() ? tr("game.ply_n", { n: S.moves.length }) : tr("game.move_n", { n: Math.floor(S.moves.length / S.info.seats.length) + 1 })
				)
			);
		}
	}
	if (g.status === "finished") badges.push(h("span", { class: "badge done" }, tr("game.finished")));
	if (g.rated) badges.push(h("span", { class: "badge rated", id: "rated-badge", title: FAIR_PLAY }, tr("game.rated")));
	if (g.real_time) badges.push(h("span", { class: "badge", id: "real-time-badge", title: tr("game.real_time_title") }, tr("game.real_time")));
	if (g.tournament) badges.push(h("a", { class: "badge", id: "tournament-badge", href: `/tournament/${g.tournament.id}`, title: tr("game.tournament_title"), translate: "no" }, g.tournament.name));
	if (g.seed) badges.push(seedBadge(g));
	const uncounted = { no_moves: tr("game.uncounted_no_moves"), daily_limit: tr("game.uncounted_daily"), void: tr("game.uncounted"), removed: tr("game.uncounted") }[g.rating_status];
	if (uncounted) badges.push(h("span", { class: "badge", id: "rating-note" }, uncounted));
	badges.push(h("span", { class: "badge" + (S.conn === "online" ? " online" : ""), id: "conn-badge" }, S.conn === "online" ? tr("game.live") : S.conn === "offline" ? tr("game.reconnecting") : tr("game.connecting")));
	for (const b of badges) bar.append(b);
	if (inAnalysis()) {
		const sim = S.analysis.sim;
		if (sim && !sim.game_ended && !S.info.withdrawn) {
			bar.append(h("button", { id: "play-from-here", onclick: playFromHere, title: tr("game.from_here_hint") }, tr("game.play_from_here")));
		}
		bar.append(h("button", { class: "primary", id: "exit-analysis", onclick: exitAnalysis }, tr("game.exit_analysis")));
	} else if (tutorialLookingBack()) {
		// Next and Back are in the tutorial's own card.
	} else if (!isLive()) {
		bar.append(h("button", { id: "analyze-here", onclick: analyzeHere }, tr("game.analyze_here")));
		bar.append(h("button", { class: "primary", id: "return-live", onclick: () => viewMove(null) }, tr("game.return_live")));
	} else if (g.status === "finished") {
		bar.append(rematchControl());
		if (g.seed && S.me.seat && !S.info.withdrawn) bar.append(replayDealButton(g));
	}
	return bar;
}

// A game of patience's seed (ADR 0136) says where every face-down card lies, so it is
// shown once the game is over, or from the start of a deal the player chose.
function seedBadge(g) {
	const title = g.start_chosen
		? tr("game.seed_chosen")
		: tr("game.seed_title");
	return h(
		"button",
		{
			type: "button",
			class: "badge seed",
			id: "seed-badge",
			"data-seed": g.seed,
			title,
			onclick: async () => {
				try {
					await navigator.clipboard.writeText(g.seed);
					toast(tr("game.seed_copied"));
				} catch (_) {
					toast(tr("game.seed", { seed: g.seed }));
				}
			},
		},
		tr("game.seed", { seed: g.seed })
	);
}

function replayDealButton(g) {
	return h(
		"button",
		{
			id: "replay-deal",
			title: tr("game.replay_title"),
			onclick: async () => {
				try {
					const res = await api.createGame({ game_def_id: g.game_def_id, player_name: S.me.name, seed: g.seed, card_set: g.card_set || undefined });
					rememberGame(res.room_code, g.game_def_id, S.me.name);
					navigate("/game/" + res.room_code);
				} catch (err) {
					toast(err.message, "error");
				}
			},
		},
		tr("game.replay")
	);
}

function rematchControl() {
	const opp = (S.game.seats || []).find((x) => x.bot && x.seat !== S.me.seat);
	// No new game can be made of a withdrawn game: the others of its family are offered.
	const withdrawn = !!S.info.withdrawn;
	if (S.me.seat && opp && !withdrawn) {
		// A game from a custom position is replayed from it on the same side;
		// otherwise the bot gets the other side of the board.
		const custom = !!S.game.start_state && !isRuleset();
		return h(
			"button",
			{
				class: "primary",
				id: "rematch",
				onclick: async () => {
					const other = S.info.seats.find((x) => x.seat !== S.me.seat);
					try {
						const body = {
							game_def_id: S.game.game_def_id,
							player_name: S.me.name,
							opponent: opp.bot,
							seat: custom ? S.me.seat : other ? other.seat : 1,
							card_set: S.game.card_set || undefined,
						};
						if (custom) {
							body.start_state = S.game.start_state;
							body.start_seat = S.game.start_impulse_seat || undefined;
						}
						const res = await api.createGame(body);
						rememberGame(res.room_code, S.game.game_def_id, S.me.name);
						navigate("/game/" + res.room_code);
					} catch (err) {
						toast(err.message, "error");
					}
				},
			},
			custom ? tr("game.try_again") : tr("game.rematch")
		);
	}
	const next = withdrawn ? S.info.family || S.game.game_def_id : S.game.game_def_id;
	return h("a", { class: "button primary", id: "new-game", href: `/?game=${encodeURIComponent(next)}` }, tr("game.new_game"));
}

function retiredRecord() {
	const g = S.game;
	const seats = g.seats || [];
	const who = (seat) => {
		const s = seats.find((x) => x.seat === seat);
		return s && s.name ? s.name : tr("game.seat_n", { n: seat });
	};
	const and = new Intl.ListFormat(lang);
	let ending;
	if (g.end_reason === "retired") ending = tr("game.ended_retired");
	else if (g.end_reason === "abandoned") ending = tr("game.ended_abandoned");
	else if (g.status !== "finished") ending = tr("game.never_finished");
	else if ((g.winner_seat === null || g.winner_seat === undefined) && g.all_lost) ending = tr("game.every_lost");
	else if ((g.winner_seat === null || g.winner_seat === undefined) && (g.drawn_seats || []).length) ending = tr("game.shared_draw_others_lost", { names: and.format(g.drawn_seats.map(who)) });
	else if (g.winner_seat === null || g.winner_seat === undefined) ending = tr("game.ended_draw");
	else ending = tr("game.won", { who: who(g.winner_seat) });
	const players = seats.filter((s) => s.name).map((s) => (s.bot ? tr("game.name_bot", { name: s.name }) : s.name));
	return h(
		"div",
		{ class: "card", id: "retired-game" },
		h("h2", {}, tr("game.retired_title", { game: S.retired.name })),
		h("p", {}, tr("game.retired_text", { game: S.retired.name })),
		players.length ? h("p", {}, tr("game.played_by", { names: and.format(players) }) + " " + ending) : h("p", {}, ending),
		S.retired.moves.length
			? h("ol", { class: "retired-moves" }, S.retired.moves.map((m) => h("li", {}, `${who(m.seat)}: ${m.notation || m.to || "—"}`)))
			: h("p", { class: "muted" }, tr("game.no_moves_made")),
		h("a", { class: "button", href: "/" }, tr("game.back_to_lobby"))
	);
}

function resultMessage() {
	const g = S.game;
	if (g.end_reason === "unscheduled") return tr("end.unscheduled");
	const reasons = {
		road: tr("end.road"),
		"flat-win": tr("end.flat_win"),
		resignation: tr("end.resignation"),
		forfeit: tr("end.forfeit"),
		timeout: tr("end.timeout"),
		no_show: tr("end.no_show"),
		no_shows: tr("end.no_shows"),
		agreement: tr("end.agreement"),
		line: tr("end.line"),
		five: tr("end.five"),
		connection: tr("end.connection"),
		score: tr("end.score"),
		discs: tr("end.discs"),
		"no-moves": tr("end.no_moves"),
		breakthrough: tr("end.breakthrough"),
		draw: "",
		retired: "",
		cleared: tr("end.cleared"),
		// A game's own endings, in its own words (its page script's endReasons).
		...(page().endReasons || {}),
	};
	// Words that follow the result ("won on time"), after a space in a language that has them.
	const gap = /^(zh|ja)/.test(lang) ? "" : " ";
	// A reason the page does not word is the game's own, in the words of its definition.
	const own = g.end_reason in reasons ? null : gameEnding(S.info.endings, g.end_reason, g.end_detail);
	const how = g.end_reason ? `${gap}${(own ? own.words : reasons[g.end_reason]) || "(" + g.end_reason + ")"}` : "";
	const detail = g.end_detail && !(own && own.saysDetail) ? ` [${g.end_detail}]` : "";
	if (playingAlone() && (g.winner_seat === null || g.winner_seat === undefined)) {
		if (g.end_reason === "resignation") return tr("end.you_gave_up");
		if (g.end_reason === "stuck") return tr("end.no_move_left", { detail });
		return g.end_detail ? tr("end.over_detail", { detail: g.end_detail }) : tr("end.over");
	}
	if (g.winner_seat === null || g.winner_seat === undefined) {
		if (g.end_reason === "abandoned") return tr("end.abandoned");
		const drawn = page().drawnMessage && page().drawnMessage(g.end_reason, detail);
		if (drawn) return drawn;
		// Several seats may share a draw while the others lose, or every seat
		// may lose.
		if (g.all_lost) return tr("end.all_lost", { how, detail });
		const sharing = g.drawn_seats || [];
		if (sharing.length) {
			const and = new Intl.ListFormat(lang);
			const named = (list) => and.format(list.map((seat) => `${seatLabel(seat)} (${displayName(seat)})`));
			const names = named(sharing);
			if (S.me.seat) return sharing.includes(S.me.seat) ? tr("end.you_share", { names: named(sharing.filter((x) => x !== S.me.seat)), how, detail }) : tr("end.they_share_you_lost", { names, how, detail });
			return tr("end.they_share", { names, how, detail });
		}
		return tr("end.draw", { how, detail });
	}
	const who = `${seatLabel(g.winner_seat)} (${displayName(g.winner_seat)})`;
	if (S.me.seat && g.winner_seat === S.me.seat) return tr("end.you_won", { how, detail });
	return tr("end.won", { who, how, detail });
}

/** Null unless the game's page script draws one. */
function seatPicture(seat, px) {
	const draw = S.info && S.info.page && S.info.page.seatIcon;
	if (!draw) return null;
	const label = seatLabel(seat);
	return gameDrawn(draw(label, { color: paintWord(colorOf(seat)), size: px, title: label }));
}

/** As the captions under the trick's cards name players. */
function seatPictureByLabel(label, px) {
	const si = (S.info.seats || []).find((x) => x.label === label);
	return si ? seatPicture(si.seat, px) : null;
}

/**
 * Whether to show a seat as disconnected: a person holds it, the game is not over,
 * and the socket has told us who is connected, so nobody flickers as the page loads.
 */
function seatDisconnected(seat) {
	// In a tutorial the page plays the other seat itself.
	if (!S.connected || !S.game || S.game.status === "finished" || S.tut) return false;
	const si = seatInfo(seat);
	return !!seatName(seat) && !(si && si.bot) && !S.connected.has(seat);
}

/** In place: a re-render would close a card the viewer is reading. */
function paintConnections() {
	for (const strip of document.querySelectorAll(".seat-strip[data-seat]")) {
		const off = seatDisconnected(Number(strip.dataset.seat));
		const label = strip.querySelector(".seat-conn");
		if (label) label.textContent = off ? "disconnected" : "";
		strip.classList.toggle("disconnected", off);
		const kick = strip.querySelector(".seat-kick");
		if (kick) kick.hidden = !canVoteKick(Number(strip.dataset.seat));
	}
}

function seatSwatch(seat, color) {
	const picture = seatPicture(seat, 30);
	if (picture) return h("span", { class: "seat-icon" }, picture);
	return keyOf(seat, color);
}

/** A swatch in the viewer's paint of each color the seat plays (ADR 0154). */
function keyOf(seat, color = colorOf(seat), opts) {
	return seatKey(seatDef(seat) || { seat, color }, S.info, opts);
}

function seatGlyph(seat) {
	const glyph = S.info.page && S.info.page.seatGlyph;
	return glyph ? gameDrawn(glyph(seatLabel(seat))) : null;
}

function firstPlayerMark(seat) {
	const rv = rulesetView();
	if (!rv || rv.first !== seat || !rv.dir) return null;
	const word = rv.dir < 0 ? tr("game.counter_clockwise") : tr("game.clockwise");
	return h("span", { class: "first-mark", id: "first-mark", title: word, "aria-label": word }, rv.dir < 0 ? "↺" : "↻");
}

/** A seat detail of a ruleset's view (ADR 0172). An unknown kind is left out, so a new one breaks nothing. */
function seatDetail(d) {
	if (!d || !d.label) return null;
	if (d.kind === "seat" && seatDef(d.seat)) {
		const said = `${tr("game.label_value", { label: d.label })} ${seatLabel(d.seat)}`;
		// The key in the seat's paint says which seat; its label is for the tooltip and a screen reader.
		return h("span", { class: "score detail", title: said, "aria-label": said, "data-detail": d.id, "data-kind": d.kind }, tr("game.label_value", { label: d.label }) + " ", keyOf(d.seat, colorOf(d.seat), { cls: "swatch detail-key" }));
	}
	return null;
}

/**
 * A seat detail that takes more room than a line (ADR 0172), drawn under the seat's line: pieces
 * standing by the seat, each kind as its piece and how many, or rows of words, each perhaps marked
 * done or not yet. Null for any other kind.
 */
function seatDetailBlock(d) {
	if (!d || !d.label) return null;
	const heading = h("h4", { class: "detail-label small muted" }, d.label);
	if (d.kind === "pieces" && Array.isArray(d.pieces)) {
		const row = h("div", { class: "detail-pieces" });
		const said = [];
		for (const p of d.pieces) {
			if (!p || !p.piece || typeof p.count !== "number") continue;
			const def = (S.info.pieces || []).find((x) => x.type === p.piece);
			const name = def ? def.label : p.piece;
			const n = p.of ? tr("game.detail_count_of", { n: p.count, of: p.of }) : String(p.count);
			said.push(`${name} ${n}`);
			row.append(h("span", { class: "detail-piece" + (p.count ? "" : " none"), title: `${name}: ${n}`, "data-piece": p.piece, "data-color": p.color || null }, pieceIcon(def ? def.shape : "disc", p.color, 22), h("strong", { "aria-hidden": "true" }, p.of ? `${p.count}/${p.of}` : String(p.count))));
		}
		if (!said.length) return null;
		return h("section", { class: "detail detail-block", "data-detail": d.id, "data-kind": d.kind, "aria-label": `${tr("game.label_value", { label: d.label })} ${said.join(", ")}` }, heading, row);
	}
	if (d.kind === "rows" && Array.isArray(d.rows)) {
		const ul = h("ul", { class: "card-rows detail-rows" });
		for (const r of d.rows) {
			if (!r || !r.text) continue;
			const marked = typeof r.done === "boolean";
			const word = marked ? tr(r.done ? "game.detail_done" : "game.detail_not_yet") : "";
			ul.append(
				h(
					"li",
					{ class: marked ? (r.done ? "done" : "todo") : null, title: r.note || null },
					marked ? h("span", { class: "row-mark", role: "img", "aria-label": word, title: word }, r.done ? "✓" : "○") : null,
					h("span", { class: "row-text" }, r.text),
					r.note ? h("span", { class: "sr-only" }, ` (${r.note})`) : null
				)
			);
		}
		if (!ul.children.length) return null;
		return h("section", { class: "detail detail-block", "data-detail": d.id, "data-kind": d.kind }, heading, ul);
	}
	return null;
}

/** Mixed with the text color, so that it can be read on any theme. */
function seatInk(seat) {
	return `color-mix(in srgb, ${colorPaint(colorOf(seat))} 72%, var(--text))`;
}

function seatStrip(seat) {
	const color = colorOf(seat);
	const si = seatInfo(seat);
	const impulseSeat = inAnalysis()
		? !!S.analysis.sim && !S.analysis.sim.game_ended && S.analysis.sim.impulse_seat === seat
		: isActive() && S.game.impulse_seat === seat && isLive();
	const off = seatDisconnected(seat);
	const strip = h("div", { class: "seat-strip" + (impulseSeat ? " on-impulse" : "") + (off ? " disconnected" : ""), id: `seat-${seat}`, "data-seat": seat });
	const head = h("div", { class: "seat-head" });
	const glyph = seatGlyph(seat);
	// A faction's glyph says what the color box would, and its color is in the words.
	head.append(glyph || seatSwatch(seat, color));
	if (glyph) strip.style.setProperty("--seat-ink", seatInk(seat));
	const direction = glyph ? firstPlayerMark(seat) : null;
	if (direction) head.append(direction);
	head.append(seatName(seat) ? h("span", { class: "name" + (glyph ? " in-seat-ink" : ""), translate: "no" }, seatName(seat)) : h("span", { class: "name" + (glyph ? " in-seat-ink" : "") }, tr("game.open_seat")));
	head.append(h("span", { class: "badge waiting seat-conn", title: tr("game.no_connection") }, off ? tr("game.disconnected") : ""));
	// A seat of two colors says which it is: the players know each other by these.
	if (seatGradient(seat) && !(seatName(seat) || "").includes(seatLabel(seat))) head.append(seatWord(seat));
	// At a table of many seats the faction is named beside its player (a bot's
	// name already is the faction's).
	if (!glyph && S.info.seats.length > 2 && seatLabel(seat) && !(seatName(seat) || "").startsWith(seatLabel(seat))) {
		head.append(h("span", { class: "seat-faction small muted" }, seatLabel(seat)));
	}
	if (si && si.bot) head.append(h("span", { class: "badge bot" }, tr("game.bot")));
	if (si && si.replaced) head.append(h("span", { class: "seat-replaced small muted" }, tr(si.replaced.reason === "timeout" ? "game.replaced_time" : "game.replaced_vote", { name: si.replaced.name })));
	if (S.game.real_time && !(si && si.bot) && !isMine(seat) && S.me.seat) {
		head.append(h("button", { class: "seat-kick small", hidden: !canVoteKick(seat), title: tr("game.kick_title"), onclick: () => confirmKick(seat) }, tr("game.vote_replace")));
	}
	// Who holds the seat: an account, by its handle, or a guest.
	if (si && si.handle) head.append(handleBadge(si.handle, "badge account"));
	else if (si && si.guest) head.append(h("span", { class: "badge guest", title: tr("game.guest_title") }, tr("game.guest")));
	if (si && si.rating) {
		const change = (S.game.rating_changes || []).find((c) => c.seat === seat);
		const moved = change ? change.after - change.before : 0;
		head.append(
			h(
				"span",
				{ class: "badge rating", "data-rating": String(si.rating.rating), title: si.rating.provisional ? tr("game.rating_provisional") : tr("game.rating") },
				ratingText(si.rating.rating, si.rating.provisional) + (change ? ` (${moved >= 0 ? "+" : ""}${moved})` : "")
			)
		);
	}
	if (isMine(seat)) head.append(h("span", { class: "badge" }, tr("game.you")));
	// The roles of a card game's round: the dealer, who holds the bonus card, who is on the leader's team.
	const roles = S.info.cards ? rulesetView() : null;
	if (roles) {
		if (roles.dealer === seat) head.append(h("span", { class: "ct-badge", title: tr("game.dealer") }, tr("game.dealer_mark")));
		if (roles.bonus === seat) head.append(h("span", { class: "ct-badge bonus", title: tr("game.bonus_title") }, "×2"));
		if (roles.team && roles.team.includes(seat)) head.append(h("span", { class: "ct-badge team", title: tr("game.team_title") }, "★"));
	}
	head.append(h("span", { class: "grow" }));
	const onClock = seatMsLeft(seat);
	if (onClock !== null && isLive()) {
		const c = gameClock();
		const running = c.running === seat;
		head.append(
			h(
				"span",
				{
					class: "clock" + (running ? " running" : "") + (onClock < 60000 ? " low" : ""),
					"data-clock": String(seat),
					title: c.increment_seconds ? tr("game.clock_increment", { title: running ? tr("game.clock_running") : tr("game.clock_left"), s: c.increment_seconds }) : running ? tr("game.clock_running") : tr("game.clock_left"),
				},
				"⏱ " + formatClock(onClock)
			)
		);
	} else if (impulseSeat && msLeft() !== null) {
		head.append(h("span", { class: "clock", "data-clock": "turn", title: tr("game.time_to_move") }, "⏱ " + formatClock(msLeft())));
	}
	for (const sc of scores()) {
		head.append(h("span", { class: "score", title: sc.label }, tr("game.label_value", { label: sc.label }) + " ", h("strong", {}, String(sc.per[seat]))));
	}
	for (const ct of S.info.counters || []) {
		const n = ((currentState().reserves || {})[color] || {})[ct.id] || 0;
		head.append(h("span", { class: "score counter", title: ct.max ? tr("game.counter_to_win", { label: ct.label, n, max: ct.max }) : ct.label, "data-counter": ct.id }, tr("game.label_value", { label: ct.label }) + " ", h("strong", {}, ct.max ? `${n}/${ct.max}` : String(n))));
	}
	const rv = rulesetView();
	const sv = seatView(seat);
	if (sv) {
		if (sv.court) {
			const term = (S.info.display && S.info.display.terms && S.info.display.terms[sv.court]) || "";
			head.append(h("span", { class: "court-tag", title: term, "data-court": sv.court }, sv.court_label || sv.court));
		}
		// The numbers wrap as a group.
		const stats = h("span", { class: "seat-stats" });
		head.append(stats);
		const hidden = (S.info.display && S.info.display.hide_counters) || [];
		for (const c of sv.counters || []) {
			if (hidden.includes(c.id)) continue;
			// A counter of a color is shown as that color's piece and a count.
			const ofColor = colorCounter(S.info, c);
			if (ofColor) {
				stats.append(ofColor);
				continue;
			}
			// c.note may say what the value is made of.
			const title = tr(c.max ? "game.counter_title_max" : "game.counter_title", { label: c.label, value: c.value, max: c.max }) + (c.note ? " (" + c.note + ")" : "");
			const icon = statIcon(c.id, c.label, 15);
			if (icon) {
				// The pictogram stands in for the name.
				stats.append(h("span", { class: "score counter stat", title, "data-counter": c.id, "aria-label": title }, icon, h("strong", {}, String(c.value))));
				continue;
			}
			const pips = h("span", { class: "counter-pip", "aria-hidden": "true" });
			for (let i = 0; i < (c.max && c.max <= 10 ? c.max : 0); i++) pips.append(h("i", { class: `${c.id}${i < c.value ? " on" : ""}` }));
			stats.append(h("span", { class: "score counter", title, "data-counter": c.id }, tr("game.label_value", { label: c.label }) + " ", h("strong", {}, String(c.value)), c.show_max ? `/${c.max}` : null, pips));
		}
		for (const d of sv.details || []) {
			const detail = seatDetail(d);
			if (detail) stats.append(detail);
		}
	}
	// A game of patience counts its moves, a take-back among them: the fewer a game is won in, the better (ADR 0135).
	if (rv && typeof rv.moves === "number") {
		const title = tr("game.moves_so_far", { n: rv.moves });
		head.append(h("span", { class: "score counter stat", id: "seat-moves", title, "data-counter": "moves", "aria-label": title }, statIcon("moves", tr("game.moves"), 15), h("strong", {}, String(rv.moves))));
	}
	strip.append(head);
	if (sv && sv.taken && sv.taken.length) {
		const stones = h("div", { class: "taken-stones", "aria-label": tr("game.stones_captured", { stones: sv.taken.join(", ") }) });
		for (const stone of sv.taken) stones.append(h("span", { class: "taken-stone", "data-stone": stone }, pieceIcon("disc", stone, 16)));
		strip.append(stones);
	}
	// A page script that draws a seat's cards draws its larger details its own way; without one,
	// they are drawn here, folded as the cards are.
	const own = !!seatCardsView().factionCards;
	const blocks = own ? [] : ((sv && sv.details) || []).map(seatDetailBlock).filter(Boolean);
	if ((own && sv && sv.cards && sv.cards.length) || blocks.length) {
		// A phone gives each seat a page of its own: there is the room to show it all.
		const whole = isMobileLayout();
		const key = `seat-${seat}`;
		strip.append(h("div", { class: "seat-more", hidden: !whole && S.expanded !== key }, ...(own ? [factionCards(seat, sv)] : blocks)));
		if (!whole) strip.append(expandToggle(key, tr("game.details_of", { seat: seatLabel(seat) || seatName(seat) })));
	}
	const hand = handPanel(seat);
	if (hand) strip.append(hand);
	return strip;
}

// Drawn by the game's page script (seatCards, ADR 0124); a game without one has none of these.
let seatCardsParts = null;
function seatCardsView() {
	if (!seatCardsParts) seatCardsParts = (page().seatCards && page().seatCards(viewContext())) || {};
	return seatCardsParts;
}
const enhancedUnits = (...args) => (seatCardsView().enhancedUnits ? seatCardsView().enhancedUnits(...args) : null);
const factionCards = (...args) => (seatCardsView().factionCards ? seatCardsView().factionCards(...args) : null);
const neutralCard = (...args) => (seatCardsView().neutralCard ? seatCardsView().neutralCard(...args) : null);
const roundBar = (...args) => (seatCardsView().roundBar ? seatCardsView().roundBar(...args) : null);
const unitInfoCard = (...args) => (seatCardsView().unitInfoCard ? seatCardsView().unitInfoCard(...args) : null);
const unitTip = (...args) => (seatCardsView().unitTip ? seatCardsView().unitTip(...args) : null);


/** Only for a seated person on a server that can send mail. Built once per seat. */
let notifyBuiltFor = "";
function updateNotify() {
	if (!optionsWin) return;
	const show = !!S.me.seat && !!S.me.name && !!S.game && S.game.status !== "finished";
	if (!show) {
		optionsWin.hide("notify", true);
		return;
	}
	const sig = `${code}|${S.me.name}`;
	if (notifyBuiltFor === sig) return;
	notifyBuiltFor = sig;
	optionsWin.hide("notify", true);
	const host = optionsWin.section("notify");
	host.textContent = "";
	mountGameNotify(host, { code, name: S.me.name, onReady: (ok) => optionsWin.hide("notify", !ok) });
	// The profile's switch is the default for games the player has not chosen for.
	applyProfileDefault({ code, name: S.me.name });
}

/** One card is open at a time, across the seats and the neutral items. */
function expandToggle(key, label) {
	const open = S.expanded === key;
	return h(
		"button",
		{
			type: "button",
			class: "expand-toggle",
			"data-expand": key,
			"aria-expanded": open ? "true" : "false",
			"aria-label": tr(open ? "game.hide" : "game.show", { what: label }),
			title: tr(open ? "game.hide" : "game.show", { what: label }),
			onclick: () => {
				S.expanded = open ? null : key;
				render();
				// Closing a card above can carry this one out of view.
				document.querySelector(`[data-expand="${key}"]`)?.scrollIntoView({ block: "nearest" });
			},
		},
		h("span", { "aria-hidden": "true" }, open ? "▲" : "▼")
	);
}

function seatsFrom(first) {
	const all = S.info.seats.map((x) => x.seat);
	const i = Math.max(0, all.indexOf(first));
	return [...all.slice(i), ...all.slice(0, i)];
}

/** The order of the cards of the seats: the order of play where the game has one, the first player on top. */
function cardOrder(first) {
	const rv = rulesetView();
	const order = rv && rv.order ? (rv.dir < 0 ? rv.order.ccw : rv.order.cw) : null;
	return order && order.length === S.info.seats.length ? order : seatsFrom(first);
}


function cardPanels() {
	const v = rulesetView();
	if (!v || !S.info.cards || !v.table) return [];
	const ctx = cardContext(v);
	// The board of terms stands beside the trick (under it on a narrow screen).
	if (v.grid) ctx.top = termsBoard(v, ctx);
	const table = drawCardTable(ctx);
	S.ctPrev = table.state;
	return [table.node];
}

function drawCardTable(ctx) {
	const hold = trickHeld();
	if (hold && hold.ms !== null && hold.timer === null) {
		hold.timer = paceClock.after(hold.ms, () => {
			if (S.hold === hold) endHold();
		});
	}
	return ctx.view.solitaire ? solitaireTable(ctx) : cardTable(ctx);
}

function cardContext(v) {
	const b = actingSeat() ? activeBuilder() : null;
	const actions = new Set(b ? b.nextActions() : []);
	return {
		info: S.info,
		view: v,
		seats: S.info.seats,
		// The room is the key the order of a hand is remembered under.
		room: code,
		me: S.me.seat || 0,
		impulseSeat: v.impulse_seat,
		dealer: v.dealer,
		bonus: v.bonus,
		team: v.team,
		actions,
		playable: (tid) => actions.has(`card-${tid}`),
		onCard: (tid) => chooseAction(`card-${tid}`),
		onAction: (id) => chooseAction(id),
		// For a game of patience, which chooses in two clicks and works out the second itself.
		options: () => (actingSeat() ? activeBuilder().nextActions() : []),
		cancelMove: () => {
			if (!actingSeat()) return;
			activeBuilder().reset();
			render();
		},
		picked: () => (actingSeat() ? activeBuilder().gestures.map((st) => st.value) : []),
		tutorialGestures: () => (S.tut && isLive() ? tutorialExpected() : null),
		// The live position, not one looked back at: a game won is shown only as it happens.
		live: isLive() && !inAnalysis(),
		redraw: () => render(),
		playsList: () => (actingSeat() ? activeBuilder().moves.map((m) => m.notation) : []),
		prev: S.ctPrev,
		held: trickHeld() ? S.hold.zones : null,
		seatIconByLabel: seatPictureByLabel,
	};
}

function termsBoard(v, ctx) {
	return h("div", { class: "ct-grid-wrap", id: "terms-board" }, h("div", { class: "ct-round small muted" }, tr("game.round_of", { round: v.round, rounds: v.rounds })), choiceGrid(v.grid, ctx));
}

function cardsPanel() {
	const draw = page().choicePanel;
	return draw ? gameDrawn(draw(viewContext())) : null;
}


// Battles and awakenings are the game's to draw (its page script's battles,
// ADR 0124: a battle panel and theatre, and an awakening's show); a game without
// them has none of these.
let battleParts = null;
function battleView() {
	if (!battleParts) battleParts = (page().battles && page().battles(viewContext())) || {};
	return battleParts;
}
const battlePanel = () => (battleView().panel ? battleView().panel() : null);
const syncBattleTheatre = () => battleView().sync && battleView().sync();
const replayBattleAt = (seq) => (battleView().replayAt ? battleView().replayAt(seq) : Promise.resolve());
const emergedUnit = (line) => (battleView().emergedUnit ? battleView().emergedUnit(line) : null);
const emergesBadge = (unit, e) => battleView().emergesBadge(unit, e);

function viewContext() {
	return { S, abilitiesBlock, actingSeat, actionCost, activeBuilder, areaName, bookRequirements, chooseAction, closeUnitInfo, code, colorOf, currentCells, displayName, drawBoard, enterBlock, expandToggle, inAnalysis, isLive, isMyImpulse, isRuleset, latestLog, neutralTip, onToken, pendingSelections, pieceLook, rulesetView, seatGlyph, seatInk, seatLabel, seatName, spellMark, statIcon, tokenOk, unitCardFor, unitText, unitTip };
}

/**
 * Whether the pieces have cards wherever they are: two or more kinds have a rules text, so a card
 * tells them apart. With one kind it is on the hand's tiles only.
 */
function piecesHaveCards() {
	return (S.info.pieces || []).filter((p) => p.rules).length > 1;
}

/** Whether a piece's card opens at a place, board, hand or supply: the look's display.piece_cards, unset everywhere. */
function cardsAt(place) {
	const at = S.info.display && S.info.display.piece_cards;
	return !at || at.includes(place);
}

const pieceDef = (type) => (S.info.pieces || []).find((p) => p.type === type);

/** The card of a piece's rules: its picture, a heading, what else there is to say, and the rules. */
function pieceCard(def, color, heading, more = []) {
	return h("div", { class: "piece-tip" }, pieceIcon(def.shape, color, 56, S.info), h("div", {}, heading, h("p", {}, def.rules), more));
}

/** The card of a row of the supply, or null: what name says, and the rules. */
function supplyPieceCard(row, name) {
	const def = piecesHaveCards() && cardsAt("supply") && pieceDef(row.piece);
	return def && def.rules ? () => pieceCard(def, row.color, h("strong", {}, name)) : null;
}

/** The piece on top of a square, when it has a card on the board. */
function cardOnSquare(pos) {
	if (!piecesHaveCards() || !cardsAt("board") || S.info.board.style === "areas") return null;
	const stack = currentCells()[pos] || [];
	const top = stack[stack.length - 1];
	const def = top && pieceDef(top.piece);
	return def && def.rules ? { stack, top, def } : null;
}

function squareCard(pos) {
	const at = cardOnSquare(pos);
	if (!at) return null;
	const { stack, top, def } = at;
	const alike = stack.every((pc) => pc.piece === top.piece && pc.color === top.color);
	const heading = [h("strong", {}, def.label)];
	if (stack.length > 1) heading.push(h("span", { class: "muted" }, alike ? ` × ${stack.length}` : ` · ${describeStack(S.info, stack)}`));
	const tint = tintWords(pos);
	return pieceCard(def, top.color, heading, tint ? [h("p", { class: "muted" }, tint)] : []);
}

/** "label: text" of the tint on a square, as the inspector and the cards say it. */
function tintWords(pos) {
	const tints = (rulesetView() || {}).tints || declaredTints();
	const tint = tints && tints[pos];
	const legend = tint && S.info.display && S.info.display.tints ? S.info.display.tints[tint] : null;
	if (!legend || tint.startsWith("zone") || S.info.board.style === "areas") return null;
	return legend.text ? `${legend.label}: ${legend.text}` : legend.label;
}

function handPanel(seat) {
	const pools = S.info.pools || [];
	if (!pools.length) return null;
	// Games with their own unit panels have no hands.
	if (S.info.display && S.info.display.no_hands) return null;
	const color = colorOf(seat);
	const reserves = (currentState().reserves || {})[color] || {};
	// Units are only in hand while they are being deployed.
	if (isRuleset() && pools.every((p) => !(reserves[p.id] > 0))) return null;
	const mine = actingSeat() === seat;
	const b = activeBuilder();
	const nextPieces = mine ? b.nextPieces() : new Set();
	const chosen = b.gestures.find((s) => s.kind === "piece");
	const wrap = h("div", { class: "hand", id: `hand-${classWord(color)}` });
	const opening = mine && openingActive() && S.info.opening.owner === "opponent";

	for (const pool of pools) {
		const count = reserves[pool.id] ?? 0;
		const types = pool.pieces.map((t) => S.info.pieces.find((p) => p.type === t)).filter(Boolean);
		// Pieces with a rules text get a big icon and a count badge; the name
		// and the rules are on the hover card.
		const tiles = types.length > 0 && types.every((t) => t.rules);
		const group = h("span", { class: "pool" + (count === 0 ? " empty" : "") + (tiles ? " tiles" : ""), "data-pool": pool.id, title: tiles ? null : `${pool.label}: ${count} in hand` });
		if (!tiles) {
			group.append(h("span", { class: "pool-count" }, String(count)));
			if (types.length === 1) group.append(h("span", { class: "pool-name" }, types[0].label.toLowerCase()));
		}

		for (const pc of types) {
			// A piece of a color of its own (a stone that is nobody's) is drawn in it.
			const drawColor = pc.color || (opening ? placementColor() : color);
			const choosable = nextPieces.has(pc.type);
			const isChosen = !!chosen && chosen.value === pc.type && mine;
			const classes = ["hand-piece"];
			if (choosable) classes.push("choosable");
			if (isChosen) classes.push("chosen");
			let kids;
			if (tiles) {
				classes.push("tile");
				kids = [pieceIcon(pc.shape, drawColor, 44), h("span", { class: "tile-count" }, String(count))];
			} else {
				kids = [pieceIcon(pc.shape, drawColor, 22)];
				if (types.length > 1) kids.push(h("span", {}, pc.label));
			}
			const tip = tiles ? null : choosable ? tr("move.place_piece", { piece: pc.label }) : pc.label;
			let node;
			if (mine) {
				node = h("button", { class: classes.join(" "), "data-piece": pc.type, "aria-label": tr("move.left", { piece: pc.label, n: count }), disabled: !choosable && !isChosen, title: tip, onclick: () => choosePiece(pc.type) }, kids);
			} else {
				node = h("span", { class: classes.join(" "), "data-piece": pc.type, "aria-label": tr("move.left", { piece: pc.label, n: count }), title: tip, tabindex: tiles ? "0" : null }, kids);
			}
			if (tiles && cardsAt("hand")) {
				// A disabled button hears no pointer and no tap: what it is in does.
				if (piecesHaveCards() && node.disabled) node = h("span", { class: "card-holder" }, node);
				hoverCard(node, () => pieceCard(pc, drawColor, h("strong", {}, tr("move.left", { piece: pc.label, n: count }))), { onPress: piecesHaveCards() });
			}
			group.append(node);
		}
		wrap.append(group);
	}
	return wrap;
}

function moveBar() {
	const bar = h("div", { class: "move-bar", id: "move-bar" });
	const acting = actingSeat();

	if (inAnalysis()) {
		const a = S.analysis;
		if (a.moves.length) {
			bar.append(h("span", { class: "pending", id: "variation" }, tr("move.line", { moves: a.moves.join(" ") })));
		} else {
			bar.append(h("span", { class: "hint" }, tr("move.explore")));
		}
	}

	if (!acting && !inAnalysis()) {
		bar.append(
			h(
				"span",
				{ class: "hint" },
				tutorialLookingBack()
					? tr("move.looking_back")
					: isLive()
					? S.me.seat
						? ""
						: S.game.status === "waiting"
						? ""
						: S.notYours
						? tr("move.watching_other", { name: S.notYours })
						: tr("move.watching")
					: tr("move.browsing")
			)
		);
		const back = backButton();
		if (back) bar.append(h("span", { class: "move-actions" }, back));
		return bar;
	}
	const b = activeBuilder();

	if (acting && S.passAsked) {
		const confirm = () => {
			S.passConfirmed = true;
			chooseAction("pass");
		};
		bar.append(
			h(
				"span",
				{ class: "move-actions" },
				h("button", { class: "primary", id: "pass-confirm", onclick: confirm }, tr("move.pass")),
				h("button", { id: "back", class: "ghost", onclick: goBack, title: tr("move.undo_choice") }, tr("move.back"))
			)
		);
		return bar;
	}

	if (acting && S.moveQueue) {
		bar.append(moveQueueDisplay(), h("span", { class: "move-actions" }, h("button", { id: "back", class: "ghost", onclick: goBack, title: tr("move.put_back") }, tr("move.back"))));
		return bar;
	}

	if (acting && b.manualGestures().length) {
		bar.append(pendingMove(b));
	}

	const actionIds = acting && (isRuleset() || b.manualGestures().length === 0) ? b.nextActions() : [];
	if (actionIds.length) {
		const group = h("span", { class: "action-buttons" });
		const rv = rulesetView();
		for (const id of actionIds) {
			// The cards and the boxes of the board are chosen where they are drawn.
			if (rv && rv.panel_actions && rv.panel_actions.some((p) => id.startsWith(p))) continue;
			const def = actionDef(id);
			let label = def ? def.label : (rv && rv.labels && rv.labels[id]) || id;
			if (id === "done" && rv && rv.reaction && rv.reaction.seat === acting) {
				label = tr("move.pass_reaction", { ability: rv.reaction.ability });
			}
			// The game's page script may say more on a button (what it is worth just now).
			if (page().actionLabel) label = page().actionLabel(id, label, rv, acting);
			// An action the page script says brings a unit on ({kind, type}) has a button
			// of its own.
			const unit = page().unitAction ? page().unitAction(id) : null;
			if (unit) {
				const button = unitButton(unit.kind, unit.type, acting, id);
				if (button) {
					group.append(button);
					continue;
				}
			}
			group.append(actionButton(id, def, label, rv));
		}
		const backInGroup = backButton();
		if (backInGroup) group.append(backInGroup);
		bar.append(group);
		// Under the question of a reaction: a way to stop being asked.
		if (rv && rv.reaction && rv.reaction.seat === acting && acting === S.me.seat && S.reactions) {
			const stops = askShortcuts(rv.reaction);
			if (stops) bar.append(stops);
		}
	}

	// Games without hands offer unit types as buttons.
	if (acting && S.info.display && S.info.display.no_hands) {
		const kinds = [...b.nextPieces()];
		if (kinds.length) {
			const group = h("span", { class: "piece-buttons", id: "piece-buttons" });
			const color = colorOf(acting);
			for (const type of kinds) {
				const look = pieceLook(type);
				group.append(
					h(
						"button",
						{
							class: "piece-choice" + (look.onGate ? " on-gate" : ""),
							"data-piece": type,
							"aria-label": pieceWord() ? `${pieceWord()}: ${look.label}` : null,
							title: look.onGate
								? page().heldNote
									? page().heldNote(look.label, b.gestures.some((st) => st.kind === "action" && st.value === "capture"))
									: tr("move.gives_up_place", { piece: look.label })
								: look.label,
							onclick: () => choosePiece(type),
						},
						pieceIcon(look.shape, look.color || color, 22),
						h("span", {}, pieceWord() || look.label)
					)
				);
			}
			bar.append(group);
		}
	}

	const counts = acting ? b.nextCounts() : [];
	if (counts.length) {
		const picker = h("span", { class: "count-picker", id: "count-picker" }, h("span", { class: "small muted" }, countLabel(b)));
		for (const n of counts) picker.append(h("button", { "data-count": n, onclick: () => chooseCount(n) }, String(n)));
		bar.append(picker);
	}

	const carried = acting ? b.pickedCount() : 0;
	if (carried) {
		const dropped = [...b.dropCounts().values()].reduce((a, c) => a + c, 0);
		bar.append(carryDisplay(b, carried, dropped));
	}

	const actions = h("span", { class: "move-actions" });
	if (inAnalysis()) {
		actions.append(
			h("button", { id: "analysis-back", class: "ghost", disabled: !S.analysis.moves.length, onclick: analysisBack }, tr("move.take_back")),
			h("button", { id: "analysis-import", class: "ghost", onclick: showImport, title: tr("move.import_title") }, tr("move.import"))
		);
	}
	if (acting && b.manualGestures().length) {
		actions.append(h("button", { id: "back", class: "ghost", onclick: goBack, title: tr("move.undo_last") }, tr("move.back")));
		// A move that is a word and a cell (Blooms), a piece and a place (Havannah), or anything on a map: Back is enough.
		if (!pieceWord() && S.info.board.style !== "areas" && !placeOnlyImpulse()) actions.append(h("button", { id: "reset-move", class: "ghost", onclick: resetMove, title: tr("move.clear") }, tr("move.reset")));
	}
	// Taking back a step already sent is in the list of actions when there is one. With a
	// selection on the go, Back clears that first.
	if (!actionIds.length && !inAnalysis() && !(acting && b.manualGestures().length)) {
		const back = backButton();
		if (back) actions.append(back);
	}
	// With only one thing to do (a forced pass) the move is complete before any
	// click, and this button is the only way to play it.
	if (acting && !inAnalysis() && b.complete() && (needsConfirm() || b.options().length || !b.manualGestures().length)) {
		actions.append(
			h(
				"button",
				{ id: "submit-move", class: "primary", onclick: submitMove, disabled: S.busy, title: tr("move.play_this") },
				tr("move.submit")
			)
		);
	}
	if (actions.childNodes.length) bar.append(actions);
	return bar;
}

/** The only way back from a move not played or a step already sent. It asks no confirmation: what it takes back has not counted yet. */
function backButton() {
	if (inAnalysis() || !isLive() || !S.me.seat || !S.me.name || S.busy) return null;
	if (!S.pending && !canUndo()) return null;
	// A selection that another one undoes (the page script's noBack) is taken back
	// that way.
	const last = S.pending ? { notation: pendingSelections().at(-1), seat: S.me.seat } : S.moves[S.moves.length - 1];
	if (last && last.seat === S.me.seat && page().noBack && page().noBack(last.notation || "")) return null;
	if (S.pending) return h("button", { id: "back", class: "ghost", onclick: goBack, title: tr("move.take_back_part") }, tr("move.back"));
	return h("button", { id: "back", class: "ghost", onclick: goBack, title: tr("move.take_back_step") }, tr("move.back"));
}

function unitCardFor(seat, type) {
	const rv = rulesetView();
	const sv = rv && rv.seats ? rv.seats[String(seat)] : null;
	return sv ? (sv.units || []).find((u) => u.id === type) || null : null;
}


/** Null when it is free or unknown. */
function actionCost(id) {
	const rv = rulesetView();
	const c = rv && rv.costs ? rv.costs[id] : null;
	return typeof c === "number" && c > 0 ? c : null;
}

// Drawn by the game's page script (actionList, ADR 0124); a game without one has none of these.
let actionListParts = null;
function actionListView() {
	if (!actionListParts) actionListParts = (page().actionList && page().actionList(viewContext())) || {};
	return actionListParts;
}
const actionButton = (...args) => (actionListView().actionButton ? actionListView().actionButton(...args) : plainActionButton(...args));

function plainActionButton(id, def, label) {
	const button = h("button", { id: `action-${id}`, "data-action": id, onclick: () => chooseAction(id) }, h("span", {}, label));
	if (def && def.hint) {
		hoverCard(button, () =>
			h("div", { class: "unit-tip action-tip" }, h("div", { class: "unit-tip-head" }, h("div", { class: "unit-tip-title" }, h("strong", {}, label || def.label))), h("p", { class: "unit-text small" }, def.hint))
		);
	}
	return button;
}
const unitButton = (...args) => (actionListView().unitButton ? actionListView().unitButton(...args) : null);

// In drop order (bottom of the carried group first), dimming those already dropped.
function carryDisplay(b, carried, dropped) {
	const origin = b.gestures[0] && b.gestures[0].kind === "pos" ? b.gestures[0].value : null;
	const wrap = h("span", { class: "carry", id: "carry", title: tr("move.carrying", { n: carried, left: carried - dropped }) });
	const stack = (origin && currentCells()[origin]) || [];
	const group = stack.slice(Math.max(0, stack.length - carried));
	group.forEach((pc, i) => {
		const def = S.info.pieces.find((p) => p.type === pc.piece);
		const icon = pieceIcon(def ? def.shape : "disc", pc.color, 22);
		const holder = h("span", { class: "carry-piece" + (i < dropped ? " dropped" : "") }, icon);
		wrap.append(holder);
	});
	wrap.append(h("span", { class: "small muted" }, tr("move.carry_left", { n: carried - dropped })));
	return wrap;
}

/**
 * The move so far. A game with a word for its piece buttons says it again here,
 * with the picture of the piece chosen: "Place" and a yellow stone.
 */
function pendingMove(b) {
	const word = pieceWord();
	const [first, ...rest] = b.gestures;
	if (!word || !first || first.kind !== "piece") return h("span", { class: "pending", id: "pending-move" }, describeSteps(b.gestures));
	const look = pieceLook(first.value);
	const so_far = describeSteps(rest);
	return h(
		"span",
		{ class: "pending worded", id: "pending-move", "aria-label": `${word}: ${look.label}${so_far ? ` ${so_far}` : ""}` },
		word,
		pieceIcon(look.shape, look.color || colorOf(actingSeat()), 22),
		so_far
	);
}

function describeSteps(steps) {
	const parts = [];
	let dropRun = [];
	const flush = () => {
		if (dropRun.length) {
			parts.push("→ " + dropRun.join(", "));
			dropRun = [];
		}
	};
	let seenCount = false;
	for (const st of steps) {
		if (st.kind === "piece") {
			parts.push(pieceLook(st.value).label);
		} else if (st.kind === "action") {
			const def = actionDef(st.value);
			parts.push(def ? def.label : st.value);
		} else if (st.kind === "count") {
			if (isRuleset()) {
				parts.push(st.value);
				continue;
			}
			seenCount = true;
			parts.push(`×${st.value}`);
		} else if (seenCount) {
			dropRun.push(st.value);
		} else {
			// A position of the supply is off the board: it is named by its piece.
			parts.push(supplyName(S.info, st.value) || st.value);
		}
	}
	flush();
	// A placement reads "Flat stone → c3".
	if (steps.length === 2 && steps[0].kind === "piece" && steps[1].kind === "pos") return `${parts[0]} → ${parts[1]}`;
	return parts.join(" ");
}

function identityGate() {
	// Seats that have a name we could reconnect as, and any open seat.
	const seats = S.game.seats || [];
	const open = seats.find((s) => !s.name);
	const card = h("div", { class: "card", id: "identity-gate" });
	card.append(h("h2", {}, tr("game.join_title")));

	if (open && S.game.status === "waiting") {
		const input = h("input", { type: "text", id: "gate-name", placeholder: tr("game.your_name"), value: lastName(), maxlength: 32, autocomplete: "nickname" });
		// Somebody not invited to an invite-only game gives its seat code (ADR 0173).
		const seatCode = S.game.seat_code_needed ? seatCodeInput("gate-seat-code") : null;
		const join = async () => {
			const name = input.value.trim();
			if (!name) {
				input.focus();
				return;
			}
			if (seatCode && !seatCode.value.trim()) {
				seatCode.focus();
				return;
			}
			try {
				await api.join(code, name, "player", undefined, seatCode ? seatCode.value : undefined);
				rememberGame(code, S.game.game_def_id, name);
				await refreshGame();
				restartSocket();
				render();
			} catch (err) {
				toast(err.message, "error");
			}
		};
		for (const field of [input, seatCode].filter(Boolean)) {
			field.addEventListener("keydown", (ev) => {
				if (ev.key === "Enter") join();
			});
		}
		card.append(
			h(
				"div",
				{ class: "row" },
				input,
				seatCode,
				h("button", { class: "primary", id: "gate-join", onclick: join }, tr("game.play_as", { seat: seatLabel(open.seat) })),
				seatCode ? null : clientLink(code, "join")
			),
			h("p", { class: "small muted" }, tr("game.or_watch"))
		);
	}

	const named = seats.filter((s) => s.name && !s.bot);
	if (named.length) {
		card.append(h("p", { class: "small muted" }, tr("game.continue_as")));
		const row = h("div", { class: "row" });
		for (const s of named) {
			row.append(
				h(
					"button",
					{
						"data-seat": s.seat,
						onclick: async () => {
							rememberGame(code, S.game.game_def_id, s.name);
							resolveIdentity();
							await loadPosition();
							restartSocket();
							render();
						},
					},
					tr("game.name_seat", { name: s.name, seat: seatLabel(s.seat) })
				)
			);
		}
		card.append(row);
	}
	card.append(
		h(
			"div",
			{ class: "row", style: "margin-top:0.6rem" },
			h(
				"button",
				{
					class: "ghost",
					id: "gate-watch",
					onclick: () => {
						S.spectating = true;
						store.set("bingle.watch." + code, true);
						render();
					},
				},
				tr("game.just_watch")
			),
			clientLink(code, "watch")
		)
	);
	return card;
}

function restartSocket() {
	const old = ws;
	ws = null; // makes the old socket's handlers inert
	if (old) {
		try {
			old.close();
		} catch (_) {
			/* already closed */
		}
	}
	wsRetry = 0;
	connect();
}

function addBotControl() {
	if (S.game.status !== "waiting" || !S.me.seat || !S.me.name) return null;
	if (!(S.game.seats || []).some((x) => !x.name)) return null;
	if (S.info.seats.length < 2) return null;
	if (!S.bots) {
		api.bots()
			.then((list) => {
				S.bots = list;
				render();
			})
			.catch(() => {
				S.bots = [];
			});
		return null;
	}
	if (!S.bots.length) return null;
	const select = h("select", { id: "add-bot-select", "aria-label": tr("game.bot_to_add") });
	for (const b of S.bots) select.append(h("option", { value: b.id, title: b.description || null }, b.label));
	const row = h(
		"div",
		{ class: "row add-bot", style: "margin-top:0.6rem" },
		select,
		h(
			"button",
			{
				id: "add-bot",
				onclick: async () => {
					try {
						await api.addBot(code, S.me.name, select.value);
						await refreshGame();
						render();
					} catch (err) {
						toast(err.message, "error");
					}
				},
			},
			tr("game.add_bot")
		)
	);
	return row;
}

function movesPane() {
	return h("div", { class: "history-pane", id: "moves-pane" }, moveList());
}

function historyControls() {
	const total = S.moves.length;
	const cur = isLive() ? total : S.viewSeq;
	return h(
		"div",
		{ class: "history-steps" },
		h(
			"div",
			{ class: "history-controls" },
			h("button", { class: "icon", id: "hist-first", title: tr("hist.first"), disabled: cur === 0, onclick: () => viewMove(0) }, "⏮"),
			h("button", { class: "icon", id: "hist-prev", title: tr("hist.prev"), disabled: cur === 0, onclick: () => stepHistory(-1) }, "◀"),
			h("button", { class: "icon", id: "hist-next", title: tr("hist.next"), disabled: cur >= total, onclick: () => stepHistory(1) }, "▶"),
			h("button", { class: "icon", id: "hist-last", title: tr("hist.last"), disabled: cur >= total, onclick: () => viewMove(null) }, "⏭")
		),
		h(
			"button",
			{ class: "ghost", id: "hist-play", style: "margin-top:0.4rem", disabled: total === 0, onclick: toggleAutoplay, title: tr("hist.play_title") },
			S.autoplay ? tr("hist.pause") : tr("hist.replay")
		)
	);
}

/** Waits for the page to be laid out. */
function showLogEnd() {
	const go = () => {
		// A step back through the history in the meantime keeps its own place in the list.
		if (!isLive()) return;
		for (const el of [document.getElementById("events"), document.getElementById("move-list"), document.getElementById("m-page-log")]) {
			if (el) el.scrollTop = el.scrollHeight;
		}
	};
	requestAnimationFrame(go);
	// A phone that was turned may still be settling on its new shape.
	setTimeout(go, 250);
}

/** A game that narrates its turns can show them in words or as notation; the choice is remembered. */
function historyCard() {
	const log = narrates() ? eventsPane() : null;
	const card = h("div", { class: "card side-moves", id: "history-card" });
	const head = h("div", { class: "history-head" }, h("h3", {}, tr("game.history")));
	card.append(head);
	if (!log) {
		card.append(movesPane(), historyControls());
		return card;
	}
	const format = S.historyFormat || (store.get("bingle.historyFormat", "") || (store.get("bingle.historyTab", "") === "moves" ? "notation" : "friendly"));
	const toggle = h("div", { class: "history-format", role: "group", "aria-label": tr("hist.format") });
	for (const [id, label, title] of [
		["friendly", tr("hist.friendly"), tr("hist.friendly_title")],
		["notation", tr("hist.notation"), tr("hist.notation_title")],
	]) {
		toggle.append(
			h(
				"button",
				{
					type: "button",
					id: `history-${id}`,
					class: format === id ? "on" : null,
					title,
					"aria-pressed": format === id ? "true" : "false",
					onclick: () => {
						S.historyFormat = id;
						store.set("bingle.historyFormat", id);
						render();
						if (isLive()) showLogEnd();
					},
				},
				label
			)
		);
	}
	head.append(toggle);
	card.append(format === "notation" ? movesPane() : log.node, historyControls());
	return card;
}

let optionsWin = null;

/** Built once: both live outside the area that is redrawn on every move. */
function initOptions() {
	const host = document.getElementById("topbar-actions");
	if (!host || optionsWin) return;
	const rules = h(
		"button",
		{ id: "show-rules", class: "topbar-icon", onclick: () => S.info && openRules(S.info), title: tr("options.rules_title"), "aria-label": tr("setup.rules") },
		rulesIcon()
	);
	const opts = h(
		"button",
		{ id: "open-options", class: "topbar-button", "aria-haspopup": "dialog", "aria-expanded": "false", title: tr("options.button_title") },
		h("span", { "aria-hidden": "true" }, "⚙ "),
		tr("options.button")
	);
	host.append(rules, opts);
	optionsWin = createOptionsWindow({
		title: tr("options.title"),
		onToggle: (open) => opts.setAttribute("aria-expanded", open ? "true" : "false"),
	});
	opts.addEventListener("click", () => optionsWin.toggle());
	for (const [id, heading] of [
		["reactions", tr("options.reactions")],
		["autoplay", tr("autoplay.title")],
		["notify", tr("options.notify")],
		["layers", tr("options.layers")],
		["display", tr("options.display")],
		["tools", tr("options.tools")],
		["share", tr("options.share")],
		["table", tr("options.table")],
		["game", tr("options.game")],
	]) {
		optionsWin.section(id, heading);
	}
}

/**
 * The page script's mapLayers(info) gives [{id, label, on}], on being the default.
 * The player's last choice, in any game, overrides it.
 */
function pageLayers() {
	const layers = (S.info && page().mapLayers && page().mapLayers(S.info)) || [];
	return layers.map((l) => ({ ...l, shown: store.get(`bingle.layer.${l.id}`, null) ?? !!l.on }));
}

function mapLayersShown() {
	const out = { names: S.settings.names, units: S.settings.units };
	for (const l of pageLayers()) out[l.id] = l.shown;
	return out;
}

// How this game's hex board is drawn is remembered per game, not across games:
// each has a default of its own, which a choice made in another must not override.
const hexStyleKey = () => `bingle.hexStyle.${S.info.family || S.info.id}`;
function hexStyle() {
	return store.get(hexStyleKey(), defaultHexStyle(S.info));
}

function settingToggle(key, id, label, storeKey, redraw = true) {
	const box = h("input", { type: "checkbox", id, checked: S.settings[key] });
	box.addEventListener("change", () => {
		S.settings[key] = box.checked;
		store.set(storeKey, box.checked);
		if (redraw) render();
	});
	return h("label", { class: "check" }, box, h("span", {}, label));
}

function layerToggle(layer) {
	const box = h("input", { type: "checkbox", id: `opt-layer-${layer.id}`, checked: layer.shown });
	box.addEventListener("change", () => {
		store.set(`bingle.layer.${layer.id}`, box.checked);
		render();
	});
	return h("label", { class: "check" }, box, h("span", {}, layer.label));
}

/** Cheap: a section is rebuilt only when its signature changes. */
function refreshOptions() {
	if (!optionsWin || !S.info || !S.game) return;
	const w = optionsWin;
	const areas = S.info.board.style === "areas";
	const lobby = inLobby();

	// The reaction question's "stop being asked" lives here.
	updateReactionDock();
	updateAutoPlay();
	updateNotify();

	w.hide("layers", !areas);
	if (areas) {
		const extra = pageLayers();
		w.update("layers", ["v5", JSON.stringify(extra)], (el) => {
			el.append(
				settingToggle("names", "opt-layer-names", tr("options.area_names"), "bingle.layer.names"),
				...extra.map(layerToggle),
				settingToggle("units", "opt-layer-units", tr("options.units"), "bingle.layer.units")
			);
		});
	}

	w.update("display", [isRuleset(), S.settings.confirm, boardTheme(), S.settings.tileScale, areas, layoutChoice(), hexStyle(), S.settings.movePace], (el) => {
		if (areas) {
			// The phone layout is picked by screen by default; a player may force either.
			const layoutSel = h("select", { id: "opt-layout", "aria-label": tr("options.page_layout") });
			for (const [value, label] of LAYOUTS) layoutSel.append(h("option", { value, selected: layoutChoice() === value }, label));
			layoutSel.addEventListener("change", () => {
				setLayoutChoice(layoutSel.value);
				render();
			});
			el.append(h("label", { class: "field" }, h("span", { class: "small" }, tr("options.page_layout")), layoutSel));
		}
		el.append(settingToggle("confirm", "opt-confirm", tr("options.confirm"), "bingle.confirm"));
		if (!areas) {
			el.append(settingToggle("coords", "opt-coords", tr("options.coords"), "bingle.coords"));
		}
		el.append(
			settingToggle("hints", "opt-hints", tr("options.hints"), "bingle.hints"),
			settingToggle("lastMove", "opt-lastmove", tr("options.last_move"), "bingle.lastMove"),
			settingToggle("animate", "opt-animate", tr("options.animate"), "bingle.animate"),
			...(page().battles ? [settingToggle("battleAnim", "opt-battle-anim", page().battleOption || tr("options.battles"), "bingle.battleAnim")] : [])
		);
		// How fast moves that arrive together are shown (game-pace.js); a change counts from the next move.
		const paceSel = h("select", { id: "opt-move-pace", "aria-label": tr("options.move_pace") });
		for (const value of ["off", "fast", "normal", "slow"]) paceSel.append(h("option", { value, selected: S.settings.movePace === value }, tr(`options.pace_${value}`)));
		paceSel.addEventListener("change", () => {
			S.settings.movePace = paceSel.value;
			store.set("bingle.movePace", paceSel.value);
			if (paceGaps()) return;
			catchUp();
			endHold();
		});
		el.append(h("label", { class: "field" }, h("span", { class: "small" }, tr("options.move_pace")), paceSel));
		if (hasHexStyles(S.info)) {
			const styleSel = h("select", { id: "opt-hex-style", "aria-label": tr("options.board_style") });
			for (const [value, label] of [["cells", tr("options.hexagons")], ["grid", tr("options.hex_grid")]]) {
				styleSel.append(h("option", { value, selected: hexStyle() === value }, label));
			}
			styleSel.addEventListener("change", () => {
				store.set(hexStyleKey(), styleSel.value);
				render();
			});
			el.append(h("label", { class: "field" }, h("span", { class: "small" }, tr("options.board_style")), styleSel));
		}
		// No board theme changes a map of areas.
		if (!isAreaMap()) {
			const themeSel = h("select", { id: "opt-board", "aria-label": tr("options.board_theme") });
			const chosen = boardTheme();
			for (const [value, label] of [["wood", tr("options.theme_wood")], ["slate", tr("options.theme_slate")], ["green", tr("options.theme_green")], ["paper", tr("options.theme_paper")]]) {
				themeSel.append(h("option", { value, selected: chosen === value }, label));
			}
			// Illustrated themes.
			const fancy = themesFor(S.info);
			if (fancy.length) {
				const group = h("optgroup", { label: tr("options.illustrated") });
				for (const t of fancy) group.append(h("option", { value: t.id, selected: chosen === t.id }, t.label));
				themeSel.append(group);
			}
			themeSel.addEventListener("change", () => {
				S.settings.board = themeSel.value;
				store.set("bingle.board", themeSel.value);
				applyTheme();
				// The illustrated themes draw into the board: redraw it.
				render();
			});
			el.append(h("label", { class: "field" }, h("span", { class: "small" }, tr("options.board_theme")), themeSel));
		}
		if ((S.info.pieces || []).some((p) => p.rules)) {
			const sizeSel = h("select", { id: "opt-tile-scale", "aria-label": tr("options.tile_size") });
			for (const [value, label] of [[0.5, tr("options.size_small")], [0.75, tr("options.size_medium")], [1, tr("options.size_large")], [1.25, tr("options.size_larger")], [1.5, tr("options.size_largest")]]) {
				sizeSel.append(h("option", { value, selected: S.settings.tileScale === value }, label));
			}
			sizeSel.addEventListener("change", () => {
				S.settings.tileScale = Number(sizeSel.value);
				store.set("bingle.tileScale", S.settings.tileScale);
				applyTheme();
			});
			el.append(h("label", { class: "field" }, h("span", { class: "small" }, tr("options.tile_size")), sizeSel));
		}
		if ("Notification" in window) {
			const notify = h("input", { type: "checkbox", id: "opt-notify", checked: notifyOn() });
			notify.addEventListener("change", async () => {
				const on = await setNotify(notify.checked);
				if (notify.checked && !on) {
					notify.checked = false;
					toast(tr("options.notify_blocked"), "error");
				}
			});
			el.append(h("label", { class: "check" }, notify, h("span", {}, tr("options.notify_me"))));
		}
	});

	w.hide("tools", lobby);
	w.update("tools", [inAnalysis(), isLive(), S.game.status, canHint(), S.hintBusy, S.info.notation, areas], (el) => {
		const row = h("div", { class: "row" });
		// A map has one way up.
		if (!isAreaMap()) {
			row.append(
				h(
					"button",
					{
						id: "flip-board",
						onclick: () => {
							S.flipped = !S.flipped;
							S.flippedByUser = true;
							render();
						},
					},
					tr("options.flip")
				)
			);
		}
		row.append(
			h(
				"button",
				{
					id: "analyze",
					disabled: inAnalysis() || (isLive() && S.game.status !== "active"),
					onclick: analyzeHere,
					title: tr("options.analyze_title"),
				},
				tr("options.analyze")
			),
			...(canHint()
				? [h("button", { id: "hint", disabled: S.hintBusy, onclick: askHint, title: tr("options.hint_title") }, S.hintBusy ? tr("options.thinking") : tr("options.hint"))]
				: []),
			h("button", { id: "save-image", onclick: saveBoardImage, title: tr("options.image_title") }, tr("options.image")),
			...(S.info.notation === "ptn"
				? [h("button", { id: "copy-tps", onclick: copyTPS, title: tr("options.tps_title"), translate: "no" }, "TPS")]
				: []),
			h("a", { class: "button", id: "export-json", href: `/api/games/${encodeURIComponent(code)}/export`, target: "_blank", rel: "noopener" }, tr("options.export")),
			...(S.info.notation === "ptn"
				? [h("a", { class: "button", id: "export-ptn", href: `/api/games/${encodeURIComponent(code)}/export?format=ptn`, download: `${code}.ptn`, translate: "no" }, "PTN")]
				: [])
		);
		el.append(row);
	});

	w.update("share", S.game.invite_url || "", (el) => {
		const link = S.game.invite_url || location.origin + "/game/" + code;
		const linkInput = h("input", { type: "text", readonly: true, value: link, id: "share-link", "aria-label": tr("options.link") });
		el.append(
			h("p", { class: "small muted" }, tr("lobby.room", { code })),
			h(
				"div",
				{ class: "share-row" },
				linkInput,
				h(
					"button",
					{
						id: "copy-link",
						onclick: async () => {
							try {
								await navigator.clipboard.writeText(link);
								toast(tr("game.link_copied"));
							} catch (_) {
								linkInput.select();
								document.execCommand && document.execCommand("copy");
								toast(tr("game.link_selected"));
							}
						},
					},
					tr("options.copy")
				)
			)
		);
	});

	// A waiting table: fill an open seat with a bot; a spectator may take one.
	const open = (S.game.seats || []).some((x) => !x.name);
	const botRow = addBotControlReady();
	const wantsSeat = S.spectating && S.game.status === "waiting" && open;
	w.hide("table", !(botRow || wantsSeat));
	w.update("table", [S.game.status, S.me.seat, !!S.me.name, open, (S.bots || []).length, wantsSeat], (el) => {
		const row = addBotControl();
		if (row) el.append(row);
		if (wantsSeat) {
			el.append(
				h(
					"button",
					{
						id: "spectator-join",
						class: "primary",
						onclick: () => {
							S.spectating = false;
							store.set("bingle.watch." + code, false);
							render();
						},
					},
					tr("game.join_title")
				)
			);
		}
	});

	const twoParty = S.info.seats.length === 2;
	const seated = !!(S.me.seat && S.me.name);
	w.hide("game", !seated);
	w.update(
		"game",
		[seated, twoParty, isActive(), S.busy, S.confirmResign, S.game.draw_offer_seat, (S.game.seats || []).map((x) => !!x.bot)],
		(el) => {
			if (!seated) return;
			const row = h("div", { class: "row" });

			if (isActive()) {
				const opponentIsBot = (S.game.seats || []).some((x) => x.bot && x.seat !== S.me.seat);
				const offered = S.game.draw_offer_seat !== null && S.game.draw_offer_seat !== undefined;
				if (twoParty) {
					row.append(
						h(
							"button",
							{
								id: "offer-draw",
								disabled: S.busy || offered || opponentIsBot,
								title: opponentIsBot ? tr("options.bots_no_draw") : tr("options.offer_draw_title"),
								onclick: () => doDraw("offer"),
							},
							tr("options.offer_draw")
						)
					);
				}
				const leave = playingAlone() ? "give_up" : twoParty ? "resign" : "end_game";
				row.append(
					h(
						"button",
						{
							id: "resign",
							class: "danger",
							disabled: S.busy,
							title: twoParty || playingAlone() ? null : tr("options.end_title"),
							onclick: doResign,
						},
						tr(`options.${S.confirmResign ? "really_" : ""}${leave}`)
					)
				);
			}
			// The same seat, in the 3D client (ADR 0163).
			const inClient = S.game.status === "finished" ? null : clientLink(code, "join");
			if (inClient) row.append(inClient);
			if (row.childNodes.length) el.append(row);
			const age = lastMoveAgeText();
			if (S.moves.length) el.append(h("p", { class: "small muted", style: "margin-top:0.5rem" }, ...tParts("options.last_move_age", { age: h("span", { id: "last-move-age" }, age) })));
		}
	);
}

/** The bots are fetched on the way. */
function addBotControlReady() {
	if (S.game.status !== "waiting" || !S.me.seat || !S.me.name) return false;
	if (!(S.game.seats || []).some((x) => !x.name)) return false;
	if (S.info.seats.length < 2) return false;
	if (!S.bots) {
		api.bots()
			.then((list) => {
				S.bots = list;
				render();
			})
			.catch(() => {
				S.bots = [];
			});
		return false;
	}
	return S.bots.length > 0;
}

/** From the view's dice, {value, piece, used}. */
function dicePanel() {
	const v = rulesetView();
	if (!v || !Array.isArray(v.dice) || !v.dice.length) return null;
	const color = colorOf(v.impulse_seat || S.game.impulse_seat);
	const panel = h("div", { class: "dice-panel", id: "dice", role: "group", "aria-label": tr("game.dice") });
	for (const d of v.dice) {
		const look = d.piece ? pieceLook(d.piece) : null;
		const label = tr(d.used ? "game.die_used" : "game.die", { value: d.value, piece: look ? look.label : "" });
		panel.append(
			h(
				"span",
				{ class: "dice-face" + (d.used ? " used" : ""), "data-value": d.value, "data-used": d.used ? "1" : "0", role: "img", "aria-label": label, title: label },
				h("span", { class: "die", "aria-hidden": "true" }, String(d.value)),
				look ? pieceIcon(look.shape, look.color || color, 66) : null
			)
		);
	}
	return panel;
}

// exchangePanel shows the contest being resolved (or the last one): both
// sides' dice, what each needs to succeed, and — when it is your turn to
// reroll — the failed dice you may pay Momentum to roll again.
function exchangePanel() {
	const v = rulesetView();
	if (!v || !v.contest) return null;
	const c = v.contest;
	const mine = actingSeat();
	const rerolling = !c.resolved && v.stage === "reroll" && mine && v.impulse_seat === mine;
	const kind = { strike: "Strike", shoot: "Shot", shove: "Shove" }[c.kind] || c.kind;
	const [a, t] = c.sides;
	const card = h("div", { class: "exchange", id: "exchange", "data-kind": c.kind, "data-resolved": c.resolved ? "1" : "0" });
	card.append(h("h3", {}, `${kind}: ${a.unit} → ${t.unit}`, c.resolved ? h("span", { class: "muted small" }, " (resolved)") : null));

	const dice = (list, need, offset, side) =>
		(list || []).map((d, i) => {
			const k = offset + i + 1;
			const title = `needs ${need}+${d.ok ? "" : " — failed"}`;
			if (rerolling && side.seat === mine && !d.ok && !side.rerolled) {
				return h("button", { class: "die fail rerollable", "data-die": k, title: "Spend 1 Momentum to reroll this die", onclick: () => rerollDie(k) }, String(d.v));
			}
			return h("span", { class: "die " + (d.ok ? "ok" : "fail"), title }, String(d.v));
		});
	const unknown = (n) => (n === null || n === undefined || n < 0 ? [h("span", { class: "die unknown", title: "committed in secret" }, "?")] : []);

	for (const side of c.sides) {
		const row = h("div", { class: "side", "data-seat": side.seat });
		row.append(h("div", { class: "who" }, side.unit));
		const pool = h("div", { class: "pool" });
		if (c.rolled && (side.atk_dice || side.def_dice)) {
			if (side.atk_dice && side.atk_dice.length) {
				pool.append(
					h(
						"span",
						{ class: "pool-part", "data-pool": "attack" },
						h("span", { class: "pool-label" }, `attack ${side.atk_need}+`),
						...dice(side.atk_dice, side.atk_need, 0, side),
						h("strong", {}, `= ${side.atk_successes}`)
					)
				);
			}
			if (side.def_dice && side.def_dice.length) {
				pool.append(
					h(
						"span",
						{ class: "pool-part", "data-pool": "defense" },
						h("span", { class: "pool-label" }, `defense ${side.def_need}+`),
						...dice(side.def_dice, side.def_need, (side.atk_dice || []).length, side),
						h("strong", {}, `= ${side.def_successes}`)
					)
				);
			}
			if (side.rerolled) pool.append(h("span", { class: "small muted" }, "rerolled"));
		} else if (side.attack >= 0) {
			pool.append(h("span", {}, `${side.attack} on attack${side.defense >= 0 ? `, ${side.defense} on defense` : ""}`));
		} else if (side.committed) {
			pool.append(h("span", { class: "muted" }, "committed in secret"), ...unknown(-1));
		} else {
			pool.append(h("span", { class: "muted" }, "has not answered yet"));
		}
		row.append(pool);
		card.append(row);
	}
	return card;
}

function rerollDie(k) {
	chooseAction("reroll");
	if (activeBuilder().nextCounts().includes(k)) chooseCount(k);
}

/**
 * A position log counts the engine's plies, one per selection; the page counts moves
 * (impulses, ADR 0114). An entry past the known moves counts as the next one: the
 * pending move's.
 */
function logPly(enginePly) {
	let rows = 0;
	for (const m of S.moves) {
		rows += m.selections ? m.selections.length : 1;
		if (enginePly <= rows) return m.seq;
	}
	return S.moves.length + 1;
}

function latestLog(st) {
	const out = [];
	for (const e of (st && st.ext && st.ext.log) || []) {
		const ply = logPly(e.ply);
		const last = out[out.length - 1];
		if (last && last.ply === ply && last.seat === e.seat) last.lines = [...(last.lines || []), ...(e.lines || [])];
		else out.push({ ...e, ply });
	}
	return out;
}

function rulesetLog(whole = false) {
	if (!isRuleset()) return [];
	const st = currentState();
	const latest = latestLog(st);
	// A position keeps only its latest events: the whole story is fetched from
	// the server (what every move narrated), once per move made. Until the
	// fetch for the newest move arrives, the story so far gets the position's
	// own latest events added.
	if (!S.fullLog || S.fullLog.count !== S.moves.length) loadFullLog();
	// The steps of the turn being played are not told until the turn is over.
	const upTo = whole || isLive() ? S.moves.length - openSteps() : S.viewSeq;
	if (S.fullLog) {
		const seen = S.fullLog.entries.length ? S.fullLog.entries[S.fullLog.entries.length - 1].ply : 0;
		const all = S.fullLog.entries.concat(latest.filter((e) => e.ply > seen)).filter((e) => e.ply <= upTo);
		if (all.length) return all;
	}
	return latest.filter((e) => e.ply <= upTo);
}

async function loadFullLog() {
	const count = S.moves.length;
	if (S.fullLogLoading === count) return;
	S.fullLogLoading = count;
	let entries = [];
	try {
		entries = await api.history(code);
	} catch (_) {
		// The latest events are shown instead.
	}
	S.fullLogLoading = undefined;
	S.fullLog = { count, entries: entries || [] };
	if (S.moves.length === count) render();
}

const LOG_VERBS = [
	"takes control",
	"takes a Pain",
	"takes",
	"has no legal action",
	"is raised",
	"is the first player",
	"is killed",
	"chooses",
	"recruits",
	"summons",
	"awakens",
	"creates",
	"builds",
	"steps",
	"puts",
	"moves",
	"attacks",
	"captures",
	"abandons",
	"offers",
	"passes",
	"pays",
	"performs",
	"places",
	"receives",
	"reveals",
	"rolls",
	"gathers",
	"gains",
	"advances",
	"earns",
	"eliminates",
	"fulfils",
	"submerges",
	"retreats",
	"wins",
];
const LOG_VERB_RE = new RegExp("\\b(" + LOG_VERBS.join("|") + ")\\b");

function escapeRegExp(text) {
	return text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function logLine(text) {
	const banner = /^—\s*(.+?)\s*—$/.exec(text);
	if (banner) return h("li", { class: "log-banner" }, banner[1]);
	const marks = [];
	const names = S.info.seats.map((sd) => escapeRegExp(sd.label)).join("|");
	if (names) {
		const re = new RegExp(names, "g");
		for (let m = re.exec(text); m; m = re.exec(text)) {
			const sd = S.info.seats.find((x) => x.label === m[0]);
			marks.push({ start: m.index, end: m.index + m[0].length, node: () => [keyOf(sd.seat, sd.color, { cls: "swatch log-key" }), seatGradient(sd.seat) ? seatWord(sd.seat) : h("span", { class: `log-fac ${colorClass(sd.color)}` }, m[0])] });
		}
	}
	const label = /^([A-Z][A-Za-z'’ -]{1,30}):(?=\s)/.exec(text);
	const verb = label || LOG_VERB_RE.exec(text);
	if (verb) {
		const start = label ? 0 : verb.index;
		const end = start + verb[0].length;
		if (!marks.some((x) => x.start < end && x.end > start)) marks.push({ start, end, node: () => h("strong", { class: "log-verb" }, text.slice(start, end)) });
	}
	marks.sort((a, b) => a.start - b.start);
	const li = h("li", {});
	let at = 0;
	for (const m of marks) {
		if (m.start < at) continue;
		if (m.start > at) li.append(text.slice(at, m.start));
		li.append(...[m.node()].flat());
		at = m.end;
	}
	if (at < text.length) li.append(text.slice(at));
	return li;
}

function logActor(seat, ply, mark = null) {
	const sd = seatDef(seat);
	const who = seatNameAt(seat, ply);
	return h(
		"div",
		{ class: `log-actor ${colorClass(colorOf(seat))}`, "data-seat": seat, "data-auto-play": mark ? "1" : null },
		keyOf(seat),
		h("strong", {}, ...withSeatWords(sd ? sd.label : tr("game.seat_n", { n: seat }))),
		who ? h("span", { class: "muted small" }, seat === S.me.seat && who === seatName(seat) ? tr("hist.who_you", { who }) : ` · ${who}`) : null,
		mark
	);
}

/** Null if the History tab says nothing of the move. */
function moveStory(seq) {
	const entries = rulesetLog().filter((e) => e.ply === seq && e.lines && e.lines.length);
	if (!entries.length) return null;
	const box = h("div", { class: "events history-told", id: "history-told" });
	for (const e of entries) {
		if (e.seat) box.append(logActor(e.seat, e.ply));
		box.append(h("ul", { class: "log-turn" }, ...e.lines.map(logLine)));
	}
	return box;
}

/**
 * `mark` is the log's first entry of the viewer's last move, `markSeen` whether they
 * have moved before, `recent` the entries from the mark on. They start at the player's
 * last decision that another's followed, so a turn in progress keeps the others'
 * summary in view and adds the player's own decisions to it.
 */
function lastMoveMark(log) {
	const none = { mark: null, markSeen: false, recent: [] };
	if (!log.length || !S.me.seat) return none;
	let from = 0;
	let found = false;
	let seenOther = false;
	for (let i = log.length - 1; i >= 0; i--) {
		if (log[i].seat !== S.me.seat) seenOther = true;
		else if (seenOther) {
			from = i;
			found = true;
			break;
		}
	}
	if (!found) return none;
	// The whole of that turn, not just its last decision (a Done says nothing:
	// what the turn did is in the decisions before it).
	while (from > 0 && log[from - 1].seat === S.me.seat) from--;
	const recent = log.slice(from).filter((e) => e.lines && e.lines.length);
	return { mark: recent[0] || null, markSeen: true, recent };
}

function sinceRule(seq) {
	return h(
		"div",
		{ class: "log-since", id: "history-since" },
		h("button", { type: "button", class: "log-since-button", id: "history-rewind", title: tr("hist.since_title"), disabled: !seq, onclick: () => jumpToMove(seq) }, tr("hist.since"))
	);
}

function logStep(line, e) {
	const emerged = emergedUnit(line);
	if (emerged) return h("li", { class: "log-emerges-line" }, emergesBadge(emerged, e));
	const li = e.silent ? h("li", { class: "log-silent muted" }, line) : logLine(line);
	if (!e.ply) return li;
	li.classList.add("log-step");
	if (!isLive() && S.viewSeq === e.ply) li.classList.add("current");
	li.dataset.seq = e.ply;
	li.tabIndex = 0;
	const go = () => viewMove(e.ply >= S.moves.length ? null : e.ply);
	li.addEventListener("click", go);
	li.addEventListener("keydown", (ev) => {
		if (ev.key === "Enter" || ev.key === " ") {
			ev.preventDefault();
			go();
		}
	});
	return li;
}

/** Whether the game has told anything in words so far: many rules never do (#331). */
function narrates() {
	return rulesetLog(true).some((e) => e.lines && e.lines.length) || rulesetEvents().length > 0;
}

// A spectator sees the log without the mark. Null for a game that is not a ruleset.
// Once a game has narrated it keeps the tab: with nothing to tell (only silent
// decisions such as Done), the tab says so instead of leaving only Moves.
function eventsPane() {
	if (!isRuleset()) return null;
	const log = rulesetLog(true);
	let entries = [];
	let since = "";
	const { mark, markSeen, recent } = lastMoveMark(log);
	if (log.length) {
		entries = log.filter((e) => e.lines && e.lines.length);
		since = !S.me.seat ? "full history" : markSeen ? "since your last move" : "so far";
	} else {
		const events = isLive() && openSteps() ? [] : rulesetEvents();
		if (events.length) entries = [{ seat: 0, lines: events }];
	}
	// A move that told nothing (a Done, say) has its notation here while it is the one in
	// view, so that a step never looks as if it did nothing.
	const viewed = isLive() ? null : S.viewSeq;
	if (viewed && !entries.some((e) => e.ply === viewed)) {
		const mv = S.moves[viewed - 1];
		if (mv) {
			entries.push({ seat: mv.seat, ply: viewed, lines: [mv.notation || `${mv.from}-${mv.to}`], silent: true });
			entries.sort((x, y) => (x.ply || 0) - (y.ply || 0));
		}
	}
	const card = h("div", { class: "history-pane", id: "history-pane" });
	const box = h("div", { class: "events", id: "events" });
	if (!entries.length) {
		box.append(h("p", { class: "muted small empty-history", id: "history-empty" }, tr("hist.empty")));
	}
	// Only the viewer's own turn is told after the mark: nobody else has said
	// anything since.
	const quiet = markSeen && recent.every((e) => e.seat === S.me.seat);
	// Consecutive decisions of one seat read as one turn, except that the mark
	// always starts a new one. Decisions a tactical bot took for a person whose
	// Auto-Play Timeout ran out are marked.
	const groups = [];
	for (const e of entries) {
		const last = groups[groups.length - 1];
		if (last && last.seat === e.seat && e !== mark) last.entries.push(e);
		else groups.push({ seat: e.seat, entries: [e], mark: e === mark });
	}
	const botPlayed = (e) => {
		const mv = e.ply ? S.moves.find((m) => m.seq === e.ply) : null;
		return !!(mv && mv.auto_play);
	};
	const badge = (all) =>
		h("span", { class: "badge auto-play", title: tr("hist.auto_play_title") }, all ? tr("hist.auto_play") : tr("hist.partly_auto_play"));
	for (const g of groups) {
		if (g.mark) {
			box.append(sinceRule(mark && mark.ply));
			if (quiet) box.append(h("p", { class: "muted small empty-history", id: "history-quiet" }, tr("hist.quiet_others")));
		}
		const all = g.entries.every(botPlayed);
		const some = g.entries.some(botPlayed);
		const turnClass = "log-turn" + (some ? " has-auto-play" : "");
		let group = h("ul", { class: turnClass });
		if (g.seat) box.append(logActor(g.seat, g.entries[0].ply, some ? badge(all) : null));
		box.append(group);
		for (const e of g.entries) {
			const auto = botPlayed(e);
			e.lines.forEach((line, i) => {
				// A new round starts a new section of the log.
				const round = /^—\s*Round\s+(\d+)\s*—$/.exec(line);
				if (round) {
					box.append(h("div", { class: "log-round", role: "separator" }, h("span", {}, tr("game.round_n", { n: Number(round[1]) }))));
					group = h("ul", { class: turnClass });
					box.append(group);
					return;
				}
				const li = logStep(line, e);
				if (auto) {
					li.classList.add("auto-play");
					// The turn's header says it when the whole turn was the bot's.
					if (i === 0 && !all) li.append(" ", h("span", { class: "badge auto-play small" }, tr("hist.auto_play")));
				}
				group.append(li);
			});
		}
	}
	if (markSeen && !mark) {
		box.append(sinceRule(null), h("p", { class: "muted small empty-history", id: "history-quiet" }, tr("hist.quiet")));
	}
	card.append(box);
	// Open on what is new: the rule marking the viewer's last move at the top,
	// or the end of the log when there is no rule.
	queueMicrotask(() => {
		const el = document.getElementById("events");
		if (!el) return;
		if (!isLive()) {
			el.querySelector(".log-step.current")?.scrollIntoView({ block: "nearest" });
			return;
		}
		const rule = document.getElementById("history-since");
		el.scrollTop = rule ? Math.max(0, rule.getBoundingClientRect().top - el.getBoundingClientRect().top + el.scrollTop - 6) : el.scrollHeight;
	});
	return { node: card, since };
}

function moveList() {
	const n = S.info.seats.length;
	const list = h("ol", { class: "move-list" + (isRuleset() ? " flat" : ""), id: "move-list" });
	// The steps of the turn being played are not moves yet.
	const moves = S.moves.slice(0, S.moves.length - openSteps());
	if (!moves.length) {
		list.append(h("li", { class: "empty-row" }, h("span", { class: "empty" }, tr("hist.no_moves"))));
		return list;
	}
	const cur = isLive() ? S.moves.length : S.viewSeq;
	if (isRuleset()) {
		// A turn is several decisions, often by the same seat, so the list is
		// flat: one entry per decision, tinted by who made it.
		const { mark } = lastMoveMark(rulesetLog(true));
		for (const m of moves) {
			if (mark && mark.ply === m.seq) list.append(h("li", { class: "empty-row" }, sinceRule(m.seq)));
			list.append(
				h(
					"li",
					{ class: `by-seat-${m.seat}` },
					h("span", { class: "num" }, `${m.seq}.`),
					keyOf(m.seat, colorOf(m.seat), { cls: "seat-dot swatch", title: seatNameAt(m.seat, m.seq) || seatLabel(m.seat) }),
					h(
						"button",
						{
							class: "mv" + (m.seq === cur ? " current" : ""),
							"data-seq": m.seq,
							title: tr("hist.move_by", { n: m.seq, who: seatNameAt(m.seat, m.seq) || seatLabel(m.seat) }) + (m.auto ? tr("hist.auto_pass_note") : "") + (m.auto_play ? tr("hist.auto_play_note") : ""),
							onclick: () => viewMove(m.seq >= S.moves.length ? null : m.seq),
						},
						m.notation + (m.auto ? tr("hist.auto_short") : "") + (m.auto_play ? tr("hist.auto_play_short") : "")
					)
				)
			);
		}
		queueMicrotask(showMoveInList);
		return list;
	}
	for (let i = 0; i < moves.length; i += n) {
		const li = h("li", {}, h("span", { class: "num" }, `${i / n + 1}.`));
		for (let j = 0; j < n; j++) {
			const m = moves[i + j];
			if (!m) {
				li.append(h("span", {}));
				continue;
			}
			li.append(
				h(
					"button",
					{
						class: "mv" + (m.seq === cur ? " current" : ""),
						"data-seq": m.seq,
						title: tr("hist.move_by", { n: m.seq, who: seatNameAt(m.seat, m.seq) || seatLabel(m.seat) }) + (m.created_at ? " — " + ago(m.created_at) : "") + (m.auto_play ? tr("hist.auto_play_note") : ""),
						onclick: () => viewMove(m.seq >= S.moves.length ? null : m.seq),
					},
					(m.notation || `${m.from}-${m.to}`) + (m.auto_play ? " 🤖" : "")
				)
			);
		}
		list.append(li);
	}
	queueMicrotask(showMoveInList);
	return list;
}

function showMoveInList() {
	const el = document.getElementById("move-list");
	if (!el) return;
	if (isLive()) el.scrollTop = el.scrollHeight;
	else el.querySelector(".mv.current")?.scrollIntoView({ block: "nearest" });
}


// The live board with the styles that matter inlined, so the file renders anywhere.
function saveBoardImage() {
	const svg = document.getElementById("board-svg");
	if (!svg) return;
	const clone = svg.cloneNode(true);
	const props = ["fill", "stroke", "stroke-width", "stroke-dasharray", "stroke-linejoin", "opacity", "font-size", "font-weight", "font-family", "text-anchor", "dominant-baseline"];
	const src = svg.querySelectorAll("*");
	const dst = clone.querySelectorAll("*");
	src.forEach((el, i) => {
		const cs = getComputedStyle(el);
		const target = dst[i];
		for (const p of props) {
			const v = cs.getPropertyValue(p);
			if (v) target.style.setProperty(p, v);
		}
		target.removeAttribute("tabindex");
	});
	// Hover previews and hit areas are interface, not position.
	clone.querySelectorAll(".ghost-piece, .cell-hit, .target-ring, .target-dot, .quick-dot, .hint-ring, title").forEach((n) => n.remove());
	clone.setAttribute("xmlns", "http://www.w3.org/2000/svg");
	const blob = new Blob([new XMLSerializer().serializeToString(clone)], { type: "image/svg+xml" });
	const a = h("a", { href: URL.createObjectURL(blob), download: `bingle-${code}${isLive() ? "" : "-move" + S.viewSeq}.svg` });
	document.body.append(a);
	a.click();
	setTimeout(() => {
		URL.revokeObjectURL(a.href);
		a.remove();
	}, 1000);
}

// The position on screen (live, historical or in analysis), in Tak's TPS notation.
async function copyTPS() {
	try {
		let sim;
		if (inAnalysis()) {
			sim = await api.simulate(code, S.analysis.moves, S.analysis.base === null ? undefined : S.analysis.base);
		} else if (!isLive()) {
			sim = await api.simulate(code, [], S.viewSeq);
		} else {
			sim = await api.simulate(code, []);
		}
		if (!sim.tps) {
			toast(tr("options.no_tps"), "error");
			return;
		}
		try {
			await navigator.clipboard.writeText(sim.tps);
			toast(tr("options.tps_copied", { tps: sim.tps }));
		} catch (_) {
			window.prompt(tr("options.tps_prompt"), sim.tps);
		}
	} catch (err) {
		toast(err.message, "error");
	}
}


function debugPanel() {
	const d = h("details", { class: "debug" }, h("summary", {}, tr("options.debug")));
	d.append(
		h(
			"pre",
			{ id: "board-state" },
			JSON.stringify(
				{
					board_state: legacyView(),
					state: currentState(),
					impulse_seat: S.game.impulse_seat,
					status: S.game.status,
					move_seq: S.game.move_seq,
				},
				null,
				2
			)
		)
	);
	return d;
}

function legacyView() {
	const out = {};
	const cells = currentCells();
	for (const [pos, stack] of Object.entries(cells)) {
		if (stack.length) out[pos] = { Piece: stack[stack.length - 1].piece, Color: stack[stack.length - 1].color };
	}
	return out;
}

initKeyboard({ isMyImpulse, submitMove, resetMove, closeUnitInfo, goBack, stepHistory, viewMove });

window.addEventListener("beforeunload", () => {
	wsStopped = true;
});

boot();
