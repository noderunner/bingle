package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/noderunner/bingle/internal/batch"
	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/envs"
	"github.com/noderunner/bingle/internal/puzzles"
)

func registerEnvTools(s *server.MCPServer, em *envs.Manager, bm *batch.Manager) {
	addEnvReset(s, em)
	addListPuzzles(s)
	addEnvStep(s, em)
	addEnvBatchStep(s, em)
	addEnvSpec(s, em)
	addEnvObserve(s, em)
	addEnvFork(s, em)
	addEnvClose(s, em)
	addMatchBots(s, em, bm)
	addEnvList(s, em)
}

func addEnvReset(s *server.MCPServer, em *envs.Manager) {
	s.AddTool(
		mcp.NewTool("env_reset",
			mcp.WithDescription("Start a new in-memory training episode (nothing is written to the database) and return the first observation. The agent plays `seat`; a built-in bot plays the other seat(s) and replies automatically inside env_step. Use opponent=\"self\" for self-play where you move for whoever is to move."),
			mcp.WithString("game_def_id", mcp.Required(), mcp.Description("Game to play (see list_game_defs).")),
			mcp.WithNumber("seat", mcp.Description("Seat the agent plays (default 1; seat 1 normally moves first).")),
			mcp.WithString("opponent", mcp.Description("Bot id (random, tactical, minimax, mcts) or \"self\" for self-play. Default \"random\".")),
			mcp.WithNumber("seed", mcp.Description("Seed for reproducible bot behaviour (0 = random).")),
			mcp.WithNumber("max_plies", mcp.Description("Truncate the episode after this many plies (default 1000).")),
			mcp.WithString("start_tps", mcp.Description("Optional starting position in TPS (Tak) instead of the standard start; useful for curricula and puzzles.")),
			mcp.WithNumber("bot_iterations", mcp.Description("For opponent=mcts: search iterations per move instead of ~1 s of wall-clock time. Much faster, and reproducible with a seed.")),
			mcp.WithArray("include", mcp.WithStringItems(), mcp.Description("Extra observation fields for model input: \"planes\" (numeric board tensor, relative to the agent; see env_spec) and/or \"action_ids\" (fixed integer ID of every legal move).")),
			mcp.WithNumber("plane_depth", mcp.Description("With planes: how many stack levels to encode (default 1, or 4 for stacking games).")),
			mcp.WithString("puzzle_id", mcp.Description("Start from a puzzle (see list_puzzles): the position, side to move and truncation are set for you; reward +1 means you found the win. game_def_id may then be omitted.")),
			mcp.WithObject("start_state", mcp.Description("Start from a position document (the `state` of any observation) instead of the standard start; with start_seat naming who moves first.")),
			mcp.WithNumber("start_seat", mcp.Description("With start_state: the seat that moves first.")),
		),
		handleEnvReset(em),
	)
}

func handleEnvReset(em *envs.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id := strings.TrimSpace(request.GetString("game_def_id", ""))
		startState := startStateArg(request.GetArguments()["start_state"])
		startSeat := request.GetInt("start_seat", 0)
		seat := request.GetInt("seat", 0)
		maxPlies := request.GetInt("max_plies", 0)
		if pid := strings.TrimSpace(request.GetString("puzzle_id", "")); pid != "" {
			po := envs.ResetOptions{GameDefID: id, Seat: seat, MaxPlies: maxPlies}
			if err := envs.ApplyPuzzle(&po, pid); err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			id, startState, startSeat, seat, maxPlies = po.GameDefID, po.StartState, po.StartSeat, po.Seat, po.MaxPlies
		}
		if id == "" {
			return mcp.NewToolResultError("game_def_id (or puzzle_id) is required"), nil
		}
		var wantPlanes, wantIDs bool
		for _, inc := range request.GetStringSlice("include", nil) {
			switch strings.ToLower(strings.TrimSpace(inc)) {
			case "planes":
				wantPlanes = true
			case "action_ids", "action-ids":
				wantIDs = true
			default:
				return mcp.NewToolResultError(fmt.Sprintf("unknown include %q (use \"planes\" or \"action_ids\")", inc)), nil
			}
		}
		opp := strings.TrimSpace(request.GetString("opponent", "random"))
		obs, err := em.Reset(ctx, envs.ResetOptions{
			GameDefID:  id,
			Seat:       seat,
			Opponent:   opp,
			Seed:       int64(request.GetInt("seed", 0)),
			MaxPlies:   maxPlies,
			StartTPS:   strings.TrimSpace(request.GetString("start_tps", "")),
			StartState: startState,
			StartSeat:  startSeat,

			BotIterations: request.GetInt("bot_iterations", 0),
			Planes:        wantPlanes,
			ActionIDs:     wantIDs,
			PlaneDepth:    request.GetInt("plane_depth", 0),
		})
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return envObservationResult(obs), nil
	}
}

