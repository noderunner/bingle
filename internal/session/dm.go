package session

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/noderunner/bingle/internal/mail"
	"github.com/noderunner/bingle/internal/session/presence"
	"github.com/noderunner/bingle/internal/store"
)

// Direct messages: a signed-in account that is here (see package presence)
// writes to a friend, here or not, and two friends who are both here may put a
// voice call up between them (ADR 0073).
//
// A message is addressed to the **address** of an account and sent by a
// signed-in one, so its sender is the account it says — under its handle.
//
// A correspondence is stored (ADR 0168): by the two accounts, as plain text,
// for the number of days an administrator sets (60 unless changed), at most
// maxDMThread messages a pair. Only its two accounts can read it, and while
// either has blocked the other it is hidden from both, as if it did not exist.
//
// It is a mailbox between friends (ADR 0169): a friend who is away finds what
// was written when they come back, each account's server-side mark says how
// far it has read, and a friend who asked for it is mailed, once until they
// read, that something waits. Nothing the writer is answered says whether the
// friend is here, hidden or gone.
//
// Delivery is the hub: a browser listens on a channel of its own (presence.DMRoom) over
// /ws-dm, and messages, the ringing of a call and the small WebRTC messages of
// one all travel on it — REST in, WebSocket out, as a game's voice chat does.

const (
	// maxDMRunes bounds one message.
	maxDMRunes = 500
	// maxDMThread is how many messages a pair keeps: the oldest go first.
	maxDMThread = 5000
	// dmLatest is how many messages a history gives unless asked for fewer,
	// and maxDMLatest the most it gives.
	dmLatest    = 100
	maxDMLatest = 200
	// dmAnswerFor is how long somebody hidden who wrote can be answered
	// (presence.CanReach): as long as memory used to keep a correspondence.
	dmAnswerFor = 2 * time.Hour
	// dmSweepEvery is how often the messages older than the setting go.
	dmSweepEvery = time.Hour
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
	// written to; a "dm-translation" event brings it as it is made. Kept with
	// the message, and deleted with it.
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
	// Unread is how many of the other's messages come after the last this
	// account read (POST /dm/read), on whatever device (ADR 0169).
	Unread int `json:"unread"`
}

// DirectRead is how far an account has read one correspondence: the data of
// /ws-dm's "dm-read" event, which tells its other pages and devices when one
// of them reads (ADR 0169).
type DirectRead struct {
	// With is the other person's address.
	With string `json:"with"`
	// LastReadID is the last message read, and Unread how many of the
	// other's come after it, counting up to the message LastID.
	LastReadID int64 `json:"last_read_id"`
	Unread     int   `json:"unread"`
	LastID     int64 `json:"last_id"`
}

// DirectQuery is which messages of a correspondence a history asks for: those
// before the message Before or after the message After (0 for neither), at most
// Limit (0 for dmLatest) of them.
type DirectQuery struct {
	Before, After int64
	Limit         int
}

// directOf is a stored message as the API names it, by addresses.
func directOf(row store.DirectMessage) DirectMessage {
	return DirectMessage{
		ID:   row.ID,
		From: presence.AddressOf(row.SenderPrincipal),
		Name: "@" + row.SenderHandle,
		To:   presence.AddressOf(row.RecipientPrincipal),
		Text: row.Body,
		At:   row.CreatedAt.UTC().Format(time.RFC3339),
	}
}

