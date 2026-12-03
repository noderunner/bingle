// Card games: the table drawn from the definition's "cards" section and the
// position's view, which lists the zones with the cards the viewer may see. It knows
// nothing about any game's rules: a card is clickable when the game says it can be
// chosen. It also draws a "grid" of lines of boxes, for games that settle the terms
// of a round by crossing boxes off.
//
// Other players' hands are not drawn: the game page lists each with its number of
// cards. In a hand private to its owner (visibility "owner"), a card under the
// pointer or focus shows twice as large, and the player can drag the cards into an
// order of their own, which only this browser keeps.

import { h, store, gameDrawn } from "./util.js";
import { cardFaceSvg, isClassicSuit } from "./card-art.js";
import { backSvg, currentCardSet, setFace, setSuitName } from "./card-sets.js";
import { t as tr } from "./i18n.js";

function typeId(id) {
	const i = String(id).indexOf("#");
	return i < 0 ? id : id.slice(0, i);
}

function typeOf(info, id) {
	const c = info.cards;
	if (!c) return null;
	if (!c._byId) c._byId = new Map(c.types.map((t) => [t.id, t]));
	return c._byId.get(typeId(id)) || null;
}

/** A box's words; a box about a suit speaks of that suit as the table's set draws it. */
function setWords(box, info) {
	const set = currentCardSet(info);
	const [kind, suit] = String(box.icon || "").split(":");
	if (!set || !(info.cards.suits || {})[suit]) return box.label;
	if (kind === "suit") return setSuitName(set, info, suit);
	if (kind === "super") return `1s of ${setSuitName(set, info, suit)}`;
	return box.label;
}

/**
 * The classic suits are drawn as pictures; any other deck gets rank and pip in two
 * corners, the pip in the middle and its text. A game set up with a set of cards
 * draws from it (card-sets.js).
 */
export function cardFace(info, id, extra = {}) {
	const t = typeOf(info, id);
	const set = t ? currentCardSet(info) : null;
	if (set) {
		const face = setFace(set, info, t, id);
		return h("span", { class: "pcard face themed" + (extra.class ? " " + extra.class : ""), style: face.style, "data-card": id, "data-type": typeId(id), "data-set": set.id, title: face.title }, face.picture);
	}
	const suit = t && t.suit ? info.cards.suits[t.suit] || {} : {};
	const label = t ? t.label : "?";
	const pip = suit.symbol || "";
	const cls = "pcard face" + (extra.class ? " " + extra.class : "");
	const style = suit.paint ? `--suit: ${suit.paint}` : null;
	if (t && isClassicSuit(pip) && !t.text && !(t.symbols && t.symbols.length)) {
		const name = tr("cards.of", { rank: label, suit: (suit.label || "").toLowerCase() });
		return h("span", { class: cls, style, "data-card": id, "data-type": typeId(id), title: name }, cardFaceSvg(pip, label));
	}
	const corner = (c) => h("span", { class: `pc-corner ${c}` }, h("span", { class: "pc-rank" }, label), pip ? h("span", { class: "pc-pip" }, pip) : null);
	const mid = h("span", { class: "pc-mid" }, ...(t && t.symbols && t.symbols.length ? t.symbols.map((s) => h("i", {}, s)) : [pip || label]));
	return h(
		"span",
		{ class: cls, style, "data-card": id, "data-type": typeId(id), title: t ? `${suit.label ? suit.label + " " : ""}${label}${t.text ? " — " + t.text : ""}` : "" },
		corner("top"),
		mid,
		t && t.text ? h("span", { class: "pc-text" }, t.text) : null,
		corner("bottom")
	);
}