func addListPuzzles(s *server.MCPServer) {
	s.AddTool(
		mcp.NewTool("list_puzzles",
			mcp.WithDescription("List curated puzzles: positions where the side to move wins by force within a few moves (proven by exhaustive search). Start one with env_reset(puzzle_id=...) or create_game(start_state=...). Solutions are hidden unless reveal is true."),
			mcp.WithString("game_def_id", mcp.Description("Only puzzles for this game.")),
			mcp.WithNumber("max_win_in", mcp.Description("Only puzzles solvable in at most this many of your own moves.")),
			mcp.WithBoolean("reveal", mcp.Description("Include the winning first moves and a solution line.")),
		),
		handleListPuzzles(),
	)
}

func handleListPuzzles() server.ToolHandlerFunc {
	return func(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		list, err := puzzles.Filter(strings.TrimSpace(request.GetString("game_def_id", "")), request.GetInt("max_win_in", 0))
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		reveal := request.GetBool("reveal", false)
		type item struct {
			ID          string          `json:"id"`
			GameDefID   string          `json:"game_def_id"`
			Title       string          `json:"title"`
			ImpulseSeat int             `json:"impulse_seat"`
			WinIn       int             `json:"win_in"`
			TPS         string          `json:"tps,omitempty"`
			State       json.RawMessage `json:"state"`
			FirstMoves  []string        `json:"first_moves,omitempty"`
			Solution    []string        `json:"solution,omitempty"`
		}
		items := make([]item, 0, len(list))
		for _, p := range list {
			it := item{ID: p.ID, GameDefID: p.GameDefID, Title: p.Title, ImpulseSeat: p.ImpulseSeat, WinIn: p.WinIn, TPS: p.TPS, State: p.State}
			if reveal {
				it.FirstMoves, it.Solution = p.FirstMoves, p.Solution
			}
			items = append(items, it)
		}
		return mcp.NewToolResultStructured(map[string]any{"puzzles": items}, fmt.Sprintf("%d puzzles.", len(items))), nil
	}
}

func addEnvStep(s *server.MCPServer, em *envs.Manager) {
	s.AddTool(
		mcp.NewTool("env_step",
			mcp.WithDescription("Play your move in an environment, given as notation (from legal_moves) or as a fixed action_id (see env_spec). Any bot replies are played too; the returned observation is your next decision point, with reward (+1 win / -1 loss / 0 draw) and done once the episode ends. An illegal move is an error and leaves the environment unchanged."),
			mcp.WithString("env_id", mcp.Required(), mcp.Description("Environment ID from env_reset or env_fork.")),
			mcp.WithString("move", mcp.Description("The move in notation. Give this or action_id.")),
			mcp.WithNumber("action_id", mcp.Description("The move's fixed action ID instead of notation (games with a fixed action space).")),
		),
		handleEnvStep(em),
	)
}

func handleEnvStep(em *envs.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := request.RequireString("env_id")
		if err != nil {
			return mcp.NewToolResultError("env_id is required"), nil
		}
		var obs envs.Observation
		if mv := strings.TrimSpace(request.GetString("move", "")); mv != "" {
			obs, err = em.Step(ctx, id, mv)
		} else if _, given := request.GetArguments()["action_id"]; given {
			obs, err = em.StepAction(ctx, id, request.GetInt("action_id", -1))
		} else {
			return mcp.NewToolResultError("move or action_id is required"), nil
		}
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return envObservationResult(obs), nil
	}
}

