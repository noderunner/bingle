package mcpserver

import (
	"context"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/noderunner/bingle/internal/session"
)

func addListTournaments(s *server.MCPServer, mgr *session.Manager) {
	s.AddTool(
		mcp.NewTool("list_tournaments",
			mcp.WithDescription("List the tournaments: those open for entries first, then those being played, then finished ones."),
			mcp.WithReadOnlyHintAnnotation(true),
		),
		handleListTournaments(mgr),
	)
}

func handleListTournaments(mgr *session.Manager) server.ToolHandlerFunc {
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		list, err := mgr.ListTournaments(ctx)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(map[string]any{"tournaments": list}), nil
	}
}

func addTournamentTool(s *server.MCPServer, name, description string, do func(context.Context, int64) (session.TournamentDetail, error), opts ...mcp.ToolOption) {
	opts = append([]mcp.ToolOption{
		mcp.WithDescription(description),
		mcp.WithNumber("id", mcp.Required(), mcp.Description("The tournament's id, from list_tournaments.")),
	}, opts...)
	s.AddTool(mcp.NewTool(name, opts...), func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := request.RequireInt("id")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		out, err := do(ctx, int64(id))
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultStructuredOnly(out), nil
	})
}

func addGetTournament(s *server.MCPServer, mgr *session.Manager) {
	addTournamentTool(s, "get_tournament", "Read a tournament: its settings, standings and schedule, with the room code of each game.", mgr.Tournament, mcp.WithReadOnlyHintAnnotation(true))
}

func addEnterTournament(s *server.MCPServer, mgr *session.Manager) {
	addTournamentTool(s, "enter_tournament", "Enter a tournament that is open for entries. It takes an account. Tournament games are for people playing their own moves: using a bot or another program to choose them is against the rules.", mgr.EnterTournament)
}

func addCheckInTournament(s *server.MCPServer, mgr *session.Manager) {
	addTournamentTool(s, "check_in_tournament", "Check in to a real-time tournament you have entered, during its check-in window. Whoever has not checked in by its start time is dropped from it.", mgr.CheckInTournament)
}

func addLeaveTournament(s *server.MCPServer, mgr *session.Manager) {
	addTournamentTool(s, "leave_tournament", "Leave a tournament. Once it is running you forfeit your games in progress and take no further part, and what you have played stands.", func(ctx context.Context, id int64) (session.TournamentDetail, error) {
		return mgr.LeaveTournament(ctx, id, "")
	})
}