export function cardBack(info, extra = {}) {
	const set = currentCardSet(info);
	if (set) return h("span", { class: "pcard back themed" + (extra.class ? " " + extra.class : ""), "data-set": set.id, "aria-label": tr("cards.face_down") }, backSvg(set));
	const back = (info.cards && info.cards.back) || {};
	return h(
		"span",
		{ class: "pcard back" + (extra.class ? " " + extra.class : ""), style: back.paint ? `--back: ${back.paint}` : null, "aria-label": tr("cards.face_down") },
		back.text ? h("span", { class: "pc-back-text" }, back.text) : null
	);
}

// ---- the card under the pointer, twice as large ------------------------------------

let zoomed = null;

/** The game page calls this whenever it redraws. */
export function hideCardZoom() {
	if (zoomed) {
		zoomed.remove();
		zoomed = null;
	}
}

function showCardZoom(card) {
	hideCardZoom();
	const r = card.getBoundingClientRect();
	const w = r.width * 2;
	const hh = r.height * 2;
	const z = card.cloneNode(true);
	for (const a of ["data-card", "data-type", "title", "id"]) z.removeAttribute(a);
	z.classList.remove("flip-in", "deal-in");
	z.classList.add("pc-zoom");
	z.setAttribute("aria-hidden", "true");
	// Above the card; below it when the card is near the top; always inside the window.
	const left = Math.min(Math.max(8, r.left + r.width / 2 - w / 2), Math.max(8, window.innerWidth - w - 8));
	let top = r.top - hh - 10;
	if (top < 8) top = Math.min(r.bottom + 10, Math.max(8, window.innerHeight - hh - 8));
	z.style.width = `${w}px`;
	z.style.height = `${hh}px`;
	z.style.setProperty("--cw", `${w}px`);
	z.style.setProperty("--ch", `${hh}px`);
	z.style.left = `${left}px`;
	z.style.top = `${top}px`;
	document.body.append(z);
	zoomed = z;
}

/** While a card is dragged, nothing it passes over is enlarged. */
export function holdCardZoom(on) {
	reordering = on;
	if (on) hideCardZoom();
}

export function enableZoom(zone) {
	const faceOf = (el) => (el && el.closest ? el.closest(".pcard.face") : null);
	zone.addEventListener("pointerover", (ev) => {
		if (ev.pointerType === "touch" || reordering) return;
		const c = faceOf(ev.target);
		if (c && zone.contains(c)) showCardZoom(c);
	});
	zone.addEventListener("pointerout", (ev) => {
		const to = faceOf(ev.relatedTarget);
		if (!to || !zone.contains(to)) hideCardZoom();
	});
	zone.addEventListener("pointerdown", hideCardZoom);
	zone.addEventListener("focusin", (ev) => {
		const c = ev.target.querySelector ? ev.target.querySelector(".pcard.face") : null;
		if (c) showCardZoom(c);
	});
	zone.addEventListener("focusout", hideCardZoom);
}

// ---- the order the player holds their hand in -------------------------------

const ORDER_KEY = "bingle.handOrder";

function orderKey(ctx, zv) {
	return ctx.room ? `${ctx.room}:${zv.id}:${zv.owner}` : "";
}

function savedOrders() {
	const m = store.get(ORDER_KEY, {});
	return m && typeof m === "object" ? m : {};
}

function savedOrder(key) {
	const ids = savedOrders()[key];
	return Array.isArray(ids) ? ids : [];
}

/** Remembers the order, forgetting the oldest games once there are many. */
function saveOrder(key, ids) {
	const all = savedOrders();
	delete all[key];
	all[key] = ids;
	const keys = Object.keys(all);
	for (const k of keys.slice(0, Math.max(0, keys.length - 40))) delete all[k];
	store.set(ORDER_KEY, all);
}

/**
 * The order the player last dragged the cards into, then any it does not know (just
 * dealt or drawn) as the server sent them, so a fresh deal comes out sorted.
 */
function inHandOrder(key, cards) {
	const want = key ? savedOrder(key) : [];
	if (!want.length) return cards;
	const at = new Map(want.map((id, i) => [id, i]));
	const known = cards.filter((c) => c.id && at.has(c.id));
	const fresh = cards.filter((c) => !(c.id && at.has(c.id)));
	known.sort((a, b) => at.get(a.id) - at.get(b.id));
	return [...known, ...fresh];
}

