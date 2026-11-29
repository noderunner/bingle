package session

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/noderunner/bingle/internal/session/presence"
)

// ErrNotSeated is returned when a name that holds no human seat tries to do
// something only a player can.
var ErrNotSeated = errors.New("session: only a player with a seat can do that")

// Presence is who is here, the calls between them and each game's voice chat.
func (m *Manager) Presence() *presence.Presence { return m.presence }

// presenceHost is what presence reaches of the manager. Its methods take no
// room lock.
type presenceHost struct{ m *Manager }

func (h presenceHost) Publish(room, typ string, data any) {
	h.m.hub.publish(room, Event{Type: typ, Data: data})
}

func (h presenceHost) Now() time.Time { return h.m.now() }

func (h presenceHost) AllowChat(key string, now time.Time) bool { return h.m.chat.allow(key, now) }

func (h presenceHost) HumanSeat(ctx context.Context, roomCode, name string) (int, string, error) {
	return h.m.humanSeat(ctx, roomCode, name)
}

func (h presenceHost) Wrote(from, to string) bool { return h.m.wroteLately(from, to) }

// humanSeat finds the seat of the person called name in the game.
func (m *Manager) humanSeat(ctx context.Context, roomCode, name string) (int, string, error) {
	game, err := m.store.GetGame(ctx, roomCode)
	if err != nil {
		return 0, "", err
	}
	players, err := m.store.ListPlayers(ctx, game.ID)
	if err != nil {
		return 0, "", err
	}
	for _, p := range players {
		if p.Bot == "" && strings.EqualFold(p.Name, strings.TrimSpace(name)) {
			if err := m.mayActFor(ctx, &p); err != nil {
				return 0, "", err
			}
			return p.Seat, p.Name, nil
		}
	}
	return 0, "", ErrNotSeated
}

// SubscribeRTC returns the channel of the messages for one seat of a game
// (the "rtc" events), and a function that stops the delivery.
func (m *Manager) SubscribeRTC(roomCode string, seat int) (<-chan Event, func()) {
	return m.hub.subscribe(presence.RTCRoom(canonRoom(roomCode), seat))
}
