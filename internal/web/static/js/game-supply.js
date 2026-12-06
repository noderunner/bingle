// The supply: regions of the board that a game's look draws in a card under the
// players' card instead of on the board (web.yaml's board.supply). A row the move
// being made can start from is a button, and pressing it is a click on the region's
// cell. A ruleset whose supply is not on the board at all (a bag) says what it holds
// in its view (supply: [{piece, color, count}]), as rows that only count. A seat's
// counter that names a color is drawn here too, so the seats' strips picture colors
// the same way.
import { h } from "./util.js";
import { pieceIcon } from "./render.js";
import { colorName } from "./paint.js";
import { t as tr, lang } from "./i18n.js";
import { hoverCard } from "./tooltip.js";

export function supplyRows(info) {
	return (info && info.board && info.board.supply) || [];
}

function supplyCount(info, cells, row) {
	let n = 0;
	for (const id of ((info.board && info.board.regions) || {})[row.region] || []) {
		for (const pc of (cells || {})[id] || []) if (pc.piece === row.piece && pc.color === row.color) n++;
	}
	return n;
}

function rowName(info, row) {
	const def = ((info && info.pieces) || []).find((p) => p.type === row.piece);
	return tr("board.piece", { color: colorName(row.color), piece: def ? def.label.toLowerCase() : row.piece });
}

/** A supply position is not on the board to be seen, so a move names it by its piece. Null outside the supply. */
export function supplyName(info, pos) {
	const regions = (info && info.board && info.board.regions) || {};
	const row = supplyRows(info).find((r) => (regions[r.region] || []).includes(pos));
	return row ? rowName(info, row) : null;
}

/** A row with its card, if it has one: a tab stop, and no native title. */
function withCard(node, name, build) {
	if (!build) return node;
	node.removeAttribute("title");
	// A disabled button takes neither the pointer nor the focus: what it is in does.
	if (node.disabled) node = h("span", { class: "card-holder", role: "group", "aria-label": name }, node);
	if (node.tagName !== "BUTTON") node.tabIndex = 0;
	hoverCard(node, build, { onPress: true });
	return node;
}

/**
 * Null for a game without a supply. While the player is making a move, choose(pos)
 * takes a position; offered and chosen are those the move may take next and has
 * taken. held is what a ruleset's view says its supply holds ({piece, color, count}).
 * card(row, name) gives what builds a row's card, or null for a row without one.
 * draw(held, info, {withCard}), a game's page script's heldSupply, draws what the view
 * says the supply holds its own way, in place of the rows and the card's title, where the
 * look draws no supply regions; withCard(node, row) gives a node of it a row's card.
 */
export function supplyCard(info, cells, { offered = new Set(), chosen = new Set(), choose = null, held = [], card = () => null, draw = null } = {}) {
	const rows = supplyRows(info);
	if (!rows.length && !held.length) return null;
	if (!rows.length && draw) {
		const own = draw(held, info, {
			withCard: (node, row) => {
				const name = tr("move.left", { piece: rowName(info, row), n: row.count });
				node.setAttribute("aria-label", name);
				return withCard(node, name, card(row, name));
			},
		});
		if (own) return h("section", { class: "card supply-card", id: "supply-card", "aria-label": tr("game.supply") }, own);
	}
	const regions = (info.board && info.board.regions) || {};
	const list = h("div", { class: "supply-rows" });
	for (const row of rows) {
		const ids = regions[row.region] || [];
		const n = supplyCount(info, cells, row);
		const def = (info.pieces || []).find((p) => p.type === row.piece);
		const name = tr("move.left", { piece: rowName(info, row), n });
		const kids = [pieceIcon(def && def.shape ? def.shape : "disc", row.color, 22, info), h("strong", { class: "supply-count" }, String(n))];
		const at = ids.find((id) => offered.has(id));
		const taken = ids.some((id) => chosen.has(id));
		const cls = "hand-piece supply-row" + (at ? " choosable" : "") + (taken ? " chosen" : "") + (n === 0 ? " empty" : "");
		const attrs = { class: cls, "data-region": row.region, "aria-label": name, title: name };
		const node = choose
			? h("button", { ...attrs, type: "button", disabled: !at, "aria-pressed": taken ? "true" : "false", onclick: () => at && choose(at) }, kids)
			: h("span", { ...attrs, role: "img" }, kids);
		list.append(withCard(node, name, card(row, name)));
	}
	// Held rows have nothing to press.
	for (const row of held) {
		const def = (info.pieces || []).find((p) => p.type === row.piece);
		const name = tr("move.left", { piece: rowName(info, row), n: row.count });
		const node = h(
			"span",
			{ class: "hand-piece supply-row" + (row.count === 0 ? " empty" : ""), "data-piece": row.piece, "aria-label": name, title: name, role: "img" },
			pieceIcon(def && def.shape ? def.shape : "disc", row.color, 22, info),
			h("strong", { class: "supply-count" }, String(row.count))
		);
		list.append(withCard(node, name, card(row, name)));
	}
	return h("section", { class: "card supply-card", id: "supply-card", "aria-labelledby": "supply-title" }, h("h3", { id: "supply-title" }, tr("game.supply")), list);
}

/** With its most where it has one ("2/4"). Null for a counter that names no color. */
export function colorCounter(info, c) {
	if (!c || !c.color) return null;
	const name = colorName(c.color);
	const label = name.charAt(0).toLocaleUpperCase(lang) + name.slice(1);
	const title = c.max ? tr("game.counter_title_max", { label, value: c.value, max: c.max }) : tr("game.counter_title", { label, value: c.value });
	return h(
		"span",
		{ class: "score counter color-counter", title, "aria-label": title, "data-counter": c.id, "data-color": c.color },
		pieceIcon("disc", c.color, 15, info),
		h("span", {}, h("strong", {}, String(c.value)), c.max && c.show_max ? `/${c.max}` : null)
	);
}
