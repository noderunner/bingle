package app_test

import (
	"sync"
	"testing"
	"time"
)

// The Analysis tab makes a game's bot report: asked for, left, and read after
// coming back, then opened rather than made again by the same button, and out
// of date once a version has moved.
func TestWebBotReport_MadeLeftAndRead(t *testing.T) {
	alone(t) // it fills the CPUs every server of this process shares
	_, base, ana, dbPath := botReportServer(t)
	ctx, cancel := newChromedpContext(t, 180*time.Second)
	defer cancel()
	signInChrome(t, ctx, base, ana)
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(ctx, &mu, &jsErrors)
	open := func() {
		t.Helper()
		if err := runSteps(ctx, stepNavigate("about:blank"), stepNavigate(base+"/#analysis")); err != nil {
			t.Fatal(err)
		}
		waitScripts(t, ctx)
		waitJS(t, ctx, "the form", `document.getElementById("analysis-bot-report") !== null`, 30*time.Second)
		evalString(t, ctx, `(function () {
			var g = document.getElementById("analysis-game");
			g.value = "tic-tac-toe";
			g.dispatchEvent(new Event("change", { bubbles: true }));
			return "ok";
		})()`)
	}
	const row = `document.querySelector('#analysis-bot-reports li[data-bot-report="tic-tac-toe"]')`

	release := fillCPUs(t)
	open()
	if evalBool(t, ctx, `!document.getElementById("analysis-bot-reports").hidden`) {
		t.Error("the list of no reports is shown")
	}
	clickSel(t, ctx, "#analysis-bot-report")
	waitJS(t, ctx, "the report in the list", row+` && `+row+`.querySelector(".batch-status.running, .batch-status.queued")`, 30*time.Second)
	if got := evalString(t, ctx, row+`.querySelector(".title").textContent`); got != "Tic-Tac-Toe · Bot Report" {
		t.Errorf("its title is %q", got)
	}
	// One more is refused, and the form says why; this one can be stopped.
	evalString(t, ctx, `document.getElementById("analysis-game").value = "hex-9"`)
	clickSel(t, ctx, "#analysis-bot-report")
	waitJS(t, ctx, "the refusal", `document.getElementById("analysis-error").textContent.includes("queued_per_player")`, 30*time.Second)
	clickSel(t, ctx, "#analysis-bot-reports [data-stop-report]")
	waitJS(t, ctx, "the stopped report gone", `!`+row, 30*time.Second)
	evalString(t, ctx, `document.getElementById("analysis-game").value = "tic-tac-toe"`)
	clickSel(t, ctx, "#analysis-bot-report")
	waitJS(t, ctx, "the report again", row, 30*time.Second)

	// Left, and come back to.
	release()
	if err := runSteps(ctx, stepNavigate("about:blank")); err != nil {
		t.Fatal(err)
	}
	waitBotReport(t, base, "tic-tac-toe")
	open()
	waitJS(t, ctx, "the finished report", row+` && `+row+`.querySelector(".batch-status.done")`, 30*time.Second)
	// The button opens it rather than making another.
	clickSel(t, ctx, "#analysis-bot-report")
	waitJS(t, ctx, "the report's numbers", row+`.querySelector(".bot-report-text")?.textContent.includes("Random games: 20")`, 30*time.Second)
	if !evalBool(t, ctx, row+`.querySelector(".bot-report-findings") && `+row+`.querySelector(".bot-report-text").lang === "en"`) {
		t.Error("the report has no findings, or does not say it is English")
	}
	if evalBool(t, ctx, `document.documentElement.scrollWidth > document.documentElement.clientWidth`) {
		t.Error("the page scrolls sideways")
	}
	shot(t, ctx, "bot-report", func(b *[]byte) error { return runSteps(ctx, stepScreenshot(b)) })
	if err := runSteps(ctx, stepViewport(390, 844)); err != nil {
		t.Fatal(err)
	}
	if evalBool(t, ctx, `document.documentElement.scrollWidth > document.documentElement.clientWidth`) {
		t.Error("the page scrolls sideways on a phone")
	}
	shot(t, ctx, "bot-report-phone", func(b *[]byte) error { return runSteps(ctx, stepScreenshot(b)) })
	if err := runSteps(ctx, stepViewport(1200, 900)); err != nil {
		t.Fatal(err)
	}

	// Out of date once the engine has moved; Make Again makes it new.
	db, err := openServerDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE bot_reports SET engine = '0.1.0'`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	open()
	waitJS(t, ctx, "a report out of date", row+` && `+row+`.querySelector(".batch-status").textContent === "Out of date"`, 30*time.Second)
	clickSel(t, ctx, "#analysis-bot-reports [data-open-report]")
	waitJS(t, ctx, "the old report", row+`.querySelector(".bot-report-text")`, 30*time.Second)
	clickSel(t, ctx, "#analysis-bot-reports [data-make-report]")
	waitJS(t, ctx, "the report made again", row+`.querySelector(".batch-status")?.textContent === "Finished"`, 90*time.Second)

	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("uncaught JS exceptions: %v", jsErrors)
	}
}

// Without run_batch there is a report to read and no way to make one.
func TestWebBotReport_AGuestReads(t *testing.T) {
	_, base, ana, _ := botReportServer(t)
	if code := doJSONMember(t, ana, "POST", base+"/api/bot-reports/tic-tac-toe", nil, nil); code != 202 {
		t.Fatalf("making it: %d", code)
	}
	waitBotReport(t, base, "tic-tac-toe")
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	if err := runSteps(ctx, stepNavigate(base+"/#analysis")); err != nil {
		t.Fatal(err)
	}
	waitScripts(t, ctx)
	waitJS(t, ctx, "the report", `document.querySelector("#analysis-bot-reports [data-open-report]")`, 30*time.Second)
	clickSel(t, ctx, "#analysis-bot-reports [data-open-report]")
	waitJS(t, ctx, "its numbers", `document.querySelector(".bot-report-text")`, 30*time.Second)
	if evalBool(t, ctx, `document.getElementById("analysis-bot-report") || document.querySelector("[data-make-report], [data-stop-report]")`) {
		t.Error("a guest is offered what is an account's")
	}
}
