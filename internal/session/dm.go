package session

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/noderunner/bingle/internal/session/presence"
	"github.com/noderunner/bingle/internal/store"
)

// Direct messages: two accounts that are here (see package presence) write
// to each other, and may put a voice call up between them (ADR 0073).
//
// A message is addressed to the **address** of an account and sent by a
// signed-in one, so its sender is the account it says — under its handle —
// and anybody who is here can be written to.
//
// Nothing is stored: the messages live in memory, the last few hundred per
// pair, and a correspondence is forgotten a couple of hours after its last
// message (and at a restart). It is a way to say "fancy a game?", not a mailbox.
//
// Delivery is the hub: a browser listens on a channel of its own (presence.DMRoom) over
// /ws-dm, and messages, the ringing of a call and the small WebRTC messages of
// one all travel on it — REST in, WebSocket out, as a game's voice chat does.

const (
	// maxDMRunes bounds one message.
	maxDMRunes = 500
	// maxDMThread is how many messages a pair keeps, and maxDMThreads how
	// many pairs are remembered at once.
	maxDMThread  = 200
	maxDMThreads = 2000
	// dmTTL is how long after its last message a correspondence is kept.
	dmTTL = 2 * time.Hour
)

// DirectMessage is one message from one browser to another.
type DirectMessage struct {
	ID int64 `json:"id"`
	// From and To are addresses; Name is what the sender went by.
	From string `json:"from"`
	Name string `json:"name"`
	To   string `json:"to"`
	Text string `json:"text"`
	At   string `json:"at"`
	// Translation is the message in its reader's language (ADR 0143): only in
	// the correspondence as POST /dm/history gives it, to the one it was
	// written to; a "dm-translation" event brings it as it is made. Kept in
	// memory with the message, and forgotten with it.
	Translation *ChatTranslation `json:"translation,omitempty"`
}

// DirectThread is one correspondence, as the list of them shows it.
type DirectThread struct {
	// With is the other person's address, and Name what they go by (empty
	// once they have gone).
	With   string `json:"with"`
	Name   string `json:"name,omitempty"`
	LastID int64  `json:"last_id"`
	LastAt string `json:"last_at"`
	// Text is the last thing said, and Count how many messages are kept.
	Text  string `json:"text"`
	Count int    `json:"count"`
}

// dmKey names the correspondence between two addresses, whichever way round.
func dmKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + "|" + b
}

type dmThread struct {
	msgs []DirectMessage
	last time.Time
	// tr is what each message came to in each language its reader read it in
	// (ADR 0143), by message: in memory only, as the messages are.
	tr map[int64]map[string]store.ChatTranslation
}

// dmBox holds every correspondence in memory.
type dmBox struct {
	mu      sync.Mutex
	threads map[string]*dmThread
	nextID  int64
}

// add appends a message and returns it, with its number.
func (b *dmBox) add(msg DirectMessage, now time.Time) DirectMessage {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.threads == nil {
		b.threads = map[string]*dmThread{}
	}
	b.sweep(now)
	b.nextID++
	msg.ID = b.nextID
	key := dmKey(msg.From, msg.To)
	t := b.threads[key]
	if t == nil {
		t = &dmThread{}
		b.threads[key] = t
	}
	t.msgs = append(t.msgs, msg)
	if len(t.msgs) > maxDMThread {
		for _, gone := range t.msgs[:len(t.msgs)-maxDMThread] {
			delete(t.tr, gone.ID)
		}
		t.msgs = t.msgs[len(t.msgs)-maxDMThread:]
	}
	t.last = now
	return msg
}

// sweep forgets the correspondences nobody has added to for a while, and the
// oldest of them when there are too many. The caller holds the lock.
func (b *dmBox) sweep(now time.Time) {
	for key, t := range b.threads {
		if now.Sub(t.last) > dmTTL {
			delete(b.threads, key)
		}
	}
	for len(b.threads) > maxDMThreads {
		oldest, at := "", time.Time{}
		for key, t := range b.threads {
			if oldest == "" || t.last.Before(at) {
				oldest, at = key, t.last
			}
		}
		delete(b.threads, oldest)
	}
}

// keepTranslation keeps what message id of the correspondence pair came to in
// lang, while the message is kept.
func (b *dmBox) keepTranslation(pair string, id int64, lang string, kept store.ChatTranslation) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.threads[pair]
	if t == nil || !slices.ContainsFunc(t.msgs, func(m DirectMessage) bool { return m.ID == id }) {
		return
	}
	if t.tr == nil {
		t.tr = map[int64]map[string]store.ChatTranslation{}
	}
	if t.tr[id] == nil {
		t.tr[id] = map[string]store.ChatTranslation{}
	}
	t.tr[id][lang] = kept
}

