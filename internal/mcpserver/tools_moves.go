package mcpserver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/wire"
)

func addGetState(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("get_state",
			mcp.WithDescription("Get a game room's current position, turn, status, and move sequence number. board_state is a flat position -> top piece map; state is the complete position (full stacks bottom-to-top, reserves, ply). For a decision-ready view with legal moves use get_observation."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game to fetch state for.")),
		),
		handleGetState(mgr),
	)
}

// getStateResult is the get_state tool's result shape, from
// session.StateSnapshot — the same wire shape as GET
// /games/{code}/state's getGameStateResponse (internal/api/games.go),
// minus at_ply support (a REST-only replay convenience, not part of the
// tool table). board_state is embedded as a raw JSON object (it's already a
// JSON string from state.BoardState.MarshalJSON), not a plain string field,
// so it appears nested rather than doubly-encoded.
type getStateResult struct {
	// RealTime is set in a game played in real time.
	RealTime    *session.RealTimeSnapshot `json:"real_time,omitempty"`
	BoardState  json.RawMessage           `json:"board_state"`
	State       json.RawMessage           `json:"state,omitempty"`
	ImpulseSeat *int                      `json:"impulse_seat"`
	Status      string                    `json:"status"`
	MoveSeq     int                       `json:"move_seq"`
	WinnerSeat  *int                      `json:"winner_seat"`
	DrawnSeats  []int                     `json:"drawn_seats,omitempty"`
	AllLost     bool                      `json:"all_lost,omitempty"`
	EndReason   string                    `json:"end_reason,omitempty"`
	// DrawOfferSeat is the seat with an open draw offer (null when none).
	DrawOfferSeat *int `json:"draw_offer_seat"`
}

// handleGetState implements the get_state tool: read {"room_code"}, reject
// a blank/whitespace-only value with a tool-level error before calling
// Manager, then respond with the room's current board_state/impulse_seat/
// status/move_seq (no at_ply support, unlike REST's .../state endpoint).
// Business-logic failures (e.g. an unknown room_code, store.ErrNotFound)
// are reported as a tool-level error via mcp.NewToolResultError, not a
// transport-level error, per docs/history/plan.md section 6.10.
func handleGetState(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		roomCode, err := request.RequireString("room_code")
		if err != nil {
			return mcp.NewToolResultError("room_code is required: " + err.Error()), nil
		}
		if strings.TrimSpace(roomCode) == "" {
			return mcp.NewToolResultError("room_code is required"), nil
		}

		snapshot, err := mgr.GetState(ctx, roomCode, nil)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultStructuredOnly(getStateResult{
			RealTime:    snapshot.RealTime,
			BoardState:  json.RawMessage(snapshot.BoardState),
			State:       json.RawMessage(snapshot.State),
			ImpulseSeat: snapshot.ImpulseSeat,
			Status:      snapshot.Status,
			MoveSeq:     snapshot.MoveSeq,
			WinnerSeat:  snapshot.WinnerSeat,
			DrawnSeats:  snapshot.DrawnSeats,
			AllLost:     snapshot.AllLost,
			EndReason:   snapshot.EndReason,
		}), nil
	}
}

func addMakeMove(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("make_move",
			mcp.WithDescription("Make a move for a seated player on that player's turn. Preferred form: pass `notation` using a string from get_observation's legal_moves (e.g. Tak PTN \"a1\", \"Sc3\", \"3c3>111\"). Alternatively give a structured move (action/piece/from/to/count/path/drops), or from+to for simple piece moves. If a bot opponent replies, its moves are returned in bot_moves."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game to move in.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Display name of the player making the move (must hold the seat whose turn it currently is).")),
			mcp.WithString("notation", mcp.Description("The move in the game's notation (see get_game_info notation_help).")),
			mcp.WithString("from", mcp.Description("The position of the piece or stack to move.")),
			mcp.WithString("to", mcp.Description("The position to move that piece to, or the square to place on.")),
			mcp.WithString("action", mcp.Description("Action id, for structured moves (e.g. \"place\" or \"move\").")),
			mcp.WithString("piece", mcp.Description("Piece type to place, for structured placements (e.g. \"flat\", \"wall\", \"cap\").")),
			mcp.WithNumber("count", mcp.Description("Number of pieces to pick up from the stack, for structured stack moves.")),
			mcp.WithArray("path", mcp.Description("Squares dropped onto in order, for structured stack moves."), mcp.WithStringItems()),
			mcp.WithArray("drops", mcp.Description("Pieces dropped on each path square, for structured stack moves."), mcp.WithNumberItems()),
			mcp.WithString("aim", mcp.Description("For compound moves (Amazons): the square the follow-up shot lands on, after from/to.")),
			mcp.WithNumber("ply", mcp.Description("The ply this move was made against (from list_selections): it is refused if the game has moved on since.")),
		),
		handleMakeMove(mgr),
	)
}

// makeMoveResult is the make_move tool's result shape, from
// docs/history/plan.md section 6.10: {"move": {...}, "state": {...}} — the MCP
// equivalent of POST /games/{code}/moves' makeMoveResponse
// (internal/api/games.go). State reuses getStateResult's shape.
type makeMoveResult struct {
	Move     wire.Move      `json:"move"`
	State    getStateResult `json:"state"`
	BotMoves []wire.Move    `json:"bot_moves,omitempty"`
}