// SendDirect writes text from the account me, which must be here, to the
// address to, a friend whether or not they are here, and delivers it to any
// page either has open (so every tab of the sender sees it too). It is stored,
// put into the language of the one it is written to when they read in another
// (ADR 0143), and mailed about if they asked for that and have no page open
// (ADR 0169). Nothing in the answer, or in how long it takes, depends on
// whether the friend is here.
func (m *Manager) SendDirect(ctx context.Context, me store.Account, to, text string) (DirectMessage, error) {
	from := presence.AddressOf(me.PrincipalID)
	name := m.presence.NameHere(from)
	if name == "" {
		return DirectMessage{}, presence.ErrNotHere
	}
	if to == "" || to == from {
		return DirectMessage{}, fmt.Errorf("%w: write to somebody else", presence.ErrNoSuchPerson)
	}
	// Looked for among the account's own friends only, so for anybody else
	// the answer is the same whether the address is somebody's or here.
	friend, err := m.friendAt(ctx, me.ID, to)
	if err != nil {
		return DirectMessage{}, err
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
	row, err := m.store.AddDirectMessage(ctx, me.ID, friend.OtherID, text, now, maxDMThread)
	if err != nil {
		return DirectMessage{}, err
	}
	msg := directOf(row)
	m.hub.publish(presence.DMRoom(to), Event{Type: "dm", Data: msg})
	m.hub.publish(presence.DMRoom(from), Event{Type: "dm", Data: msg})
	m.translateSaid(ctx, lineToTranslate{kind: directChat, room: presence.DMRoom(to), id: msg.ID, text: msg.Text,
		keep: []string{name, "@" + friend.Handle}})
	// After the answer, whatever it finds: the writer cannot tell from it
	// whether a mail went.
	m.detach(func(ctx context.Context) { m.mailDirect(ctx, me, friend.OtherID, to) })
	return msg, nil
}

// mailDirect tells the account readerID, at the address to, that me has
// written, when it asked for that, has a confirmed address and no /ws-dm socket
// open, and has not been mailed about this correspondence since it last read
// it. The mail never carries the message. A failure to send is no failure of
// the message, which is stored.
func (m *Manager) mailDirect(ctx context.Context, me store.Account, readerID int64, to string) {
	if !m.MailEnabled() || m.hub.count(presence.DMRoom(to)) > 0 {
		return
	}
	reader, err := m.store.AccountByID(ctx, readerID)
	if err != nil || !reader.EmailVerified || reader.Status != store.AccountActive {
		return
	}
	settings, err := m.store.FriendSettings(ctx, reader.ID)
	if err != nil || !settings.MailMessages {
		return
	}
	claimed, err := m.store.ClaimDirectMail(ctx, reader.ID, me.ID, m.now().UTC())
	if err != nil || !claimed {
		return
	}
	_ = m.SendAccountMail(ctx, "dm", reader.Email, "", func(base string) mail.Message {
		return mail.DirectMessageWaiting(reader.MailLanguage(), reader.Email, me.Handle, base)
	})
}

// MarkDirectRead marks the correspondence of the account me with the address
// with read up to the message upTo, and tells the account's other pages. A
// correspondence that does not exist, or is hidden, is left alone, and the
// answer is the same.
func (m *Manager) MarkDirectRead(ctx context.Context, me store.Account, with string, upTo int64) error {
	other, ok, err := m.correspondentAt(ctx, me.ID, with)
	if err != nil || !ok {
		return err
	}
	read, err := m.store.MarkDirectRead(ctx, me.ID, other.Account, upTo)
	if err != nil || read.LastID == 0 {
		return err
	}
	m.hub.publish(presence.DMRoom(presence.AddressOf(me.PrincipalID)), Event{Type: "dm-read",
		Data: DirectRead{With: with, LastReadID: read.LastReadID, Unread: read.Unread, LastID: read.LastID}})
	return nil
}

// correspondentAt finds the correspondence of the account me with the address
// with. One hidden by a block, or with a deleted account, is not found, as one
// that does not exist is not.
func (m *Manager) correspondentAt(ctx context.Context, me int64, with string) (store.Correspondent, bool, error) {
	if with == "" {
		return store.Correspondent{}, false, nil
	}
	list, err := m.store.Correspondents(ctx, me)
	if err != nil {
		return store.Correspondent{}, false, err
	}
	for _, c := range list {
		if presence.AddressOf(c.PrincipalID) == with {
			return c, true, nil
		}
	}
	return store.Correspondent{}, false, nil
}

// DirectMessages returns part of the correspondence of the account me with
// the address with, oldest first: the latest messages, or those before or after
// one. What the other wrote comes in the request's reader's language, once it
// has been made. A correspondence that does not exist, or is hidden, is empty.
func (m *Manager) DirectMessages(ctx context.Context, me store.Account, with string, q DirectQuery) ([]DirectMessage, error) {
	out := []DirectMessage{}
	other, ok, err := m.correspondentAt(ctx, me.ID, with)
	if err != nil || !ok {
		return out, err
	}
	if q.Limit <= 0 {
		q.Limit = dmLatest
	}
	q.Limit = min(q.Limit, maxDMLatest)
	rows, err := m.store.DirectMessages(ctx, me.ID, other.Account, store.DirectQuery{Before: q.Before, After: q.After, Limit: q.Limit})
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		out = append(out, directOf(r))
	}
	addr := presence.AddressOf(me.PrincipalID)
	m.translationsOf(ctx, directChat, presence.DMRoom(addr), len(out), []string{"@" + me.Handle, "@" + other.Handle},
		func(i int) (int64, string, bool) { return out[i].ID, out[i].Text, out[i].From == addr },
		func(i int, t ChatTranslation) { out[i].Translation = &t })
	return out, nil
}

