// Tests that MCP keeps to the rule for a player's name that REST keeps to, and to REST's other bounds.

package app_test

import (
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
)

// restRefusal is what REST answers to a create with name: its status and words.
func restRefusal(t *testing.T, baseURL, name string) (int, string) {
	t.Helper()
	var out struct {
		Error string `json:"error"`
	}
	code := doJSON(t, "POST", baseURL+"/api/games", map[string]any{"game_def_id": "test-freeplay", "player_name": name}, &out)
	return code, out.Error
}

// dummyArgs fills every argument a tool requires, so that a refusal can only
// be for the name.
func dummyArgs(tool mcp.Tool, name string) map[string]any {
	args := map[string]any{}
	for _, req := range tool.InputSchema.Required {
		prop, _ := tool.InputSchema.Properties[req].(map[string]any)
		switch prop["type"] {
		case "number", "integer":
			args[req] = 1
		case "boolean":
			args[req] = true
		case "array":
			args[req] = []any{"a1"}
		case "object":
			args[req] = map[string]any{}
		default:
			args[req] = "x"
		}
	}
	args["player_name"] = name
	return args
}

func TestMCP_EveryToolRefusesTheNamesRESTRefuses(t *testing.T) {
	baseURL := newRESTTestServer(t)
	c := newMCPClient(t, baseURL)

	list, err := c.ListTools(t.Context(), mcp.ListToolsRequest{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var named []mcp.Tool
	for _, tool := range list.Tools {
		if _, ok := tool.InputSchema.Properties["player_name"]; ok {
			named = append(named, tool)
		}
	}
	if len(named) < 10 {
		t.Fatalf("only %d tools take a player_name", len(named))
	}

	for _, name := range []string{strings.Repeat("n", 41), strings.Repeat("é", 41), "bad\x07name", "bad\nname"} {
		status, want := restRefusal(t, baseURL, name)
		if status != 400 || !strings.HasPrefix(want, "api: player_name ") {
			t.Fatalf("REST answered %d %q to %q", status, want, name)
		}
		want = strings.TrimPrefix(want, "api: ")
		for _, tool := range named {
			res := callTool(t, c, tool.Name, dummyArgs(tool, name))
			if !res.IsError || !strings.Contains(toolErrorText(res), want) {
				t.Errorf("%s with name %q: error %v, %q; want %q", tool.Name, name, res.IsError, toolErrorText(res), want)
			}
		}
	}
}

func TestMCP_NamesOfFortyCharactersAreTaken(t *testing.T) {
	baseURL := newRESTTestServer(t)
	c := newMCPClient(t, baseURL)

	ascii, accented := strings.Repeat("n", 40), strings.Repeat("é", 40) // 80 bytes
	for _, name := range []string{ascii, accented, " " + ascii + " "} {
		if status, msg := restRefusal(t, baseURL, name); status != 200 {
			t.Errorf("REST refuses %q: %d %s", name, status, msg)
		}
	}
	var created struct {
		RoomCode string `json:"room_code"`
	}
	decodeToolResult(t, callTool(t, c, "create_game", map[string]any{"game_def_id": "test-freeplay", "player_name": ascii}), &created)
	if r := callTool(t, c, "join_game", map[string]any{"room_code": created.RoomCode, "player_name": accented}); r.IsError {
		t.Errorf("join_game with 40 multi-byte characters: %s", toolErrorText(r))
	}
}

func TestMCP_SimulateAndHintRefuseWhatRESTRefuses(t *testing.T) {
	baseURL := newRESTTestServer(t)
	c := newMCPClient(t, baseURL)

	var created struct {
		RoomCode string `json:"room_code"`
	}
	decodeToolResult(t, callTool(t, c, "create_game", map[string]any{"game_def_id": "test-freeplay", "player_name": "Agent"}), &created)
	moves := make([]string, 401)
	for i := range moves {
		moves[i] = "a1-a2"
	}

	var rest struct {
		Error string `json:"error"`
	}
	if code := doJSON(t, "POST", baseURL+"/api/games/"+created.RoomCode+"/simulate", map[string]any{"moves": moves}, &rest); code != 400 || rest.Error != "api: at most 400 moves may be simulated at once" {
		t.Fatalf("REST simulate: %d %q", code, rest.Error)
	}
	want := strings.TrimPrefix(rest.Error, "api: ")
	for tool, args := range map[string]map[string]any{
		"simulate":     {"room_code": created.RoomCode, "moves": moves},
		"suggest_move": {"room_code": created.RoomCode, "player_name": "Agent", "moves": moves},
	} {
		if res := callTool(t, c, tool, args); !res.IsError || !strings.Contains(toolErrorText(res), want) {
			t.Errorf("%s with 401 moves: %v, %q; want %q", tool, res.IsError, toolErrorText(res), want)
		}
	}
}
