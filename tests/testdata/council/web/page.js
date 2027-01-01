// Council's page script (tests/testdata/council): one part, so the tests see
// a game's own script loaded and asked (ADR 0124).

import { s } from "/static/js/util.js";
import { gameLink, number, resultsSection, seriesPaints, statsFigures, statsLines, statsSection } from "/static/js/player-stats.js";

/** The games list's picture: four houses round a hall. */
export function listIcon() {
	const svg = s("svg", { viewBox: "0 0 100 100", role: "img", "aria-label": "Council: four houses round a hall", class: "council-icon" });
	svg.append(s("rect", { x: 30, y: 30, width: 40, height: 40, fill: "#d8c9a3" }));
	for (const [x, y, c] of [[50, 12, "#c62f2f"], [88, 50, "#2f5fc6"], [50, 88, "#2f8f4f"], [12, 50, "#d0a020"]]) {
		svg.append(s("circle", { cx: x, cy: y, r: 9, fill: c }));
	}
	return svg;
}

/**
 * A layer of the map for the options window beside its names and units, off
 * until the player turns it on: the tests' vehicle for a game's own layers.
 */
export function mapLayers() {
	return [{ id: "council-claims", label: "Claims", on: false }];
}

const HOUSES = { crow: ["Crow", "#c62f2f"], stag: ["Stag", "#2f5fc6"], wolf: ["Wolf", "#2f8f4f"], ram: ["Ram", "#d0a020"], owl: ["Owl", "#e8e4da"] };

/** What a house is called, and its paint. */
export const pickName = (key) => (HOUSES[key] || [key])[0];
export const pickColor = (key) => (HOUSES[key] || [])[1];

/**
 * A player's statistics: the claims they made, and the most in a game, with a chart of made-up rounds, then what any game's
 * report has.
 */
export function playerStats(report, info) {
	const { claims, most } = report.stats;
	const lines = [
		{ label: "Made", paint: () => seriesPaints[0], points: [[1, claims, 14], [2, claims + 2, 2], [3, claims + 9, 1]] },
		{ label: "Lost", paint: () => seriesPaints[1], points: [[1, 0, 1]] },
		{ label: "Never", paint: () => "red", points: [] },
	];
	return [statsSection("Claims", statsFigures([["Made", number(claims)], ["Most in a game", gameLink(most.room, number(most.claims))]]), statsLines(lines)), resultsSection(report, info)];
}
