package app_test

// Bot reports on the server (ADR 0184): who may make and stop one, what the
// routes answer, and that it fits the schema. What the runner does with the
// turn, the limits and a fault is internal/botreport/runner's own test.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/cpu"
)

type botReportInfo struct {
	Game    string `json:"game_def_id"`
	Status  string `json:"status"`
	CanStop bool   `json:"can_stop"`
	Kept    *struct {
		OutOfDate bool `json:"out_of_date"`
	} `json:"kept"`
}

// botReportServer is a server whose bot reports take a moment, @ana's session
// cookie there and the path of its database.
func botReportServer(t *testing.T) (a *app.App, base, ana, dbPath string) {
	t.Helper()
	cfg := newTestConfig(t)
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	registerFixtures(t, a)
	t.Cleanup(func() { _ = a.Close() })
	a.BotReports().SetSearch(8, 100)
	srv := httptest.NewServer(a.Router())
	t.Cleanup(srv.Close)
	return a, srv.URL, signedIn(t, a, srv.URL, "ana").cookie(auth.SessionCookie), cfg.DBPath
}

// fillCPUs keeps background work waiting, as live play on every CPU does, until
// release is called.
func fillCPUs(t *testing.T) (release func()) {
	t.Helper()
	var done []func()
	for range cpu.Shared().Size() {
		done = append(done, cpu.Shared().Live())
	}
	release = func() {
		for _, d := range done {
			d()
		}
	}
	t.Cleanup(release)
	return release
}

// waitBotReport waits until game's report is made.
func waitBotReport(t *testing.T, base, game string) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Minute); ; time.Sleep(50 * time.Millisecond) {
		var out struct {
			BotReport botReportInfo `json:"bot_report"`
		}
		if code := doJSON(t, "GET", base+"/api/bot-reports/"+game, nil, &out); code == 200 && out.BotReport.Status == "done" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the report of %s: %+v", game, out)
		}
	}
}

func TestBotReports_REST(t *testing.T) {
	alone(t) // it fills the CPUs every server of this process shares
	a, base, ana, _ := botReportServer(t)
	path := base + "/api/bot-reports/tic-tac-toe"

	// A guest and a token are refused, making and stopping alike; reading is
	// anybody's.
	guest := newGuestKey(t, base)
	for _, method := range []string{"POST", "DELETE"} {
		if code := doJSONAs(t, guest, method, path, nil, nil); code != http.StatusForbidden {
			t.Errorf("a guest's %s: %d, want 403", method, code)
		}
	}
	var made struct{ Token string }
	if code := doJSONMember(t, ana, "POST", base+"/auth/tokens", map[string]any{"name": "a script", "scopes": []string{"play", "create_game"}}, &made); code != http.StatusCreated {
		t.Fatalf("token: %d", code)
	}
	if code := doJSONAs(t, made.Token, "POST", path, nil, nil); code != http.StatusForbidden {
		t.Errorf("a token's report: %d, want 403", code)
	}
	var list struct {
		BotReports []botReportInfo `json:"bot_reports"`
	}
	if code := doJSONAs(t, guest, "GET", base+"/api/bot-reports", nil, &list); code != 200 || len(list.BotReports) != 0 {
		t.Errorf("a guest reads the list: %d %+v", code, list)
	}
	if code := doJSONAs(t, guest, "GET", path, nil, nil); code != http.StatusNotFound {
		t.Errorf("a report there is not: %d, want 404", code)
	}

	// A game there is not, one made with options, and a withdrawn one.
	for id, want := range map[string]int{"no-such-game": 404, "hex-9~nopie": 404, "hex-7": 400} {
		if code := doJSONMember(t, ana, "POST", base+"/api/bot-reports/"+id, nil, nil); code != want {
			t.Errorf("a report of %s: %d, want %d", id, code, want)
		}
	}

	// While people's games fill the CPUs a report waits; whoever asked may stop
	// it, and one more of theirs is refused.
	release := fillCPUs(t)
	var started botReportInfo
	if code := doJSONMember(t, ana, "POST", path, nil, &started); code != http.StatusAccepted || (started.Status != "queued" && started.Status != "running") || !started.CanStop || started.Kept != nil {
		t.Errorf("starting: %d %+v", code, started)
	}
	var refused limitBody
	if code := doJSONMember(t, ana, "POST", base+"/api/bot-reports/hex-9", nil, &refused); code != http.StatusTooManyRequests || refused.Limit != "queued_per_player" || refused.Max != 1 {
		t.Errorf("a second: %d %+v", code, refused)
	}
	ben := signedIn(t, a, base, "ben")
	if code := ben.do("DELETE", "/api/bot-reports/tic-tac-toe", nil, nil); code != http.StatusForbidden {
		t.Errorf("ben stops ana's: %d, want 403", code)
	}
	if code := doJSONMember(t, ana, "DELETE", path, nil, nil); code != http.StatusNoContent {
		t.Errorf("ana stops hers: %d", code)
	}
	if code := doJSONMember(t, ana, "DELETE", path, nil, nil); code != http.StatusNotFound {
		t.Errorf("ana stops hers again: %d, want 404", code)
	}
	release()

	// Made, and read by anybody.
	if code := doJSONMember(t, ana, "POST", path, nil, nil); code != http.StatusAccepted {
		t.Fatalf("starting again: %d", code)
	}
	waitBotReport(t, base, "tic-tac-toe")
	var got struct {
		BotReport botReportInfo `json:"bot_report"`
		Report    struct {
			Game     string         `json:"game"`
			Host     map[string]any `json:"host"`
			Findings []any          `json:"findings"`
		} `json:"report"`
		Text string `json:"text"`
	}
	if code := doJSONAs(t, guest, "GET", path, nil, &got); code != 200 || got.Report.Game != "tic-tac-toe" || got.BotReport.Kept == nil || got.BotReport.Kept.OutOfDate || !strings.Contains(got.Text, "Random games: 20") {
		t.Errorf("a guest reads it: %d %+v", code, got)
	}
	for _, k := range []string{"cpu", "go"} {
		if got.Report.Host[k] != nil {
			t.Errorf("the server says its %s", k)
		}
	}
}

// What the routes answer fits the schema.
func TestAPISchema_DescribesTheBotReportRoutes(t *testing.T) {
	a, base := membersServer(t)
	a.BotReports().SetSearch(8, 100)
	schema := apiSchema(t)
	ana := nativeMember(t, a, base, "ana", schema)
	const path = "/api/bot-reports/hex-9"
	ana.do("POST /api/bot-reports/{game}", path, nil, 202)
	waitBotReport(t, base, "hex-9")
	if rep := ana.do("GET /api/bot-reports/{game}", path, nil, 200); rep["report"] == nil || rep["text"] == "" {
		t.Errorf("the report: %v", rep)
	}
	if list := ana.do("GET /api/bot-reports", "/api/bot-reports", nil, 200); len(list["bot_reports"].([]any)) != 1 {
		t.Errorf("the listing: %v", list)
	}
	if e := schema["x-endpoints"].(map[string]any)["DELETE /api/bot-reports/{game}"].(map[string]any); len(e) != 0 {
		t.Errorf("DELETE: %v", e)
	}
}
