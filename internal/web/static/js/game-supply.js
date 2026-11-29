// The supply: regions of the board that a game's look draws in a card of
// their own, under the players' card, and not on the board (web.yaml's
// board.supply). Each row is a region's piece, in its color, and how many of
// them are in it. A row the move being made can start from is a button, and
// pressing it is a click on the region's cell: Zèrtz's pool, which both
// players place their marbles from.
//
// A ruleset whose supply is not on the board at all (a bag of stones) says what
// it holds in its view (supply: [{piece, color, count}]): rows of the same
// card, which only count.
//
// A seat's counter that names a color (a ruleset's view) is drawn here too,
// as a piece in that color's paint and its count, so that the seats' strips
// say how many of each color they have taken in the same pictures.
import { h } from "./util.js";
import { pieceIcon } from "./render.js";
import { colorName } from "./paint.js";
import { t as tr, lang } from "./i18n.js";

/** The rows of a game's supply card: its look's, or none. */
export function supplyRows(info) {
	return (info && info.board && info.board.supply) || [];
}

/** How many of a row's piece, in its color, the cells of its region hold. */
export function supplyCount(info, cells, row) {
	let n = 0;
	for (const id of ((info.board && info.board.regions) || {})[row.region] || []) {
		for (const pc of (cells || {})[id] || []) if (pc.piece === row.piece && pc.color === row.color) n++;
	}
	return n;
}

/** A row's piece in words, in its color ("white marble"). */
function rowName(info, row) {
	const def = ((info && info.pieces) || []).find((p) => p.type === row.piece);
	return tr("board.piece", { color: colorName(row.color), piece: def ? def.label.toLowerCase() : row.piece });
}

/**
 * What a position of the supply is called in a move being made, since it is
 * not on the board to be seen: its row's piece ("white marble"). Null for a
 * position that is not in the supply.
 */
export function supplyName(info, pos) {
	const regions = (info && info.board && info.board.regions) || {};
	const row = supplyRows(info).find((r) => (regions[r.region] || []).includes(pos));
	return row ? rowName(info, row) : null;
}

/**
 * The supply card, or null for a game without one. cells is the position on
 * show. While the player is making a move, choose(pos) takes a position, and
 * offered and chosen are the positions the move may take next and has taken.
 * held is what a ruleset's view says its supply holds ({piece, color, count}).
 */
export function supplyCard(info, cells, { offered = new Set(), chosen = new Set(), choose = null, held = [] } = {}) {
	const rows = supplyRows(info);
	if (!rows.length && !held.length) return null;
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
		list.append(
			choose
				? h("button", { ...attrs, type: "button", disabled: !at, "aria-pressed": taken ? "true" : "false", onclick: () => at && choose(at) }, kids)
				: h("span", { ...attrs, role: "img" }, kids)
		);
	}
	// What the rules' view says the supply holds: a piece and how many, nothing to press.
	for (const row of held) {
		const def = (info.pieces || []).find((p) => p.type === row.piece);
		const name = tr("move.left", { piece: rowName(info, row), n: row.count });
		list.append(
			h(
				"span",
				{ class: "hand-piece supply-row" + (row.count === 0 ? " empty" : ""), "data-piece": row.piece, "aria-label": name, title: name, role: "img" },
				pieceIcon(def && def.shape ? def.shape : "disc", row.color, 22, info),
				h("strong", { class: "supply-count" }, String(row.count))
			)
		);
	}
	return h("section", { class: "card supply-card", id: "supply-card", "aria-labelledby": "supply-title" }, h("h3", { id: "supply-title" }, tr("game.supply")), list);
}

/**
 * A seat's counter that names a color: a piece in that color's paint, and the
 * count, out of its most where it has one ("2/4"). Null for any other counter.
 */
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
