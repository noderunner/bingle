package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/wire"
)

func registerTools(s *server.MCPServer, mgr *session.Manager) {
	addListGameDefs(s, mgr)
	addCreateGame(s, mgr)
	addJoinGame(s, mgr)
	addGetState(s, mgr)
	addMakeMove(s, mgr)
	addListSelections(s, mgr)
	addGetMoves(s, mgr)
}

func addListGameDefs(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("list_game_defs",
			mcp.WithDescription("List every registered game definition available to create a room for."),
		),
		handleListGameDefs(mgr),
	)
}

// handleListGameDefs implements the list_game_defs tool: no args, respond
// with every registered game definition's id/name/seats_required.
func handleListGameDefs(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		defs := mgr.ListGameDefs(ctx)

		return mcp.NewToolResultStructuredOnly(wire.GameDefs(defs)), nil
	}
}

func addCreateGame(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("create_game",
			mcp.WithDescription("Create a new game room for a given game definition, seating the caller as its creator."),
			mcp.WithString("game_def_id", mcp.Required(), mcp.Description("ID of the game definition to create a room for (see list_game_defs).")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Display name of the player creating the room.")),
			mcp.WithNumber("seat", mcp.Description("Seat to take (default 1). In most games seat 1 moves first.")),
			mcp.WithString("opponent", mcp.Description("Optional built-in bot to fill the other seat(s) and start immediately: one of the ids from list_bots (random, tactical, minimax, mcts). Omit to wait for a human or another agent to join.")),
			mcp.WithArray("also_seats", mcp.Description("Optional seats, besides yours, that you play too (a game against yourself): each is a player of its own named \"<you> · <faction or color>\"."), mcp.WithNumberItems()),
			mcp.WithNumber("move_time_seconds", mcp.Description("Optional per-move time limit in seconds; a player who runs out of time loses. Omit or 0 for no limit.")),
			mcp.WithArray("clock_seconds", mcp.Description("Optional game clock (a chess clock) instead of a per-move limit, for a game of two seats or more: the seconds each seat starts with, in seat order (they may differ for handicap play). A player whose clock runs out forfeits at two seats; at three or more a tactical bot takes the seat for good, and the game goes on."), mcp.WithNumberItems()),
			mcp.WithNumber("clock_increment_seconds", mcp.Description("Optional seconds added to a player's clock each time they hand the turn on. Needs clock_seconds. Omit or 0 for none.")),
			mcp.WithBoolean("real_time", mcp.Description("Play in real time: the players are expected to stay until the game ends. With no clock and no time per move, a slow player is warned, then the table is, and another connected player may have a bot play the turn.")),
			mcp.WithNumber("first_warning_seconds", mcp.Description("With real_time: seconds before the slow player is warned (30 to 3600; 120 if omitted).")),
			mcp.WithNumber("second_warning_seconds", mcp.Description("With real_time: seconds after that before the table is told and a bot is on offer (30 to 3600; 300 if omitted).")),
			mcp.WithBoolean("rated", mcp.Description("Make the game move both players' ratings when it ends. It takes two accounts, a game of two seats and the same clock for both; Auto-Play is off. Using an outside engine in a rated game is against the rules.")),
			mcp.WithString("card_set", mcp.Description("Optional themed set of cards for everybody at the table, in a game with a standard deck (get_game_info: cards.standard): ancient, amphibians, fantasy, lovecraftian, atomic or classic-extended. It changes how the cards look, never the notation. Omit for the game's own cards.")),
			mcp.WithBoolean("lobby", mcp.Description("Wait in a lobby until the host starts the game (start_game), even with every seat filled: other players join (with a seat of their choice), add bots and chat first.")),
			mcp.WithObject("options", mcp.Description("Setup choices of games that offer them (see get_game_info \"options\"; a multi-choice option takes a list of its choice ids, as a list of neutral units would). Cthulhu Wars: {\"factions\": [\"gc\",\"cc\",\"bg\",\"ys\",\"ww\"] (one per seat, in seat order), \"high-priests\": true}.")),
			mcp.WithString("start_tps", mcp.Description("Optional starting position in TPS (Tak) instead of the standard start; the TPS says who moves first. For puzzles and endgame practice.")),
			mcp.WithObject("start_state", mcp.Description("Optional starting position as a position document (the `state` object of an observation), for any game. Use start_seat to say who moves first.")),
			mcp.WithNumber("start_seat", mcp.Description("With start_state: the seat that moves first (default: the game's first seat).")),
			mcp.WithString("seed", mcp.Description("Optional, for a game of patience (get_game_info: seeded): the seed to deal from, a whole number. The same seed deals the same cards, so a finished game's seed plays its deal again. Such a game keeps no best score and earns no quick-win badge. Omit for a new deal.")),
		),
		handleCreateGame(mgr),
	)
}

