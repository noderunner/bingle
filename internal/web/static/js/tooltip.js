// Hover cards: a small floating card that follows the pointer or the keyboard
// focus to an element and shows more than a native `title` can — an icon, a few
// numbers, a list. One card is open at a time.
//
// A touch screen has no hover, so there a tap stands for it: a tap on an element
// with a card pins its card open, and a touch anywhere outside the card closes it
// (a second tap on the element too). An element that does something when clicked
// (a button or a link) keeps doing it on a tap, and opens no card, unless it asked
// for keepOnClick: then the tap does both. A pinned card takes the pointer, so it
// can be read and scrolled; a hovered one never does.
//
// Where a tap does something, a long press can open the card instead (hoverCard's
// onPress, and restCards): the press then does nothing else.

import { h } from "./util.js";
import { onNavigate, untracked } from "./nav.js";

let card = null;
let owner = null;
let pinned = false;
let described = null; // owner's aria-describedby before the card's id was in it
let touchAt = -Infinity; // when a touch last went down on an element with a card, or came up
let restTimer = 0; // a pointer resting on an element of restCards
let press = null; // the touch that may become a long press: {id, x, y, held, open, timer}
let swallowUntil = -Infinity; // a click before this is the end of a long press

const TOUCH_MS = 1000; // the mouse events a browser makes up after a touch come within this
const REST_MS = 500;
const PRESS_MS = 500;
const PRESS_MOVE = 10; // px a finger may wander and still press
const CARD_ID = "hover-card";

function hide() {
	clearTimeout(restTimer);
	if (card) card.remove();
	if (owner) {
		if (described === null) owner.removeAttribute("aria-describedby");
		else owner.setAttribute("aria-describedby", described);
	}
	card = null;
	owner = null;
	pinned = false;
}

const isTouch = (ev) => ev.pointerType === "touch" || ev.pointerType === "pen";
const touched = () => performance.now() - touchAt < TOUCH_MS;

function endPress() {
	if (press) clearTimeout(press.timer);
	press = null;
}

/** The press under way is a long one: its card opens, and the click that ends it does nothing. */
function hold() {
	clearTimeout(press.timer);
	press.held = true;
	swallowUntil = Infinity;
	press.open();
}

/** A touch held on what find(event) finds opens its card, open(found). */
function longPress(root, find, open) {
	root.addEventListener("pointerdown", (ev) => {
		if (!isTouch(ev)) return;
		touchAt = performance.now();
		endPress();
		const found = ev.isPrimary && find(ev);
		if (!found) return;
		press = { id: ev.pointerId, x: ev.clientX, y: ev.clientY, held: false, open: () => open(found), timer: setTimeout(hold, PRESS_MS) };
	});
}

onNavigate(() => {
	hide();
	endPress();
	swallowUntil = -Infinity;
});

// A touch outside the pinned card (and outside its element, whose own tap closes it) closes it.
untracked(() => {
	document.addEventListener(
		"pointerdown",
		(ev) => {
			swallowUntil = -Infinity;
			// A second finger is a pinch, not a press.
			if (press && ev.pointerId !== press.id) endPress();
			if (!pinned || !card) return;
			const t = ev.target;
			if (card.contains(t) || (owner && owner.contains(t))) return;
			hide();
		},
		true
	);
	document.addEventListener(
		"pointermove",
		(ev) => {
			if (press && !press.held && ev.pointerId === press.id && Math.hypot(ev.clientX - press.x, ev.clientY - press.y) > PRESS_MOVE) endPress();
		},
		true
	);
	for (const kind of ["pointerup", "pointercancel"]) {
		document.addEventListener(
			kind,
			(ev) => {
				if (!press || ev.pointerId !== press.id) return;
				touchAt = performance.now();
				if (press.held) swallowUntil = touchAt + 400;
				endPress();
			},
			true
		);
	}
	// A phone's own long press (a menu, the selection of text) is the same gesture.
	document.addEventListener(
		"contextmenu",
		(ev) => {
			if (!press) return;
			ev.preventDefault();
			if (!press.held) hold();
		},
		true
	);
	document.addEventListener(
		"click",
		(ev) => {
			if (performance.now() > swallowUntil) return;
			swallowUntil = -Infinity;
			ev.preventDefault();
			ev.stopImmediatePropagation();
		},
		true
	);
});

function place(el, node, beside) {
	node.style.left = "0px";
	node.style.top = "0px";
	const r = el.getBoundingClientRect();
	const w = node.offsetWidth;
	const hgt = node.offsetHeight;
	if (beside) {
		// Beside the board: in the margin before it, or over what is after it.
		const b = beside.getBoundingClientRect();
		const before = b.left - w - 8;
		const after = b.right + 8;
		const sides = document.documentElement.dir === "rtl" ? [after, before] : [before, after];
		const x = sides.find((at) => at >= 8 && at + w <= window.innerWidth - 8);
		if (x !== undefined) {
			const y = Math.max(8, Math.min(r.top + r.height / 2 - hgt / 2, window.innerHeight - hgt - 8));
			node.style.left = `${Math.round(x)}px`;
			node.style.top = `${Math.round(y)}px`;
			return;
		}
	}
	let left = r.left + r.width / 2 - w / 2;
	left = Math.max(8, Math.min(left, window.innerWidth - w - 8));
	// Below the element, or above it when there is no room.
	let top = r.bottom + 8;
	if (top + hgt > window.innerHeight - 8 && r.top - hgt - 8 > 8) top = r.top - hgt - 8;
	// Room on neither side: inside the window all the same.
	top = Math.max(8, Math.min(top, window.innerHeight - hgt - 8));
	node.style.left = `${Math.round(left)}px`;
	node.style.top = `${Math.round(top)}px`;
}

