package presence

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
)

// A call between two people who are here: the ringing, the WebRTC messages
// with which their browsers find each other, and the rule that a browser is
// in one call at a time, a game's or a direct one.

// ErrNotInCall is returned for a message about a call that is not up.
var ErrNotInCall = errors.New("session: there is no call with that person")

// DirectSignal is the wire form of a "dm-rtc" event: one browser's WebRTC
// message for another.
type DirectSignal struct {
	From string          `json:"from"`
	Kind string          `json:"kind"` // "offer", "answer", "ice" or "retry"
	Data json.RawMessage `json:"data"`
}

// DirectCall is the wire form of a "dm-call" event: somebody is calling, or a
// call has ended. A ring still waiting for an answer when /ws-dm opens follows
// its ready event, and may come twice.
type DirectCall struct {
	// Kind is "ring" (this person wants to talk, or has answered) or "end".
	Kind string `json:"kind"`
	From string `json:"from"`
	Name string `json:"name,omitempty"`
	// Dropped says the call ended because the person joined another one.
	Dropped bool `json:"dropped,omitempty"`
	// Declined says the one being rung would not answer.
	Declined bool `json:"declined,omitempty"`
}

// PendingRings are the rings still waiting for this browser: somebody who is
// still here has called it, and it has neither answered nor declined. A ring
// is pushed only to the sockets open when it is made, so /ws-dm sends these
// again when one opens, after a sign-in or a reconnect (#232).
func (p *Presence) PendingRings(address string) []DirectCall {
	var out []DirectCall
	for _, from := range p.calls.ringing(address) {
		if name := p.NameHere(from); name != "" {
			out = append(out, DirectCall{Kind: "ring", From: from, Name: name})
		}
	}
	return out
}

// ---- a call between two people ---------------------------------------------

// JoinDirectCall says that this browser wants to talk to the address to (or,
// when they are already calling, that it answers). The other side is told, and
// any other call this browser was in is left: one voice at a time.
func (p *Presence) JoinDirectCall(from, to string) error {
	name := p.NameHere(from)
	if name == "" {
		return ErrNotHere
	}
	if to == "" || to == from {
		return fmt.Errorf("%w: call somebody else", ErrNoSuchPerson)
	}
	if !p.CanReach(from, to) {
		return ErrNoSuchPerson
	}
	p.claimVoice(from, CallWhere{Peer: to})
	p.host.Publish(DMRoom(to), "dm-call", DirectCall{Kind: "ring", From: from, Name: name})
	return nil
}

// LeaveDirectCall ends the call this browser is in with to (with anybody when
// to is empty), telling the other side. When it is in no call with to but to
// is ringing it, it declines: the caller's ring ends and they are told.
func (p *Presence) LeaveDirectCall(from, to string) {
	if where, ok := p.calls.in(from); ok && (to == "" || where.Peer == to) {
		p.calls.release(from)
		if where.Peer != "" {
			// The call ends for both: the other side is no longer in it either.
			p.calls.releaseIf(where.Peer, CallWhere{Peer: from})
			p.host.Publish(DMRoom(where.Peer), "dm-call", DirectCall{Kind: "end", From: from})
		}
		return
	}
	if to != "" && to != from && p.calls.releaseIf(to, CallWhere{Peer: from}) {
		p.host.Publish(DMRoom(to), "dm-call", DirectCall{Kind: "end", From: from, Declined: true})
	}
}

// SignalDirect relays one WebRTC message from this browser to the person it is
// in a call with. The data is passed on untouched and never logged: it carries
// network addresses.
func (p *Presence) SignalDirect(from, to, kind string, data json.RawMessage) error {
	switch kind {
	case "offer", "answer", "ice", "retry":
	default:
		return fmt.Errorf("%w: kind must be offer, answer, ice or retry", ErrBadSignal)
	}
	if len(data) == 0 || len(data) > maxSignalBytes || !json.Valid(data) || string(data) == "null" {
		return fmt.Errorf("%w: data must be JSON of at most %d bytes", ErrBadSignal, maxSignalBytes)
	}
	if where, ok := p.calls.in(from); !ok || where.Peer != to {
		return ErrNotInCall
	}
	if !p.host.AllowChat("dmrtc|"+from, p.host.Now()) {
		return ErrSignalTooFast
	}
	p.host.Publish(DMRoom(to), "dm-rtc", DirectSignal{From: from, Kind: kind, Data: data})
	return nil
}

// ---- one voice at a time ----------------------------------------------------

// CallWhere says where a browser's voice is: in the call of a game (Room, Seat
// and the Name that seat is held by) or in a direct call with Peer.
type CallWhere struct {
	Room string
	Seat int
	Name string
	Peer string
}

// callRegistry remembers the one call each principal is in. An anonymous
// client is not tracked, and keeps the old free-for-all.
type callRegistry struct {
	mu sync.Mutex
	at map[string]CallWhere
}

// claim puts addr in where and returns the call it was in before, if any.
func (c *callRegistry) claim(addr string, where CallWhere) (CallWhere, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at == nil {
		c.at = map[string]CallWhere{}
	}
	old, had := c.at[addr]
	c.at[addr] = where
	return old, had
}

// release takes addr out of whatever call it was in.
func (c *callRegistry) release(addr string) (CallWhere, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	old, had := c.at[addr]
	delete(c.at, addr)
	return old, had
}

// releaseIf takes addr out of its call if that call is where, and says
// whether it did.
func (c *callRegistry) releaseIf(addr string, where CallWhere) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, had := c.at[addr]; !had || old != where {
		return false
	}
	delete(c.at, addr)
	return true
}

// ringing lists, in order, who is calling addr without addr having answered.
func (c *callRegistry) ringing(addr string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for from, w := range c.at {
		if w.Peer == addr && c.at[addr] != (CallWhere{Peer: from}) {
			out = append(out, from)
		}
	}
	slices.Sort(out)
	return out
}

// in reports the call addr is in.
func (c *callRegistry) in(addr string) (CallWhere, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	w, ok := c.at[addr]
	return w, ok
}

// claimVoice puts a browser in one call and takes it out of any other: a person
// can be in one voice chat at a time, and joining a new one leaves the old.
func (p *Presence) claimVoice(addr string, where CallWhere) {
	if addr == "" {
		return
	}
	old, had := p.calls.claim(addr, where)
	if !had || old == where {
		return
	}
	switch {
	case old.Room != "":
		if p.voice.set(old.Room, old.Seat, old.Name, false, nil) {
			p.host.Publish(old.Room, "voice", VoiceEventData{Kind: "leave", Seat: old.Seat, Name: old.Name})
		}
	case old.Peer != "":
		p.calls.releaseIf(old.Peer, CallWhere{Peer: addr})
		p.host.Publish(DMRoom(old.Peer), "dm-call", DirectCall{Kind: "end", From: addr})
		p.host.Publish(DMRoom(addr), "dm-call", DirectCall{Kind: "end", From: old.Peer, Dropped: true})
	}
}

// dropVoiceClaim forgets where a browser's voice was (it has left of its own
// accord).
func (p *Presence) dropVoiceClaim(addr string) {
	if addr != "" {
		p.calls.release(addr)
	}
}
