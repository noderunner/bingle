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

func registerPlayTools(s *server.MCPServer, mgr *session.Manager) {
	addGetGameInfo(s, mgr)
	addGetGameGuide(s, mgr)
	addAddBot(s, mgr)
	addListTournaments(s, mgr)
	addGetTournament(s, mgr)
	addEnterTournament(s, mgr)
	addCheckInTournament(s, mgr)
	addLeaveTournament(s, mgr)
	addGetLeaderboard(s, mgr)
	addGetBadges(s, mgr)
	addListBadges(s, mgr)
	addListBots(s, mgr)
	addGetObservation(s, mgr)
	addUndoMove(s, mgr)
	addResign(s, mgr)
	addAutoPlayImpulse(s, mgr)
	addVoteKick(s, mgr)
	addDraw(s, mgr)
	addSuggestMove(s, mgr)
	addImportGame(s, mgr)
	addSimulate(s, mgr)
	addExportGame(s, mgr)
}

func requireRoomAndPlayer(request mcp.CallToolRequest) (room, player string, errRes *mcp.CallToolResult) {
	room, err := request.RequireString("room_code")
	if err != nil || strings.TrimSpace(room) == "" {
		return "", "", mcp.NewToolResultError("room_code is required")
	}
	player, err = request.RequireString("player_name")
	if err != nil {
		return "", "", mcp.NewToolResultError(session.ErrNameRequired.Error())
	}
	// The rule is the session's, the one REST keeps to as well.
	if err := session.CheckName(player); err != nil {
		return "", "", mcp.NewToolResultError(err.Error())
	}
	return room, player, nil
}

func addGetObservation(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("get_observation",
			mcp.WithDescription("Get everything needed to choose a move in one call: a text rendering of the board, the position (stacks/reserves), whose turn it is, and — when it is your turn — the exact list of legal moves in notation. After the game ends it reports the result and a reward (+1 win, -1 loss, 0 draw) from your seat."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Your player name (whose perspective to report).")),
		),
		handleGetObservation(mgr),
	)
}

func handleGetObservation(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		o, err := mgr.Observe(ctx, room, player)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		res := wire.ObservationFromSession(o)

		var b strings.Builder
		fmt.Fprintf(&b, "%s — room %s — status: %s\n", o.GameDefID, o.RoomCode, o.Status)
		switch {
		case o.Seat == 0:
			b.WriteString("You are not seated (spectating).\n")
		case o.Done:
			fmt.Fprintf(&b, "Game over — you are seat %d (%s): %s", o.Seat, o.Color, orDash(o.Result))
			if o.EndReason != "" {
				fmt.Fprintf(&b, " by %s", o.EndReason)
			}
			b.WriteString(".\n")
		case o.YourImpulse:
			fmt.Fprintf(&b, "You are seat %d (%s) — YOUR TURN (move %d).\n", o.Seat, o.Color, o.MoveSeq+1)
		default:
			fmt.Fprintf(&b, "You are seat %d (%s) — waiting for the opponent.\n", o.Seat, o.Color)
		}
		if o.LastMove != nil {
			fmt.Fprintf(&b, "Last move: %s (seat %d)\n", o.LastMove.Notation, o.LastMove.Seat)
		}
		b.WriteString(o.BoardText)
		b.WriteByte('\n')
		if o.TPS != "" {
			fmt.Fprintf(&b, "TPS: %s\n", o.TPS)
		}
		if o.YourImpulse {
			fmt.Fprintf(&b, "Legal moves (%d): %s\n", len(o.LegalMoves), strings.Join(o.LegalMoves, " "))
		}
		return mcp.NewToolResultStructured(res, b.String()), nil
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func addUndoMove(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("undo_move",
			mcp.WithDescription("In a game for one seat (patience), take back your last move, unless it drew or turned a card up. In any other game a move stands: it is a whole impulse, sent at once."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Your player name.")),
		),
		handleUndoMove(mgr),
	)
}

func handleUndoMove(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		out, err := mgr.Undo(ctx, room, player)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(struct {
			Removed []int          `json:"removed"`
			State   getStateResult `json:"state"`
		}{Removed: out.Removed, State: stateResultFromSnapshot(out.Snapshot)}), nil
	}
}

func stateResultFromSnapshot(s session.StateSnapshot) getStateResult {
	return getStateResult{
		RealTime:    s.RealTime,
		BoardState:  json.RawMessage(s.BoardState),
		State:       json.RawMessage(s.State),
		ImpulseSeat: s.ImpulseSeat,
		Status:      s.Status,
		MoveSeq:     s.MoveSeq,
		WinnerSeat:  s.WinnerSeat,
		EndReason:   s.EndReason,

		DrawOfferSeat: s.DrawOfferSeat,
	}
}

func addResign(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("resign",
			mcp.WithDescription("Resign the game; your opponent wins."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Your player name.")),
		),
		handleResign(mgr),
	)
}

