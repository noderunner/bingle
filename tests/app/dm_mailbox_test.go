package app_test

// Direct messages are a mailbox between friends (ADR 0169): a friend who is
// away is written to and finds it on return, how much is unread is the
// server's, and a friend who asked for it is mailed, once until they read.

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/config"
	"github.com/noderunner/bingle/internal/mail/fakesmtp"
)

// mailboxThreads is a browser's correspondences, by the address each is with:
// how many messages are kept and how many are unread.
func mailboxThreads(t *testing.T, b *browser) map[string][2]int {
	t.Helper()
	var out struct {
		Threads []struct {
			With   string `json:"with"`
			Count  int    `json:"count"`
			Unread int    `json:"unread"`
		} `json:"threads"`
	}
	if code := b.do("POST", "/api/dm/threads", map[string]any{}, &out); code != 200 {
		t.Fatalf("the correspondences: %d", code)
	}
	m := map[string][2]int{}
	for _, th := range out.Threads {
		m[th.With] = [2]int{th.Count, th.Unread}
	}
	return m
}

// mailboxRead marks a correspondence read up to a message.
func mailboxRead(t *testing.T, b *browser, with string, id int64) {
	t.Helper()
	if code := b.do("POST", "/api/dm/read", map[string]any{"with": with, "id": id}, nil); code != 200 {
		t.Fatalf("marking it read: %d", code)
	}
}

// mailboxEvent waits for an event of one type on a /ws-dm socket.
func mailboxEvent(t *testing.T, r *reader, typ string, wait time.Duration) (json.RawMessage, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	for {
		var e wsEvent
		if err := wsjson.Read(ctx, r.conn, &e); err != nil {
			return nil, false
		}
		if e.Type == typ {
			return e.Data, true
		}
	}
}

// A friend who is not here is written to; they find the message when they come
// back, marked unread, and on another device too, until one of them reads it.
// The count is of the other's messages after the last read, whatever is kept.
func TestDirectMessages_AFriendAwayFindsTheMessage(t *testing.T) {
	cfg := newTestConfig(t)
	a, base := serve(t, cfg)
	anaB, bobB := member(t, a, base, "ana"), member(t, a, base, "bob")
	befriend(t, anaB, bobB, "bob", "ana")
	ana := anaB.here()
	var bob string
	for _, f := range friendsOf(t, anaB).Friends {
		if f.Handle == "bob" {
			bob = f.Address
			if f.Online || !f.CanWrite || f.CanCall {
				t.Errorf("Bob, away, in Ana's list: %+v", f)
			}
		}
	}
	// A long correspondence Bob has read already.
	keptWrite(t, cfg.DBPath, "ana", "bob", 150)
	old := keptHistory(t, bobB, map[string]any{"with": ana})
	mailboxRead(t, bobB, ana, old[len(old)-1].ID)
	if th := mailboxThreads(t, bobB); th[ana] != [2]int{150, 0} {
		t.Fatalf("Bob's correspondence once read: %v", th)
	}

	msg := keptSend(t, anaB, bob, "Fancy a game of Hex tonight?")
	if msg.To != bob || msg.From != ana || msg.Text != "Fancy a game of Hex tonight?" {
		t.Fatalf("the message = %+v", msg)
	}
	keptSend(t, anaB, bob, "Or tomorrow")
	if th := mailboxThreads(t, anaB); th[bob] != [2]int{152, 0} {
		t.Errorf("what Ana wrote is not unread for her: %v", th)
	}

	// Bob comes back, and signs in on a second device too.
	bobB.here()
	other := newBrowser(t, base)
	if code := other.login("bob", "bob's own password"); code != 200 {
		t.Fatalf("Bob's second device: %d", code)
	}
	for who, b := range map[string]*browser{"the first device": bobB, "the second device": other} {
		if th := mailboxThreads(t, b); th[ana] != [2]int{152, 2} {
			t.Errorf("Bob on %s: %v, want 2 unread of 152", who, th)
		}
		if got := keptHistory(t, b, map[string]any{"with": ana, "after": old[len(old)-1].ID}); len(got) != 2 || got[0].ID != msg.ID || got[1].Text != "Or tomorrow" {
			t.Errorf("Bob reads on %s: %+v", who, got)
		}
	}
	// Reading on one device reads on both, and never further than what is there.
	mailboxRead(t, other, ana, msg.ID)
	if th := mailboxThreads(t, bobB); th[ana] != [2]int{152, 1} {
		t.Errorf("after reading the first on the second device: %v", th)
	}
	mailboxRead(t, bobB, ana, 1<<40)
	if th := mailboxThreads(t, other); th[ana] != [2]int{152, 0} {
		t.Errorf("after reading everything: %v", th)
	}
	mailboxRead(t, bobB, ana, msg.ID)
	keptSend(t, anaB, bob, "Well?")
	if th := mailboxThreads(t, other); th[ana] != [2]int{153, 1} {
		t.Errorf("a read never goes back, nor past the latest message: %v", th)
	}
	// Bob's answer is unread for Ana, not for him.
	keptSend(t, bobB, ana, "Tonight")
	if th := mailboxThreads(t, anaB); th[bob] != [2]int{154, 1} {
		t.Errorf("Ana's correspondence after Bob answers: %v", th)
	}
	for _, bad := range []map[string]any{{"with": ana, "id": 0}, {"with": ana, "id": -4}, {"with": ana}} {
		if code := bobB.do("POST", "/api/dm/read", bad, nil); code != http.StatusBadRequest {
			t.Errorf("reading %v: %d, want 400", bad, code)
		}
	}
}

