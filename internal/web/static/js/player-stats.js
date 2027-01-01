// A player's statistics in one game (ADR 0188): the Player Stats tab of a
// game's setup and the same report on the player's page.
//
// This module asks for the report, draws the two filters over it, and has the
// game's page script draw the rest: its playerStats(report, info) returns the
// report's sections in order. The pieces exported below are for those
// scripts, resultsSection above all, which any game's report ends with.

import { api } from "./api.js";
import { lineChart } from "./charts.js";
import { h, clear, gameDrawn, gameEnding } from "./util.js";
import { t, lang } from "./i18n.js";

// ---- the pieces a report is drawn with -----------------------------------------------

const percents = new Intl.NumberFormat(lang, { style: "percent", maximumFractionDigits: 1 });
const numbers = new Intl.NumberFormat(lang, { maximumFractionDigits: 2 });

/** n out of `of`, as a percentage in the page's language; a dash for none. */
export const percent = (n, of = 1) => (of ? percents.format(n / of) : "–");

/** A number in the page's language, with two decimals at most. */
export const number = (n) => numbers.format(n);

/** children, as a link to the game in room; without a room, which most readers are not told, as they are. */
export function gameLink(room, ...children) {
	return room ? h("a", { href: "/game/" + encodeURIComponent(room) }, ...children) : h("span", {}, ...children);
}

/** A section of a report under its heading. */
export function statsSection(title, ...children) {
	return h("section", { class: "player-stats-section" }, h("h3", {}, title), ...children);
}

/** A row of figures, each a number over what it counts: [[label, value], …]. */
export function statsFigures(list) {
	return h("dl", { class: "player-stats-figures" }, list.filter(Boolean).map(([label, value]) => h("div", {}, h("dt", {}, label), h("dd", {}, value))));
}

/** A table: the heads of its columns ("" for none), then rows whose first cell heads the row. */
export function statsTable(heads, rows) {
	return h(
		"div",
		{ class: "table-scroll" },
		h(
			"table",
			{ class: "data" },
			h("thead", {}, h("tr", {}, heads.map((x) => (x ? h("th", { scope: "col" }, x) : h("td", {}))))),
			h("tbody", {}, rows.map(([first, ...rest]) => h("tr", {}, h("th", { scope: "row" }, first), rest.map((x) => h("td", {}, x)))))
		)
	);
}

/** The paints of a chart's two series, told apart on either theme and by a color-blind eye. */
export const seriesPaints = ["var(--accent)", "#d0702a"];

/** Parts of a section side by side, where there is room. */
export const statsColumns = (...parts) => h("div", { class: "player-stats-columns" }, parts);

/** A part of a section under a smaller heading. */
export const statsPart = (title, ...children) => h("div", {}, h("h4", {}, title), ...children);

const legend = (series) => h("div", { class: "legend" }, series.map((x) => h("span", {}, h("i", { style: `background:${x.paint()}` }), x.label)));

// A picture under its legend, and the table behind it for whoever cannot see it.
const chart = (legend, picture, table) => h("div", { class: "player-stats-chart" }, h("div", { "aria-hidden": "true" }, legend, picture), h("details", {}, h("summary", {}, t("stats.as_table")), table));

/**
 * A chart of counts, a bar for each with the number at its end, and the table behind it for whoever cannot see it.
 * rows are [label, count, …], a count for each series; series is [{label, paint(row)}], named over the chart where
 * there are several.
 */
export function statsBars(series, rows, table) {
	const most = Math.max(1, ...rows.flatMap(([, ...counts]) => counts));
	return chart(
		series.length > 1 ? legend(series) : null,
		h(
			"div",
			{ class: "player-stats-bars" },
			rows.flatMap(([label, ...counts]) => [
				h("span", {}, label),
				h("div", {}, counts.map((n, i) => h("div", { title: `${label} · ${series[i].label}: ${number(n)}` }, h("i", { style: `inline-size:${(n / most) * 100}%; background:${series[i].paint(label)}` }), h("b", {}, number(n))))),
			])
		),
		table
	);
}

/**
 * A chart of averages by round, a line for each series with the table behind it: series is [{label, paint(), points}],
 * points [[round, average, games], …] with how many games the average is of. A round that few games reached is in the
 * table alone, since a line through it would tell of those games and not of the player's.
 */
export function statsLines(series) {
	const drawn = series.filter((x) => x.points.length);
	const rounds = [...new Set(drawn.flatMap((x) => x.points.map(([round]) => round)))].sort((a, b) => a - b);
	const often = ({ points }) => points.filter(([, , games]) => games * 7 >= Math.max(...points.map((p) => p[2])));
	return chart(
		legend(drawn),
		lineChart(drawn.map((x) => ({ label: x.label, color: x.paint(), points: often(x) })), { width: 340, height: 220, xLabel: t("game.round") }),
		statsTable(
			[t("game.round"), ...drawn.flatMap((x) => [x.label, `${x.label} · ${t("stats.games")}`])],
			rounds.map((round) => [
				number(round),
				...drawn.flatMap((x) => {
					const p = x.points.find(([r]) => r === round);
					return p ? [number(p[1]), number(p[2])] : ["–", number(0)];
				}),
			])
		)
	);
}

/** What a faction is called, with a dot of its paint. */
export function factionName(key, page) {
	const paint = page.pickColor && page.pickColor(key);
	return gameDrawn(h("span", {}, paint ? h("i", { class: "player-stats-dot", style: `background:${paint}` }) : null, nameOf(key, page)));
}

