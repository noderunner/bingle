package mcpserver

import (
	"context"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/noderunner/bingle/internal/session"
)

func registerLobbyTools(s *server.MCPServer, mgr *session.Manager) {
	addStartGame(s, mgr)
	addSetSeatFaction(s, mgr)
	addSendChat(s, mgr)
	addGetChat(s, mgr)
	addGetReactions(s, mgr)
	addSetReactions(s, mgr)
}

func addAddBot(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("add_bot",
			mcp.WithDescription("Seat a built-in bot (see list_bots) in an open seat — the lowest, or `seat` — of a game that is still waiting for players. Only someone already seated may do this; a game without a lobby starts when the last seat is filled. The bot is named after the faction or color of its seat and its kind (\"Black Goat (MCTS)\")."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Your player name (you must hold a seat).")),
			mcp.WithString("bot", mcp.Required(), mcp.Description("Bot id, e.g. \"random\", \"tactical\" or \"mcts\".")),
			mcp.WithNumber("seat", mcp.Description("The open seat the bot takes (default: the lowest open seat).")),
		),
		handleAddBot(mgr),
	)
}

func handleAddBot(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		bot, err := request.RequireString("bot")
		if err != nil || strings.TrimSpace(bot) == "" {
			return mcp.NewToolResultError("bot is required"), nil
		}
		res, err := mgr.AddBotAt(ctx, room, player, bot, request.GetInt("seat", 0))
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(res), nil
	}
}

func addStartGame(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("start_game",
			mcp.WithDescription("Start a game that is waiting in its lobby (create_game with lobby=true). Only the host — the player who created the game — may, and every seat must be filled (add_bot fills open seats). A game created without a lobby starts by itself when its last seat fills."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Your player name (the host).")),
		),
		handleStartGame(mgr),
	)
}

func handleStartGame(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		snap, err := mgr.StartGame(ctx, room, player)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(map[string]any{"status": snap.Status, "impulse_seat": snap.ImpulseSeat, "move_seq": snap.MoveSeq}), nil
	}
}

func addSetSeatFaction(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("set_seat_faction",
			mcp.WithDescription("Change the faction of an open seat of a game that waits in its lobby, in a game whose seats are factions chosen at setup (get_game_info's options: a seat-choice). A faction played by another open seat changes places with it; seats a player or bot holds keep theirs. Any player at the table may."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Your player name.")),
			mcp.WithNumber("seat", mcp.Required(), mcp.Description("The open seat to change.")),
			mcp.WithString("faction", mcp.Required(), mcp.Description("The key of the faction the seat should play: one of the seat-choice option's choices.")),
		),
		handleSetSeatFaction(mgr),
	)
}

func handleSetSeatFaction(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		faction, err := request.RequireString("faction")
		if err != nil || strings.TrimSpace(faction) == "" {
			return mcp.NewToolResultError("faction is required"), nil
		}
		snap, err := mgr.SetSeatFaction(ctx, room, player, request.GetInt("seat", 0), faction)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(map[string]any{"status": snap.Status, "game_def_id": snap.GameDefID, "seats": snap.Seats}), nil
	}
}

func addSendChat(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("send_chat",
			mcp.WithDescription("Say something in a game's chat, as a seated player or as a spectator (any name). At most 500 characters; floods are refused."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Who speaks.")),
			mcp.WithString("text", mcp.Required(), mcp.Description("The message.")),
		),
		handleSendChat(mgr),
	)
}

func handleSendChat(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		text, err := request.RequireString("text")
		if err != nil || strings.TrimSpace(text) == "" {
			return mcp.NewToolResultError("text is required"), nil
		}
		line, err := mgr.SendChat(ctx, room, player, text)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(line), nil
	}
}

func addGetChat(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("get_chat",
			mcp.WithDescription("Read a game's chat: the latest messages, or those after message id `after`."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithNumber("after", mcp.Description("Only messages with an id greater than this.")),
			mcp.WithNumber("limit", mcp.Description("At most this many messages (default 100).")),
		),
		handleGetChat(mgr),
	)
}

func handleGetChat(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, err := request.RequireString("room_code")
		if err != nil || strings.TrimSpace(room) == "" {
			return mcp.NewToolResultError("room_code is required"), nil
		}
		lines, err := mgr.ChatLog(ctx, room, int64(request.GetInt("after", 0)), request.GetInt("limit", 100))
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(map[string]any{"messages": lines}), nil
	}
}

func addGetReactions(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("get_reactions",
			mcp.WithDescription("Your faction's reaction abilities in a game (Devolve, Necrophagy, Madness…: abilities used on another player's turn; 'held' says whether the spellbook is earned yet), when the game asks you about them, and the reaction waiting for your answer, if any. As an AI client you are asked about every reaction (ask_all) unless you choose otherwise with set_reactions."),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Your player name.")),
		),
		handleGetReactions(mgr),
	)
}

func handleGetReactions(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		set, err := mgr.ReactionSettings(ctx, room, player)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(set), nil
	}
}

func addSetReactions(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("set_reactions",
			mcp.WithDescription("Choose when the game asks you about your reactions; the rest are declined for you automatically. targeted=true asks when an action is aimed at you (you, one of your units, or an area where you have a unit or a Gate); ask_all=true asks after every other player's action; ask_seats lists the seats whose actions always ask. With ability (an id from get_reactions) the choice is for that reaction alone — Madness and the Unspeakable Oath can differ; without it, for every reaction. Arguments you leave out keep their value."),
			mcp.WithString("ability", mcp.Description("The id of one reaction (see get_reactions); leave out to choose for all.")),
			mcp.WithString("room_code", mcp.Required(), mcp.Description("The room code of the game.")),
			mcp.WithString("player_name", mcp.Required(), mcp.Description("Your player name.")),
			mcp.WithBoolean("targeted", mcp.Description("Ask when an action is aimed at you.")),
			mcp.WithBoolean("ask_all", mcp.Description("Ask after any other player's action.")),
			mcp.WithArray("ask_seats", mcp.Description("Seat numbers whose actions always ask you."), mcp.WithNumberItems()),
		),
		handleSetReactions(mgr),
	)
}

func handleSetReactions(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		room, player, errRes := requireRoomAndPlayer(request)
		if errRes != nil {
			return errRes, nil
		}
		args := request.GetArguments()
		var upd session.ReactionUpdate
		if v, ok := args["ability"].(string); ok {
			upd.Ability = v
		}
		if v, ok := args["targeted"].(bool); ok {
			upd.Targeted = &v
		}
		if v, ok := args["ask_all"].(bool); ok {
			upd.AskAll = &v
		}
		if raw, ok := args["ask_seats"].([]any); ok {
			seats := []int{}
			for _, v := range raw {
				if f, ok := v.(float64); ok {
					seats = append(seats, int(f))
				}
			}
			upd.AskSeats = &seats
		}
		set, err := mgr.SetReactions(ctx, room, player, upd)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(set), nil
	}
}