// Reading in one session tells the account's other sessions, at once.
func TestDirectMessages_ReadingClearsTheMarkInAnotherSession(t *testing.T) {
	a, base := membersServer(t)
	anaB, bobB := member(t, a, base, "ana"), member(t, a, base, "bob")
	ana, bob := anaB.here(), bobB.here()
	befriend(t, anaB, bobB, "bob", "ana")
	other := newBrowser(t, base)
	if code := other.login("bob", "bob's own password"); code != 200 {
		t.Fatalf("Bob's second session: %d", code)
	}
	elsewhere := dmReader(t, base, other, "en")
	first := keptSend(t, anaB, bob, "one")
	second := keptSend(t, anaB, bob, "two")
	mailboxRead(t, bobB, ana, first.ID)
	data, ok := mailboxEvent(t, elsewhere, "dm-read", 5*time.Second)
	if !ok {
		t.Fatal("the second session was not told")
	}
	var read struct {
		With       string `json:"with"`
		LastReadID int64  `json:"last_read_id"`
		Unread     int    `json:"unread"`
		LastID     int64  `json:"last_id"`
	}
	_ = json.Unmarshal(data, &read)
	if read.With != ana || read.LastReadID != first.ID || read.Unread != 1 || read.LastID != second.ID {
		t.Errorf("the dm-read event: %s", data)
	}
	mailboxRead(t, bobB, ana, second.ID)
	data, _ = mailboxEvent(t, elsewhere, "dm-read", 5*time.Second)
	_ = json.Unmarshal(data, &read)
	if read.Unread != 0 || read.LastReadID != second.ID {
		t.Errorf("the second dm-read event: %s", data)
	}
	// A correspondence that does not exist is answered the same, and tells nobody.
	if code := bobB.do("POST", "/api/dm/read", map[string]any{"with": strings.Repeat("0", 16), "id": 1}, nil); code != 200 {
		t.Errorf("reading nobody's: %d", code)
	}
	if data, ok := mailboxEvent(t, elsewhere, "dm-read", 300*time.Millisecond); ok {
		t.Errorf("told of reading nobody's: %s", data)
	}
}