func addEnvBatchStep(s *server.MCPServer, em *envs.Manager) {
	s.AddTool(
		mcp.NewTool("env_batch_step",
			mcp.WithDescription("Step many environments in one call (vectorised training). Each step gives env_id and either move (notation) or action_id. Steps on different environments run concurrently; a bad step reports its own error and does not affect the others. At most 128 steps."),
			mcp.WithArray("steps", mcp.Required(), mcp.Description("List of {env_id, move | action_id}."), mcp.Items(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"env_id":    map[string]any{"type": "string"},
					"move":      map[string]any{"type": "string"},
					"action_id": map[string]any{"type": "integer"},
				},
				"required": []string{"env_id"},
			})),
		),
		handleEnvBatchStep(em),
	)
}

func handleEnvBatchStep(em *envs.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		raw, _ := request.GetArguments()["steps"].([]any)
		if len(raw) == 0 {
			return mcp.NewToolResultError("steps must be a non-empty list"), nil
		}
		if len(raw) > envs.MaxBatch {
			return mcp.NewToolResultError(fmt.Sprintf("at most %d steps per call", envs.MaxBatch)), nil
		}
		reqs := make([]envs.StepRequest, 0, len(raw))
		for i, item := range raw {
			obj, ok := item.(map[string]any)
			if !ok {
				return mcp.NewToolResultError(fmt.Sprintf("steps[%d] must be an object", i)), nil
			}
			r := envs.StepRequest{}
			r.EnvID, _ = obj["env_id"].(string)
			r.Move, _ = obj["move"].(string)
			if v, ok := obj["action_id"].(float64); ok {
				n := int(v)
				r.ActionID = &n
			}
			reqs = append(reqs, r)
		}
		outcomes := em.StepMany(ctx, reqs)
		failed := 0
		for _, o := range outcomes {
			if o.Error != "" {
				failed++
			}
		}
		text := fmt.Sprintf("%d steps, %d failed.", len(outcomes), failed)
		return mcp.NewToolResultStructured(map[string]any{"results": outcomes}, text), nil
	}
}

func addEnvSpec(s *server.MCPServer, em *envs.Manager) {
	s.AddTool(
		mcp.NewTool("env_spec",
			mcp.WithDescription("Describe a game for model building: board geometry, piece types, the observation planes (channel names and shape) and the size of the fixed action space. Use it to size a network before playing; pass include_actions to also get every action's notation by ID."),
			mcp.WithString("game_def_id", mcp.Required(), mcp.Description("Game to describe (see list_game_defs).")),
			mcp.WithBoolean("include_actions", mcp.Description("Include the notation of every action by ID (large for big Tak boards).")),
			mcp.WithNumber("plane_depth", mcp.Description("Stack levels to encode in planes (default 1, or 4 for stacking games).")),
		),
		handleEnvSpec(em),
	)
}

func handleEnvSpec(em *envs.Manager) server.ToolHandlerFunc {
	return func(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := request.RequireString("game_def_id")
		if err != nil || strings.TrimSpace(id) == "" {
			return mcp.NewToolResultError("game_def_id is required"), nil
		}
		spec, err := em.Spec(id, request.GetBool("include_actions", false), request.GetInt("plane_depth", 0))
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		text := fmt.Sprintf("%s: %s board %dx%d, %d piece types", spec.GameDefID, spec.Board.Kind, spec.Board.Width, spec.Board.Height, len(spec.Pieces))
		if spec.Planes != nil {
			text += fmt.Sprintf(", planes %v", spec.Planes.Shape)
		}
		if spec.Actions.Fixed {
			text += fmt.Sprintf(", %d fixed actions", spec.Actions.Count)
		} else {
			text += ", dynamic action space"
		}
		return mcp.NewToolResultStructured(spec, text), nil
	}
}

func addEnvObserve(s *server.MCPServer, em *envs.Manager) {
	s.AddTool(
		mcp.NewTool("env_observe",
			mcp.WithDescription("Get an environment's current observation again."),
			mcp.WithString("env_id", mcp.Required(), mcp.Description("Environment ID.")),
		),
		handleEnvObserve(em),
	)
}

func handleEnvObserve(em *envs.Manager) server.ToolHandlerFunc {
	return func(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := request.RequireString("env_id")
		if err != nil {
			return mcp.NewToolResultError("env_id is required"), nil
		}
		obs, err := em.Observe(id)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return envObservationResult(obs), nil
	}
}

