package app_test

// A player's time zone (ADR 0171): found by the browser, or chosen in the settings, and used for
// the times on the page and in mail.

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/mail/fakesmtp"
	"github.com/noderunner/bingle/internal/zone"
)

type zoneMe struct {
	Kind            string `json:"kind"`
	TimeZone        string `json:"time_zone"`
	TimeZoneChoice  string `json:"time_zone_choice"`
	BrowserTimeZone string `json:"browser_time_zone"`
}

func zoneMeOf(t *testing.T, b *browser) zoneMe {
	t.Helper()
	var me zoneMe
	if code := b.do("GET", "/auth/me", nil, &me); code != 200 {
		t.Fatalf("who am I: %d", code)
	}
	return me
}

// setZones sets an account's browser's zone and the zone it chose ("" for none) through the routes.
func setZones(t *testing.T, b *browser, found, chosen string) {
	t.Helper()
	if found != "" {
		if code := b.do("POST", "/auth/browser-time-zone", map[string]any{"time_zone": found}, nil); code != 200 {
			t.Fatalf("the browser's zone %q: %d", found, code)
		}
	}
	if code := b.do("POST", "/auth/time-zone", map[string]any{"time_zone": chosen}, nil); code != 200 {
		t.Fatalf("the zone chosen %q: %d", chosen, code)
	}
}

// The zone found and the zone chosen, read and written; a name that is not a zone is refused.
func TestTimeZone_FoundChosenAndRefused(t *testing.T) {
	a, base := membersServer(t)
	ana := member(t, a, base, "ana")
	if me := zoneMeOf(t, ana); me.TimeZone != "" || me.TimeZoneChoice != "" || me.BrowserTimeZone != "" {
		t.Errorf("before any: %+v", me)
	}
	if code := ana.do("POST", "/auth/browser-time-zone", map[string]any{"time_zone": "Australia/Sydney"}, nil); code != 200 {
		t.Fatalf("the zone found: %d", code)
	}
	if me := zoneMeOf(t, ana); me.TimeZone != "Australia/Sydney" || me.TimeZoneChoice != "" || me.BrowserTimeZone != "Australia/Sydney" {
		t.Errorf("with the zone found: %+v", me)
	}
	var got struct {
		TimeZone       string `json:"time_zone"`
		TimeZoneChoice string `json:"time_zone_choice"`
	}
	if code := ana.do("POST", "/auth/time-zone", map[string]any{"time_zone": "Europe/Paris"}, &got); code != 200 || got.TimeZone != "Europe/Paris" || got.TimeZoneChoice != "Europe/Paris" {
		t.Fatalf("choosing one: %d %+v", code, got)
	}
	if me := zoneMeOf(t, ana); me.TimeZone != "Europe/Paris" || me.TimeZoneChoice != "Europe/Paris" || me.BrowserTimeZone != "Australia/Sydney" {
		t.Errorf("with one chosen: %+v", me)
	}
	// The page is told the zone chosen, to tell its times in.
	resp, err := ana.c.Get(base + "/profile")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(page), `<meta name="bingle-time-zone" content="Europe/Paris">`) {
		t.Error("the page does not carry the zone chosen")
	}

	for _, bad := range []string{"Mars/Olympus_Mons", "../../../etc/passwd", "/etc/localtime", "Local", `Europe\Paris`, "Europe/../Paris", "<b>Paris</b>", "Europe/Paris\r\nBcc: x@example.com", strings.Repeat("A", 200)} {
		for _, route := range []string{"/auth/time-zone", "/auth/browser-time-zone"} {
			if code := ana.do("POST", route, map[string]any{"time_zone": bad}, nil); code != http.StatusBadRequest {
				t.Errorf("%s %q: %d, want 400", route, bad, code)
			}
		}
	}
	if code := ana.do("POST", "/auth/browser-time-zone", map[string]any{"time_zone": ""}, nil); code != http.StatusBadRequest {
		t.Errorf("an empty zone found: %d, want 400", code)
	}
	if me := zoneMeOf(t, ana); me.TimeZone != "Europe/Paris" || me.BrowserTimeZone != "Australia/Sydney" {
		t.Errorf("after the refusals: %+v", me)
	}
	// Back to automatic.
	if code := ana.do("POST", "/auth/time-zone", map[string]any{"time_zone": ""}, nil); code != 200 {
		t.Fatalf("automatic: %d", code)
	}
	if me := zoneMeOf(t, ana); me.TimeZone != "Australia/Sydney" || me.TimeZoneChoice != "" {
		t.Errorf("automatic again: %+v", me)
	}
	// A guest has the browser's own, and nothing to set.
	guest := newBrowser(t, base)
	if code := guest.do("POST", "/auth/time-zone", map[string]any{"time_zone": "Europe/Paris"}, nil); code == 200 {
		t.Error("a guest set a zone")
	}
	if me := zoneMeOf(t, guest); me.TimeZone != "" {
		t.Errorf("a guest's: %+v", me)
	}
}

