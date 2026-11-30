// Small DOM and storage helpers shared by the lobby and the game page.

import { funName } from "./names.js";
import { t } from "./i18n.js";

/** h("div", {class: "x", onclick: fn}, child, "text") builds a DOM element. */
export function h(tag, attrs, ...children) {
	const el = document.createElement(tag);
	for (const [k, v] of Object.entries(attrs || {})) {
		if (v === null || v === undefined || v === false) continue;
		if (k.startsWith("on") && typeof v === "function") {
			el.addEventListener(k.slice(2).toLowerCase(), v);
		} else if (k === "class") {
			el.className = v;
		} else if (k === "dataset") {
			Object.assign(el.dataset, v);
		} else if (v === true) {
			el.setAttribute(k, "");
		} else {
			el.setAttribute(k, String(v));
		}
	}
	for (const c of children.flat()) {
		if (c === null || c === undefined || c === false) continue;
		el.append(c instanceof Node ? c : document.createTextNode(String(c)));
	}
	return el;
}

const SVG_NS = "http://www.w3.org/2000/svg";

/** s("rect", {x: 1, ...}, children) builds an SVG element. */
export function s(tag, attrs, ...children) {
	const el = document.createElementNS(SVG_NS, tag);
	for (const [k, v] of Object.entries(attrs || {})) {
		if (v === null || v === undefined || v === false) continue;
		if (k.startsWith("on") && typeof v === "function") {
			el.addEventListener(k.slice(2).toLowerCase(), v);
		} else {
			el.setAttribute(k === "className" ? "class" : k, String(v));
		}
	}
	for (const c of children.flat()) {
		if (c === null || c === undefined || c === false) continue;
		el.append(c instanceof Node ? c : document.createTextNode(String(c)));
	}
	return el;
}

/**
 * Marks what a game's own page script drew: an element one of its exports returned,
 * or one the page handed it to fill. Its words are the game's own, not the page's
 * (docs/languages.md), and the translation tests leave them as they are. Returns node.
 */
export function gameDrawn(node) {
	if (node instanceof Element) node.setAttribute("data-game-script", "");
	return node;
}

export function clear(el) {
	while (el.firstChild) el.removeChild(el.firstChild);
	return el;
}

// ---- storage (every access is guarded: private windows can throw) --------

export const store = {
	get(key, fallback = null) {
		try {
			const raw = window.localStorage.getItem(key);
			return raw === null ? fallback : JSON.parse(raw);
		} catch (_) {
			return fallback;
		}
	},
	set(key, value) {
		try {
			window.localStorage.setItem(key, JSON.stringify(value));
		} catch (_) {
			/* storage unavailable: the page still works, just forgets */
		}
	},
};

const GAMES_KEY = "bingle.games";
const FORGOTTEN_KEY = "bingle.forgottenGames";
const AUTO_NAME_KEY = "bingle.nameMadeUp";
const CHAT_READ_KEY = "bingle.chatRead";

/** Games this browser has joined: [{code, def, name, ts}], newest first. */
export function rememberedGames() {
	const list = store.get(GAMES_KEY, []);
	return Array.isArray(list) ? list : [];
}

export function rememberGame(code, def, name) {
	store.set(FORGOTTEN_KEY, forgottenGames().filter((c) => c !== code));
	const list = rememberedGames().filter((g) => g.code !== code);
	list.unshift({ code, def, name, ts: Date.now() });
	store.set(GAMES_KEY, list.slice(0, 30));
	store.set("bingle.name", name);
}

/**
 * Remembers a game this browser learned of from the server (a game of its guest
 * key or account started elsewhere): after the games it already remembers, so a
 * long list never pushes out a game the browser is playing, such as the one open.
 */
export function rememberOlderGame(code, def, name) {
	const list = rememberedGames();
	if (list.some((g) => g.code === code) || list.length >= 30) return;
	list.push({ code, def, name, ts: 0 });
	store.set(GAMES_KEY, list);
}

export function forgetGame(code) {
	store.set(GAMES_KEY, rememberedGames().filter((g) => g.code !== code));
	store.set(FORGOTTEN_KEY, [code, ...forgottenGames()].slice(0, 100));
}

/** The last chat message of a game this browser has had on screen, by room. */
export function chatReadUpTo(code) {
	return store.get(CHAT_READ_KEY, {})[code] || 0;
}

export function markChatRead(code, id) {
	const read = store.get(CHAT_READ_KEY, {});
	if ((read[code] || 0) >= id) return;
	read[code] = id;
	store.set(CHAT_READ_KEY, read);
}

/** The games taken off this browser's list: the server still knows the seat, and is not to bring them back. */
export function forgottenGames() {
	return store.get(FORGOTTEN_KEY, []);
}

export function nameFor(code) {
	const g = rememberedGames().find((x) => x.code === code);
	return g ? g.name : null;
}

export function lastName() {
	return store.get("bingle.name", "") || "";
}

const PROFILE_KEY = "bingle.profile";

/**
 * The settings of this browser's player that are not a game's: the email
 * address (kept for the email notifications that are planned, never sent
 * anywhere yet) and whether those notifications are wanted.
 */