// Only a friend is written to: a stranger gets the same answer whether the
// address is somebody's, here or away, or nobody's, and so does somebody the
// friend has blocked.
func TestDirectMessages_AStrangerAndABlockedWriterAreRefused(t *testing.T) {
	a, base := membersServer(t)
	anaB, bobB, cydB, danB := member(t, a, base, "ana"), member(t, a, base, "bob"), member(t, a, base, "cyd"), member(t, a, base, "dan")
	ana, bob := anaB.here(), bobB.here()
	cydB.here()
	befriend(t, anaB, danB, "dan", "ana")
	befriend(t, anaB, bobB, "bob", "ana")
	var dan string
	for _, f := range friendsOf(t, anaB).Friends {
		if f.Handle == "dan" {
			dan = f.Address // away: never here
		}
	}
	answer := func(b *browser, to string) (int, string) {
		t.Helper()
		var out json.RawMessage
		code := b.do("POST", "/api/dm", map[string]any{"to": to, "text": "hello"}, &out)
		return code, string(out)
	}
	wantCode, want := answer(cydB, strings.Repeat("0", 16))
	if wantCode != http.StatusForbidden {
		t.Fatalf("a stranger writing to nobody: %d %s", wantCode, want)
	}
	for name, to := range map[string]string{"here": ana, "away": dan} {
		if code, got := answer(cydB, to); code != wantCode || got != want {
			t.Errorf("a stranger writing to somebody %s: %d %s, want %d %s", name, code, got, wantCode, want)
		}
	}
	// Bob blocks Ana: the friendship goes, and she is answered as a stranger.
	if code := friendPost(bobB, "block", map[string]any{"handle": "ana"}); code != 200 {
		t.Fatalf("Bob blocks Ana: %d", code)
	}
	if code, got := answer(anaB, bob); code != wantCode || got != want {
		t.Errorf("Ana writing to Bob, who blocked her: %d %s", code, got)
	}
	_ = bobB.do("POST", "/api/here", map[string]any{"here": false}, nil)
	if code, got := answer(anaB, bob); code != wantCode || got != want {
		t.Errorf("Ana writing to Bob, gone, who blocked her: %d %s", code, got)
	}
	if code, got := answer(bobB, ana); code != wantCode || got != want {
		t.Errorf("Bob writing to Ana, whom he blocked: %d %s", code, got)
	}
}