// createGameResult is the create_game tool's result shape, from
// session.CreateGameResult — the same wire shape as POST /api/games's
// createGameResponse (internal/api/games.go).
type createGameResult struct {
	RoomCode string      `json:"room_code"`
	Seat     int         `json:"seat"`
	Color    string      `json:"color"`
	Status   string      `json:"status"`
	BotMoves []wire.Move `json:"bot_moves,omitempty"`
}

// handleCreateGame implements the create_game tool: read {"game_def_id",
// "player_name"}, reject blank/whitespace-only values with a tool-level
// error before calling Manager (same pre-validation discipline as REST'S
// handleCreateGame), then create the game and respond with its
// room_code/seat/color/status. Business-logic failures (e.g. an unknown
// game_def_id, session.ErrGameDefNotFound) are reported as a tool-level
// error via mcp.NewToolResultError, not a transport-level error, per
// docs/history/plan.md section 6.10.
func handleCreateGame(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		gameDefID, err := request.RequireString("game_def_id")
		if err != nil {
			return mcp.NewToolResultError("game_def_id is required: " + err.Error()), nil
		}
		playerName, err := request.RequireString("player_name")
		if err != nil {
			return mcp.NewToolResultError("player_name is required: " + err.Error()), nil
		}

		if strings.TrimSpace(gameDefID) == "" {
			return mcp.NewToolResultError("game_def_id is required"), nil
		}
		if err := session.CheckName(playerName); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		result, err := mgr.CreateGameWithOptions(ctx, session.CreateOptions{
			GameDefID:   gameDefID,
			CreatorName: playerName,
			Seat:        request.GetInt("seat", 0),
			Opponent:    strings.TrimSpace(request.GetString("opponent", "")),
			Also:        intsArg(request.GetArguments()["also_seats"]),

			MoveTimeSeconds:       request.GetInt("move_time_seconds", 0),
			ClockSeconds:          intsArg(request.GetArguments()["clock_seconds"]),
			ClockIncrementSeconds: request.GetInt("clock_increment_seconds", 0),
			RealTime:              realTimeArg(request),
			Rated:                 request.GetBool("rated", false),
			CardSet:               strings.TrimSpace(request.GetString("card_set", "")),
			Lobby:                 request.GetBool("lobby", false),
			Options:               optionsArg(request.GetArguments()["options"]),

			StartTPS:   strings.TrimSpace(request.GetString("start_tps", "")),
			StartState: startStateArg(request.GetArguments()["start_state"]),
			StartSeat:  request.GetInt("start_seat", 0),
			Seed:       strings.TrimSpace(request.GetString("seed", "")),
		})
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		// An AI client answers each reaction window itself: nothing is passed
		// for it unless it asks (set_reactions).
		_ = mgr.AskEveryReaction(ctx, result.RoomCode, playerName)

		return mcp.NewToolResultStructuredOnly(createGameResult{
			RoomCode: result.RoomCode,
			Seat:     result.Seat,
			Color:    result.Color,
			Status:   result.Status,
			BotMoves: wire.MovesFromOutcomes(result.BotMoves),
		}), nil
	}
}

