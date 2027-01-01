// Thin fetch wrapper around bingle's REST API.

import { applyLook, outlineMissing, pageOf } from "./look.js";
import { t } from "./i18n.js";
import { browserZone } from "./times.js";

// Every request says it comes from bingle's own page: the server refuses a
// state-changing request that is proved by the guest cookie but lacks it, and
// a page's first such request is the one that makes its guest (ADR 0067).
const PAGE_HEADER = "X-Bingle-Session";

export const gameTitle = (d) => (d.prototype ? `${d.name} ${d.version}` : d.name);

export class ApiError extends Error {
	constructor(message, status) {
		super(message);
		this.status = status;
	}
}

// The first state-changing request of a page goes alone, and the rest wait
// for its answer: a browser without a guest yet gets one from that answer's
// cookie, and two such requests at once would make two guests, the second
// cookie overwriting the first and leaving a seat with the guest nobody has.
let first = null;

async function call(path, { method = "GET", body, form, headers, keepalive } = {}) {
	const init = { method, headers: { [PAGE_HEADER]: "1", ...(headers || {}) } };
	if (keepalive) init.keepalive = true;
	// A form (FormData) goes as the browser encodes it, files and all.
	if (form) init.body = form;
	else if (body !== undefined) {
		init.headers["Content-Type"] = "application/json";
		init.body = JSON.stringify(body);
	}
	let resp;
	let done = null;
	if (method !== "GET") {
		if (first) await first;
		else first = new Promise((resolve) => (done = resolve));
	}
	try {
		resp = await fetch(path, init);
	} catch (err) {
		throw new ApiError(t("common.no_server"), 0);
	} finally {
		// After the first answer the cookie is there (or the server chose not
		// to make a guest): nothing more to wait for.
		if (done) {
			done();
			first = Promise.resolve();
		}
	}
	let data = null;
	const text = await resp.text();
	if (text) {
		try {
			data = JSON.parse(text);
		} catch (_) {
			data = null;
		}
	}
	if (!resp.ok) {
		const msg = (data && data.error) || `Request failed (${resp.status})`;
		throw new ApiError(msg.replace(/^(api|state|session|store|catalog): /, ""), resp.status);
	}
	return data;
}

const enc = encodeURIComponent;

let mePromise = null;
let meDrawn = null; // the first answer, which the page was drawn for: "kind handle", or "?" when it failed
let watching = false;

/**
 * Who this browser is (GET /auth/me), asked once per page. A failed answer is
 * not kept: a page that asked while the server was away would otherwise show
 * a signed-in player as a guest for as long as it stays open, while everything
 * it sends goes as them.
 */
export function whoAmI() {
	if (!mePromise) {
		mePromise = call("/auth/me")
			.then((me) => {
				if (meDrawn === null) meDrawn = identityOf(me);
				keepBrowserZone(me);
				return me;
			})
			.catch(() => {
				mePromise = null;
				if (meDrawn === null) meDrawn = "?";
				return { kind: "anonymous", caps: [] };
			});
		watchIdentity();
	}
	return mePromise;
}

/** For the account's mail (ADR 0171). Sent only when it differs from the server's, so that opening a page is not a write each time. */
function keepBrowserZone(me) {
	const zone = browserZone();
	if (me.kind !== "account" || !zone || zone === me.browser_time_zone) return;
	call("/auth/browser-time-zone", { method: "POST", body: { time_zone: zone } }).catch(() => {});
}

function identityOf(me) {
	return `${me.kind || ""} ${me.handle || ""}`;
}

/**
 * When the tab comes back into view, asks again who this browser is: signed in
 * or out in another tab, or asked while the server was away, the page is drawn
 * again for whoever it is now.
 */
function watchIdentity() {
	if (watching || typeof document === "undefined") return;
	watching = true;
	document.addEventListener("visibilitychange", () => {
		if (document.visibilityState !== "visible") return;
		call("/auth/me")
			.then((me) => {
				if (meDrawn !== null && identityOf(me) !== meDrawn) location.reload();
			})
			.catch(() => {});
	});
}