// handleMakeMove implements the make_move tool: read {"room_code",
// "player_name", "from", "to"}, reject blank/whitespace-only values with a
// tool-level error before calling Manager (same pre-validation discipline as
// handleCreateGame/handleJoinGame), then apply the move and respond with the
// resulting move/state. Business-logic failures (e.g. an illegal move,
// session.ErrGameNotActive, session.ErrNotYourImpulse, store.ErrNotFound) are
// reported as a tool-level error via mcp.NewToolResultError, not a
// transport-level error, per docs/history/plan.md section 6.10. This call goes
// through the same Manager.MakeMove REST uses, so it also triggers
// hub.publish — an open spectator WebSocket connection to the room receives
// the resulting "move" event with no extra wiring needed here.
func handleMakeMove(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		roomCode, err := request.RequireString("room_code")
		if err != nil {
			return mcp.NewToolResultError("room_code is required: " + err.Error()), nil
		}
		playerName, err := request.RequireString("player_name")
		if err != nil {
			return mcp.NewToolResultError("player_name is required: " + err.Error()), nil
		}
		if strings.TrimSpace(roomCode) == "" {
			return mcp.NewToolResultError("room_code is required"), nil
		}
		if err := session.CheckName(playerName); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		notation := strings.TrimSpace(request.GetString("notation", ""))
		action := strings.TrimSpace(request.GetString("action", ""))
		piece := strings.TrimSpace(request.GetString("piece", ""))
		count := request.GetInt("count", 0)
		path := request.GetStringSlice("path", nil)
		aim := strings.TrimSpace(request.GetString("aim", ""))

		var outcome session.MoveOutcome
		switch {
		case notation != "":
			outcome, err = mgr.PlayNotationAt(ctx, roomCode, playerName, notation, plyArg(request))
		case action != "" || piece != "" || count != 0 || len(path) > 0 || aim != "":
			mv := state.Selection{
				Action: action,
				Piece:  piece,
				From:   board.PositionID(strings.TrimSpace(request.GetString("from", ""))),
				To:     board.PositionID(strings.TrimSpace(request.GetString("to", ""))),
				Count:  count,
				Drops:  request.GetIntSlice("drops", nil),
				Aim:    board.PositionID(aim),
			}
			for _, p := range path {
				mv.Path = append(mv.Path, board.PositionID(strings.TrimSpace(p)))
			}
			outcome, err = mgr.PlayAt(ctx, roomCode, playerName, mv, plyArg(request))
		default:
			from, ferr := request.RequireString("from")
			if ferr != nil {
				return mcp.NewToolResultError("from is required (or give notation): " + ferr.Error()), nil
			}
			to, terr := request.RequireString("to")
			if terr != nil {
				return mcp.NewToolResultError("to is required (or give notation): " + terr.Error()), nil
			}
			if strings.TrimSpace(from) == "" {
				return mcp.NewToolResultError("from is required"), nil
			}
			if strings.TrimSpace(to) == "" {
				return mcp.NewToolResultError("to is required"), nil
			}
			outcome, err = mgr.MakeMove(ctx, roomCode, playerName, board.PositionID(from), board.PositionID(to))
		}
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		final := outcome
		for _, b := range outcome.BotMoves {
			final = b
		}
		var impulseSeat *int
		if !final.GameEnded {
			impulseSeat = &final.NextImpulseSeat
		}

		return mcp.NewToolResultStructuredOnly(makeMoveResult{
			Move: wire.MoveFromOutcome(outcome),
			State: getStateResult{
				BoardState:  json.RawMessage(final.BoardState),
				State:       json.RawMessage(final.State),
				ImpulseSeat: impulseSeat,
				Status:      final.Status,
				MoveSeq:     final.Plies,
				WinnerSeat:  final.WinnerSeat,
				EndReason:   final.EndReason,
			},
			BotMoves: wire.MovesFromOutcomes(outcome.BotMoves),
		}), nil
	}
}

func addGetMoves(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("get_moves",
			mcp.WithDescription("Get a game room's move history, optionally starting after a given sequence number."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game to fetch move history for.")),
			mcp.WithNumber("since_ply", mcp.Description("Only return moves after this many (a move is one impulse: the selections of a turn of several are one move); defaults to 0 (all moves).")),
		),
		handleGetMoves(mgr),
	)
}

// handleGetMoves implements the get_moves tool: read {"room_code",
// "since_ply"} (since_ply optional, defaulting to 0, i.e. all moves), reject
// a blank/whitespace-only room_code with a tool-level error before calling
// Manager, then respond with a JSON array of moves in ascending seq order.
// Always returns "[]" rather than "null" when there are no moves.
// Business-logic failures (e.g. an unknown room_code, store.ErrNotFound) are
// reported as a tool-level error via mcp.NewToolResultError, not a
// transport-level error, per docs/history/plan.md section 6.10.
func handleGetMoves(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		roomCode, err := request.RequireString("room_code")
		if err != nil {
			return mcp.NewToolResultError("room_code is required: " + err.Error()), nil
		}
		if strings.TrimSpace(roomCode) == "" {
			return mcp.NewToolResultError("room_code is required"), nil
		}

		sincePly := request.GetInt("since_ply", 0)

		records, err := mgr.ListMoves(ctx, roomCode, 0)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultStructuredOnly(wire.MovesByImpulse(records, sincePly)), nil
	}
}
