// Package wire holds the JSON shapes that the REST API and the MCP server
// both send, so a move or a game definition looks the same to every client
// and is defined once.
package wire

import (
	"encoding/json"
	"slices"

	"github.com/noderunner/bingle/internal/session"
)

// Move is one move as clients see it: the "move" object of a make-move
// response, an entry of the move history, and the last move of a game.
type Move struct {
	Seq      int     `json:"seq"`
	Seat     int     `json:"seat"`
	Color    string  `json:"color"`
	From     string  `json:"from"`
	To       string  `json:"to"`
	Captured *string `json:"captured"`
	// Captures are every position the move took a piece from, in order:
	// captured is the first, and a draughts chain or a Go capture takes
	// several. Absent for none.
	Captures []string `json:"captures,omitempty"`

	Action string `json:"action,omitempty"`
	Piece  string `json:"piece,omitempty"`
	Count  int    `json:"count,omitempty"`
	// Path is the positions the selection goes through, in order. With From and no Count they are the
	// landings of a piece that hops from one to the next, the last of them To, and a client may draw each
	// leg as a hop; with Count they are where a stack drops, the last of them To. A ruleset may also send
	// positions that nothing moves through, with neither From nor To. Absent for a step, slide, leap or
	// placement.
	Path []string `json:"path,omitempty"`
	// Drops is the count dropped on each position of Path for a stack. A ruleset may use it for something
	// else (one game sends what happens to each piece jumped): a client reads it only beside Count.
	Drops    []int  `json:"drops,omitempty"`
	Aim      string `json:"aim,omitempty"`
	Notation string `json:"notation,omitempty"`

	CreatedAt string `json:"created_at,omitempty"`
	// Auto: the server played the move for a person (a reaction they chose
	// to pass automatically). AutoPlay: a tactical bot played it for a person
	// whose Auto-Play Timeout ran out. Locked: the move rolled dice or drew a
	// hidden token, so nothing can be taken back across it.
	Auto     bool `json:"auto,omitempty"`
	AutoPlay bool `json:"auto_play,omitempty"`
	// Reaction: the move answered a reaction of its seat, one the game asked or one the server
	// declined for them; a client that marks "since your last turn" skips it. A move of several
	// selections has it when any of them does.
	Reaction bool `json:"reaction,omitempty"`
	Locked   bool `json:"locked,omitempty"`
	// Ply is the impulse the move is a selection of (ADR 0114).
	Ply int `json:"ply,omitempty"`
	// Selections are the parts of a move of several (ADR 0114), in order, each
	// with its own seq (its row); the move itself then has the last one's
	// fields, the notation of all of them joined by "; " and its ply as seq.
	Selections []Move `json:"selections,omitempty"`
}

// MovesByImpulse groups the history's selections into moves, one per impulse
// (ADR 0114), keeping those after sincePly.
func MovesByImpulse(recs []session.MoveRecord, sincePly int) []Move {
	out := make([]Move, 0, len(recs))
	for _, rec := range recs {
		if rec.Ply <= sincePly {
			continue
		}
		sel := MoveFromRecord(rec)
		mv := sel
		mv.Seq = rec.Ply
		if n := len(out); n > 0 && out[n-1].Ply == rec.Ply {
			prev := out[n-1]
			mv.Notation = prev.Notation + "; " + sel.Notation
			mv.Captures = append(slices.Clone(prev.Captures), sel.Captures...)
			mv.Reaction = prev.Reaction || sel.Reaction
			mv.Selections = append(prev.Selections, sel)
			out[n-1] = mv
			continue
		}
		mv.Selections = []Move{sel}
		out = append(out, mv)
	}
	for i := range out {
		if len(out[i].Selections) == 1 {
			out[i].Selections = nil
		}
	}
	return out
}

// MoveFromOutcome is the Move of a move that was just played.
func MoveFromOutcome(o session.MoveOutcome) Move {
	return Move{
		Seq: o.Ply, Seat: o.Seat, Color: o.Color, From: o.From, To: o.To, Captured: o.Captured, Captures: o.Captures,
		Action: o.Action, Piece: o.Piece, Count: o.Count, Path: o.Path, Drops: o.Drops, Aim: o.Aim, Notation: o.Notation,
		Auto: o.Auto, AutoPlay: o.AutoPlay, Reaction: o.Reaction, Locked: o.Locked, Ply: o.Ply,
	}
}

// MovesFromOutcomes is MoveFromOutcome for each of a list (nil for none).
func MovesFromOutcomes(os []session.MoveOutcome) []Move {
	if len(os) == 0 {
		return nil
	}
	out := make([]Move, len(os))
	for i, o := range os {
		out[i] = MoveFromOutcome(o)
	}
	return out
}

// MoveFromRecord is the Move of a move read back from the game's history.
func MoveFromRecord(rec session.MoveRecord) Move {
	return Move{
		Seq: rec.Seq, Seat: rec.Seat, Color: rec.Color, From: rec.From, To: rec.To, Captured: rec.Captured, Captures: rec.Captures,
		Action: rec.Action, Piece: rec.Piece, Count: rec.Count, Path: rec.Path, Drops: rec.Drops, Aim: rec.Aim, Notation: rec.Notation,
		CreatedAt: rec.CreatedAt, Auto: rec.Auto, AutoPlay: rec.AutoPlay, Reaction: rec.Reaction, Locked: rec.Locked, Ply: rec.Ply,
	}
}