// An invitation is mailed in the zone the reader chose, else the one their browser sent, else UTC,
// each saying which.
func TestTimeZone_MailIsInTheReadersZone(t *testing.T) {
	e := newNotifyEnv(t, fakesmtp.Options{})
	people := map[string]*browser{}
	for _, h := range []string{"ana", "bob", "cyd", "dan"} {
		b := newBrowser(t, e.URL)
		if code := b.login(h, signUp(t, e, b, h, h+"@example.com")); code != 200 {
			t.Fatalf("@%s signs in", h)
		}
		people[h] = b
	}
	setZones(t, people["bob"], "Australia/Sydney", "")
	setZones(t, people["cyd"], "Australia/Sydney", "America/New_York")
	at := time.Now().UTC().Add(30 * time.Hour).Truncate(time.Minute)
	sydney, _ := zone.Load("Australia/Sydney")
	newYork, _ := zone.Load("America/New_York")
	for _, c := range []struct{ who, want string }{
		{"bob", at.In(sydney).Format("15:04") + " " + zone.Label(at, sydney)},   // the zone found
		{"cyd", at.In(newYork).Format("15:04") + " " + zone.Label(at, newYork)}, // the zone chosen
		{"dan", at.Format("15:04") + " UTC"},                                    // neither
	} {
		before := len(e.SMTP.Mails())
		schedule(t, people["ana"], map[string]any{"at": at.Format(time.RFC3339), "invite": []string{c.who}})
		// Two mails: Ana's calendar, in UTC since she has no zone, and the invitation.
		for _, m := range e.waitMails(t, before+2)[before:] {
			to := strings.Join(m.To, ",")
			subject, text := readMail(t, m.Data)
			want := map[string]string{"ana@example.com": at.Format("15:04") + " UTC", c.who + "@example.com": c.want}[to]
			if want == "" || !strings.Contains(text, want) {
				t.Errorf("to %s, want %q:\n%s\n%s", to, want, subject, text)
			}
		}
	}
}

