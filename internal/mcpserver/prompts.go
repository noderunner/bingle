package mcpserver

import (
	"context"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func registerPrompts(s *server.MCPServer) {
	addPlayGamePrompt(s)
	addTrainAgentPrompt(s)
	addSolvePuzzlesPrompt(s)
}

func addPlayGamePrompt(s *server.MCPServer) {
	s.AddPrompt(
		mcp.NewPrompt("play_game",
			mcp.WithPromptDescription("Instructions for playing a complete game of a Bingle game through the MCP tools."),
			mcp.WithArgument("game_def_id", mcp.RequiredArgument(), mcp.ArgumentDescription("The game to play, e.g. tak-5x5 (see list_game_defs).")),
			mcp.WithArgument("player_name", mcp.ArgumentDescription("The name to play under (default: Claude).")),
			mcp.WithArgument("opponent", mcp.ArgumentDescription("A built-in bot to play against: random, tactical, minimax or mcts (default: tactical).")),
		),
		handlePlayGamePrompt(),
	)
}

func handlePlayGamePrompt() server.PromptHandlerFunc {
	return func(_ context.Context, req mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		args := req.Params.Arguments
		game := args["game_def_id"]
		if game == "" {
			return nil, fmt.Errorf("game_def_id is required")
		}
		name := args["player_name"]
		if name == "" {
			name = "Claude"
		}
		opp := args["opponent"]
		if opp == "" {
			opp = "tactical"
		}
		text := fmt.Sprintf(`Play a complete game of %[1]s on the Bingle server, as player %[2]q against the %[3]q bot.

1. Call get_game_info with game_def_id=%[1]q and read the rules and the move notation carefully before moving.
2. Call create_game with game_def_id=%[1]q, player_name=%[2]q, opponent=%[3]q. Remember the room_code it returns.
3. Repeat until the game is over:
   a. Call get_observation(room_code, player_name=%[2]q). Read the board_text and the legal_moves list.
   b. Think about what your opponent threatens and what you threaten. Check for an immediate win for either side first.
   c. Call make_move with notation set to EXACTLY one string from legal_moves. If the call is rejected, read the error, fix the move and try again.
4. When done is true, report the result and a short summary of how the game went.

Never invent a move that is not in legal_moves, and do not undo or resign unless asked.`, game, name, opp)
		return mcp.NewGetPromptResult(
			fmt.Sprintf("Play %s against a bot", game),
			[]mcp.PromptMessage{mcp.NewPromptMessage(mcp.RoleUser, mcp.NewTextContent(text))},
		), nil
	}
}

func addTrainAgentPrompt(s *server.MCPServer) {
	s.AddPrompt(
		mcp.NewPrompt("train_agent",
			mcp.WithPromptDescription("A procedure for evaluating or training a policy on a game using the in-memory env_* tools."),
			mcp.WithArgument("game_def_id", mcp.RequiredArgument(), mcp.ArgumentDescription("The game to train on, e.g. tak-5x5.")),
			mcp.WithArgument("episodes", mcp.ArgumentDescription("How many episodes to run (default 20).")),
		),
		handleTrainAgentPrompt(),
	)
}

func handleTrainAgentPrompt() server.PromptHandlerFunc {
	return func(_ context.Context, req mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		args := req.Params.Arguments
		game := args["game_def_id"]
		if game == "" {
			return nil, fmt.Errorf("game_def_id is required")
		}
		episodes := args["episodes"]
		if episodes == "" {
			episodes = "20"
		}
		text := fmt.Sprintf(`Evaluate a policy on %[1]s for %[2]s episodes using Bingle's environments.

For each episode:
1. env_reset(game_def_id=%[1]q, opponent="tactical", seed=<episode number>, bot_iterations=50 if you use mcts) and keep the env_id.
2. While the observation's done is false: choose a move from legal_moves (the observation's board_text and tps describe the position) and call env_step(env_id, move). The opponent's reply is already included in the next observation.
3. Record result/reward (+1 win, -1 loss, 0 draw), the number of plies and the game's history.
4. Call env_close(env_id).

Use env_fork(env_id) before a risky move if you want to try alternatives from the same position. Finish with the win/draw/loss tally and the average game length. To establish baselines first, call match_bots between random, tactical, minimax and mcts.`, game, episodes)
		return mcp.NewGetPromptResult(
			fmt.Sprintf("Evaluate a policy on %s", game),
			[]mcp.PromptMessage{mcp.NewPromptMessage(mcp.RoleUser, mcp.NewTextContent(text))},
		), nil
	}
}

func addSolvePuzzlesPrompt(s *server.MCPServer) {
	s.AddPrompt(
		mcp.NewPrompt("solve_puzzles",
			mcp.WithPromptDescription("Work through Bingle's proven puzzles (positions with a forced win) and report a solve rate — a quick reasoning benchmark."),
			mcp.WithArgument("game_def_id", mcp.ArgumentDescription("Only puzzles for this game, e.g. tak-5x5 (default: all).")),
			mcp.WithArgument("max_win_in", mcp.ArgumentDescription("Only puzzles solvable in at most this many of your moves (default: all).")),
		),
		handleSolvePuzzlesPrompt(),
	)
}

func handleSolvePuzzlesPrompt() server.PromptHandlerFunc {
	return func(_ context.Context, req mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		args := req.Params.Arguments
		filter := "list_puzzles()"
		if g := args["game_def_id"]; g != "" {
			filter = fmt.Sprintf("list_puzzles(game_def_id=%q", g)
			if w := args["max_win_in"]; w != "" {
				filter += ", max_win_in=" + w
			}
			filter += ")"
		} else if w := args["max_win_in"]; w != "" {
			filter = "list_puzzles(max_win_in=" + w + ")"
		}
		text := fmt.Sprintf(`Solve Bingle puzzles and report how many you got right.

1. Call %s to get the puzzle list (each entry names the side to move and how many moves the win takes).
2. For each puzzle: call env_reset(puzzle_id=<id>, opponent="tactical"). The observation shows the position (board_text) and legal_moves; you move first and have a forced win. Search for it: look for moves that win at once, then moves after which every defence loses.
3. Play your move with env_step(env_id, move). If the opponent replies, find your next move. The puzzle is solved when the observation says done with result "win" (reward +1); it is failed on a loss, a draw or truncated.
4. Call env_close(env_id), and never peek at solutions (do not call list_puzzles with reveal=true).

Finish with a table: puzzle id, win_in, solved or not, and the overall solve rate.`, filter)
		return mcp.NewGetPromptResult(
			"Solve proven puzzles",
			[]mcp.PromptMessage{mcp.NewPromptMessage(mcp.RoleUser, mcp.NewTextContent(text))},
		), nil
	}
}