// codeBody is a typed second factor as the server wants it: six digits are a
// code from the app, anything else a recovery code.
function codeBody(typed) {
	const t = String(typed || "").replace(/\s+/g, "");
	if (!t) return {};
	return /^\d{6}$/.test(t) ? { code: t } : { recovery_code: t };
}

export const api = {
	// Accounts (ADR 0068).
	me: () => call("/auth/me"),
	// The welcome tour was skipped or finished (ADR 0139). Sent with keepalive, so that it
	// reaches the server even when the player leaves the page as the tour closes.
	tourSeen: () => call("/auth/tour-seen", { method: "POST", keepalive: true }),
	// Announcements (ADR 0155): every one published, and marking those a card showed as
	// seen, with keepalive as the tour's mark.
	announcements: () => call("/api/announcements"),
	announcementsSeen: (ids) => call("/auth/announcements-seen", { method: "POST", body: { ids }, keepalive: true }),
	// The interface's language (ADR 0141): a language's code, or "" for the browser's own.
	setLanguage: (language) => call("/auth/language", { method: "POST", body: { language } }),
	setTranslate: (on) => call("/auth/translate", { method: "POST", body: { on } }),
	// An account's time zone (ADR 0171): an IANA name, or "" for the browser's own.
	setTimeZone: (zone) => call("/auth/time-zone", { method: "POST", body: { time_zone: zone } }),
	ownDeals: (gameDefID) => call(`/api/me/deals?game_def_id=${enc(gameDefID)}`),
	login: (handle, password) => call("/auth/login", { method: "POST", body: { handle, password } }),
	logout: () => call("/auth/logout", { method: "POST" }),
	signupWithContact: (contactID, contactSecret, handle, password) =>
		call("/auth/signup", { method: "POST", body: { contact_id: contactID, contact_secret: contactSecret, handle, password } }),
	signup: (handle, email, password, invite) => call("/auth/signup", { method: "POST", body: { handle, email, password, invite: invite || undefined } }),
	confirmAccount: (token) => call("/auth/confirm", { method: "POST", body: { token } }),
	changePassword: (old, next) => call("/auth/password", { method: "POST", body: { old, new: next } }),
	secondFactor: (typed) => call("/auth/second", { method: "POST", body: codeBody(typed) }),
	totpSetup: (password) => call("/auth/totp/setup", { method: "POST", body: { password } }),
	totpEnable: (code) => call("/auth/totp/enable", { method: "POST", body: { code } }),
	totpDisable: (password, typed) => call("/auth/totp/disable", { method: "POST", body: { password, ...codeBody(typed) } }),
	newRecoveryCodes: (password) => call("/auth/recovery", { method: "POST", body: { password } }),
	ownGames: () => call("/api/me/games"),
	ratedGames: () => call("/api/ratings"),
	leaderboard: (family) => call(`/api/ratings/${enc(family)}`),
	botRatings: () => call("/api/bot-ratings"),
	playerRatings: (handle) => call(`/api/players/${enc(handle)}/ratings`),
	playerBadges: (handle) => call(`/api/players/${enc(handle)}/badges`),
	// What is narrowed: {game_def_id, faction, opponents}; nothing for the games there are statistics of.
	playerStats: (handle, narrowed = {}) => call(`/api/players/${enc(handle)}/stats?${new URLSearchParams(Object.entries(narrowed).filter(([, v]) => v))}`),
	badges: () => call("/api/badges"),
	gameLook: (id) => call(`/api/game-defs/${enc(id)}/web`),
	guestKey: () => call("/api/guest/key"),
	// Where to download a build: with the player's own setup file in it, or as published (#475).
	clientDownload: (file) => call("/api/client/download", { method: "POST", body: { file } }),
	// A code for a link that opens the client at a game, good once for a minute (ADR 0163).
	clientCode: () => call("/api/client/code", { method: "POST" }),
	adoptGuest: (key) => call("/api/guest/adopt", { method: "POST", body: { key } }),
	rotateGuest: () => call("/api/guest/rotate", { method: "POST" }),
	discardGuest: () => call("/api/guest/discard", { method: "POST" }),
	rename: (handle) => call("/auth/handle", { method: "POST", body: { handle } }),
	sessions: () => call("/auth/sessions"),
	endOtherSessions: () => call("/auth/sessions/end-others", { method: "POST" }),
	adminEvents: () => call("/auth/admin/events"),
	// A moderator's (ADR 0157): an account's rated games, and taking one out of the ratings.
	ratedGamesOf: (handle) => call(`/api/rated-games?player=${enc(handle)}`),
	removeRatedGame: (room) => call(`/api/rated-games/${enc(room)}/remove`, { method: "POST" }),
	tokens: () => call("/auth/tokens"),
	newToken: (name, scopes) => call("/auth/tokens", { method: "POST", body: { name, scopes } }),
	revokeToken: (id) => call(`/auth/tokens/${enc(id)}`, { method: "DELETE" }),
	adminCaps: () => call("/auth/admin/caps"),
	adminSettings: () => call("/auth/admin/settings"),
	setAdminSettings: (settings) => call("/auth/admin/settings", { method: "PUT", body: settings }),
	setCap: (cls, capability, allowed) => call("/auth/admin/caps", { method: "PUT", body: { class: cls, capability, allowed } }),
	invite: () => call("/auth/admin/invites", { method: "POST" }),
	adminAnnouncements: () => call("/auth/admin/announcements"),
	// form: title, body and its pictures files (#357).
	announce: (form) => call("/auth/admin/announcements", { method: "POST", form }),
	withdrawAnnouncement: (id) => call(`/auth/admin/announcements/${enc(id)}/withdraw`, { method: "POST" }),
	deleteAnnouncement: (id) => call(`/auth/admin/announcements/${enc(id)}/delete`, { method: "POST" }),
	oidcFinish: (handle) => call("/auth/oidc/finish", { method: "POST", body: { handle } }),
	oidcUnlink: (provider, password) => call("/auth/oidc/unlink", { method: "POST", body: { provider, password } }),
	forgot: (who) => call("/auth/forgot", { method: "POST", body: { who } }),
	resetPassword: (token, password, typed) => call("/auth/reset", { method: "POST", body: { token, password, ...codeBody(typed) } }),
	batches: () => call("/api/batches"),
	startBatch: (body) => call("/api/batches", { method: "POST", body }),
	batchReport: (id) => call(`/api/batches/${enc(id)}/report`),
	batchGames: (id) => call(`/api/batches/${enc(id)}/games`),
	batchEvents: (id, n) => call(`/api/batches/${enc(id)}/games/${n}/events`),
	cancelBatch: (id) => call(`/api/batches/${enc(id)}/cancel`, { method: "POST" }),
	deleteBatch: (id) => call(`/api/batches/${enc(id)}`, { method: "DELETE" }),
	// Bot reports (ADR 0184), one a game.
	botReports: () => call("/api/bot-reports"),
	botReport: (game) => call(`/api/bot-reports/${enc(game)}`),
	startBotReport: (game) => call(`/api/bot-reports/${enc(game)}`, { method: "POST" }),
	stopBotReport: (game) => call(`/api/bot-reports/${enc(game)}`, { method: "DELETE" }),
	botGuide: () => fetch("/api/bot-guide").then((r) => (r.ok ? r.text() : Promise.reject(new Error("The guide could not be read.")))),
	gameDefs: () => call("/api/game-defs"),
	// A game's info with this page's look for it laid over (ADR 0124). The look
	// is only how the page draws the game: without it the game is still drawn.
	gameDef: async (id) => {
		const [info, look] = await Promise.all([call(`/api/game-defs/${enc(id)}`), call(`/api/game-defs/${enc(id)}/web`).catch(() => ({}))]);
		const out = applyLook(info, look);
		out.page = await pageOf(out.family || out.id, look);
		return outlineMissing(out, out.page);
	},
	setupCatalog: (id) => call(`/api/game-defs/${enc(id)}/setup-catalog`),
	setupProfiles: (family) => call(`/api/setup-profiles?family=${enc(family)}`),
	saveSetupProfile: (body) => call("/api/setup-profiles", { method: "POST", body }),
	deleteSetupProfile: (id) => call(`/api/setup-profiles/${enc(id)}`, { method: "DELETE" }),
	guide: (id) => call(`/api/game-defs/${enc(id)}/guide`),
	tutorials: (id) => call(`/api/game-defs/${enc(id)}/tutorials`),
	tutorial: (id, tutorial) => call(`/api/game-defs/${enc(id)}/tutorials/${enc(tutorial)}`),
	startTutorial: (body) => call("/api/tutorials", { method: "POST", body }),
	tutorialDone: (code) => call("/api/tutorials/done", { method: "POST", body: { room_code: code } }),
	bots: () => call("/api/bots"),
	puzzles: (gameDefID) => call("/api/puzzles" + (gameDefID ? `?game_def_id=${enc(gameDefID)}` : "")),
	puzzle: (id, reveal) => call(`/api/puzzles/${enc(id)}${reveal ? "?reveal=1" : ""}`),
	createGame: (body) => call("/api/games", { method: "POST", body }),
	importGame: (body) => call("/api/games/import", { method: "POST", body }),
	botMatch: (body) => call("/api/bot-matches", { method: "POST", body }),
	game: (code) => call(`/api/games/${enc(code)}`),
	join: (code, name, role = "player", seat, seatCode) =>
		call(`/api/games/${enc(code)}/join`, { method: "POST", body: { player_name: name, role, seat: seat || undefined, seat_code: seatCode || undefined } }),
	addBot: (code, name, bot, seat) =>
		call(`/api/games/${enc(code)}/bots`, { method: "POST", body: { player_name: name, bot, seat: seat || undefined } }),
	config: () => call("/api/config"),
	// The newest release of the changelog: {version, date?, markdown}; 404 when the server has none.
	changelog: () => call("/api/changelog"),
	// Every release newer than a version, the newest first: {entries: [{version, date?, markdown}]}.
	changelogSince: (version) => call(`/api/changelog/entries?since=${enc(version)}`),
	start: (code, name) => call(`/api/games/${enc(code)}/start`, { method: "POST", body: { player_name: name } }),
	chooseSeat: (code, name, seat) => call(`/api/games/${enc(code)}/seat`, { method: "POST", body: { player_name: name, seat } }),
	// Before the game starts: the faction an open seat plays (a choice of the game's seat-choice option).
	setSeatFaction: (code, name, seat, faction) => call(`/api/games/${enc(code)}/seat-faction`, { method: "POST", body: { player_name: name, seat, faction } }),
	leave: (code, name) => call(`/api/games/${enc(code)}/leave`, { method: "POST", body: { player_name: name } }),
	voteSlot: (code, slot, on) => call(`/api/games/${enc(code)}/schedule/vote`, { method: "POST", body: { slot, on } }),
	decideSchedule: (code) => call(`/api/games/${enc(code)}/schedule/decide`, { method: "POST", body: {} }),
	// body: {slots} (moments) or {zone, local_slots} (wall times in that zone, ADR 0171).
	offerSlots: (code, body) => call(`/api/games/${enc(code)}/schedule/slots`, { method: "POST", body }),
	cancelSchedule: (code) => call(`/api/games/${enc(code)}/schedule/cancel`, { method: "POST", body: {} }),
	releaseSeat: (code, name, seat) => call(`/api/games/${enc(code)}/release`, { method: "POST", body: { player_name: name, seat } }),
	removeSeat: (code, name, seat) => call(`/api/games/${enc(code)}/remove`, { method: "POST", body: { player_name: name, seat } }),
	tournaments: () => call("/api/tournaments"),
	tournament: (id) => call(`/api/tournaments/${enc(id)}`),
	createTournament: (body) => call("/api/tournaments", { method: "POST", body }),
	updateTournament: (id, body) => call(`/api/tournaments/${enc(id)}`, { method: "PUT", body }),
	tournamentAction: (id, action, body) => call(`/api/tournaments/${enc(id)}/${action}`, { method: "POST", body: body || {} }),
	reactions: (code, name) => call(`/api/games/${enc(code)}/reactions?player_name=${enc(name)}`),
	// patch: {targeted?, ask_all?, ask_seats?}: when the player wants to be asked (the rest is passed for them).
	setReactions: (code, name, patch) => call(`/api/games/${enc(code)}/reactions`, { method: "PUT", body: { player_name: name, ...patch } }),
	autoplay: (code, name) => call(`/api/games/${enc(code)}/autoplay?player_name=${enc(name)}`),
	voteKick: (code, name, seat) => call(`/api/games/${enc(code)}/kick-vote`, { method: "POST", body: { player_name: name, seat } }),
	autoPlayImpulse: (code, name) => call(`/api/games/${enc(code)}/auto-play-impulse`, { method: "POST", body: { player_name: name } }),
	// patch: {enabled?, timeout_seconds?}
	setAutoplay: (code, name, patch) => call(`/api/games/${enc(code)}/autoplay`, { method: "PUT", body: { player_name: name, ...patch } }),
	chat: (code, after) => call(`/api/games/${enc(code)}/chat?limit=100${after ? `&after=${after}` : ""}`),
	say: (code, name, text) => call(`/api/games/${enc(code)}/chat`, { method: "POST", body: { player_name: name, text } }),
	globalChat: (after) => call(`/api/chat?limit=100${after ? `&after=${after}` : ""}`),
	sayGlobal: (name, text) => call("/api/chat", { method: "POST", body: { player_name: name, text } }),
	rtcConfig: () => call("/api/rtc/config"),
	notifyConfig: () => call("/api/notify/config"),
	notifySaveContact: (body) => call("/api/notify/contact", { method: "POST", body }),
	notifyContactStatus: (id, secret) => call("/api/notify/contact/status", { method: "POST", body: { contact_id: id, contact_secret: secret } }),
	notifyResend: (id, secret) => call("/api/notify/contact/resend", { method: "POST", body: { contact_id: id, contact_secret: secret } }),
	notifyForget: (id, secret) => call("/api/notify/contact/forget", { method: "POST", body: { contact_id: id, contact_secret: secret } }),
	gameNotify: (code, name) => call(`/api/games/${enc(code)}/notify?player_name=${enc(name)}`),
	setGameNotify: (code, body) => call(`/api/games/${enc(code)}/notify`, { method: "PUT", body }),
	voice: (code) => call(`/api/games/${enc(code)}/voice`),
	setVoice: (code, name, active) => call(`/api/games/${enc(code)}/voice`, { method: "POST", body: { player_name: name, active } }),
	// The tab is closing: a request that outlives the page.
	leaveVoice: (code, name) => call(`/api/games/${enc(code)}/voice`, { method: "POST", body: { player_name: name, active: false }, keepalive: true }),
	voiceSignal: (code, name, to, kind, data) => call(`/api/games/${enc(code)}/voice/signal`, { method: "POST", body: { player_name: name, to, kind, data } }),
	state: (code, atSeq, name) => {
		const q = [];
		if (atSeq !== undefined && atSeq !== null) q.push(`at_ply=${atSeq}`);
		if (name) q.push(`player_name=${enc(name)}`);
		return call(`/api/games/${enc(code)}/state${q.length ? "?" + q.join("&") : ""}`);
	},
	moves: (code) => call(`/api/games/${enc(code)}/moves`),
	openGames: ({ family, openSeats } = {}) => call("/api/games?" + new URLSearchParams({ ...(family ? { family } : {}), ...(openSeats ? { open_seats: "1" } : {}) })),
	friends: () => call("/api/friends"),
	friendRequest: (handle) => call("/api/friends/request", { method: "POST", body: { handle } }),
	friendAnswer: (handle, accept) => call("/api/friends/answer", { method: "POST", body: { handle, accept } }),
	friendRemove: (handle) => call("/api/friends/remove", { method: "POST", body: { handle } }),
	friendInvite: (handle, room) => call("/api/friends/invite", { method: "POST", body: { handle, room } }),
	answerInvite: (room, accept) => call("/api/friends/invite-answer", { method: "POST", body: { room, accept } }),
	friendDismiss: (room) => call("/api/friends/dismiss", { method: "POST", body: { room } }),
	friendBlock: (handle) => call("/api/friends/block", { method: "POST", body: { handle } }),
	friendUnblock: (handle) => call("/api/friends/unblock", { method: "POST", body: { handle } }),
	friendBlocks: () => call("/api/friends/blocks"),
	friendSettings: () => call("/api/friends/settings"),
	setFriendSettings: (settings) => call("/api/friends/settings", { method: "PUT", body: settings }),
	sendDirect: (to, text) => call("/api/dm", { method: "POST", body: { to, text } }),
	directHistory: (with_, after, before) => call("/api/dm/history", { method: "POST", body: { with: with_, after: after || 0, before: before || 0 } }),
	directThreads: () => call("/api/dm/threads", { method: "POST", body: {} }),
	directRead: (with_, id) => call("/api/dm/read", { method: "POST", body: { with: with_, id } }),
	directCall: (to, join) => call("/api/dm/call", { method: "POST", body: { to, join } }),
	directSignal: (to, kind, data) => call("/api/dm/signal", { method: "POST", body: { to, kind, data } }),
	here: (present = true) => call("/api/here", { method: "POST", body: { here: present } }),
	whoIsHere: () => call("/api/here"),
	history: (code) => call(`/api/games/${enc(code)}/history`),
	// A move is the selections of one impulse joined by "; " (ADR 0114); ply, when given,
	// is the position it was made at, and the server refuses it if the game has moved on.
	move: (code, name, notation, ply) =>
		call(`/api/games/${enc(code)}/moves`, { method: "POST", body: ply === undefined ? { player_name: name, notation } : { player_name: name, notation, ply } }),
	selections: (code, made, ply) => call(`/api/games/${enc(code)}/selections?made=${encodeURIComponent(made)}${ply == null ? "" : `&ply=${ply}`}`),
	undo: (code, name) => call(`/api/games/${enc(code)}/undo`, { method: "POST", body: { player_name: name } }),
	resign: (code, name) => call(`/api/games/${enc(code)}/resign`, { method: "POST", body: { player_name: name } }),
	hint: (code, name, atSeq, moves) =>
		call(`/api/games/${enc(code)}/hint`, {
			method: "POST",
			body: { player_name: name, at_ply: atSeq === undefined || atSeq === null ? undefined : atSeq, moves: moves || [] },
		}),
	draw: (code, name, action) =>
		call(`/api/games/${enc(code)}/draw`, { method: "POST", body: { player_name: name, action } }),
	simulate: (code, moves, atSeq) =>
		call(`/api/games/${enc(code)}/simulate`, {
			method: "POST",
			body: atSeq === undefined || atSeq === null ? { moves } : { moves, at_ply: atSeq },
		}),
};

// A link from another device, "/#guest=bgg_…": this browser becomes that
// guest, its own guest merged in so nothing is lost. The key is taken out of
// the address at once, so it is not left in the history or a bookmark.
const fromLink = /^#guest=(bgg_[A-Za-z0-9_-]+)$/.exec(window.location.hash || "");
if (fromLink) {
	window.history.replaceState(null, "", window.location.pathname + window.location.search);
	api.adoptGuest(fromLink[1])
		.then(() => window.location.reload())
		.catch((err) => window.alert(err.message || "That guest key did not work."));
}