// A wall time typed with a zone is the moment it is there, across the clocks' changes north and
// south: the hour skipped falls after the change, the hour repeated is its first time.
func TestTimeZone_AWallTimeIsReadInItsZone(t *testing.T) {
	a, base := membersServer(t)
	ana, bob := member(t, a, base, "ana"), member(t, a, base, "bob")
	var now time.Time
	a.Manager().SetClock(func() time.Time { return now })
	for _, c := range []struct {
		now              string
		zone, wall, want string
	}{
		{"2026-03-20T12:00:00Z", "Europe/Paris", "2026-03-29T02:30", "2026-03-29T01:30:00Z"},
		{"2026-03-20T12:00:00Z", "Europe/Paris", "2026-03-28T18:00", "2026-03-28T17:00:00Z"},
		{"2026-03-20T12:00:00Z", "Europe/Paris", "2026-03-29T18:00", "2026-03-29T16:00:00Z"},
		{"2026-10-20T12:00:00Z", "Europe/Paris", "2026-10-25T02:30", "2026-10-25T00:30:00Z"},
		{"2026-03-20T12:00:00Z", "Australia/Sydney", "2026-04-05T02:30", "2026-04-04T15:30:00Z"},
		{"2026-09-20T12:00:00Z", "Australia/Sydney", "2026-10-04T02:30", "2026-10-03T16:30:00Z"},
	} {
		now, _ = time.Parse(time.RFC3339, c.now)
		room := schedule(t, ana, map[string]any{"zone": c.zone, "local_at": c.wall})
		if got := scheduleOf(t, ana, room).StartAt; got != c.want {
			t.Errorf("%s in %s: %s, want %s", c.wall, c.zone, got, c.want)
		}
	}
	// Times offered, and new times offered, the same way.
	now, _ = time.Parse(time.RFC3339, "2026-03-20T12:00:00Z")
	room := schedule(t, ana, map[string]any{"zone": "Europe/Paris", "local_slots": []string{"2026-03-29T18:00", "2026-03-28T18:00"}, "invite": []string{"bob"}})
	if s := scheduleOf(t, ana, room); len(s.Slots) != 2 || s.Slots[0].At != "2026-03-28T17:00:00Z" || s.Slots[1].At != "2026-03-29T16:00:00Z" {
		t.Errorf("the times offered: %+v", s.Slots)
	}
	if code := ana.do("POST", "/api/games/"+room+"/schedule/slots", map[string]any{"zone": "Asia/Tokyo", "local_slots": []string{"2026-03-30T09:00"}}, nil); code != 200 {
		t.Fatalf("new times: %d", code)
	}
	if s := scheduleOf(t, bob, room); len(s.Slots) != 1 || s.Slots[0].At != "2026-03-30T00:00:00Z" {
		t.Errorf("the new times: %+v", s.Slots)
	}
	// What is refused.
	body := func(sched map[string]any) map[string]any {
		return map[string]any{"game_def_id": "tic-tac-toe", "player_name": "Ana", "real_time": map[string]any{}, "schedule": sched}
	}
	for name, sched := range map[string]map[string]any{
		"not a zone":   {"zone": "Mars/Olympus_Mons", "local_at": "2026-03-29T18:00"},
		"a path":       {"zone": "../../etc/localtime", "local_at": "2026-03-29T18:00"},
		"no zone":      {"local_at": "2026-03-29T18:00"},
		"both ways":    {"zone": "Europe/Paris", "local_at": "2026-03-29T18:00", "at": "2026-03-29T16:00:00Z"},
		"not a time":   {"zone": "Europe/Paris", "local_at": "tomorrow"},
		"a zone again": {"zone": "Europe/Paris", "local_at": "2026-03-29T18:00+02:00"},
	} {
		if code := ana.do("POST", "/api/games", body(sched), nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if code := ana.do("POST", "/api/games/"+room+"/schedule/slots", map[string]any{"zone": "Nowhere/At_All", "local_slots": []string{"2026-03-30T09:00"}}, nil); code != http.StatusBadRequest {
		t.Errorf("new times in no zone: %d, want 400", code)
	}
}

// stepTimeZone makes the browser's own time zone zone, whatever the machine's.
func stepTimeZone(zone string) browserStep {
	return stepCommand(emulation.SetTimezoneOverride, emulation.SetTimezoneOverrideParams{TimezoneID: zone})
}

// shownText is the text of the element the expression finds, with the narrow spaces Intl puts
// before "PM" made plain.
func shownText(t *testing.T, ctx context.Context, expr string) string {
	t.Helper()
	return evalString(t, ctx, `(function(){var e=`+expr+`;return e?e.textContent.replace(/[\u202f\u00a0]/g," "):""})()`)
}

// In a browser set to New York, an account that chose another zone has its tournament's start, its
// invitation, a muster's times and a time it types told and read in the zone chosen; and the page
// sends the zone it found.
func TestWebTimeZone_TheZoneChosenOverTheBrowsers(t *testing.T) {
	a, base := membersServer(t)
	org := administrator(t, a, base, "org")
	ana, bob := member(t, a, base, "ana"), member(t, a, base, "bob")
	befriend(t, ana, bob, "bob", "ana")
	tokyo, _ := zone.Load("Asia/Tokyo")
	paris, _ := zone.Load("Europe/Paris")

	// Ana chooses Tokyo on her profile page, in a browser in New York.
	anaCtx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	signInChrome(t, anaCtx, base, ana.cookie(auth.SessionCookie))
	if err := runSteps(anaCtx, stepTimeZone("America/New_York"), stepViewport(1400, 1000), stepNavigate(base+"/profile")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, anaCtx, "the setting", `(function(){var s=document.getElementById("profile_time_zone");return !!s && !document.getElementById("time-zone-card").hidden && s.options.length > 100})()`, 20*time.Second)
	if got := evalString(t, anaCtx, `document.querySelector('#profile_time_zone option[value=""]').textContent`); got != "Automatic (America/New_York)" {
		t.Errorf("automatic says %q", got)
	}
	evalString(t, anaCtx, `(function(){var s=document.getElementById("profile_time_zone");s.value="Asia/Tokyo";s.dispatchEvent(new Event("change",{bubbles:true}));return "ok"})()`)
	waitJS(t, anaCtx, "the page again, in Tokyo", `document.querySelector('meta[name="bingle-time-zone"]').content === "Asia/Tokyo" && document.getElementById("profile_time_zone") && document.getElementById("profile_time_zone").value === "Asia/Tokyo"`, 20*time.Second)
	if me := zoneMeOf(t, ana); me.TimeZoneChoice != "Asia/Tokyo" || me.BrowserTimeZone != "America/New_York" {
		t.Errorf("what the account keeps: %+v", me)
	}

	// A time typed on the setup page is read in Tokyo (a clock change is TestTimeZone_AWallTimeIsReadInItsZone's).
	at := time.Now().Add(5 * time.Hour).Truncate(time.Hour)
	if err := runSteps(anaCtx, stepNavigate(base+"/?game=tic-tac-toe")); err != nil {
		t.Fatal(err)
	}
	waitJS(t, anaCtx, "the setup", `document.getElementById("real-time") !== null && document.getElementById("create-submit") !== null`, 20*time.Second)
	evalString(t, anaCtx, `(function(){var b=document.getElementById("real-time");b.checked=true;b.dispatchEvent(new Event("change",{bubbles:true}));return "ok"})()`)
	waitJS(t, anaCtx, "the friend", `!document.getElementById("schedule-field").hidden && document.querySelector('.schedule-friend[value="bob"]') !== null`, 10*time.Second)
	if got := evalString(t, anaCtx, `(document.querySelector('input[name="schedule-mode"][value="time"]').click(), document.getElementById("schedule-tz").textContent)`); !strings.Contains(got, "Asia/Tokyo") {
		t.Errorf("the setup names %q", got)
	}
	evalString(t, anaCtx, `(function(){
		document.getElementById("schedule-at").value = "`+at.In(tokyo).Format("2006-01-02T15:04")+`";
		document.querySelector('.schedule-friend[value="bob"]').click();
		document.getElementById("create-submit").click();return "ok"})()`)
	waitJS(t, anaCtx, "the lobby", `document.getElementById("schedule-when") !== null`, 20*time.Second)
	room := evalString(t, anaCtx, `location.pathname.split("/").pop()`)
	if got := scheduleOf(t, ana, room).StartAt; got != at.UTC().Format(time.RFC3339) {
		t.Errorf("the time typed is stored as %s, want %s", got, at.UTC().Format(time.RFC3339))
	}
	if got := shownText(t, anaCtx, `document.getElementById("schedule-when")`); !strings.Contains(got, at.In(tokyo).Format("3:04 PM")) || !strings.Contains(got, "GMT+9") {
		t.Errorf("the lobby says %q, want %s in Tokyo", got, at.In(tokyo).Format("3:04 PM"))
	}

	// A muster's times, in Tokyo.
	slots := []time.Time{at.Add(24 * time.Hour), at.Add(26 * time.Hour)}
	muster := schedule(t, ana, map[string]any{"slots": []string{slots[0].UTC().Format(time.RFC3339), slots[1].UTC().Format(time.RFC3339)}, "invite": []string{"bob"}})
	if err := runSteps(anaCtx, stepNavigate(base+"/game/"+muster)); err != nil {
		t.Fatal(err)
	}
	waitJS(t, anaCtx, "the times", `document.querySelectorAll('#schedule-slot-list input[data-slot]').length === 2`, 20*time.Second)
	for i, s := range slots {
		got := shownText(t, anaCtx, `document.querySelectorAll("#schedule-slot-list li")[`+itoa(i)+`]`)
		if !strings.Contains(got, s.In(tokyo).Format("3:04 PM")) || !strings.Contains(got, "GMT+9") {
			t.Errorf("time %d says %q, want %s in Tokyo", i, got, s.In(tokyo).Format("3:04 PM"))
		}
	}

	// A tournament's start, in Tokyo.
	starts := at.Add(48 * time.Hour)
	cup := cupBody()
	cup["real_time"], cup["starts_at"], cup["clock_seconds"] = true, starts.UTC().Format(time.RFC3339), 600
	var made struct {
		ID int64 `json:"id"`
	}
	if code := org.do("POST", "/api/tournaments", cup, &made); code != http.StatusCreated {
		t.Fatalf("the tournament: %d", code)
	}
	if code := org.do("POST", "/api/tournaments/"+itoa(int(made.ID))+"/open", nil, nil); code != 200 {
		t.Fatalf("opening it: %d", code)
	}
	if err := runSteps(anaCtx, stepNavigate(base+"/tournament/"+itoa(int(made.ID)))); err != nil {
		t.Fatal(err)
	}
	waitJS(t, anaCtx, "the settings", `document.getElementById("tournament-settings") !== null`, 20*time.Second)
	if got := shownText(t, anaCtx, `document.getElementById("tournament-settings")`); !strings.Contains(got, starts.In(tokyo).Format("Jan 2, 2006, 3:04 PM")) {
		t.Errorf("the tournament says %q, want %s in Tokyo", got, starts.In(tokyo).Format("Jan 2, 2006, 3:04 PM"))
	}

	// Bob, in New York too, chose Paris: his invitation in the friends list is in Paris.
	setZones(t, bob, "", "Europe/Paris")
	bobCtx, cancelBob := newChromedpContext(t, 90*time.Second)
	defer cancelBob()
	signInChrome(t, bobCtx, base, bob.cookie(auth.SessionCookie))
	if err := runSteps(bobCtx, stepTimeZone("America/New_York"), stepViewport(1400, 1000), stepNavigate(base+"/")); err != nil {
		t.Fatal(err)
	}
	waitScripts(t, bobCtx)
	clickSel(t, bobCtx, "#open-friends")
	waitJS(t, bobCtx, "the invitation", `document.querySelector('#friend-invites li[data-room="`+room+`"] .invite-when') !== null`, 15*time.Second)
	if got := shownText(t, bobCtx, `document.querySelector('#friend-invites li[data-room="`+room+`"] .invite-when')`); !strings.Contains(got, at.In(paris).Format("Jan 2, 2006, 3:04 PM")) {
		t.Errorf("the invitation says %q, want %s in Paris", got, at.In(paris).Format("Jan 2, 2006, 3:04 PM"))
	}
	// The page sent the zone its browser is in, which Bob's account had not had.
	me := zoneMeOf(t, bob)
	for deadline := time.Now().Add(10 * time.Second); me.BrowserTimeZone == "" && time.Now().Before(deadline); me = zoneMeOf(t, bob) {
		time.Sleep(50 * time.Millisecond)
	}
	if me.BrowserTimeZone != "America/New_York" || me.TimeZone != "Europe/Paris" {
		t.Errorf("Bob's: %+v", me)
	}
}