let reordering = false;

/**
 * The order lasts, in this browser for this game, until a deal brings cards it does
 * not know. Alt+← and Alt+→ move the focused card, for playing without a pointer.
 */
function enableReorder(zone, key) {
	if (!key) return;
	const slots = () => [...zone.children].filter((el) => el.classList.contains("pc-slot"));
	const idOf = (slot) => {
		const c = slot.querySelector("[data-card]");
		return c ? c.getAttribute("data-card") : null;
	};
	const remember = () => saveOrder(key, slots().map(idOf).filter(Boolean));
	let drag = null;
	// A drag ends in a click on the card it started on: that click is not a play.
	let dropped = false;

	function onMove(ev) {
		if (!drag) return;
		if (!drag.slot.isConnected) return end(false);
		const dx = ev.clientX - drag.x;
		if (!drag.on) {
			if (Math.abs(dx) < 6) return;
			// The cards keep their places while one is held, so where each of
			// them lies is measured once: only transforms move after this.
			drag.others = slots().filter((s) => s !== drag.slot);
			drag.middles = drag.others.map((s) => {
				const r = s.getBoundingClientRect();
				return r.left + r.width / 2;
			});
			drag.on = true;
			reordering = true;
			hideCardZoom();
			zone.classList.add("reordering");
			drag.slot.classList.add("pc-dragging");
		}
		ev.preventDefault();
		const dy = Math.max(-60, Math.min(60, ev.clientY - drag.y));
		drag.slot.style.transform = `translate(${dx}px, ${dy}px)`;
		drag.at = drag.middles.filter((mid) => mid < ev.clientX).length;
		drag.others.forEach((s, i) => s.classList.toggle("pc-shift", i >= drag.at));
	}

	function end(keep) {
		window.removeEventListener("pointermove", onMove);
		window.removeEventListener("pointerup", onUp);
		window.removeEventListener("pointercancel", onCancel);
		if (!drag) return;
		const { slot, on, at, others } = drag;
		drag = null;
		reordering = false;
		zone.classList.remove("reordering");
		slot.classList.remove("pc-dragging");
		slot.style.transform = "";
		for (const s of slots()) s.classList.remove("pc-shift");
		if (!on || !slot.isConnected) return;
		// The click of this release follows at once; anything later is a play.
		dropped = true;
		setTimeout(() => (dropped = false), 0);
		if (keep && at >= 0) {
			zone.insertBefore(slot, others[at] || null);
			remember();
		}
	}

	function onUp() {
		end(true);
	}

	function onCancel() {
		end(false);
	}

	zone.addEventListener("pointerdown", (ev) => {
		if (ev.button) return;
		const slot = ev.target.closest ? ev.target.closest(".pc-slot") : null;
		if (!slot || slot.parentElement !== zone || !idOf(slot) || slots().length < 2) return;
		drag = { slot, x: ev.clientX, y: ev.clientY, on: false, at: -1, others: [], middles: [] };
		window.addEventListener("pointermove", onMove);
		window.addEventListener("pointerup", onUp);
		window.addEventListener("pointercancel", onCancel);
	});
	zone.addEventListener(
		"click",
		(ev) => {
			if (!dropped) return;
			dropped = false;
			ev.preventDefault();
			ev.stopPropagation();
			ev.stopImmediatePropagation();
		},
		true
	);
	zone.addEventListener("keydown", (ev) => {
		if (!ev.altKey || (ev.key !== "ArrowLeft" && ev.key !== "ArrowRight")) return;
		const slot = ev.target.closest ? ev.target.closest(".pc-slot") : null;
		if (!slot || slot.parentElement !== zone) return;
		const list = slots();
		const i = list.indexOf(slot);
		const j = ev.key === "ArrowLeft" ? i - 1 : i + 1;
		if (i < 0 || j < 0 || j >= list.length) return;
		ev.preventDefault();
		const focused = document.activeElement;
		zone.insertBefore(slot, j < i ? list[j] : list[j].nextSibling);
		remember();
		if (focused && focused.isConnected && document.activeElement !== focused) focused.focus();
	});
}