// Writing to a friend who is away and to one who is hidden is answered alike,
// field by field, in the list of friends, and on the writer's own socket; each
// finds the message.
func TestDirectMessages_AwayAndHiddenAreAnsweredAlike(t *testing.T) {
	a, base := membersServer(t)
	anaB, bobB, cydB := member(t, a, base, "ana"), member(t, a, base, "bob"), member(t, a, base, "cyd")
	befriend(t, anaB, bobB, "bob", "ana")
	befriend(t, anaB, cydB, "cyd", "ana")
	ana := anaB.here()
	// Bob is away. Cyd is here, hidden, with his socket open.
	if code := cydB.do("PUT", "/api/friends/settings", map[string]any{"show_presence": false}, nil); code != 200 {
		t.Fatalf("Cyd hides: %d", code)
	}
	cydB.here()
	cydR := dmReader(t, base, cydB, "en")
	anaR := dmReader(t, base, anaB, "en")

	type line struct {
		Name, Handle, Address     string
		Online, CanWrite, CanCall bool
	}
	lines := map[string]line{}
	for _, f := range friendsOf(t, anaB).Friends {
		lines[f.Handle] = line{f.Name, f.Handle, f.Address, f.Online, f.CanWrite, f.CanCall}
	}
	bob, cyd := lines["bob"].Address, lines["cyd"].Address
	strip := func(l line) line { l.Name, l.Handle, l.Address = "", "", ""; return l }
	if strip(lines["bob"]) != strip(lines["cyd"]) || !lines["bob"].CanWrite || lines["bob"].Online || lines["bob"].CanCall {
		t.Errorf("Ana's friends list: away %+v, hidden %+v", lines["bob"], lines["cyd"])
	}

	send := func(to string) (int, map[string]any, http.Header) {
		t.Helper()
		req, _ := http.NewRequest("POST", base+"/api/dm", strings.NewReader(`{"to":"`+to+`","text":"Are you there?"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(auth.PageHeader, "1")
		resp, err := anaB.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out, resp.Header
	}
	awayCode, away, awayHead := send(bob)
	hiddenCode, hidden, hiddenHead := send(cyd)
	if awayCode != 200 || hiddenCode != 200 {
		t.Fatalf("writing to a friend away: %d, and hidden: %d", awayCode, hiddenCode)
	}
	keys := func(m map[string]any) []string {
		var out []string
		for k := range m {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}
	if !slices.Equal(keys(away), keys(hidden)) {
		t.Errorf("the fields differ: %v and %v", keys(away), keys(hidden))
	}
	for k := range away {
		switch k {
		case "id", "to", "at":
		default:
			if away[k] != hidden[k] {
				t.Errorf("%s: %v away and %v hidden", k, away[k], hidden[k])
			}
		}
	}
	if away["to"] != bob || hidden["to"] != cyd {
		t.Errorf("addressed to %v and %v", away["to"], hidden["to"])
	}
	if awayHead.Get("Content-Type") != hiddenHead.Get("Content-Type") {
		t.Errorf("the content types: %q and %q", awayHead.Get("Content-Type"), hiddenHead.Get("Content-Type"))
	}
	// The writer's own socket echoes both, alike.
	for range 2 {
		data, ok := mailboxEvent(t, anaR, "dm", 5*time.Second)
		if !ok {
			t.Fatal("the writer's echo")
		}
		var echo map[string]any
		_ = json.Unmarshal(data, &echo)
		if !slices.Equal(keys(echo), keys(away)) {
			t.Errorf("the echo's fields: %v", keys(echo))
		}
	}
	if data, ok := mailboxEvent(t, anaR, "dm", 300*time.Millisecond); ok {
		t.Errorf("a third event: %s", data)
	}
	// Calls still ring only somebody who is here.
	for name, to := range map[string]string{"away": bob, "hidden": cyd} {
		if code := anaB.do("POST", "/api/dm/call", map[string]any{"to": to, "join": true}, nil); code != 404 {
			t.Errorf("ringing a friend %s: %d, want 404", name, code)
		}
	}
	// The hidden friend has it at once; the away one when he comes back.
	if _, ok := mailboxEvent(t, cydR, "dm", 5*time.Second); !ok {
		t.Error("Cyd, hidden, was not sent it")
	}
	bobB.here()
	if got := keptHistory(t, bobB, map[string]any{"with": ana}); len(got) != 1 || got[0].Text != "Are you there?" {
		t.Errorf("Bob comes back to %+v", got)
	}
	if th := mailboxThreads(t, bobB); th[ana] != [2]int{1, 1} {
		t.Errorf("Bob's mark: %v", th)
	}
}

// A friend who asked for it is mailed when a message waits and they have no
// page open: once, and not again until they read; never with the setting off,
// to an address not confirmed, or while their page is open. The mail says who
// wrote, not what.
func TestDirectMessages_AMailSaysAMessageWaits(t *testing.T) {
	var dbPath string
	e := newNotifyEnv(t, fakesmtp.Options{}, func(c *config.Config) { dbPath = c.DBPath })
	anaB, bobB, cydB := member(t, e.App, e.URL, "ana"), member(t, e.App, e.URL, "bob"), member(t, e.App, e.URL, "cyd")
	befriend(t, anaB, bobB, "bob", "ana")
	befriend(t, anaB, cydB, "cyd", "ana")
	ana := anaB.here()
	var bob, cyd string
	for _, f := range friendsOf(t, anaB).Friends {
		switch f.Handle {
		case "bob":
			bob = f.Address
		case "cyd":
			cyd = f.Address
		}
	}
	var settings struct {
		MailMessages bool `json:"mail_messages"`
	}
	if code := bobB.do("GET", "/api/friends/settings", nil, &settings); code != 200 || settings.MailMessages {
		t.Fatalf("the default: %d %+v", code, settings)
	}
	before := len(e.SMTP.Mails())
	keptSend(t, anaB, bob, "the secret plan")
	e.quiet(t, before)

	if code := bobB.do("PUT", "/api/friends/settings", map[string]any{"mail_messages": true}, &settings); code != 200 || !settings.MailMessages {
		t.Fatalf("Bob asks for mail: %d %+v", code, settings)
	}
	keptSend(t, anaB, bob, "the secret plan, again")
	got := e.waitMails(t, before+1)[before]
	if !strings.Contains(got.Data, "@ana") || !strings.Contains(got.Data, "https://bingle.example.test/") || !strings.Contains(got.Data, "/profile") || !strings.Contains(got.Data, "turn it off") {
		t.Errorf("the mail: %s", got.Data)
	}
	if strings.Contains(got.Data, "secret") || strings.Contains(got.Data, "plan") {
		t.Errorf("the mail carries the message: %s", got.Data)
	}
	if !strings.Contains(strings.Join(got.To, ","), "bob@example.com") {
		t.Errorf("sent to %v", got.To)
	}
	keptSend(t, anaB, bob, "and a third")
	e.quiet(t, before+1)

	// Once Bob reads, the next message is mailed again.
	last := keptSend(t, anaB, bob, "a fourth")
	e.quiet(t, before+1)
	mailboxRead(t, bobB, ana, last.ID)
	keptSend(t, anaB, bob, "after reading")
	e.waitMails(t, before+2)
	e.quiet(t, before+2)

	// While a page of his is open, nothing is mailed.
	mailboxRead(t, bobB, ana, 1<<40)
	bobR := dmReader(t, e.URL, bobB, "en")
	keptSend(t, anaB, bob, "while he looks")
	if _, ok := mailboxEvent(t, bobR, "dm", 5*time.Second); !ok {
		t.Fatal("Bob's page was not sent it")
	}
	e.quiet(t, before+2)
	_ = bobR.conn.CloseNow()

	// Cyd asks for mail, but his address is not confirmed.
	if code := cydB.do("PUT", "/api/friends/settings", map[string]any{"mail_messages": true}, nil); code != 200 {
		t.Fatalf("Cyd asks for mail: %d", code)
	}
	st := keptStore(t, dbPath)
	if _, err := st.DB().Exec(`UPDATE accounts SET email_verified_at = NULL WHERE handle = 'cyd'`); err != nil {
		t.Fatal(err)
	}
	keptSend(t, anaB, cyd, "hello Cyd")
	e.quiet(t, before+2)
}

// A message that waits is put into its reader's language when they read the
// correspondence: nothing is asked while nobody listens.
func TestChatTranslation_AWaitingMessageIsTranslatedWhenRead(t *testing.T) {
	f := newFakeTranslator(t)
	a, base, _ := translatingAppDB(t, f.URL, "")
	anaB, beaB := member(t, a, base, "ana"), member(t, a, base, "bea")
	befriend(t, anaB, beaB, "bea", "ana")
	ana := anaB.here()
	var bea string
	for _, fr := range friendsOf(t, anaB).Friends {
		bea = fr.Address
	}
	sent := keptSend(t, anaB, bea, "rematch tomorrow?")
	time.Sleep(300 * time.Millisecond)
	if n := len(f.requests()); n != 0 {
		t.Fatalf("asked %d times while nobody listened", n)
	}
	beaB.here()
	beaR := dmReader(t, base, beaB, "es")
	beaB.do("POST", "/api/dm/history", map[string]any{"with": ana}, nil)
	data, ok := mailboxEvent(t, beaR, "dm-translation", 5*time.Second)
	if !ok {
		t.Fatal("no translation once Bea read it")
	}
	var tr struct {
		ID   int64  `json:"id"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(data, &tr)
	if tr.ID != sent.ID || tr.Text != "[Spanish] rematch tomorrow?" {
		t.Errorf("the translation: %s", data)
	}
}

// The page writes to a friend who is away; they find it marked when they come
// back, and once read on one device it is read on another.
func TestWebDirectMessages_AFriendAwayFindsTheMessage(t *testing.T) {
	a, base := membersServer(t)
	anaB, bobB := member(t, a, base, "ana"), member(t, a, base, "bob")
	befriend(t, anaB, bobB, "bob", "ana")
	ana, cancelA := newChromedpContext(t, 90*time.Second)
	defer cancelA()
	signInChrome(t, ana, base, anaB.cookie(auth.SessionCookie))
	if err := runSteps(ana, stepNavigate(base+"/")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ana, "Ana's icon", `getComputedStyle(document.getElementById("open-friends")).display !== "none"`, 20*time.Second)
	clickSel(t, ana, "#open-friends")
	waitJS(t, ana, "Bob, offline, in the list", `document.querySelector("#friends-list .dm-person") !== null && document.querySelector("#friends-list .friend-dot.online") === null`, 15*time.Second)
	clickSel(t, ana, "#friends-list .dm-person")
	waitJS(t, ana, "a box to write in", `!document.getElementById("dm-input").disabled && document.getElementById("dm-offline").hidden && document.getElementById("dm-call").hidden`, 10*time.Second)
	if err := runSteps(ana, stepEval(`(function () {
		document.getElementById("dm-input").value = "See you tonight";
		document.getElementById("dm-send").click();
		return true;
	})()`)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ana, "the message on Ana's side", `[...document.querySelectorAll("#dm-log .chat-line")].some(li => li.textContent.includes("See you tonight"))`, 10*time.Second)

	// Bob comes back on two devices: each shows one message unread.
	devices := make([]context.Context, 2)
	for i := range devices {
		ctx, cancel := newChromedpContext(t, 90*time.Second)
		defer cancel()
		other := newBrowser(t, base)
		if code := other.login("bob", "bob's own password"); code != 200 {
			t.Fatalf("Bob signs in: %d", code)
		}
		signInChrome(t, ctx, base, other.cookie(auth.SessionCookie))
		if err := runSteps(ctx, stepNavigate(base+"/")); err != nil {
			t.Fatal(err)
		}
		waitJS(t, ctx, "Bob's badge", `!document.getElementById("dm-badge").hidden && document.getElementById("dm-badge").textContent === "1"`, 20*time.Second)
		devices[i] = ctx
	}
	clickSel(t, devices[0], "#open-friends")
	waitJS(t, devices[0], "the message", `[...document.querySelectorAll("#dm-log .chat-line")].some(li => li.textContent.includes("See you tonight"))`, 15*time.Second)
	waitJS(t, devices[0], "the badge cleared", `document.getElementById("dm-badge").hidden === true`, 10*time.Second)
	waitJS(t, devices[1], "the badge cleared on the other device", `document.getElementById("dm-badge").hidden === true`, 15*time.Second)
}

// The profile's Friends section has the switch for mail about messages, off
// until it is ticked.
func TestWebProfile_MailAboutMessagesIsASwitch(t *testing.T) {
	a, base := membersServer(t)
	anaB := member(t, a, base, "ana")
	ctx, cancel := newChromedpContext(t, 60*time.Second)
	defer cancel()
	signInChrome(t, ctx, base, anaB.cookie(auth.SessionCookie))
	if err := runSteps(ctx, stepNavigate(base+"/profile")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, ctx, "the Friends section", `!document.getElementById("friends-card").hidden && document.getElementById("friend-dm-mail").checked === false`, 20*time.Second)
	clickSel(t, ctx, "#friend-dm-mail")
	waitJS(t, ctx, "saved", `document.getElementById("friend-settings-status").textContent !== ""`, 10*time.Second)
	var settings struct {
		MailRequests bool `json:"mail_requests"`
		MailMessages bool `json:"mail_messages"`
	}
	if code := anaB.do("GET", "/api/friends/settings", nil, &settings); code != 200 || !settings.MailMessages || settings.MailRequests {
		t.Errorf("after ticking it: %d %+v", code, settings)
	}
}
