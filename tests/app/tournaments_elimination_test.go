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