function zoneDef(info, id) {
	return ((info.cards && info.cards.zones) || []).find((z) => z.id === id) || {};
}

/**
 * The player a caption names, and whether they took the cards: the zone says so
 * (taken_by), or the caption ends in a star.
 */
function captionOf(ctx, zv, text) {
	const name = text.replace(/\s★$/, "");
	const taker = zv.taken_by ? ctx.seats.find((s) => s.seat === zv.taken_by) : null;
	return { name, took: name !== text || (!!taker && taker.label === name) };
}

/** The player's picture when the page can draw one (ctx.seatIconByLabel), else the words. */
function captionNode(ctx, { name, took }) {
	const star = took ? h("span", { class: "pc-star", role: "img", title: tr("cards.took_trick", { seat: name }), "aria-label": tr("cards.took_trick", { seat: name }) }, "★") : null;
	const icon = ctx.seatIconByLabel ? ctx.seatIconByLabel(name, 26) : null;
	if (!icon) return h("span", { class: "pc-caption" }, name, star ? " " : null, star);
	return h("span", { class: "pc-caption icon", title: name }, icon, star);
}

/** A zone's own key: a seat's zone carries its owner. */
function zoneKey(zv) {
	return zv.owner ? `${zv.id}:${zv.owner}` : zv.id;
}

/**
 * The keys of the zones of the view now whose cards came together from another zone
 * (`from`) since the view before: a trick just finished.
 */
export function cameTogether(before, now) {
	const ids = (zv) => ((zv && zv.cards) || []).map((c) => c.id).join();
	const was = new Map(((before && before.table) || []).map((zv) => [zoneKey(zv), zv]));
	return ((now && now.table) || []).filter((zv) => zv.from && ids(zv) && ids(zv) !== ids(was.get(zoneKey(zv)))).map(zoneKey);
}

/** The view's zones, with the cards of those in ctx.held still in the zone they came from. */
function tableZones(ctx) {
	const zones = (ctx.view && ctx.view.table) || [];
	const held = zones.filter((z) => ctx.held && ctx.held.includes(zoneKey(z)));
	if (!held.length) return zones;
	const back = new Map(held.map((z) => [z.from, { ...z, id: z.from, owner: 0, from: "" }]));
	return [...zones.filter((z) => !held.includes(z) && (z.owner || !back.has(z.id))), ...back.values()];
}

/**
 * cards are {id?, up?, caption?}: an empty id is a card the viewer cannot see.
 * ctx.playable(typeId) says whether a card can be chosen, ctx.onCard(typeId) chooses it.
 */