export function getProfile() {
	const p = store.get(PROFILE_KEY, {}) || {};
	return { email: typeof p.email === "string" ? p.email : "", notify: !!p.notify };
}

export function saveProfile(patch) {
	store.set(PROFILE_KEY, { ...getProfile(), ...patch });
}

/** Sets the name offered when creating or joining a game. */
export function setLastName(name) {
	store.set("bingle.name", name);
	store.set(AUTO_NAME_KEY, false);
}

/** Gives a browser with no name yet one to play under, until its player chooses one. */
export function ensureName() {
	if (lastName()) return;
	store.set("bingle.name", funName());
	store.set(AUTO_NAME_KEY, true);
}

/** Whether the name was made up here, and not chosen. */
export const nameIsMadeUp = () => store.get(AUTO_NAME_KEY, false) === true;

// ---- formatting -----------------------------------------------------------

/** "3 min ago" for a SQLite UTC timestamp ("YYYY-MM-DD HH:MM:SS") or ms. */
export function ago(ts) {
	let ms;
	if (typeof ts === "number") {
		ms = ts;
	} else if (typeof ts === "string" && ts) {
		ms = Date.parse(ts.includes("T") ? ts : ts.replace(" ", "T") + "Z");
	}
	if (!ms || Number.isNaN(ms)) return "";
	const sec = Math.max(0, Math.round((Date.now() - ms) / 1000));
	if (sec < 45) return t("time.just_now");
	const min = Math.round(sec / 60);
	if (min < 60) return t("time.min_ago", { n: min });
	const hr = Math.round(min / 60);
	if (hr < 36) return t("time.h_ago", { n: hr });
	return t("time.d_ago", { n: Math.round(hr / 24) });
}

export function titleCase(str) {
	return str ? str.charAt(0).toUpperCase() + str.slice(1) : "";
}

let toastTimer = null;
/** Brief non-blocking message at the bottom of the page. kind "error" or "long" keeps it up longer. */
export function toast(message, kind = "") {
	let el = document.getElementById("toast");
	if (!el) {
		el = h("div", { id: "toast", class: "toast hidden", role: "status", "aria-live": "polite" });
		document.body.append(el);
	}
	el.textContent = message;
	el.className = "toast" + (kind ? " " + kind : "");
	clearTimeout(toastTimer);
	toastTimer = setTimeout(() => el.classList.add("hidden"), kind === "error" || kind === "long" ? 6000 : 2800);
}

const brandMeta = () => document.querySelector('meta[name="bingle-brand"]');

/** What this instance calls itself (ADR 0110). */
export function brandName() {
	return brandMeta()?.content || "Bingle";
}

/** The link to this instance's Discord, or "" when it has none. */
export function brandDiscord() {
	return brandMeta()?.dataset.discord || "";
}

/** Where this instance's own icon is, if it has one. */
function brandIcon() {
	return brandMeta()?.dataset.icon || "";
}

/** An instance's own icon, with the orange dot drawn over it while it is your turn. */
function markBrandIcon(link, on) {
	if (!on) {
		link.href = brandIcon();
		return;
	}
	const img = new Image();
	img.onload = () => {
		const size = 64;
		const canvas = document.createElement("canvas");
		canvas.width = canvas.height = size;
		const g = canvas.getContext("2d");
		g.drawImage(img, 0, 0, size, size);
		g.fillStyle = "#e8590c";
		g.strokeStyle = "#fff";
		g.lineWidth = 4;
		g.beginPath();
		g.arc(50, 14, 13, 0, 2 * Math.PI);
		g.fill();
		g.stroke();
		link.href = canvas.toDataURL("image/png");
	};
	img.src = brandIcon();
}

/**
 * Marks the browser tab icon with an orange dot while it is your turn
 * (somewhere), so a pinned or background tab says so at a glance.
 */
export function setTurnBadge(on) {
	const link = document.getElementById("favicon");
	if (!link) return;
	if (brandIcon()) {
		markBrandIcon(link, on);
		return;
	}
	const dot = on ? '<circle cx="25" cy="7" r="7" fill="#e8590c" stroke="#fff" stroke-width="2"/>' : "";
	const svg =
		'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="7" fill="#2f6f5e"/>' +
		'<circle cx="16" cy="16" r="8" fill="#f5f0e6"/>' +
		dot +
		"</svg>";
	link.href = "data:image/svg+xml," + encodeURIComponent(svg);
}

/**
 * How long a page waits before reconnecting its socket: doubling up to about 45
 * seconds, or up to 3 in a real-time game, where others are waiting on the player.
 */
export function reconnectDelay(retry, realTime) {
	const wait = 700 * 2 ** retry;
	return realTime ? Math.min(wait, 3000) : wait;
}

/**
 * A game's own words for how it ended (ADR 0150), from the endings of its
 * info: its words for the reason and this detail of it, which then say the
 * detail too, else its words for the reason alone. Null when it has none.
 */
export function gameEnding(endings, reason, detail) {
	if (!endings || !reason) return null;
	const both = detail ? endings[`${reason}:${detail}`] : undefined;
	if (both) return { words: both, saysDetail: true };
	return endings[reason] ? { words: endings[reason], saysDetail: false } : null;
}