// intsArg reads a list of numbers.
func intsArg(v any) []int {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []int
	for _, x := range list {
		if f, ok := x.(float64); ok {
			out = append(out, int(f))
		}
	}
	return out
}

// optionsArg reads the options argument: an object, or the same object as a
// JSON string.
func optionsArg(v any) map[string]any {
	switch t := v.(type) {
	case map[string]any:
		return t
	case string:
		var m map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(t)), &m); err == nil {
			return m
		}
	}
	return nil
}

// startStateArg turns a start_state argument — a position object, or the same
// document as a JSON string — into the JSON text the session layer parses.
func startStateArg(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

// realTimeArg reads the real-time arguments of create_game (nil when not asked for).
func realTimeArg(request mcp.CallToolRequest) *session.RealTimeSettings {
	if !request.GetBool("real_time", false) {
		return nil
	}
	return &session.RealTimeSettings{
		FirstWarningSeconds:  request.GetInt("first_warning_seconds", 0),
		SecondWarningSeconds: request.GetInt("second_warning_seconds", 0),
	}
}

func addJoinGame(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("join_game",
			mcp.WithDescription("Join an existing game room as a player (taking a seat) or a spectator (read-only)."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game to join.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Display name of the player/spectator joining.")),
			mcp.WithString("role", mcp.Description(`Either "player" or "spectator"; defaults to "player" if omitted.`)),
			mcp.WithString("seat_code", mcp.Description("The six-digit seat code of an invite-only game, which its creator sends with the link: needed to take an open seat there unless you made the game or were invited to it.")),
		),
		handleJoinGame(mgr),
	)
}

// joinGameResult is the join_game tool's result shape, from
// session.JoinResult — the same wire shape as POST /games/{code}/join's
// joinGameResponse (internal/api/games.go). Seat/Color are tagged omitempty
// so a spectator's result (Seat == 0, Color == "") genuinely omits those
// keys rather than sending zero values.
type joinGameResult struct {
	Role   string `json:"role"`
	Seat   int    `json:"seat,omitempty"`
	Color  string `json:"color,omitempty"`
	Status string `json:"status"`
}

// handleJoinGame implements the join_game tool: read {"room_code",
// "player_name", "role"}, reject blank/whitespace-only room_code/player_name
// with a tool-level error before calling Manager, resolve role (blank/
// omitted defaults to "player"; anything other than "player"/"spectator" is
// a tool-level error), then join the room and respond with the resulting
// role/seat/color/status. Business-logic failures (e.g. an unknown
// room_code, session.ErrSeatsFull) are reported as a tool-level error via
// mcp.NewToolResultError, not a transport-level error, per docs/history/plan.md
// section 6.10.
func handleJoinGame(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		roomCode, err := request.RequireString("room_code")
		if err != nil {
			return mcp.NewToolResultError("room_code is required: " + err.Error()), nil
		}
		playerName, err := request.RequireString("player_name")
		if err != nil {
			return mcp.NewToolResultError("player_name is required: " + err.Error()), nil
		}
		rawRole := request.GetString("role", "")
		seatCode := request.GetString("seat_code", "")

		if strings.TrimSpace(roomCode) == "" {
			return mcp.NewToolResultError("room_code is required"), nil
		}
		if err := session.CheckName(playerName); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		var role session.Role
		switch strings.TrimSpace(rawRole) {
		case "", string(session.RolePlayer):
			role = session.RolePlayer
		case string(session.RoleSpectator):
			role = session.RoleSpectator
		default:
			return mcp.NewToolResultError(fmt.Sprintf("invalid role %q", rawRole)), nil
		}

		result, err := mgr.JoinGameAt(ctx, roomCode, playerName, role, 0, seatCode)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if result.Role == session.RolePlayer {
			_ = mgr.AskEveryReaction(ctx, roomCode, playerName)
		}

		return mcp.NewToolResultStructuredOnly(joinGameResult{
			Role:   string(result.Role),
			Seat:   result.Seat,
			Color:  result.Color,
			Status: result.Status,
		}), nil
	}
}