func handleResign(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		snap, err := mgr.Resign(ctx, room, player)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(stateResultFromSnapshot(snap)), nil
	}
}

func addAutoPlayImpulse(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("auto_play_impulse",
			mcp.WithDescription("In a real-time game with no timer, have a tactical bot play the turn of a player who is past the second warning. It takes another player at the table whose seat shows as connected, which takes an open WebSocket: an agent with none is refused."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Your player name.")),
		),
		handleAutoPlayImpulse(mgr),
	)
}

func handleAutoPlayImpulse(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		snap, err := mgr.AutoPlayImpulse(ctx, room, player)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(stateResultFromSnapshot(snap)), nil
	}
}

func addVoteKick(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("vote_kick",
			mcp.WithDescription("In a real-time game that is not rated, vote to have a tactical bot take the seats of another player for good, opening a vote if none is open. It passes when more than half of the connected players and the target have voted, and lapses after 2 minutes. It takes a seat that shows as connected, which takes an open WebSocket: an agent with none is refused."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Your player name.")),
			mcp.WithNumber("seat", mcp.Required(), mcp.Description("The seat of the player to replace.")),
		),
		handleVoteKick(mgr),
	)
}

func handleVoteKick(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		snap, err := mgr.VoteKick(ctx, room, player, request.GetInt("seat", 0))
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(stateResultFromSnapshot(snap)), nil
	}
}

func addDraw(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("draw",
			mcp.WithDescription("Offer, withdraw, accept or decline a draw with a human opponent, in a game of two seats. Accepting ends the game as a draw; any move withdraws an outstanding offer. Bots never answer offers."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Your player name.")),
			mcp.WithString("action", mcp.Required(), mcp.Description("One of: offer, cancel, accept, decline.")),
		),
		handleDraw(mgr),
	)
}

func handleDraw(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		action, err := request.RequireString("action")
		if err != nil {
			return mcp.NewToolResultError("action is required"), nil
		}
		snap, err := mgr.Draw(ctx, room, player, action)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(stateResultFromSnapshot(snap)), nil
	}
}

func addSuggestMove(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("suggest_move",
			mcp.WithDescription("Ask a built-in bot (default: the stronger of minimax and MCTS for the game, about a second of thought) which move it would play — in the current position, or after `at_ply` moves plus an optional variation. Only available in games against bots, or after the game has ended, so it can never be used against another person."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Your player name.")),
			mcp.WithNumber("at_ply", mcp.Description("Position after this many moves (default: current).")),
			mcp.WithArray("moves", mcp.Description("A variation to play out first, in notation."), mcp.WithStringItems()),
			mcp.WithString("bot", mcp.Description("Which bot to ask: random, tactical, minimax or mcts (default: minimax in games where piece counts matter, such as Tak, otherwise mcts).")),
		),
		handleSuggestMove(mgr),
	)
}

func handleSuggestMove(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		var at *int
		if _, given := request.GetArguments()["at_ply"]; given {
			n := request.GetInt("at_ply", 0)
			at = &n
		}
		hint, err := mgr.Hint(ctx, room, player, at, request.GetStringSlice("moves", nil), strings.TrimSpace(request.GetString("bot", "")))
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		out := map[string]any{
			"notation": hint.Notation, "steps": hint.Gestures, "impulse_seat": hint.ImpulseSeat, "bot": hint.Bot,
		}
		text := fmt.Sprintf("Suggested move: %s", hint.Notation)
		if hint.Estimated {
			out["win_rate"] = hint.WinRate
			alts := make([]map[string]any, 0, len(hint.Alternatives))
			for _, a := range hint.Alternatives {
				alts = append(alts, map[string]any{"notation": a.Notation, "win_rate": a.WinRate})
			}
			out["alternatives"] = alts
			text += fmt.Sprintf(" (estimated %.0f%% to win)", hint.WinRate*100)
		}
		return mcp.NewToolResultStructured(out, text), nil
	}
}

func addSimulate(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("simulate",
			mcp.WithDescription("What-if analysis: apply a sequence of moves (in notation, alternating seats) to the current position — or to the position after `at_ply` moves — without changing the game. Returns the resulting position, whether it is terminal, and the legal moves there."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithArray("moves", mcp.Required(), mcp.Description("Moves to apply in order, in the game's notation."), mcp.WithStringItems()),
			mcp.WithNumber("at_ply", mcp.Description("Start from the position after this many moves (0 = initial position); defaults to the current position.")),
		),
		handleSimulate(mgr),
	)
}