function drawZone(info, zv, ctx, next) {
	const def = zoneDef(info, zv.id);
	// The layout is the look's (ADR 0124); a pile is a stack unless it says otherwise.
	const layout = def.layout || (def.pile ? "stack" : "row");
	const own = def.visibility === "owner" && zv.owner && zv.owner === ctx.me;
	const order = own && !def.pile ? orderKey(ctx, zv) : "";
	const cards = own && !def.pile ? inHandOrder(order, zv.cards || []) : zv.cards || [];
	const key = zoneKey(zv);
	const el = h("div", { class: `zone layout-${layout}`, "data-zone": zv.id, "data-owner": zv.owner || null, "data-count": zv.count });
	if (own) {
		el.classList.add("zoomable");
		enableZoom(el);
	}
	if (own && !def.pile) {
		el.classList.add("reorderable");
		enableReorder(el, order);
	}
	const card = (c, i) => {
		const stateKey = `${key}/${i}`;
		const was = ctx.prev ? ctx.prev.get(stateKey) : undefined;
		const face = !!c.id;
		next.set(stateKey, face ? "face" : "back");
		const classes = [];
		if (face && was === "back") classes.push("flip-in");
		else if (was === undefined && ctx.prev && ctx.prev.size) classes.push("deal-in");
		let node = face ? cardFace(info, c.id, { class: classes.join(" ") }) : cardBack(info, { class: classes.join(" ") });
		if (face && ctx.playable && ctx.playable(typeId(c.id))) {
			const btn = h("button", { type: "button", class: "pc-btn playable", "data-card": c.id, "data-type": typeId(c.id), onclick: () => ctx.onCard(typeId(c.id)), title: node.title }, node);
			node = btn;
		}
		const wrap = h("span", { class: "pc-slot", style: `--i: ${i}` }, node);
		if (zv.captions && zv.captions[i]) {
			const caption = captionOf(ctx, zv, zv.captions[i]);
			if (caption.took) wrap.classList.add("took");
			wrap.append(captionNode(ctx, caption));
		}
		return wrap;
	};
	if (layout === "stack") {
		// A pile: its top card, or an empty slot, and how many cards it holds.
		const top = cards.length ? cards[cards.length - 1] : null;
		const inner = h("span", { class: "pile" + (zv.count ? "" : " empty") });
		if (zv.count) {
			inner.append(top && top.id ? cardFace(info, top.id) : cardBack(info));
			next.set(`${key}/top`, top && top.id ? "face" : "back");
		}
		inner.append(h("span", { class: "pile-count" }, String(zv.count)));
		el.append(inner);
	} else {
		cards.forEach((c, i) => el.append(card(c, i)));
		if (!cards.length) {
			// An empty zone shows its count if it is a hand that has been played out.
			el.append(h("span", { class: "zone-empty muted small" }, zv.count ? `${zv.count} card${zv.count === 1 ? "" : "s"}` : "—"));
		}
		if (!zv.cards && zv.count) {
			// Only a count was sent: draw that many backs, overlapped.
			el.classList.add("counted");
			for (let i = 0; i < Math.min(zv.count, 12); i++) el.append(h("span", { class: "pc-slot", style: `--i: ${i}` }, cardBack(info)));
		}
	}
	return el;
}

function inOrder(info, list) {
	const defs = (info.cards && info.cards.zones) || [];
	return [...list].sort((a, b) => defs.findIndex((d) => d.id === a.id) - defs.findIndex((d) => d.id === b.id));
}

/** The shared zones. One that cards go on from (a trick) has its place while it is empty. */
function tableCenter(ctx, next) {
	const { info } = ctx;
	const zones = tableZones(ctx);
	const from = new Set(["trick", ...zones.map((z) => z.from)]);
	const mid = h("div", { class: "ct-center" });
	for (const z of inOrder(info, zones.filter((z) => !z.owner))) {
		const def = zoneDef(info, z.id);
		if (!z.count && !from.has(z.id)) continue;
		mid.append(h("div", { class: `ct-zone zone-${z.id}` }, h("div", { class: "ct-zone-label small muted" }, def.label || z.id), drawZone(info, z, ctx, next)));
	}
	return mid;
}

/** Draws the shared zones of a table on the page again, leaving the player's own alone. → its state */
export function redrawCenter(center, ctx) {
	const next = new Map([...(ctx.prev || [])].filter(([key]) => key.includes(":")));
	center.replaceWith(tableCenter(ctx, next));
	return next;
}

/**
 *   ctx.info, ctx.view ({table: [...]}), ctx.seats [{seat,label,color}], ctx.me,
 *   ctx.impulseSeat, ctx.playable, ctx.onCard, ctx.prev (Map),
 *   ctx.held (keys of zones drawn where their cards came from: cameTogether),
 *   ctx.seatIconByLabel(label, px) (the picture of the player a caption names),
 *   ctx.top (a node drawn beside the shared zones: the board of terms)
 * → {node, state}
 */
