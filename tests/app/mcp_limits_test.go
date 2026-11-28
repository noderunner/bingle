package app_test

// MCP's tools count towards limits of MCP's own (ADR 0165, #379): the same
// kinds as their REST twins', apart from them.

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/noderunner/bingle/internal/auth"
)

const mcpLimitsFile = `classes:
  guest: [play, join, create_game, chat_game]
  user:  [play, join, create_game, chat_game]
limits:
  guest: { create_game: 2, mcp_create_game: 3, mcp_chat: 1 }
`

func TestMCPLimitsAreTheirOwn(t *testing.T) {
	cfg := newTestConfig(t)
	cfg.Addr = "127.0.0.1:0"
	cfg.CapsFile = filepath.Join(t.TempDir(), "caps.yaml")
	if err := os.WriteFile(cfg.CapsFile, []byte(mcpLimitsFile), 0o600); err != nil {
		t.Fatal(err)
	}
	_, base := serve(t, cfg)
	args := map[string]any{"game_def_id": "tic-tac-toe", "player_name": "Ann"}

	// A guest by key: three games over MCP, a fourth refused, saying which
	// limit and when to try again.
	keyA := newGuestKey(t, base)
	c := mcpWith(t, base, map[string]string{"Authorization": "Bearer " + keyA})
	for i := 0; i < 3; i++ {
		if res := callTool(t, c, "create_game", args); res.IsError {
			t.Fatalf("game %d: %s", i+1, toolErrorText(res))
		}
	}
	res := callTool(t, c, "create_game", args)
	if !res.IsError {
		t.Fatal("a fourth game in a minute over MCP was made")
	}
	var out struct {
		Status int    `json:"status"`
		Limit  string `json:"limit"`
		Per    int    `json:"per_minute"`
		Retry  int    `json:"retry_after_seconds"`
	}
	decodeToolResult(t, res, &out)
	if out.Status != http.StatusTooManyRequests || out.Limit != auth.LimitMCPCreateGame || out.Per != 3 || out.Retry < 1 || out.Retry > 60 {
		t.Errorf("refusal: %+v (%s)", out, toolErrorText(res))
	}
	// import_game counts against the same limit.
	if res := callTool(t, c, "import_game", map[string]any{"game_def_id": "tic-tac-toe", "player_name": "Ann"}); !res.IsError {
		t.Error("import_game was not counted with create_game")
	}
	// The MCP calls took nothing from REST's count for the same guest ...
	for i := 0; i < 2; i++ {
		if code := createAs(t, keyA, base); code != http.StatusOK {
			t.Fatalf("REST game %d after MCP's: %d", i+1, code)
		}
	}
	if code := createAs(t, keyA, base); code != http.StatusTooManyRequests {
		t.Errorf("a third game over REST: %d, want 429 (REST's own limit is 2)", code)
	}
	// ... nor REST's from MCP's: another guest spends REST's, MCP's is whole.
	keyB := newGuestKey(t, base)
	for i := 0; i < 3; i++ {
		createAs(t, keyB, base)
	}
	cb := mcpWith(t, base, map[string]string{"Authorization": "Bearer " + keyB})
	if res := callTool(t, cb, "create_game", args); res.IsError {
		t.Errorf("MCP after REST's limit was spent: %s", toolErrorText(res))
	}
	// Chat has its own: one a minute here. The room need not exist for the
	// first line to be counted, only for the tool to answer.
	cc := mcpWith(t, base, map[string]string{"Authorization": "Bearer " + newGuestKey(t, base)})
	chat := map[string]any{"room_code": "ABCD", "player_name": "Ann", "text": "hi"}
	callTool(t, cc, "send_chat", chat)
	res = callTool(t, cc, "send_chat", chat)
	decodeToolResult(t, res, &out)
	if !res.IsError || out.Limit != auth.LimitMCPChat {
		t.Errorf("a second line in a minute: %+v", out)
	}
	// A caller with no key is counted by its address, as REST counts it.
	anon := mcpWith(t, base, nil)
	for i := 0; i < 3; i++ {
		if res := callTool(t, anon, "create_game", args); res.IsError {
			t.Fatalf("anonymous game %d: %s", i+1, toolErrorText(res))
		}
	}
	if res := callTool(t, mcpWith(t, base, nil), "create_game", args); !res.IsError {
		t.Error("a second anonymous client from the same address was not counted with the first")
	}
}
