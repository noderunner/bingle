package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/noderunner/bingle/internal/session"
)

func addGetGameInfo(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("get_game_info",
			mcp.WithDescription("Describe a game: its rules text, board, piece types, available actions, reserves, win rules and move notation (with examples). Read this before playing an unfamiliar game."),
			mcp.WithString("game_def_id", mcp.Required(), mcp.Description("ID of the game definition (see list_game_defs).")),
		),
		handleGetGameInfo(mgr),
	)
}

func handleGetGameInfo(mgr *session.Manager) server.ToolHandlerFunc {
	return func(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := request.RequireString("game_def_id")
		if err != nil || strings.TrimSpace(id) == "" {
			return mcp.NewToolResultError("game_def_id is required"), nil
		}
		info, err := mgr.GameInfo(id)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultStructured(info, rulesText(info)), nil
	}
}

func addGetGameGuide(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("get_game_guide",
			mcp.WithDescription("Read a game's full rules guide as Markdown pages (the tabs of the rules window): overview, the round, actions, battle, factions, spellbooks, the map… Games without a hand-written guide get one generated from their definition. Use `tab` to read a single page."),
			mcp.WithString("game_def_id", mcp.Required(), mcp.Description("ID of the game definition (see list_game_defs).")),
			mcp.WithString("tab", mcp.Description("Page id to return (default: every page).")),
		),
		handleGetGameGuide(mgr),
	)
}

func handleGetGameGuide(mgr *session.Manager) server.ToolHandlerFunc {
	return func(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := request.RequireString("game_def_id")
		if err != nil || strings.TrimSpace(id) == "" {
			return mcp.NewToolResultError("game_def_id is required"), nil
		}
		guide, err := mgr.Guide(id)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if tab := strings.TrimSpace(request.GetString("tab", "")); tab != "" {
			var kept []session.GuideTab
			for _, t := range guide.Tabs {
				if t.ID == tab {
					kept = append(kept, t)
				}
			}
			if len(kept) == 0 {
				return mcp.NewToolResultError(fmt.Sprintf("no guide page %q (pages: %s)", tab, guidePageIDs(guide))), nil
			}
			guide.Tabs = kept
		}
		var text strings.Builder
		for i, t := range guide.Tabs {
			if i > 0 {
				text.WriteString("\n\n---\n\n")
			}
			text.WriteString(t.Markdown)
		}
		return mcp.NewToolResultStructured(guide, text.String()), nil
	}
}

func guidePageIDs(g session.Guide) string {
	ids := make([]string, len(g.Tabs))
	for i, t := range g.Tabs {
		ids[i] = t.ID
	}
	return strings.Join(ids, ", ")
}

func addListBots(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("list_bots",
			mcp.WithDescription("List the built-in computer opponents that create_game (opponent=...) and env_reset (opponent=...) accept."),
		),
		handleListBots(mgr),
	)
}

func handleListBots(mgr *session.Manager) server.ToolHandlerFunc {
	return func(_ context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultStructuredOnly(mgr.Bots().List()), nil
	}
}

func addListBadges(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("list_badges",
			mcp.WithDescription("List every badge there is to earn: the platform's first, then each game's. Each says what it is for, its game (family) for a game's badge, its kind (player, rated or bot, with the weakest bot that will do), whether a player badge is also earned in games with bots (bots) and whether it is checked during play or at the end. get_badges says who holds them."),
			mcp.WithReadOnlyHintAnnotation(true),
		),
		handleListBadges(mgr),
	)
}

func handleListBadges(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultStructuredOnly(map[string]any{"badges": mgr.Badges()}), nil
	}
}

func addGetBadges(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("get_badges",
			mcp.WithDescription("Read the badges an account holds, oldest first: what each is for, the game it was earned in and when, and how (against: people or bots; a badge earned both ways is listed once for each). It takes an account. Your own list also has the badges others see only once their game ends (hidden), and the room each was earned in."),
			mcp.WithString("handle", mcp.Required(), mcp.Description("An account's handle, without the @.")),
			mcp.WithReadOnlyHintAnnotation(true),
		),
		handleGetBadges(mgr),
	)
}

func handleGetBadges(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		list, err := mgr.PlayerBadges(ctx, strings.TrimPrefix(request.GetString("handle", ""), "@"))
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(map[string]any{"badges": list}), nil
	}
}

func addGetLeaderboard(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("get_leaderboard",
			mcp.WithDescription("Read the ratings: with no arguments, the games that have a leaderboard; with family, that game's leaderboard, highest first; with handle, that account's ratings. Rated games are chosen with create_game (rated=true)."),
			mcp.WithString("family", mcp.Description("The game family, as the list of games with a leaderboard names it (\"hex-11\").")),
			mcp.WithString("handle", mcp.Description("An account's handle, without the @.")),
		),
		handleGetLeaderboard(mgr),
	)
}

func handleGetLeaderboard(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if handle := request.GetString("handle", ""); handle != "" {
			list, err := mgr.PlayerRatings(ctx, handle)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultStructuredOnly(map[string]any{"ratings": list}), nil
		}
		if family := request.GetString("family", ""); family != "" {
			list, err := mgr.Leaderboard(ctx, family, 0)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultStructuredOnly(map[string]any{"family": family, "players": list}), nil
		}
		list, err := mgr.RatedFamilies(ctx)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(map[string]any{"games": list}), nil
	}
}
