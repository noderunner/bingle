// The quick setup page (ADR 0151): the section for this computer's platform comes first, and
// each section's download is the player's own copy (ADR 0174).

import { downloadsWithSetup, platform } from "./client-setup.js";

const page = document.getElementById("quick-setup");
if (page) {
	const mine = page.querySelector(`.quick-platform[data-platform="${platform()}"]`);
	if (mine) {
		mine.classList.add("current");
		page.querySelector("h1").after(mine);
	}
	downloadsWithSetup(page);
}