export function cardTable(ctx) {
	const { info } = ctx;
	const next = new Map();
	const mine = tableZones(ctx).filter((z) => z.owner && z.owner === ctx.me);
	const mid = tableCenter(ctx, next);
	const node = h("div", { class: "card-table", id: "card-table", "aria-label": "Cards" });
	const top = h("div", { class: "ct-top" });
	if (ctx.top) top.append(ctx.top);
	top.append(mid);
	node.append(top);

	const me = ctx.seats.find((s) => s.seat === ctx.me);
	if (me) {
		const box = h("div", { class: "ct-seat me" + (ctx.impulseSeat === me.seat ? " on-impulse" : ""), "data-seat": me.seat });
		const parts = h("div", { class: "ct-zones" });
		for (const z of inOrder(info, mine)) {
			const def = zoneDef(info, z.id);
			if (z.count === 0 && z.id !== "hand") continue;
			const part = h("div", { class: `ct-zone zone-${z.id}` });
			if (z.id !== "hand" || z.count > 0) part.append(h("div", { class: "ct-zone-label small muted" }, def.label || z.id));
			part.append(drawZone(info, z, ctx, next));
			parts.append(part);
		}
		box.append(parts);
		node.append(box);
	}
	return { node, state: next };
}

/** Null without a page script that draws it (info.page.choiceIcon, ADR 0124); the board then shows the words. */
export function choiceIcon(desc, ctx, size) {
	const draw = ctx.info && ctx.info.page && ctx.info.page.choiceIcon;
	return draw && desc ? gameDrawn(draw(desc, ctx, size)) : null;
}

/**
 * Each box is open, crossed off (by a seat), covered, or the one left open (chosen),
 * and clickable when the game offers `cross-<line>-<box>`.
 *   ctx.actions (Set), ctx.onAction(id), ctx.seats, ctx.info
 */
export function choiceGrid(grid, ctx) {
	const widest = Math.max(...grid.lines.map((l) => l.boxes.length));
	const root = h("div", { class: "choice-grid", id: "choice-grid", role: "table", "aria-label": tr("cards.terms_board"), style: `--cols: ${widest}` });
	for (const line of grid.lines) {
		const boxes = h("div", { class: "cg-boxes", role: "presentation", style: `--n: ${line.boxes.length}` });
		for (const b of line.boxes) {
			const id = `cross-${line.id}-${b.id}`;
			const can = b.state === "open" && ctx.actions.has(id);
			const crosser = b.by ? ctx.seats.find((s) => s.seat === b.by) : null;
			let words = setWords(b, ctx.info);
			if (b.state === "crossed") words = crosser ? tr("cards.crossed_by", { box: words, seat: crosser.label }) : tr("cards.crossed", { box: words });
			else if (b.state === "chosen") words = tr("cards.chosen", { box: words });
			else if (b.state === "covered") words = tr("cards.covered", { box: words });
			const pic = b.state === "crossed" && b.by_icon ? choiceIcon(b.by_icon, ctx, 34) : choiceIcon(b.icon, ctx, 34);
			const attrs = { class: `cg-box ${b.state}` + (can ? " clickable" : ""), "data-line": line.id, "data-box": b.id, "data-state": b.state, "data-by": b.by || null, title: words, "aria-label": words, role: "cell" };
			const kids = [pic || h("span", { class: "cg-label" }, b.label)];
			boxes.append(can ? h("button", { type: "button", ...attrs, onclick: () => ctx.onAction(id) }, ...kids) : h("span", attrs, ...kids));
		}
		const head = choiceIcon(line.icon, ctx, 30);
		root.append(
			h(
				"div",
				{ class: "cg-line", "data-line": line.id, role: "row" },
				h("div", { class: "cg-title", role: "rowheader", title: `${line.label}: ${line.hint}`, "aria-label": line.label }, head || line.label),
				boxes
			)
		);
	}
	return root;
}