func addEnvFork(s *server.MCPServer, em *envs.Manager) {
	s.AddTool(
		mcp.NewTool("env_fork",
			mcp.WithDescription("Clone an environment (position, history, opponent) into a new independent environment — the primitive tree search and exploration need. Returns the new environment's observation."),
			mcp.WithString("env_id", mcp.Required(), mcp.Description("Environment ID to clone.")),
		),
		handleEnvFork(em),
	)
}

func handleEnvFork(em *envs.Manager) server.ToolHandlerFunc {
	return func(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := request.RequireString("env_id")
		if err != nil {
			return mcp.NewToolResultError("env_id is required"), nil
		}
		obs, err := em.Fork(id)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return envObservationResult(obs), nil
	}
}

func addEnvClose(s *server.MCPServer, em *envs.Manager) {
	s.AddTool(
		mcp.NewTool("env_close",
			mcp.WithDescription("Discard an environment and free its memory."),
			mcp.WithString("env_id", mcp.Required(), mcp.Description("Environment ID.")),
		),
		handleEnvClose(em),
	)
}

func handleEnvClose(em *envs.Manager) server.ToolHandlerFunc {
	return func(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := request.RequireString("env_id")
		if err != nil {
			return mcp.NewToolResultError("env_id is required"), nil
		}
		em.Close(id)
		return mcp.NewToolResultStructuredOnly(map[string]any{"closed": id}), nil
	}
}

func addMatchBots(s *server.MCPServer, em *envs.Manager, bm *batch.Manager) {
	s.AddTool(
		mcp.NewTool("match_bots",
			mcp.WithDescription("Play a series of games between two built-in bots and return the tally (wins, draws, average length) and, optionally, every game's moves. Seats alternate between games. Use it to baseline opponents or to generate move records for supervised training; it stops early if it runs out of its time budget."),
			mcp.WithString("game_def_id", mcp.Required(), mcp.Description("Game to play (see list_game_defs).")),
			mcp.WithString("bot_a", mcp.Required(), mcp.Description("First bot id (random, tactical, minimax, mcts).")),
			mcp.WithString("bot_b", mcp.Required(), mcp.Description("Second bot id.")),
			mcp.WithNumber("games", mcp.Description("Number of games (default 20, at most 500).")),
			mcp.WithNumber("seed", mcp.Description("Seed for reproducible play.")),
			mcp.WithNumber("max_plies", mcp.Description("Truncate games longer than this (default 400).")),
			mcp.WithBoolean("include_moves", mcp.Description("Include every game's move list in the result (default false).")),
			mcp.WithNumber("bot_iterations", mcp.Description("Limit mcts bots to this many search iterations per move (fast and reproducible) instead of ~1 s.")),
			mcp.WithObject("bot_a_settings", mcp.Description(settingsHelp)),
			mcp.WithObject("bot_b_settings", mcp.Description("The same for bot_b.")),
			mcp.WithBoolean("record", mcp.Description("Return every position of every game as a training example: state, move played, fixed action_id, and the result for the mover (+1/0/-1). At most 50 games.")),
			mcp.WithBoolean("record_planes", mcp.Description("With record: also include each position's mover-relative planes (see env_spec).")),
			mcp.WithNumber("plane_depth", mcp.Description("With record_planes: stack levels to encode.")),
		),
		handleMatchBots(em, bm),
	)
}

// settingsHelp describes bot_a_settings.
const settingsHelp = "bot_a's search options, to compare two settings of one bot: {mcts_iterations, mcts_playout_plies (default 120), mcts_exploration (default 1.4), minimax_nodes (default 30000), minimax_depth (default 6), minimax_no_connectivity}. Each is for the bot named; 0 or left out keeps its default, which is the game's own setting where it has one (bot_iterations where mcts_iterations is not set). Held to the ceilings of a batch."

// botSettings reads the argument name of a match_bots call as a bot's search
// options.
func botSettings(request mcp.CallToolRequest, name string) (bots.Config, error) {
	var cfg bots.Config
	raw, err := json.Marshal(request.GetArguments()[name])
	if err == nil {
		err = json.Unmarshal(raw, &cfg)
	}
	if err != nil {
		return cfg, fmt.Errorf("%s must be an object of a bot's search options", name)
	}
	return cfg, nil
}

