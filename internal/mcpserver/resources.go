package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/noderunner/bingle/internal/puzzles"
	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/wire"
)

// rulesText renders a game description as plain markdown-ish text: rules,
// how it ends, the pieces and the move notation. It is what get_game_info and
// the bingle://games/{id}/rules resource show a language model.
func rulesText(info session.GameInfo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s)\n", info.Name, info.ID)
	if info.Description != "" {
		fmt.Fprintf(&b, "%s\n", info.Description)
	}
	for _, r := range info.Rules {
		fmt.Fprintf(&b, "\n%s\n", r)
	}
	if len(info.WinRules) > 0 {
		b.WriteString("\nHow the game ends:\n")
		for _, r := range info.WinRules {
			fmt.Fprintf(&b, "- %s\n", r)
		}
	}
	if len(info.Pieces) > 0 {
		b.WriteString("\nPieces:\n")
		for _, p := range info.Pieces {
			code := ""
			if p.Code != "" {
				code = fmt.Sprintf(" [%s]", p.Code)
			}
			extra := ""
			if !p.Coverable {
				extra = " (cannot be covered)"
			}
			fmt.Fprintf(&b, "- %s%s%s\n", p.Label, code, extra)
		}
	}
	if len(info.NotationDoc) > 0 {
		b.WriteString("\nMove notation:\n")
		for _, n := range info.NotationDoc {
			fmt.Fprintf(&b, "- %s\n", n)
		}
	}
	return b.String()
}

func registerResources(s *server.MCPServer, mgr *session.Manager) {
	addGamesResource(s, mgr)
	addPuzzlesResource(s)
	addGameRulesResource(s, mgr)
}

func addGamesResource(s *server.MCPServer, mgr *session.Manager) {
	s.AddResource(
		mcp.NewResource("bingle://games", "Available games",
			mcp.WithResourceDescription("Every game this server can host, with a one-line description."),
			mcp.WithMIMEType("application/json"),
		),
		handleGamesResource(mgr),
	)
}

func handleGamesResource(mgr *session.Manager) server.ResourceHandlerFunc {
	return func(ctx context.Context, req mcp.ReadResourceRequest) ([]mcp.ResourceContents, error) {
		defs := mgr.ListGameDefs(ctx)
		data, err := json.MarshalIndent(wire.GameDefs(defs), "", "  ")
		if err != nil {
			return nil, err
		}
		return []mcp.ResourceContents{mcp.TextResourceContents{URI: req.Params.URI, MIMEType: "application/json", Text: string(data)}}, nil
	}
}

func addPuzzlesResource(s *server.MCPServer) {
	s.AddResource(
		mcp.NewResource("bingle://puzzles", "Puzzles",
			mcp.WithResourceDescription("The proven \"win in N\" puzzles (without solutions). Start one with env_reset(puzzle_id=...)."),
			mcp.WithMIMEType("application/json"),
		),
		handlePuzzlesResource(),
	)
}

func handlePuzzlesResource() server.ResourceHandlerFunc {
	return func(_ context.Context, req mcp.ReadResourceRequest) ([]mcp.ResourceContents, error) {
		list, err := puzzles.All()
		if err != nil {
			return nil, err
		}
		type item struct {
			ID          string `json:"id"`
			GameDefID   string `json:"game_def_id"`
			Title       string `json:"title"`
			ImpulseSeat int    `json:"impulse_seat"`
			WinIn       int    `json:"win_in"`
		}
		out := make([]item, len(list))
		for i, p := range list {
			out[i] = item{ID: p.ID, GameDefID: p.GameDefID, Title: p.Title, ImpulseSeat: p.ImpulseSeat, WinIn: p.WinIn}
		}
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return nil, err
		}
		return []mcp.ResourceContents{mcp.TextResourceContents{URI: req.Params.URI, MIMEType: "application/json", Text: string(data)}}, nil
	}
}

func addGameRulesResource(s *server.MCPServer, mgr *session.Manager) {
	s.AddResourceTemplate(
		mcp.NewResourceTemplate("bingle://games/{id}/rules", "Game rules",
			mcp.WithTemplateDescription("The rules, pieces, win conditions and move notation of one game."),
			mcp.WithTemplateMIMEType("text/plain"),
		),
		handleGameRulesResource(mgr),
	)
}

func handleGameRulesResource(mgr *session.Manager) server.ResourceTemplateHandlerFunc {
	return func(_ context.Context, req mcp.ReadResourceRequest) ([]mcp.ResourceContents, error) {
		uri := req.Params.URI
		id := strings.TrimSuffix(strings.TrimPrefix(uri, "bingle://games/"), "/rules")
		info, err := mgr.GameInfo(id)
		if err != nil {
			return nil, err
		}
		return []mcp.ResourceContents{mcp.TextResourceContents{URI: uri, MIMEType: "text/plain", Text: rulesText(info)}}, nil
	}
}
