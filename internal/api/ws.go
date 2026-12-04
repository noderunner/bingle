package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/go-chi/chi/v5"

	"github.com/noderunner/bingle/internal/session"
)

// handleWS joins the room before it upgrades (docs/history/plan.md section 6.9).
// Every rejection comes before websocket.Accept, while a plain HTTP error can
// still be sent.
//
// With only=voice the socket belongs to a voice call, not to a page: it carries
// just the call's events, it stays open while the player moves from page to
// page, and it does not count as the player being connected to the game.
func (h *handlers) handleWS(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")

	name := r.URL.Query().Get("name")
	if err := checkName(name); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var role session.Role
	switch strings.TrimSpace(r.URL.Query().Get("role")) {
	case "", string(session.RolePlayer):
		role = session.RolePlayer
	case string(session.RoleSpectator):
		role = session.RoleSpectator
	default:
		http.Error(w, "api: invalid role", http.StatusBadRequest)
		return
	}

	// A new player at an invite-only game gives its seat code (ADR 0173).
	result, err := h.mgr.JoinGameAt(r.Context(), code, name, role, 0, r.URL.Query().Get("seat_code"))
	if err != nil {
		http.Error(w, err.Error(), statusForError(err))
		return
	}

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		// websocket.Accept has already written an HTTP error response.
		return
	}
	defer func() { _ = conn.CloseNow() }()

	// Clients send nothing. CloseRead reads in the background, which keeps control
	// frames flowing, and cancels ctx when the connection closes for any reason.
	ctx := conn.CloseRead(withReader(r))

	events, unsubscribe := h.mgr.Subscribe(code)
	defer unsubscribe()
	voiceOnly := r.URL.Query().Get("only") == "voice"
	// The chat's lines are put into this reader's language while the socket is open
	// (ADR 0143).
	lang := ""
	if !voiceOnly {
		lang = h.mgr.TranslationLanguage(ctx)
		defer h.mgr.ReadIn(ctx, code)()
	}
	// Closing a socket that stops answering ends this handler, which disconnects
	// the seat.
	go pingUntilDead(ctx, conn, h.mgr.ConnectionTimes())
	// While this socket connects the seat, no "your turn" mail is sent to its
	// player.
	if !voiceOnly && result.Role == session.RolePlayer && result.Seat > 0 {
		defer h.mgr.TrackConnection(code, result.Seat)()
	}

	// Only the voice socket gets its seat's RTC messages: for any other, a nil
	// channel never fires.
	var rtc <-chan session.Event
	if voiceOnly && result.Role == session.RolePlayer && result.Seat > 0 {
		var stop func()
		rtc, stop = h.mgr.SubscribeRTC(code, result.Seat)
		defer stop()
	}

	// Subscribe before "joined": a client that waits for it then loses nothing (a
	// call must not miss the first offer). The connected seats are read after this
	// socket's own is counted, and the selection count after subscribing, so there
	// is no gap between them and the events, and a page that loaded the game before
	// a move it then missed sees that it has.
	moveSeq, err := h.mgr.MoveSeq(ctx, code)
	if err != nil {
		return
	}
	joined := wsJoined{
		joinGameResponse: joinGameResponse{
			Role:   string(result.Role),
			Seat:   result.Seat,
			Color:  result.Color,
			Status: result.Status,
		},
		Connected: h.mgr.ConnectedSeats(code),
		MoveSeq:   moveSeq,
	}
	if err := wsjson.Write(ctx, conn, session.Event{Type: "joined", Data: joined}); err != nil {
		return
	}

	for {
		var ev session.Event
		var ok bool
		select {
		case <-ctx.Done():
			// Without this a closed socket would count as open until the room's
			// next event happened to fail to write to it.
			return
		case ev, ok = <-events:
		case ev, ok = <-rtc:
		}
		if !ok {
			return
		}
		if voiceOnly && ev.Type != "voice" && ev.Type != "rtc" {
			continue
		}
		if !keepsTranslation(ev, lang) {
			continue
		}
		if err := wsjson.Write(ctx, conn, ev); err != nil {
			return
		}
	}
}

// wsJoined is the data of the "joined" event a game socket starts with.
type wsJoined struct {
	joinGameResponse
	// Connected lists the seats that show as connected.
	Connected []int `json:"connected"`
	// MoveSeq is the selections played so far: the seq of the last move event.
	MoveSeq int `json:"move_seq"`
}

// pingUntilDead pings conn until ctx ends, and closes it at the first ping not
// answered in time. A connection that dies silently is noticed no other way.
func pingUntilDead(ctx context.Context, conn *websocket.Conn, times session.ConnectionTimes) {
	tick := time.NewTicker(times.PingEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		pingCtx, cancel := context.WithTimeout(ctx, times.PingTimeout)
		err := conn.Ping(pingCtx)
		cancel()
		if err != nil {
			_ = conn.CloseNow()
			return
		}
	}
}

func (h *handlers) handleGlobalChatWS(w http.ResponseWriter, r *http.Request) {
	// Subscribed before the socket is open, so a line said once the page
	// sees it open comes over it: the page reads what was said before then.
	events, unsubscribe := h.mgr.SubscribeGlobalChat()
	defer unsubscribe()
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	ctx := conn.CloseRead(withReader(r))
	lang := h.mgr.TranslationLanguage(ctx)
	defer h.mgr.ReadIn(ctx, session.GlobalChatRoom)()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			if !keepsTranslation(ev, lang) {
				continue
			}
			if err := wsjson.Write(ctx, conn, ev); err != nil {
				return
			}
		}
	}
}
