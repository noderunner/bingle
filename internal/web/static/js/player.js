// A player's page: /players/{handle}. Their badges, which every account may
// see (ADR 0130), the ratings they show on a leaderboard, and their statistics
// in each game that has them, for anybody (ADR 0188). Your own page
// shows you what others see: the badges you hold, without those still
// waiting for their game to end.

import { installTopbar } from "./topbar.js";
import { installNav } from "./nav.js";
import { api, whoAmI } from "./api.js";
import { paintShelf } from "./badges.js";
import { ratingText } from "./ratings.js";
import { drawsPlayerStats, mountPlayerStats } from "./player-stats.js";
import { t, tParts } from "./i18n.js";

installNav();
installTopbar();

const handle = decodeURIComponent(window.location.pathname.split("/").filter(Boolean).pop() || "");
const title = document.getElementById("player-title");
const note = document.getElementById("player-note");
title.textContent = "@" + handle;
// The handle in a sentence: as it is, and whole in a sentence written right to left.
const handleNode = () => {
	const b = document.createElement("bdi");
	b.translate = false;
	b.textContent = "@" + handle;
	return b;
};
document.title = `${document.title.slice(0, document.title.lastIndexOf(" — "))} — @${handle}`;

function say(...parts) {
	note.replaceChildren(...parts);
	note.hidden = false;
}

function paintRatings() {
	api.playerRatings(handle)
		.then(({ ratings }) => {
			const listed = ratings.filter((r) => r.listed);
			if (!listed.length) return;
			const rows = document.getElementById("player-ratings");
			for (const r of listed) {
				const row = document.createElement("tr");
				row.dataset.family = r.family;
				for (const text of [r.name, ratingText(r.rating, r.provisional), r.won, r.drawn, r.lost]) {
					const cell = document.createElement("td");
					cell.textContent = String(text);
					row.append(cell);
				}
				rows.append(row);
			}
			document.getElementById("player-ratings-box").hidden = false;
		})
		.catch(() => {});
}

async function paintStats() {
	const { games } = await api.playerStats(handle);
	const infos = (await Promise.all(games.map((g) => api.gameDef(g.game_def_id).catch(() => null)))).filter(drawsPlayerStats);
	if (!infos.length) return;
	const select = document.getElementById("player-stats-game");
	for (const info of infos) select.append(new Option(games.find((g) => g.game_def_id === info.id).name, info.id));
	const report = mountPlayerStats(document.getElementById("player-stats"), handle);
	const show = () => report.show(infos.find((info) => info.id === select.value));
	select.addEventListener("change", show);
	document.getElementById("player-stats-box").hidden = false;
	show();
}

async function paint() {
	const me = await whoAmI().catch(() => null);
	if (!me || me.kind !== "account") {
		say(t("player.sign_in"));
		paintRatings();
		return;
	}
	let held;
	try {
		held = (await api.playerBadges(handle)).badges.filter((b) => !b.hidden);
	} catch (err) {
		say(...(err.status === 404 ? tParts("player.none", { handle: handleNode() }) : [t("player.not_loaded", { error: err.message })]));
		return;
	}
	const self = me.handle && me.handle.toLowerCase() === handle.toLowerCase();
	const mineHeld = self ? null : await api.playerBadges(me.handle).then((r) => r.badges).catch(() => []);
	if (self) say(t("player.yours"));
	document.getElementById("player-badges-box").hidden = false;
	await paintShelf(document.getElementById("player-badges"), { held, mineHeld });
	paintRatings();
}

paint();
paintStats().catch(() => {});
