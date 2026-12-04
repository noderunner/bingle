// Single elimination through the API and on the tournament's page.

package app_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/session"
)

func TestElimination_FormPageAndAPI(t *testing.T) {
	a, base := membersServer(t)
	org := administrator(t, a, base, "org")
	players := map[string]*browser{}
	for _, name := range []string{"ana", "bea", "cyd"} {
		players[name] = member(t, a, base, name)
	}

	body := cupBody()
	body["format"], body["games_per_pairing"] = "elimination", 1
	body["rounds"] = 2
	if code := org.do("POST", "/api/tournaments", body, nil); code != http.StatusBadRequest {
		t.Errorf("rounds of its own: %d, want 400", code)
	}
	delete(body, "rounds")
	var d session.TournamentDetail
	if code := org.do("POST", "/api/tournaments", body, &d); code != http.StatusCreated || d.Bracket != nil {
		t.Fatalf("making one: %d %+v", code, d.Bracket)
	}
	path := fmt.Sprintf("/api/tournaments/%d", d.ID)

	// The form has the format, and no rounds for it.
	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
	signInChrome(t, ctx, base, org.cookie(auth.SessionCookie))
	page := fmt.Sprintf("%s/tournament/%d", base, d.ID)
	if err := runSteps(ctx, stepViewport(390, 800), stepNavigate(page)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the draft", `document.getElementById("t-edit") !== null`, 15*time.Second)
	if !evalBool(t, ctx, `document.getElementById("tournament-settings").textContent.includes("Single elimination")`) {
		t.Error("the settings do not name the format")
	}
	clickSel(t, ctx, "#t-edit")
	waitJS(t, ctx, "the form", `document.getElementById("t-format") && document.getElementById("t-format").value === "elimination" && document.getElementById("t-rounds").closest(".field").hidden`, 10*time.Second)
	clickSel(t, ctx, "#t-save")
	waitJS(t, ctx, "the draft again", `document.getElementById("t-edit") !== null`, 10*time.Second)

	if code := org.do("POST", path+"/open", nil, nil); code != 200 {
		t.Fatalf("opening: %d", code)
	}
	for name, p := range players {
		if code := p.do("POST", path+"/enter", nil, nil); code != 200 {
			t.Fatalf("%s enters: %d", name, code)
		}
	}
	if code := org.do("POST", path+"/start", nil, &d); code != 200 || len(d.Bracket) != 2 || len(d.Bracket[0].Matches) != 2 {
		t.Fatalf("starting: %d %+v", code, d.Bracket)
	}
	var g session.TournamentGameInfo
	for _, line := range d.Games[0].Games {
		if line.RoomCode != "" {
			g = line
		}
	}
	loser := players[g.Second]
	if code := loser.do("POST", "/api/games/"+g.RoomCode+"/resign", map[string]any{"player_name": g.Second}, nil); code != 200 {
		t.Fatalf("resigning: %d", code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for d.CurrentRound != 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		loser.do("GET", path, nil, &d)
	}
	if d.CurrentRound != 2 || !d.You.Out || d.Bracket[1].Matches[0].First == "" || d.Bracket[1].Matches[0].Second == "" {
		t.Fatalf("the final: %+v %+v", d.You, d.Bracket)
	}
	if code := loser.do("POST", path+"/leave", nil, nil); code != http.StatusConflict {
		t.Errorf("leaving when out: %d, want 409", code)
	}

	// The loser's page has nothing to withdraw from, and no points.
	lctx, lcancel := newChromedpContext(t, 60*time.Second)
	defer lcancel()
	signInChrome(t, lctx, base, loser.cookie(auth.SessionCookie))
	if err := runSteps(lctx, stepViewport(390, 800), stepNavigate(page)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, lctx, "the standings", `document.querySelectorAll("#tournament-standings tbody tr").length === 3`, 15*time.Second)
	if evalBool(t, lctx, `document.getElementById("t-leave") !== null`) {
		t.Error("a player who is out is offered Withdraw")
	}
	if got := evalString(t, lctx, `[...document.querySelectorAll("#tournament-standings th")].map((x) => x.textContent).join(",")`); got != ",Player,Won,Drawn,Lost" {
		t.Errorf("the columns: %q", got)
	}
	if evalBool(t, lctx, `/\bnull\b/.test(document.getElementById("tournament-page").innerText)`) {
		t.Error("an empty part of the page reads null")
	}
	if evalBool(t, lctx, `document.documentElement.scrollWidth > document.documentElement.clientWidth + 1`) {
		t.Error("the page scrolls sideways on a phone")
	}

	// Whoever is still in may withdraw.
	if err := runSteps(ctx, stepNavigate(page)); err != nil {
		t.Fatal(err)
	}
	if code := players[g.First].do("POST", path+"/leave", nil, &d); code != 200 || d.Status != "finished" || d.Standings[0].Place != 1 || d.Standings[2].Handle != g.Second || d.Standings[2].Place != 3 {
		t.Errorf("withdrawing from the final: %d %+v", code, d.Standings)
	}
}

// The bracket on the page: a column a round, which mirrors in a language written from
// the right, and scrolls inside itself on a phone rather than the page.
func TestElimination_TheBracket(t *testing.T) {
	a, base := membersServer(t)
	org := administrator(t, a, base, "org")
	players := map[string]*browser{}
	for _, name := range []string{"ana", "bea", "cyd", "dia", "eve", "fay"} {
		players[name] = member(t, a, base, name)
	}
	body := cupBody()
	body["format"], body["games_per_pairing"] = "elimination", 1
	var d session.TournamentDetail
	if code := org.do("POST", "/api/tournaments", body, &d); code != http.StatusCreated {
		t.Fatalf("making one: %d", code)
	}
	path := fmt.Sprintf("/api/tournaments/%d", d.ID)
	if code := org.do("POST", path+"/open", nil, nil); code != 200 {
		t.Fatalf("opening: %d", code)
	}
	for name, p := range players {
		if code := p.do("POST", path+"/enter", nil, nil); code != 200 {
			t.Fatalf("%s enters: %d", name, code)
		}
	}
	if code := org.do("POST", path+"/start", nil, &d); code != 200 {
		t.Fatalf("starting: %d", code)
	}
	// Round 1's first match goes to the worse seed.
	g := d.Games[0].Games[0]
	for _, line := range d.Games[0].Games {
		if line.RoomCode != "" {
			g = line
			break
		}
	}
	if code := players[g.Second].do("POST", "/api/games/"+g.RoomCode+"/resign", map[string]any{"player_name": g.Second}, nil); code != 200 {
		t.Fatalf("resigning: %d", code)
	}
	page := fmt.Sprintf("%s/tournament/%d", base, d.ID)

	ctx, cancel := newChromedpContext(t, 90*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepViewport(1280, 900), stepNavigate(page)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the bracket", `document.querySelectorAll("#tournament-bracket .bracket-round").length === 3 && document.querySelector('#tournament-bracket .bracket-player.won[data-handle="`+g.First+`"]') !== null`, 15*time.Second)
	if got := evalString(t, ctx, `[...document.querySelectorAll("#tournament-bracket h3")].map((x) => x.textContent).join(",")`); got != "Round 1,Semi-finals,Final" {
		t.Errorf("the rounds: %q", got)
	}
	if got := evalString(t, ctx, `String(document.querySelectorAll('#tournament-bracket [data-round="1"] .bracket-match').length) + " " + [...document.querySelectorAll('#tournament-bracket [data-round="1"] .bracket-player')].filter((x) => x.textContent === "bye").length`); got != "4 2" {
		t.Errorf("round 1's matches and byes: %q", got)
	}
	// The winner is in the semi-final, with their seed.
	if !evalBool(t, ctx, `document.querySelector('#tournament-bracket [data-round="2"] .bracket-player[data-handle="`+g.First+`"] .bracket-seed').textContent !== ""`) {
		t.Error("the winner has not gone through")
	}
	if !evalBool(t, ctx, `(() => { const r = [...document.querySelectorAll("#tournament-bracket .bracket-round")].map((x) => x.getBoundingClientRect()); return r[0].right <= r[1].left && r[1].right <= r[2].left; })()`) {
		t.Error("the rounds do not run from left to right")
	}
	shot(t, ctx, "bracket-desktop", func(b *[]byte) error { return runSteps(ctx, stepViewportScreenshot(b)) })

	if err := runSteps(ctx, stepViewport(390, 844), stepNavigate(page)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the bracket on a phone", `document.querySelectorAll("#tournament-bracket .bracket-round").length === 3`, 15*time.Second)
	if evalBool(t, ctx, `document.documentElement.scrollWidth > document.documentElement.clientWidth + 1`) {
		t.Error("the page scrolls sideways on a phone")
	}
	if !evalBool(t, ctx, `(() => { const b = document.getElementById("tournament-bracket"); return b.scrollWidth > b.clientWidth; })()`) {
		t.Error("the bracket does not scroll inside itself on a phone")
	}
	shot(t, ctx, "bracket-phone", func(b *[]byte) error {
		return runSteps(ctx, stepEval(`document.getElementById("tournament-bracket").scrollIntoView(); true`), stepViewportScreenshot(b))
	})

	if err := runSteps(ctx, stepViewport(1280, 900), stepEval(`document.cookie = "bingle_lang=ar; path=/"; true`), stepNavigate(page)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the bracket in Arabic", `document.documentElement.dir === "rtl" && document.querySelectorAll("#tournament-bracket .bracket-round").length === 3`, 15*time.Second)
	if !evalBool(t, ctx, `(() => { const r = [...document.querySelectorAll("#tournament-bracket .bracket-round")].map((x) => x.getBoundingClientRect()); return r[0].left >= r[1].right && r[1].left >= r[2].right; })()`) {
		t.Error("the rounds do not run from the right")
	}
	// A handle reads as it is written, @ first, on a page written from the right.
	if !evalBool(t, ctx, `(() => { const s = document.querySelector("#tournament-bracket .bracket-handle bdi"); const r = document.createRange(); r.setStart(s.firstChild, 0); r.setEnd(s.firstChild, 1); return r.getBoundingClientRect().right <= s.getBoundingClientRect().left + s.getBoundingClientRect().width / 2; })()`) {
		t.Error("a handle's @ is not at its start")
	}
	shot(t, ctx, "bracket-rtl", func(b *[]byte) error { return runSteps(ctx, stepViewportScreenshot(b)) })
}
