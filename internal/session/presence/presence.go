// Package presence is who is here, the calls between two of them and the
// voice chat of each game (ADR 0073), all in memory. The messages they write
// to each other, with their chat and translation, are the session's.
//
// Lock order: this package never takes a room lock. Host's methods are called
// with none of its mutexes held, except Now, which must take no lock of its
// own that is held while calling into this package.
package presence

import (
	"context"
	"strconv"
	"time"
)

// Host is what presence needs from the session around it.
type Host interface {
	// Publish delivers an event of type typ to whoever listens on room.
	Publish(room, typ string, data any)
	Now() time.Time
	// AllowChat takes one message from the limit kept under key.
	AllowChat(key string, now time.Time) bool
	// HumanSeat finds the seat of the person called name in the game, if the
	// request may act for it (ADR 0071).
	HumanSeat(ctx context.Context, roomCode, name string) (seat int, who string, err error)
	// Wrote says whether from has written to the address to lately (within the
	// two hours an answer to somebody hidden may take; ADR 0168).
	Wrote(from, to string) bool
}

// Presence holds who is here, who is in which call, and who is in each game's
// voice chat.
type Presence struct {
	host  Host
	here  hereTracker
	calls callRegistry
	voice voiceTracker
}

// New returns an empty Presence that reaches the session through host.
func New(host Host) *Presence {
	return &Presence{host: host}
}

// DMRoom is the hub channel a browser hears its own messages on.
func DMRoom(address string) string { return "dm:" + address }

// RTCRoom is the hub room that carries the messages for one seat, so that
// nothing else listening to the game (other seats, spectators, anything that
// follows the game's events) ever receives them.
func RTCRoom(room string, seat int) string {
	return room + "#rtc#" + strconv.Itoa(seat)
}
