package app_test

import (
	"testing"
	"time"
)

// What a guide folds away (::: details) is found by the rules window's search,
// and choosing such a result opens the part it is in and goes there. So does a
// link to a heading in one. What is in plain sight opens nothing.
func TestWebRules_AFoundPlaceInAFoldedPartIsOpened(t *testing.T) {
	baseURL := newRESTTestServer(t)
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepNavigate(baseURL+"/")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the page", `document.readyState === "complete"`, 15*time.Second)
	script := `(async () => {
		const { showRules } = await import("/static/js/rules.js");
		const filler = "A line of rules.\n\n".repeat(80);
		const tabs = [
			{ id: "one", title: "One", markdown: "# One\n\n[Over there](tab:two#hidden-heading)\n\n" + filler },
			{ id: "two", title: "Two", markdown: "# Two\n\nThe heron stands.\n\n" + filler + [
				"## Birds",
				"",
				"The kestrel hovers.",
				"",
				"::: details Questions (1)",
				"Does the kestrel sing? The bittern booms.",
				"",
				"::: details More",
				"The nightjar churrs.",
				":::",
				":::",
				"",
				"1. A dipper",
				"",
				"   ::: details Its nest",
				"   Behind a waterfall.",
				"   :::",
				"",
				"::: details Another",
				"### Hidden heading",
				"",
				"The wryneck twists.",
				":::",
				"",
				filler,
			].join("\n") },
		];
		const real = window.fetch;
		window.fetch = (u, o) => String(u).endsWith("/guide") ? Promise.resolve(new Response(JSON.stringify({ tabs }), { headers: { "Content-Type": "application/json" } })) : real(u, o);
		const info = { id: "made-up", name: "Made up", seats: [], pieces: [] };
		const out = [];
		const open = () => [...document.querySelectorAll("#rules-dialog details[open] > summary")].map((s) => s.textContent).join(", ");
		// What is at the top of the window's text, give or take a line.
		const atTop = (el) => {
			const body = document.querySelector("#rules-dialog .rules-body");
			return Math.abs(el.getBoundingClientRect().top - body.getBoundingClientRect().top) < 40;
		};
		const opened = async (name, wantOpen, top, act) => {
			await showRules(info, { tab: "one" });
			document.querySelector("#rules-dialog .rules-body").style.scrollBehavior = "auto";
			act();
			await new Promise((r) => requestAnimationFrame(() => setTimeout(r, 0)));
			if (document.getElementById("rules-panel-two").hidden) out.push(name + ": the page is not shown");
			if (open() !== wantOpen) out.push(name + ": open are [" + open() + "], want [" + wantOpen + "]");
			const el = top();
			if (!atTop(el)) out.push(name + ": what was asked for is not at the top");
			const gone = new Promise((r) => window.addEventListener("popstate", r, { once: true }));
			document.getElementById("rules-dialog").close();
			await gone;
		};
		const searched = (q) => () => {
			const box = document.getElementById("rules-search");
			box.value = q;
			box.dispatchEvent(new Event("input"));
			const hits = document.querySelectorAll("#rules-results .rules-hit");
			if (hits.length !== 1) out.push(q + ": " + hits.length + " results, want 1");
			hits[0].click();
		};
		const summary = (title) => () => [...document.querySelectorAll("#rules-panel-two summary")].find((s) => s.textContent === title);
		const heading = (id) => () => document.getElementById("rules-two-md-" + id);
		await opened("in plain sight", "", heading("birds"), searched("hovers"));
		await opened("in plain sight first", "", heading("birds"), searched("kestrel"));
		await opened("in a folded part", "Questions (1)", summary("Questions (1)"), searched("bittern"));
		await opened("in a part of a part", "Questions (1), More", summary("More"), searched("nightjar"));
		await opened("in a list", "Its nest", summary("Its nest"), searched("waterfall"));
		await opened("a link to a folded heading", "Another", heading("hidden-heading"), () => document.querySelector("#rules-panel-one a").click());
		window.fetch = real;
		return out.join("\n") || "ok";
	})()`
	if got := evalStringAwait(t, ctx, script); got != "ok" {
		t.Errorf("the rules window:\n%s", got)
	}
}