// GameDef is one entry of the list of games.
type GameDef struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	SeatsRequired int    `json:"seats_required"`
	Description   string `json:"description,omitempty"`
	BoardWidth    int    `json:"board_width,omitempty"`
	BoardHeight   int    `json:"board_height,omitempty"`
	Family        string `json:"family,omitempty"`
	// Version is the game implementation's semantic version; a version below
	// 1.0.0 is a beta.
	Version   string   `json:"version,omitempty"`
	Designers []string `json:"designers,omitempty"`
	Publisher string   `json:"publisher,omitempty"`
	// Prototype marks a game whose rules are not final: each version of them is
	// listed as a game of the family, and Version says which.
	Prototype bool `json:"prototype,omitempty"`
	// Tutorials is how many tutorials a player of this game is offered (see
	// GET /game-defs/{id}/tutorials).
	Tutorials int `json:"tutorials,omitempty"`
	// Private marks a game built from the private overlay (ADR 0140); a public
	// build marks none.
	Private bool `json:"private,omitempty"`
	// Clients are the clients other than the web page that the game has
	// files for (ADR 0147), listed at /game-defs/{id}/clients/{client}.
	Clients []string `json:"clients,omitempty"`
	// Withdrawn marks a game that is no longer offered for a new game, and
	// that a list to choose from leaves out. Games of it already made play on,
	// so it is still listed to name them.
	Withdrawn bool `json:"withdrawn,omitempty"`
	// Arranges says positions of the game may be laid by hand (POST
	// /game-defs/{id}/arrange).
	Arranges bool `json:"arranges,omitempty"`
	// Digest is the SHA-256 of what GET /game-defs/{id} answers, which is also
	// its ETag: a client that keeps something made from a game's description
	// need not ask for it again while the digest is the same. The REST list
	// alone has it.
	Digest string `json:"digest,omitempty"`
}

// GameDefs converts the manager's list of games.
func GameDefs(defs []session.GameDefSummary) []GameDef {
	out := make([]GameDef, len(defs))
	for i, d := range defs {
		out[i] = GameDef{
			ID: d.ID, Name: d.Name, SeatsRequired: d.SeatsRequired, Description: d.Description,
			BoardWidth: d.BoardWidth, BoardHeight: d.BoardHeight, Family: d.Family,
			Version: d.Version, Designers: d.Designers, Publisher: d.Publisher, Prototype: d.Prototype, Tutorials: d.Tutorials,
			Private: d.Private, Clients: d.Clients, Withdrawn: d.Withdrawn, Arranges: d.Arranges,
		}
	}
	return out
}

// observationResponse is GET /games/{code}/observe's body.
type ObservationResponse struct {
	RoomCode    string          `json:"room_code"`
	GameDefID   string          `json:"game_def_id"`
	Status      string          `json:"status"`
	Seat        int             `json:"seat"`
	Color       string          `json:"color"`
	YourImpulse bool            `json:"your_impulse"`
	ImpulseSeat *int            `json:"impulse_seat"`
	MoveSeq     int             `json:"move_seq"`
	Ply         int             `json:"ply"`
	BoardText   string          `json:"board_text"`
	TPS         string          `json:"tps,omitempty"`
	State       json.RawMessage `json:"state"`
	LegalMoves  []string        `json:"legal_moves"`
	LastMove    *Move           `json:"last_move"`
	Done        bool            `json:"done"`
	WinnerSeat  *int            `json:"winner_seat"`
	EndReason   string          `json:"end_reason,omitempty"`
	Result      string          `json:"result,omitempty"`
	Reward      float64         `json:"reward"`

	MoveTimeSeconds int  `json:"move_time_seconds,omitempty"`
	SecondsLeft     *int `json:"seconds_left,omitempty"`
}

// ObservationFromSession is the ObservationResponse of a session.Observation.
func ObservationFromSession(o session.Observation) ObservationResponse {
	resp := ObservationResponse{
		RoomCode: o.RoomCode, GameDefID: o.GameDefID, Status: o.Status, Seat: o.Seat, Color: o.Color,
		YourImpulse: o.YourImpulse, ImpulseSeat: o.ImpulseSeat, MoveSeq: o.MoveSeq, Ply: o.Ply,
		BoardText: o.BoardText, TPS: o.TPS, State: json.RawMessage(o.State), LegalMoves: o.LegalMoves,
		Done: o.Done, WinnerSeat: o.WinnerSeat, EndReason: o.EndReason, Result: o.Result, Reward: o.Reward,
		MoveTimeSeconds: o.MoveTimeLimit, SecondsLeft: o.SecondsLeft,
	}
	if o.LastMove != nil {
		mr := MoveFromRecord(*o.LastMove)
		resp.LastMove = &mr
	}
	return resp
}