func handleSimulate(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, err := request.RequireString("room_code")
		if err != nil || strings.TrimSpace(room) == "" {
			return mcp.NewToolResultError("room_code is required"), nil
		}
		moves, err := request.RequireStringSlice("moves")
		if err != nil {
			return mcp.NewToolResultError("moves is required: " + err.Error()), nil
		}
		var atSeq *int
		if _, present := request.GetArguments()["at_ply"]; present {
			n := request.GetInt("at_ply", 0)
			atSeq = &n
		}
		sim, err := mgr.Simulate(ctx, room, atSeq, moves)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(struct {
			BoardState  json.RawMessage   `json:"board_state"`
			State       json.RawMessage   `json:"state"`
			ImpulseSeat *int              `json:"impulse_seat"`
			GameEnded   bool              `json:"game_ended"`
			WinnerSeat  *int              `json:"winner_seat"`
			EndReason   string            `json:"end_reason,omitempty"`
			Applied     []string          `json:"applied"`
			Legal       []legalMoveResult `json:"legal_moves"`
		}{
			BoardState:  json.RawMessage(sim.BoardState),
			State:       json.RawMessage(sim.State),
			ImpulseSeat: sim.ImpulseSeat,
			GameEnded:   sim.GameEnded,
			WinnerSeat:  sim.WinnerSeat,
			EndReason:   sim.EndReason,
			Applied:     sim.Applied,
			Legal:       legalMoveResults(sim.Legal),
		}), nil
	}
}

// legalMoveResult is one selection of list_selections' and simulate's results.
type legalMoveResult struct {
	Notation string   `json:"notation"`
	Action   string   `json:"action"`
	Piece    string   `json:"piece,omitempty"`
	From     string   `json:"from,omitempty"`
	To       string   `json:"to,omitempty"`
	Count    int      `json:"count,omitempty"`
	Path     []string `json:"path,omitempty"`
	Drops    []int    `json:"drops,omitempty"`
	Aim      string   `json:"aim,omitempty"`
	// Captures are the positions whose pieces the selection takes off the board.
	Captures []string `json:"captures,omitempty"`
	// Converts are the positions whose pieces it turns over where they stand.
	Converts []string `json:"converts,omitempty"`
	// ConvertsTo is the color each of those turns to, by position.
	ConvertsTo map[string]string `json:"converts_to,omitempty"`
}

func legalMoveResults(moves []session.SelectionOption) []legalMoveResult {
	out := make([]legalMoveResult, len(moves))
	for i, lm := range moves {
		r := legalMoveResult{
			Notation: lm.Notation, Action: lm.Selection.Action, Piece: lm.Selection.Piece,
			From: string(lm.Selection.From), To: string(lm.Selection.To), Count: lm.Selection.Count, Drops: lm.Selection.Drops,
			Aim: string(lm.Selection.Aim), Captures: lm.Captures, Converts: lm.Converts, ConvertsTo: lm.ConvertsTo,
		}
		for _, p := range lm.Selection.Path {
			r.Path = append(r.Path, string(p))
		}
		out[i] = r
	}
	return out
}

func addExportGame(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("export_game",
			mcp.WithDescription("Export a complete game record: players, every move in notation, initial and final position, result, and (for Tak) a PTN document. Useful for building training datasets."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
		),
		handleExportGame(mgr),
	)
}

func handleExportGame(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, err := request.RequireString("room_code")
		if err != nil || strings.TrimSpace(room) == "" {
			return mcp.NewToolResultError("room_code is required"), nil
		}
		rec, err := mgr.Export(ctx, room)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(rec), nil
	}
}

func addImportGame(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("import_game",
			mcp.WithDescription("Load a recorded game (a PTN document or a plain list of moves) into a new room with full history, so it can be replayed, analysed with simulate/suggest_move, or exported. Moves are validated by the rules engine; an illegal move is reported by number. Both seats are filled by the named players, so the room is for reviewing, not playing."),
			mcp.WithString("text", mcp.Required(), mcp.Description("PTN (with or without headers) or moves separated by whitespace. Move numbers, results and {comments} are ignored; a [TPS \"...\"] header sets the start position.")),
			mcp.WithString("game_def_id", mcp.Description("Game id; optional for PTN with a [Size] header (Tak).")),
			mcp.WithString("player1", mcp.Description("Name of seat 1 (default: PTN Player1 header, else Player 1).")),
			mcp.WithString("player2", mcp.Description("Name of seat 2.")),
		),
		handleImportGame(mgr),
	)
}

func handleImportGame(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		text, err := request.RequireString("text")
		if err != nil || strings.TrimSpace(text) == "" {
			return mcp.NewToolResultError("text is required"), nil
		}
		res, err := mgr.ImportGame(ctx, session.ImportOptions{
			Text: text, GameDefID: strings.TrimSpace(request.GetString("game_def_id", "")),
			Player1: request.GetString("player1", ""), Player2: request.GetString("player2", ""),
		})
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructured(map[string]any{
			"room_code": res.RoomCode, "game_def_id": res.GameDefID, "status": res.Status,
			"moves": res.Moves, "players": res.Players,
		}, fmt.Sprintf("Imported %d moves of %s into room %s (%s).", res.Moves, res.GameDefID, res.RoomCode, res.Status)), nil
	}
}