/** Whether a click on el does something of its own: a button or a link that can be used. */
function acts(el) {
	if (el.disabled) return false;
	return el.tagName === "BUTTON" || el.tagName === "A" || el.getAttribute("role") === "button";
}

function show(el, content, pin, beside = null) {
	hide();
	if (!el.isConnected || !content) return;
	card = h("div", { class: "hover-card" + (pin ? " pinned" : ""), role: "tooltip", id: CARD_ID }, content);
	owner = el;
	pinned = pin;
	described = el.getAttribute("aria-describedby");
	el.setAttribute("aria-describedby", described ? `${described} ${CARD_ID}` : CARD_ID);
	document.body.append(card);
	place(el, card, beside);
}

/** A tap on an element with a card. acts: the tap does something of its own, and opens none. */
function tap(el, open, acts) {
	// A second tap closes the card it opened.
	if (owner === el && pinned) hide();
	else if (acts) {
		if (owner === el) hide();
	} else open();
}

/**
 * Shows the card build() returns while the pointer is over `el` or `el` has the
 * focus, or, on a touch screen, from a tap on `el` until a touch elsewhere. build is
 * called each time, so the card is always up to date. A click closes it, unless
 * keepOnClick: a click on a tile that stays where it is. With onPress, a long press
 * opens it too, and is no tap.
 */
export function hoverCard(el, build, { keepOnClick = false, onPress = false } = {}) {
	const open = (pin) => show(el, build(), pin);
	if (onPress) longPress(el, () => el, () => open(true));
	else
		el.addEventListener("pointerdown", (ev) => {
			if (isTouch(ev)) touchAt = performance.now();
		});
	// After a touch the browser makes up a hover and a focus: the tap itself decides.
	el.addEventListener("mouseenter", () => {
		if (!touched()) open(false);
	});
	el.addEventListener("focus", () => {
		if (!touched()) open(false);
	});
	el.addEventListener("mouseleave", () => {
		if (owner === el && !pinned) hide();
	});
	el.addEventListener("blur", () => {
		if (owner === el && !pinned) hide();
	});
	el.addEventListener("click", () => {
		if (touched()) return tap(el, () => open(true), acts(el) && !keepOnClick);
		// A redraw may remove the element under the pointer: the card goes too.
		if (!keepOnClick && owner === el) hide();
	});
}

// Where a mouse was last pressed, by the key of its element: its card stays away until the pointer
// leaves it, however often the page is redrawn under the pointer meanwhile.
let quiet = null;

/**
 * Cards for many elements of root, heard in one place: build(el) gives the card of an element that
 * matches selector, or null. A card opens when the pointer has rested on its element, at once when
 * the keyboard reaches it, on a long press, and on a tap where a tap does nothing else. It stands
 * beside root where it fits. A click is never taken, and closes it. key(el) names an element across
 * redraws.
 */
export function restCards(root, selector, build, key) {
	const find = (ev) => {
		const el = ev.target.closest && ev.target.closest(selector);
		return el && root.contains(el) ? el : null;
	};
	const open = (el, pin) => show(el, build(el), pin, root);
	let over = null;
	let at = null;
	const moved = (ev) => {
		if (isTouch(ev) || touched()) return;
		const el = find(ev);
		if (el !== over) {
			clearTimeout(restTimer);
			if (owner && owner === over && !pinned) hide();
			over = el;
			at = null;
		}
		// Leaving the square pressed, and not the one that has come under a still pointer, ends the quiet.
		if (quiet !== null && (!el || key(el) !== quiet)) quiet = null;
		if (!el || quiet !== null || ev.buttons || owner === el) return;
		// A redraw makes the browser repeat where the pointer is: that is no movement.
		if (at && at.x === ev.clientX && at.y === ev.clientY) return;
		at = { x: ev.clientX, y: ev.clientY };
		clearTimeout(restTimer);
		restTimer = setTimeout(() => {
			if (el.isConnected) open(el, false);
		}, REST_MS);
	};
	root.addEventListener("pointerover", moved);
	root.addEventListener("pointermove", moved);
	root.addEventListener("pointerleave", () => {
		clearTimeout(restTimer);
		quiet = null;
		if (owner && owner === over && !pinned) hide();
		over = null;
		at = null;
	});
	root.addEventListener("pointerdown", (ev) => {
		if (isTouch(ev)) return;
		const el = find(ev);
		quiet = el ? key(el) : null;
		hide();
	});
	root.addEventListener("focusin", (ev) => {
		const el = find(ev);
		if (el && !touched() && el.matches(":focus-visible")) open(el, false);
	});
	root.addEventListener("focusout", () => {
		if (owner && root.contains(owner) && !pinned) hide();
	});
	const withCard = (ev) => {
		const el = find(ev);
		return el && build(el) ? el : null;
	};
	longPress(root, withCard, (el) => open(el, true));
	root.addEventListener("click", (ev) => {
		const el = find(ev);
		if (!el) return;
		if (touched()) tap(el, () => open(el, true), acts(el));
		else hide();
	});
}

/** Removes any open card (the page was redrawn). */
export function hideHoverCard() {
	hide();
}
