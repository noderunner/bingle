package presence_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/session/presence"
)

type published struct {
	room, typ string
	data      any
}

// host stands in for the session: it records what is published and says who
// has written to whom.
type host struct {
	mu    sync.Mutex
	sent  []published
	wrote map[[2]string]bool
}

func (h *host) Publish(room, typ string, data any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sent = append(h.sent, published{room, typ, data})
}

func (h *host) Now() time.Time                   { return time.Now() }
func (h *host) AllowChat(string, time.Time) bool { return true }

func (h *host) HumanSeat(context.Context, string, string) (int, string, error) {
	return 0, "", errors.New("no seats here")
}

func (h *host) Wrote(from, to string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.wrote[[2]string{from, to}]
}

func (h *host) setWrote(from, to string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.wrote[[2]string{from, to}] = true
}

func (h *host) published(room, typ string) []any {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []any
	for _, p := range h.sent {
		if p.room == room && p.typ == typ {
			out = append(out, p.data)
		}
	}
	return out
}

func here(t *testing.T, p *presence.Presence, addr, name string, hidden bool) {
	t.Helper()
	if _, err := p.Here(addr, name, hidden); err != nil {
		t.Fatal(err)
	}
}

// A hidden person looks gone, unless they have spoken first: by ringing, or by
// writing. A message and a call ask the same question.
func TestCanReach_AHiddenPersonIsReachedOnlyByWhomTheySpokeTo(t *testing.T) {
	h := &host{wrote: map[[2]string]bool{}}
	p := presence.New(h)
	here(t, p, "ana", "@ana", false)
	here(t, p, "bob", "@bob", true)
	here(t, p, "cat", "@cat", false)

	if !p.CanReach("bob", "ana") {
		t.Error("a hidden person cannot reach somebody who is seen")
	}
	if p.CanReach("ana", "bob") || p.CanReach("ana", "gone") {
		t.Error("a hidden person, or one who has gone, can be reached")
	}
	if err := p.JoinDirectCall("ana", "bob"); !errors.Is(err, presence.ErrNoSuchPerson) {
		t.Errorf("ringing a hidden person: %v, want ErrNoSuchPerson", err)
	}

	if err := p.JoinDirectCall("bob", "ana"); err != nil {
		t.Fatal(err)
	}
	if !p.CanReach("ana", "bob") {
		t.Error("whoever a hidden person rang cannot answer")
	}
	if p.CanReach("cat", "bob") {
		t.Error("a ring lets somebody else reach the hidden person")
	}

	h.setWrote("bob", "cat")
	if !p.CanReach("cat", "bob") {
		t.Error("whoever a hidden person wrote to cannot answer")
	}
	if err := p.JoinDirectCall("cat", "bob"); err != nil {
		t.Errorf("answering a hidden person's message with a call: %v", err)
	}
	want := presence.DirectCall{Kind: "ring", From: "bob", Name: "@bob"}
	if got := h.published(presence.DMRoom("ana"), "dm-call"); len(got) != 1 || got[0] != want {
		t.Errorf("ana was told %v, want only %v", got, want)
	}
}

// Somebody who has not said they are here can neither ring nor signal.
func TestDirectCall_NeedsToBeHereAndInTheCall(t *testing.T) {
	h := &host{wrote: map[[2]string]bool{}}
	p := presence.New(h)
	here(t, p, "ana", "@ana", false)
	if err := p.JoinDirectCall("nobody", "ana"); !errors.Is(err, presence.ErrNotHere) {
		t.Errorf("ringing without being here: %v, want ErrNotHere", err)
	}
	if err := p.SignalDirect("ana", "bob", "offer", []byte(`{}`)); !errors.Is(err, presence.ErrNotInCall) {
		t.Errorf("signalling outside a call: %v, want ErrNotInCall", err)
	}
	if err := p.SignalDirect("ana", "bob", "shout", []byte(`{}`)); !errors.Is(err, presence.ErrBadSignal) {
		t.Errorf("a bad kind: %v, want ErrBadSignal", err)
	}
}

// Who is here is safe to use from many requests at once.
func TestHere_ConcurrentUse(t *testing.T) {
	h := &host{wrote: map[[2]string]bool{}}
	p := presence.New(h)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			addr := string(rune('a' + i))
			here(t, p, addr, "@"+addr, i%2 == 0)
			p.CanReach(addr, "a")
			_ = p.JoinDirectCall(addr, "b")
			p.LeaveDirectCall(addr, "")
			p.WhoIsHere()
		}()
	}
	wg.Wait()
	if n := len(p.WhoIsHere()); n != 10 {
		t.Errorf("%d people are seen, want 10", n)
	}
}
