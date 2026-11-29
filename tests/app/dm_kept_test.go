package app_test

// Direct messages are stored, for the days an administrator sets (ADR 0168).

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/store"
)

// keptHistory is POST /dm/history with a body, as one browser reads it.
func keptHistory(t *testing.T, b *browser, body map[string]any) []dmResp {
	t.Helper()
	var out struct {
		Messages []dmResp `json:"messages"`
	}
	if code := b.do("POST", "/api/dm/history", body, &out); code != 200 {
		t.Fatalf("the history %v: %d", body, code)
	}
	return out.Messages
}

// keptThreads is the list of a browser's correspondences, by the address
// each is with.
func keptThreads(t *testing.T, b *browser) map[string]int {
	t.Helper()
	var out struct {
		Threads []struct {
			With  string `json:"with"`
			Count int    `json:"count"`
		} `json:"threads"`
	}
	if code := b.do("POST", "/api/dm/threads", map[string]any{}, &out); code != 200 {
		t.Fatalf("the correspondences: %d", code)
	}
	m := map[string]int{}
	for _, th := range out.Threads {
		m[th.With] = th.Count
	}
	return m
}

// keptStore opens the database a server is using, beside it.
func keptStore(t *testing.T, path string) *store.Store {
	t.Helper()
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func keptAccountID(t *testing.T, st *store.Store, handle string) int64 {
	t.Helper()
	acc, err := st.AccountByHandle(context.Background(), handle)
	if err != nil {
		t.Fatal(err)
	}
	return acc.ID
}

func keptSend(t *testing.T, b *browser, to, text string) dmResp {
	t.Helper()
	var msg dmResp
	if code := b.do("POST", "/api/dm", map[string]any{"to": to, "text": text}, &msg); code != 200 {
		t.Fatalf("writing %q: %d", text, code)
	}
	return msg
}

// A correspondence is read back after a restart, from a second server on the
// same database, and a third account reads nothing of it.
func TestDirectMessages_ReadBackAfterARestart(t *testing.T) {
	cfg := newTestConfig(t)
	a, base := serve(t, cfg)
	anaB, bobB := member(t, a, base, "ana"), member(t, a, base, "bob")
	ana, bob := anaB.here(), bobB.here()
	befriend(t, anaB, bobB, "bob", "ana")
	keptSend(t, anaB, bob, "Fancy a game of Hex?")
	keptSend(t, bobB, ana, "Go on then")
	_ = a.Close()

	a2, base2 := serve(t, cfg)
	bob2 := newBrowser(t, base2)
	if code := bob2.login("bob", "bob's own password"); code != 200 {
		t.Fatalf("Bob signs in again: %d", code)
	}
	got := keptHistory(t, bob2, map[string]any{"with": ana})
	if len(got) != 2 || got[0].Text != "Fancy a game of Hex?" || got[0].From != ana || got[0].To != bob || got[0].Name != "@ana" || got[1].Text != "Go on then" {
		t.Fatalf("after the restart Bob reads %+v", got)
	}
	if th := keptThreads(t, bob2); th[ana] != 2 || len(th) != 1 {
		t.Errorf("Bob's correspondences after the restart: %v", th)
	}
	cyd := member(t, a2, base2, "cyd")
	for _, with := range []string{ana, bob} {
		if got := keptHistory(t, cyd, map[string]any{"with": with}); len(got) != 0 {
			t.Errorf("Cyd reads %+v", got)
		}
		if got := keptHistory(t, cyd, map[string]any{"with": with, "before": 1 << 40}); len(got) != 0 {
			t.Errorf("Cyd reads, further back: %+v", got)
		}
	}
	if th := keptThreads(t, cyd); len(th) != 0 {
		t.Errorf("Cyd's correspondences: %v", th)
	}
}

// A message older than the setting is gone at the sweep and a younger one is
// kept; lowering the setting deletes more at the next.
func TestDirectMessages_KeptForTheDaysSet(t *testing.T) {
	a, base := membersServer(t)
	boss := administrator(t, a, base, "boss")
	anaB, bobB := member(t, a, base, "ana"), member(t, a, base, "bob")
	ana, bob := anaB.here(), bobB.here()
	befriend(t, anaB, bobB, "bob", "ana")
	if code := boss.do("PUT", "/auth/admin/settings", map[string]any{"dm_days": 10}, nil); code != 200 {
		t.Fatalf("setting ten days: %d", code)
	}
	at := func(d time.Duration) { a.Manager().SetClock(func() time.Time { return time.Now().Add(d) }) }
	defer a.Manager().SetClock(time.Now)
	at(-11 * 24 * time.Hour)
	keptSend(t, anaB, bob, "eleven days ago")
	at(-3 * 24 * time.Hour)
	keptSend(t, bobB, ana, "three days ago")
	at(0)
	keptSend(t, anaB, bob, "today")

	if _, err := a.Manager().SweepDirectMessages(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := keptHistory(t, bobB, map[string]any{"with": ana})
	if len(got) != 2 || got[0].Text != "three days ago" || got[1].Text != "today" {
		t.Fatalf("after the sweep at ten days: %+v", got)
	}
	if code := boss.do("PUT", "/auth/admin/settings", map[string]any{"dm_days": 2}, nil); code != 200 {
		t.Fatalf("setting two days: %d", code)
	}
	if _, err := a.Manager().SweepDirectMessages(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := keptHistory(t, anaB, map[string]any{"with": bob}); len(got) != 1 || got[0].Text != "today" {
		t.Fatalf("after the sweep at two days: %+v", got)
	}
}

// The setting is the admin group's alone, signed in and never with a token,
// from 1 to 365, and each change is in the audit log.
func TestDirectMessages_TheSettingIsTheAdministrators(t *testing.T) {
	a, base := membersServer(t)
	boss := administrator(t, a, base, "boss")
	ana := member(t, a, base, "ana")
	guest := newBrowser(t, base)
	var s struct {
		DMDays int `json:"dm_days"`
	}
	if code := boss.do("GET", "/auth/admin/settings", nil, &s); code != 200 || s.DMDays != 60 {
		t.Fatalf("the default: %d %+v", code, s)
	}
	for _, bad := range []any{0, -3, 366, 1000, "thirty", nil} {
		if code := boss.do("PUT", "/auth/admin/settings", map[string]any{"dm_days": bad}, nil); code != http.StatusBadRequest {
			t.Errorf("%v days: %d, want 400", bad, code)
		}
	}
	for _, good := range []int{1, 365, 30} {
		if code := boss.do("PUT", "/auth/admin/settings", map[string]any{"dm_days": good}, &s); code != 200 || s.DMDays != good {
			t.Errorf("%d days: %d %+v", good, code, s)
		}
	}
	var made struct{ Token string }
	if code := boss.do("POST", "/auth/tokens", map[string]any{"name": "a script", "scopes": []string{"play"}}, &made); code != http.StatusCreated {
		t.Fatalf("a token: %d", code)
	}
	for name, c := range map[string]struct {
		do   func(method string, body any) int
		code int
	}{
		"a member": {func(m string, body any) int { return ana.do(m, "/auth/admin/settings", body, nil) }, http.StatusForbidden},
		"a guest":  {func(m string, body any) int { return guest.do(m, "/auth/admin/settings", body, nil) }, http.StatusUnauthorized},
		"the administrator's token": {func(m string, body any) int {
			return doJSONAs(t, made.Token, m, base+"/auth/admin/settings", body, nil)
		}, http.StatusForbidden},
	} {
		if code := c.do("GET", nil); code != c.code {
			t.Errorf("%s reads it: %d, want %d", name, code, c.code)
		}
		if code := c.do("PUT", map[string]any{"dm_days": 5}); code != c.code {
			t.Errorf("%s changes it: %d, want %d", name, code, c.code)
		}
	}
	if code := boss.do("GET", "/auth/admin/settings", nil, &s); code != 200 || s.DMDays != 30 {
		t.Errorf("after the refusals: %d %+v", code, s)
	}
	var events struct {
		Events []struct {
			Account string `json:"account"`
			Kind    string `json:"kind"`
			Detail  string `json:"detail"`
		} `json:"events"`
	}
	boss.do("GET", "/auth/admin/events", nil, &events)
	changes := 0
	for _, e := range events.Events {
		if e.Kind == "setting-changed" {
			changes++
			if e.Account != "boss" || !strings.HasPrefix(e.Detail, "dm_days ") {
				t.Errorf("the audit line: %+v", e)
			}
		}
	}
	if changes != 3 {
		t.Errorf("%d changes in the audit log, want 3", changes)
	}
}

// Deleting an account deletes its correspondences for both people.
func TestDirectMessages_ADeletedAccountsCorrespondencesGo(t *testing.T) {
	cfg := newTestConfig(t)
	a, base := serve(t, cfg)
	anaB, bobB, cydB := member(t, a, base, "ana"), member(t, a, base, "bob"), member(t, a, base, "cyd")
	ana, bob, cyd := anaB.here(), bobB.here(), cydB.here()
	befriend(t, anaB, bobB, "bob", "ana")
	befriend(t, anaB, cydB, "cyd", "ana")
	keptSend(t, anaB, bob, "to Bob")
	keptSend(t, cydB, ana, "to Ana")
	st := keptStore(t, cfg.DBPath)
	if err := a.Manager().DeleteDirectMessagesOf(context.Background(), keptAccountID(t, st, "cyd")); err != nil {
		t.Fatal(err)
	}
	if got := keptHistory(t, anaB, map[string]any{"with": cyd}); len(got) != 0 {
		t.Errorf("Ana still reads %+v", got)
	}
	if got := keptHistory(t, cydB, map[string]any{"with": ana}); len(got) != 0 {
		t.Errorf("Cyd still reads %+v", got)
	}
	if th := keptThreads(t, anaB); len(th) != 1 || th[bob] != 1 {
		t.Errorf("Ana's correspondences: %v", th)
	}
	if th := keptThreads(t, cydB); len(th) != 0 {
		t.Errorf("Cyd's correspondences: %v", th)
	}
}

// A blocked correspondence is hidden from both, answered as one that does not
// exist, and shown again once unblocked.
func TestDirectMessages_ABlockHidesTheCorrespondence(t *testing.T) {
	a, base := membersServer(t)
	anaB, bobB := member(t, a, base, "ana"), member(t, a, base, "bob")
	ana, bob := anaB.here(), bobB.here()
	befriend(t, anaB, bobB, "bob", "ana")
	keptSend(t, anaB, bob, "hello")
	raw := func(b *browser, body map[string]any) string {
		t.Helper()
		var out json.RawMessage
		if code := b.do("POST", "/api/dm/history", body, &out); code != 200 {
			t.Fatalf("the history: %d", code)
		}
		return string(out)
	}
	nobody := strings.Repeat("0", 16)
	missing := raw(anaB, map[string]any{"with": nobody})
	if code := friendPost(anaB, "block", map[string]any{"handle": "bob"}); code != 200 {
		t.Fatalf("Ana blocks Bob: %d", code)
	}
	for who, c := range map[string]struct {
		b    *browser
		with string
	}{"Ana": {anaB, bob}, "Bob": {bobB, ana}} {
		for _, body := range []map[string]any{{"with": c.with}, {"with": c.with, "before": 1 << 40, "limit": 5}, {"with": c.with, "after": 0}} {
			if got := raw(c.b, body); got != missing {
				t.Errorf("%s reads %s, and a correspondence that does not exist %s", who, got, missing)
			}
		}
		if th := keptThreads(t, c.b); len(th) != 0 {
			t.Errorf("%s's correspondences while blocked: %v", who, th)
		}
	}
	if code := friendPost(anaB, "unblock", map[string]any{"handle": "bob"}); code != 200 {
		t.Fatalf("Ana unblocks Bob: %d", code)
	}
	if got := keptHistory(t, bobB, map[string]any{"with": ana}); len(got) != 1 || got[0].Text != "hello" {
		t.Errorf("unblocked, Bob reads %+v", got)
	}
	if th := keptThreads(t, anaB); th[bob] != 1 {
		t.Errorf("unblocked, Ana's correspondences: %v", th)
	}
}

// Somebody hidden who wrote can be rung for two hours after, not for as long
// as the message is kept; written to, as a friend, they can be all along.
func TestDirectMessages_AHiddenWriterIsReachableForTwoHours(t *testing.T) {
	a, base := membersServer(t)
	anaB, bobB := member(t, a, base, "ana"), member(t, a, base, "bob")
	befriend(t, anaB, bobB, "bob", "ana")
	ana, bob := anaB.here(), bobB.here()
	if code := bobB.do("PUT", "/api/friends/settings", map[string]any{"show_presence": false}, nil); code != 200 {
		t.Fatalf("Bob hides: %d", code)
	}
	keptSend(t, bobB, ana, "only me")
	canCall := func() bool {
		for _, f := range friendsOf(t, anaB).Friends {
			if f.Handle == "bob" {
				return f.CanCall
			}
		}
		return false
	}
	if !canCall() {
		t.Error("Ana cannot ring Bob at once")
	}
	defer a.Manager().SetClock(time.Now)
	a.Manager().SetClock(func() time.Time { return time.Now().Add(2*time.Hour + time.Minute) })
	if code := anaB.do("POST", "/api/dm/call", map[string]any{"to": bob, "join": true}, nil); code != 404 {
		t.Errorf("Ana rings two hours later: %d, want 404", code)
	}
	if canCall() {
		t.Error("two hours later Ana can ring Bob")
	}
	if code := anaB.do("POST", "/api/dm", map[string]any{"to": bob, "text": "still there?"}, nil); code != 200 {
		t.Errorf("Ana writes two hours later: %d, want 200", code)
	}
	if got := keptHistory(t, anaB, map[string]any{"with": bob}); len(got) != 2 {
		t.Errorf("the correspondence: %+v", got)
	}
}

// A history gives the latest 100, and older ones with before and limit; after
// gives those after a message, as it always did.
func TestDirectMessages_ReadingFurtherBack(t *testing.T) {
	cfg := newTestConfig(t)
	a, base := serve(t, cfg)
	anaB, bobB := member(t, a, base, "ana"), member(t, a, base, "bob")
	_, bob := anaB.here(), bobB.here()
	befriend(t, anaB, bobB, "bob", "ana")
	keptWrite(t, cfg.DBPath, "ana", "bob", 250)

	latest := keptHistory(t, anaB, map[string]any{"with": bob})
	if len(latest) != 100 || latest[0].Text != "151" || latest[99].Text != "250" {
		t.Fatalf("the latest: %d, %s to %s", len(latest), latest[0].Text, latest[len(latest)-1].Text)
	}
	older := keptHistory(t, anaB, map[string]any{"with": bob, "before": latest[0].ID, "limit": 30})
	if len(older) != 30 || older[0].Text != "121" || older[29].Text != "150" {
		t.Fatalf("thirty before: %d %+v", len(older), older)
	}
	most := keptHistory(t, anaB, map[string]any{"with": bob, "before": latest[0].ID, "limit": 1000})
	if len(most) != 150 || most[0].Text != "1" {
		t.Errorf("a limit over 200 gives %d", len(most))
	}
	after := keptHistory(t, anaB, map[string]any{"with": bob, "after": latest[97].ID})
	if len(after) != 2 || after[0].Text != "249" || after[1].Text != "250" {
		t.Errorf("after: %+v", after)
	}
	if code := anaB.do("POST", "/api/dm/history", map[string]any{"with": bob, "limit": -1}, nil); code != http.StatusBadRequest {
		t.Errorf("a negative limit: %d, want 400", code)
	}
}

// keptWrite stores n messages from one account to another, numbered from 1,
// beside the server: faster than any limit lets a person type.
func keptWrite(t *testing.T, dbPath, from, to string, n int) {
	t.Helper()
	st := keptStore(t, dbPath)
	f, o := keptAccountID(t, st, from), keptAccountID(t, st, to)
	for i := 1; i <= n; i++ {
		if _, err := st.AddDirectMessage(context.Background(), f, o, strconv.Itoa(i), time.Now(), 5000); err != nil {
			t.Fatal(err)
		}
	}
}

// The window shows the latest messages of a long correspondence and loads the
// older ones as it is scrolled to the top, keeping the reader's place.
func TestWebDirectMessages_ScrollingUpLoadsOlderMessages(t *testing.T) {
	cfg := newTestConfig(t)
	a, baseURL := serve(t, cfg)
	ana, cancelA := newChromedpContext(t, 90*time.Second)
	defer cancelA()
	bo, cancelB := newChromedpContext(t, 90*time.Second)
	defer cancelB()
	openAs(t, ana, a, baseURL, "ana")
	openAs(t, bo, a, baseURL, "bob")
	befriendInChrome(t, ana, bo, "bob")
	keptWrite(t, cfg.DBPath, "bob", "ana", 150)

	clickSel(t, ana, "#open-friends")
	lines := `document.querySelectorAll("#dm-log .chat-line")`
	waitJS(t, ana, "the latest hundred", lines+`.length === 100 && `+lines+`[0].textContent.includes("51")`, 15*time.Second)
	if !evalBool(t, ana, `(function () { var l = document.getElementById("dm-log"); return l.scrollHeight > l.clientHeight && l.scrollTop + l.clientHeight >= l.scrollHeight - 8; })()`) {
		t.Fatal("the log does not open on the latest message")
	}
	if err := runSteps(ana, stepEval(`(function () { document.getElementById("dm-log").scrollTop = 0; return true; })()`)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ana, "the older fifty", lines+`.length === 150 && `+lines+`[0].textContent.includes("1")`, 15*time.Second)
	if !evalBool(t, ana, `(function () {
		var l = document.getElementById("dm-log");
		var was = [...document.querySelectorAll("#dm-log .chat-line")][50].getBoundingClientRect().top - l.getBoundingClientRect().top;
		return l.scrollTop > 0 && l.scrollTop + l.clientHeight < l.scrollHeight - 8 && was >= -40 && was < l.clientHeight;
	})()`) {
		t.Error("loading the older messages lost the reader's place")
	}
}