// translations are what the messages ids of the correspondence pair came to
// in lang.
func (b *dmBox) translations(pair string, ids []int64, lang string) map[int64]store.ChatTranslation {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[int64]store.ChatTranslation{}
	t := b.threads[pair]
	if t == nil {
		return out
	}
	for _, id := range ids {
		if k, ok := t.tr[id][lang]; ok {
			out[id] = k
		}
	}
	return out
}

// wrote says whether from has written to other in what is still kept.
func (b *dmBox) wrote(from, other string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.threads[dmKey(from, other)]
	if t == nil {
		return false
	}
	for _, m := range t.msgs {
		if m.From == from {
			return true
		}
	}
	return false
}

// thread returns the messages between two addresses after afterID.
func (b *dmBox) thread(a, other string, afterID int64) []DirectMessage {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.threads[dmKey(a, other)]
	if t == nil {
		return nil
	}
	out := make([]DirectMessage, 0, len(t.msgs))
	for _, m := range t.msgs {
		if m.ID > afterID {
			out = append(out, m)
		}
	}
	return out
}

// threadsOf lists the correspondences one address has, the newest first.
func (b *dmBox) threadsOf(addr string) []DirectThread {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []DirectThread
	for key, t := range b.threads {
		one, two, _ := strings.Cut(key, "|")
		with := ""
		switch addr {
		case one:
			with = two
		case two:
			with = one
		default:
			continue
		}
		if len(t.msgs) == 0 {
			continue
		}
		last := t.msgs[len(t.msgs)-1]
		out = append(out, DirectThread{With: with, LastID: last.ID, LastAt: last.At, Text: last.Text, Count: len(t.msgs)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastID > out[j].LastID })
	return out
}

// SendDirect writes text from the account at address from to the address
// to, and delivers it to both of them (so every tab of the sender sees it too).
// It is put into the language of the one it is written to, when they read in
// another (ADR 0143).
func (m *Manager) SendDirect(ctx context.Context, from, to, text string) (DirectMessage, error) {
	name := m.presence.NameHere(from)
	if name == "" {
		return DirectMessage{}, presence.ErrNotHere
	}
	if to == "" || to == from {
		return DirectMessage{}, fmt.Errorf("%w: write to somebody else", presence.ErrNoSuchPerson)
	}
	if !m.presence.CanReach(from, to) {
		return DirectMessage{}, presence.ErrNoSuchPerson
	}
	text = cleanChat(text)
	if text == "" {
		return DirectMessage{}, ErrChatEmpty
	}
	if utf8.RuneCountInString(text) > maxDMRunes {
		return DirectMessage{}, fmt.Errorf("session: a message is at most %d characters", maxDMRunes)
	}
	now := m.now().UTC()
	if !m.chat.allow("dm|"+from, now) {
		return DirectMessage{}, ErrChatTooFast
	}
	msg := m.dms.add(DirectMessage{From: from, Name: name, To: to, Text: text, At: now.Format(time.RFC3339)}, now)
	m.hub.publish(presence.DMRoom(to), Event{Type: "dm", Data: msg})
	m.hub.publish(presence.DMRoom(from), Event{Type: "dm", Data: msg})
	m.translateSaid(ctx, lineToTranslate{kind: directChat, room: presence.DMRoom(to), pair: dmKey(from, to), id: msg.ID, text: msg.Text,
		keep: []string{name, m.presence.NameHere(to)}})
	return msg, nil
}

// DirectMessages returns the correspondence between this browser and another,
// after the message afterID (0 for all of it): what the other wrote in the
// request's reader's language, once it has been made.
func (m *Manager) DirectMessages(ctx context.Context, addr, with string, afterID int64) []DirectMessage {
	out := m.dms.thread(addr, with, afterID)
	if out == nil {
		out = []DirectMessage{}
	}
	m.translationsOf(ctx, directChat, presence.DMRoom(addr), dmKey(addr, with), len(out), []string{m.presence.NameHere(addr), m.presence.NameHere(with)},
		func(i int) (int64, string, bool) { return out[i].ID, out[i].Text, out[i].From == addr },
		func(i int, t ChatTranslation) { out[i].Translation = &t })
	return out
}

// DirectThreads lists the correspondences of this browser, newest first, with
// the names of the people who are still here.
func (m *Manager) DirectThreads(addr string) []DirectThread {
	out := m.dms.threadsOf(addr)
	for i := range out {
		out[i].Name = m.presence.SeenHere(out[i].With)
	}
	if out == nil {
		out = []DirectThread{}
	}
	return out
}

// SubscribeDirect returns a channel of the events for one browser — its
// messages, the ringing of a call and the WebRTC messages of one — and a
// function that stops the delivery.
func (m *Manager) SubscribeDirect(address string) (<-chan Event, func()) {
	return m.hub.subscribe(presence.DMRoom(address))
}