const nameOf = (key, page) => (page.pickName ? page.pickName(key) : key);

// The endings every game may have, as the game page words them.
const endings = { resignation: t("end.resignation"), timeout: t("end.timeout"), agreement: t("end.agreement"), forfeit: t("end.forfeit"), no_show: t("end.no_show"), score: t("end.score") };

function endingWords(reason, info) {
	const own = gameEnding(info.endings, reason);
	const page = info.page || {};
	return (own && own.words) || (page.endReasons || {})[reason] || endings[reason] || (page.endReason ? page.endReason(reason) : reason);
}

// The sections this module drew itself, whose words are the page's own.
const ours = new WeakSet();

/**
 * The part of a report any game has: how many games were won, as which faction, with how many players, against
 * whom and how they ended. The game may add figures ([label, value]) and tables of its own.
 */
export function resultsSection(report, info, { figures = [], tables = [] } = {}) {
	const r = report.results;
	const page = info.page || {};
	const table = (head, list, name) => (list && list.length ? statsTable([head, t("stats.games"), t("stats.wins"), t("stats.win_rate")], list.map((x) => [name(x.key), number(x.games), number(x.won), percent(x.won, x.games)])) : null);
	const favorites = r.favorites || [];
	const paints = new Map(favorites.map((x) => [nameOf(x.key, page), page.pickColor && page.pickColor(x.key)]));
	const section = statsSection(
		t("stats.results"),
		statsFigures([
			[t("stats.games"), number(r.games)],
			[t("stats.wins"), number(r.won)],
			[t("stats.win_rate"), percent(r.won, r.games)],
			[t("stats.streak"), number(r.streak)],
			[t("stats.longest_streak"), number(r.longest_streak)],
			...figures.filter(Boolean).map(([label, value]) => [gameDrawn(h("span", {}, label)), value]),
		]),
		favorites.length
			? [
					h("h4", {}, t("stats.favorites")),
					statsBars(
						[{ label: t("stats.games"), paint: (name) => paints.get(name) || "var(--accent)" }],
						favorites.map((x) => [nameOf(x.key, page), x.games]),
						statsTable([t("stats.faction"), t("stats.games")], favorites.map((x) => [factionName(x.key, page), number(x.games)]))
					),
			  ]
			: null,
		statsColumns(
			table(t("stats.faction"), r.factions, (k) => factionName(k, page)),
			table(t("stats.players"), r.players, (k) => number(Number(k))),
			table(t("stats.opponents"), r.opponents, (k) => (k ? gameDrawn(h("span", {}, k)) : t("stats.people"))),
			...tables.map(gameDrawn),
			table(t("stats.ending"), r.endings, (k) => gameDrawn(h("span", {}, endingWords(k, info))))
		)
	);
	ours.add(section);
	return section;
}

// ---- the report -----------------------------------------------------------------------

/** Whether a game's reports can be drawn: its page script draws them. */
export const drawsPlayerStats = (info) => !!(info && info.page && info.page.playerStats);

const option = (value, label) => h("option", { value }, label);

function filter(name, label, options, onchange) {
	return h("label", { class: "player-stats-filter" }, h("span", {}, label), h("select", { name, onchange }, options));
}

/**
 * Draws handle's report in host and returns {show(info)}, which draws it for
 * that game's family, or again if it is the one shown, its filters kept.
 */
export function mountPlayerStats(host, handle) {
	let info = null;
	let asked = 0;
	const opponents = filter("opponents", t("stats.opponents"), [option("", t("stats.all")), option("people", t("stats.people")), option("bots", t("stats.bots"))], () => load());
	const faction = filter("faction", t("stats.faction"), [], () => load());
	const filters = h("div", { class: "player-stats-filters", hidden: true }, faction, opponents);
	// What is said in place of a report, which is read out as it changes; a whole report would be too much.
	const said = h("p", { class: "muted", role: "status", hidden: true });
	const body = h("div", { class: "player-stats-body" });
	const chosen = (label) => label.querySelector("select").value;
	clear(host).append(filters, said, body);

	function say(words) {
		clear(body);
		said.hidden = !words;
		said.textContent = words;
	}

	function offerFactions(keys) {
		const select = faction.querySelector("select");
		const was = select.value;
		clear(select).append(option("", t("stats.all")), ...keys.map((k) => option(k, nameOf(k, info.page))));
		select.value = keys.includes(was) ? was : "";
		faction.hidden = !keys.length;
	}

	async function load() {
		const turn = ++asked;
		let report;
		try {
			({ report } = await api.playerStats(handle, { game_def_id: info.id, faction: chosen(faction), opponents: chosen(opponents) }));
		} catch (err) {
			if (turn === asked) say(t("stats.not_loaded", { error: err.message }));
			return;
		}
		// Another game or filter may have been chosen while it was on its way.
		if (turn !== asked) return;
		offerFactions(report.factions || []);
		// Nothing to narrow where nothing is narrowed and there is no game.
		const all = !chosen(faction) && !chosen(opponents);
		filters.hidden = all && !report.results.games;
		if (!report.results.games) return say(all ? t("setup.no_deals") : t("stats.no_match"));
		say("");
		body.append(...info.page.playerStats(report, info).filter(Boolean).map((part) => (ours.has(part) ? part : gameDrawn(part))));
	}

	return {
		show(next) {
			const family = (x) => x.family || x.id;
			if (!info || family(info) !== family(next)) {
				say("");
				filters.hidden = true;
				for (const f of [faction, opponents]) f.querySelector("select").value = "";
			}
			info = next;
			return load();
		},
	};
}