// DirectThreads lists the correspondences of the account me, newest first,
// with the names of the people who can be seen to be here.
func (m *Manager) DirectThreads(ctx context.Context, me store.Account) ([]DirectThread, error) {
	out := []DirectThread{}
	list, err := m.store.Correspondents(ctx, me.ID)
	if err != nil {
		return out, err
	}
	for _, c := range list {
		with := presence.AddressOf(c.PrincipalID)
		out = append(out, DirectThread{With: with, Name: m.presence.SeenHere(with), LastID: c.LastID,
			LastAt: c.LastAt.UTC().Format(time.RFC3339), Text: c.LastBody, Count: c.Count, Unread: c.Unread})
	}
	return out, nil
}

// wroteLately says whether the account here at the address from has written to
// the one here at to within dmAnswerFor. It reads the store with no lock held.
func (m *Manager) wroteLately(from, to string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a, ok := m.accountHere(ctx, from)
	if !ok {
		return false
	}
	b, ok := m.accountHere(ctx, to)
	if !ok {
		return false
	}
	wrote, err := m.store.WroteDirectSince(ctx, a.ID, b.ID, m.now().UTC().Add(-dmAnswerFor))
	if err != nil {
		m.logger().Warn("direct messages: reading who wrote", "err", err)
		return false
	}
	return wrote
}

// accountHere is the account of the browser here at an address: the handle it
// is here under, whose principal must hash to that address.
func (m *Manager) accountHere(ctx context.Context, address string) (store.Account, bool) {
	handle := strings.TrimPrefix(m.presence.NameHere(address), "@")
	if handle == "" {
		return store.Account{}, false
	}
	a, err := m.store.AccountByHandle(ctx, handle)
	if err != nil || presence.AddressOf(a.PrincipalID) != address {
		return store.Account{}, false
	}
	return a, true
}

// DeleteDirectMessagesOf deletes every correspondence of an account, for both
// of its people. Whatever deletes an account calls it (ADR 0168).
func (m *Manager) DeleteDirectMessagesOf(ctx context.Context, accountID int64) error {
	_, err := m.store.DeleteDirectMessagesOf(ctx, accountID)
	return err
}

// SweepDirectMessages deletes the messages older than the number of days the
// setting says, read each time, and returns how many went.
func (m *Manager) SweepDirectMessages(ctx context.Context) (int64, error) {
	days, err := m.store.DMDays(ctx)
	if err != nil {
		return 0, err
	}
	return m.store.DeleteDirectMessagesBefore(ctx, m.now().UTC().Add(-time.Duration(days)*24*time.Hour))
}

// RunDirectSweep runs SweepDirectMessages now and then hourly until ctx ends.
func (m *Manager) RunDirectSweep(ctx context.Context) {
	sweep := func() {
		if n, err := m.SweepDirectMessages(ctx); err != nil {
			m.logger().Error("direct messages: the sweep", "err", err)
		} else if n > 0 {
			m.logger().Info("direct messages: removed those older than the setting", "messages", n)
		}
	}
	sweep()
	t := time.NewTicker(dmSweepEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			sweep()
		}
	}
}

// SubscribeDirect returns a channel of the events for one browser — its
// messages, the ringing of a call and the WebRTC messages of one — and a
// function that stops the delivery.
func (m *Manager) SubscribeDirect(address string) (<-chan Event, func()) {
	return m.hub.subscribe(presence.DMRoom(address))
}