func handleMatchBots(em *envs.Manager, bm *batch.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := request.RequireString("game_def_id")
		if err != nil || strings.TrimSpace(id) == "" {
			return mcp.NewToolResultError("game_def_id is required"), nil
		}
		a, errA := request.RequireString("bot_a")
		b, errB := request.RequireString("bot_b")
		if errA != nil || errB != nil {
			return mcp.NewToolResultError("bot_a and bot_b are required"), nil
		}
		games := request.GetInt("games", 20)
		if games > 500 {
			games = 500
		}
		var settings [2]bots.Config
		for i, name := range []string{"bot_a_settings", "bot_b_settings"} {
			cfg, err := botSettings(request, name)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if err := bm.Ceilings().CheckBot(cfg); err != nil {
				return batchRefusal(err), nil
			}
			settings[i] = cfg
		}
		ctx, cancel := context.WithTimeout(ctx, envs.DefaultMatchBudget)
		defer cancel()
		res, err := em.PlayMatch(ctx, envs.MatchOptions{
			GameDefID: id, BotA: a, BotB: b, Games: games,
			Seed:      int64(request.GetInt("seed", 0)),
			MaxPlies:  request.GetInt("max_plies", 0),
			KeepMoves: request.GetBool("include_moves", false),

			BotIterations: request.GetInt("bot_iterations", 0),
			SettingsA:     settings[0],
			SettingsB:     settings[1],
			Record:        request.GetBool("record", false) || request.GetBool("record_planes", false),
			RecordPlanes:  request.GetBool("record_planes", false),
			PlaneDepth:    request.GetInt("plane_depth", 0),
		})
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		nameA, nameB := settings[0].Name(res.BotA), settings[1].Name(res.BotB)
		text := fmt.Sprintf("%s: %s vs %s over %d games — %s wins %d, %s wins %d, draws %d, unfinished %d, average %.1f plies.",
			res.GameDefID, nameA, nameB, res.Played, nameA, res.AWins, nameB, res.BWins, res.Draws, res.Unfinished, res.AvgPlies)
		if res.Truncated {
			text += " (stopped early: time budget reached)"
		}
		return mcp.NewToolResultStructured(res, text), nil
	}
}

func addEnvList(s *server.MCPServer, em *envs.Manager) {
	s.AddTool(
		mcp.NewTool("env_list",
			mcp.WithDescription("List the IDs of live environments."),
		),
		handleEnvList(em),
	)
}

func handleEnvList(em *envs.Manager) server.ToolHandlerFunc {
	return func(_ context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultStructuredOnly(map[string]any{"env_ids": em.List()}), nil
	}
}

func envObservationResult(o envs.Observation) *mcp.CallToolResult {
	var b strings.Builder
	fmt.Fprintf(&b, "%s — %s — agent seat %d (%s) — ply %d\n", o.EnvID, o.GameDefID, o.AgentSeat, o.AgentColor, o.Ply)
	if len(o.LastMoves) > 0 {
		fmt.Fprintf(&b, "Moves played: %s\n", strings.Join(o.LastMoves, " "))
	}
	switch {
	case o.Truncated:
		b.WriteString("Episode truncated (max plies reached).\n")
	case o.Done:
		fmt.Fprintf(&b, "Episode over: %s (reward %+g)", orDash(o.Result), o.Reward)
		if o.EndReason != "" {
			fmt.Fprintf(&b, " by %s", o.EndReason)
		}
		b.WriteString(".\n")
	case o.YourImpulse:
		b.WriteString("Your turn.\n")
	}
	b.WriteString(o.BoardText)
	b.WriteByte('\n')
	if o.TPS != "" {
		fmt.Fprintf(&b, "TPS: %s\n", o.TPS)
	}
	if o.YourImpulse {
		fmt.Fprintf(&b, "Legal moves (%d): %s\n", len(o.LegalMoves), strings.Join(o.LegalMoves, " "))
	}
	return mcp.NewToolResultStructured(o, b.String())
}
