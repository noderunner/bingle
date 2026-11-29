package store_test

// Direct messages kept by the pair of accounts (ADR 0168).

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/store"
)

func dmAccount(t *testing.T, st *store.Store, handle string) int64 {
	t.Helper()
	id, err := st.CreateAccount(context.Background(), store.NewAccount{Handle: handle, DisplayName: handle, Email: handle + "@example.com", Verified: true, PrincipalID: "p-" + handle, NewPrincipal: true, PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func dmSay(t *testing.T, st *store.Store, from, to int64, body string, at time.Time, keep int) store.DirectMessage {
	t.Helper()
	m, err := st.AddDirectMessage(context.Background(), from, to, body, at, keep)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func dmBodies(t *testing.T, st *store.Store, reader, other int64, q store.DirectQuery) []string {
	t.Helper()
	msgs, err := st.DirectMessages(context.Background(), reader, other, q)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.Body)
	}
	return out
}

func sameBodies(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// Only the two accounts of a pair read it, whichever way round; the message
// names both ends and its sender's handle.
func TestDirectMessages_OnlyThePairReadsIt(t *testing.T) {
	st := newTestStore(t)
	ana, bob, cyd := dmAccount(t, st, "ana"), dmAccount(t, st, "bob"), dmAccount(t, st, "cyd")
	now := time.Now()
	m := dmSay(t, st, ana, bob, "fancy a game?", now, 10)
	if m.Sender != ana || m.Recipient != bob || m.SenderHandle != "ana" || m.SenderPrincipal != "p-ana" || m.RecipientPrincipal != "p-bob" {
		t.Errorf("the message = %+v", m)
	}
	dmSay(t, st, bob, ana, "go on then", now, 10)
	all := store.DirectQuery{Limit: 10}
	if got := dmBodies(t, st, ana, bob, all); !sameBodies(got, "fancy a game?", "go on then") {
		t.Errorf("Ana reads %v", got)
	}
	if got := dmBodies(t, st, bob, ana, all); !sameBodies(got, "fancy a game?", "go on then") {
		t.Errorf("Bob reads %v", got)
	}
	for _, other := range []int64{ana, bob, cyd} {
		if got := dmBodies(t, st, cyd, other, all); len(got) != 0 {
			t.Errorf("Cyd reads %v with %d", got, other)
		}
	}
	if list, err := st.Correspondents(context.Background(), cyd); err != nil || len(list) != 0 {
		t.Errorf("Cyd's correspondences: %+v %v", list, err)
	}
	list, err := st.Correspondents(context.Background(), ana)
	if err != nil || len(list) != 1 || list[0].Account != bob || list[0].Count != 2 || list[0].LastBody != "go on then" || list[0].Handle != "bob" {
		t.Errorf("Ana's correspondences: %+v %v", list, err)
	}
}

// The latest come first unless older or newer ones are asked for.
func TestDirectMessages_BeforeAfterAndLimit(t *testing.T) {
	st := newTestStore(t)
	ana, bob := dmAccount(t, st, "ana"), dmAccount(t, st, "bob")
	var ids []int64
	for _, b := range []string{"1", "2", "3", "4", "5"} {
		ids = append(ids, dmSay(t, st, ana, bob, b, time.Now(), 10).ID)
	}
	for name, c := range map[string]struct {
		q    store.DirectQuery
		want []string
	}{
		"the latest two":            {store.DirectQuery{Limit: 2}, []string{"4", "5"}},
		"two before the fourth":     {store.DirectQuery{Before: ids[3], Limit: 2}, []string{"2", "3"}},
		"before the second":         {store.DirectQuery{Before: ids[1], Limit: 5}, []string{"1"}},
		"two after the first":       {store.DirectQuery{After: ids[0], Limit: 2}, []string{"2", "3"}},
		"after the last":            {store.DirectQuery{After: ids[4], Limit: 5}, nil},
		"between the first and 4th": {store.DirectQuery{After: ids[0], Before: ids[3], Limit: 5}, []string{"2", "3"}},
	} {
		if got := dmBodies(t, st, bob, ana, c.q); !sameBodies(got, c.want...) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// A pair keeps at most its ceiling, the oldest going first, and their
// translations with them.
func TestDirectMessages_APairHasACeiling(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	ana, bob, cyd := dmAccount(t, st, "ana"), dmAccount(t, st, "bob"), dmAccount(t, st, "cyd")
	first := dmSay(t, st, ana, bob, "1", time.Now(), 3)
	if err := st.AddDirectTranslation(ctx, first.ID, "es", store.ChatTranslation{Source: "en", Body: "uno"}); err != nil {
		t.Fatal(err)
	}
	dmSay(t, st, ana, cyd, "to Cyd", time.Now(), 3)
	for _, b := range []string{"2", "3", "4"} {
		dmSay(t, st, bob, ana, b, time.Now(), 3)
	}
	if got := dmBodies(t, st, ana, bob, store.DirectQuery{Limit: 10}); !sameBodies(got, "2", "3", "4") {
		t.Errorf("the pair keeps %v", got)
	}
	if got := dmBodies(t, st, ana, cyd, store.DirectQuery{Limit: 10}); !sameBodies(got, "to Cyd") {
		t.Errorf("another pair lost %v", got)
	}
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM direct_message_translations`).Scan(&n); err != nil || n != 0 {
		t.Errorf("translations of the messages gone: %d %v", n, err)
	}
}

// A block either way hides the pair from both, and lifting it shows it again; a
// deleted account's pairs read as nothing.
func TestDirectMessages_HiddenByABlockOrADeletedAccount(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	ana, bob, cyd := dmAccount(t, st, "ana"), dmAccount(t, st, "bob"), dmAccount(t, st, "cyd")
	dmSay(t, st, ana, bob, "hello Bob", time.Now(), 10)
	dmSay(t, st, ana, cyd, "hello Cyd", time.Now(), 10)
	seen := func(reader, other int64) bool {
		t.Helper()
		list, err := st.Correspondents(ctx, reader)
		if err != nil {
			t.Fatal(err)
		}
		listed := false
		for _, c := range list {
			listed = listed || c.Account == other
		}
		read := len(dmBodies(t, st, reader, other, store.DirectQuery{Limit: 10})) > 0
		wrote, err := st.WroteDirectSince(ctx, ana, other, time.Now().Add(-time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if listed != read || (reader == ana && read != wrote) {
			t.Fatalf("listed %v, read %v, wrote %v", listed, read, wrote)
		}
		return read
	}
	if err := st.Block(ctx, bob, ana, time.Now()); err != nil {
		t.Fatal(err)
	}
	if seen(ana, bob) || seen(bob, ana) {
		t.Error("a blocked correspondence is seen")
	}
	if !seen(ana, cyd) {
		t.Error("another correspondence is hidden")
	}
	if err := st.Unblock(ctx, bob, ana); err != nil {
		t.Fatal(err)
	}
	if !seen(ana, bob) || !seen(bob, ana) {
		t.Error("unblocked, the correspondence is still hidden")
	}
	if _, err := st.DB().Exec(`UPDATE accounts SET deleted_at = CURRENT_TIMESTAMP WHERE id = ?`, cyd); err != nil {
		t.Fatal(err)
	}
	if seen(ana, cyd) {
		t.Error("a deleted account's correspondence is seen")
	}
}

// Deleting an account's messages deletes them for both people; the sweep
// deletes those older than a time, and keeps the younger.
func TestDirectMessages_DeletedByAccountAndByAge(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	ana, bob, cyd := dmAccount(t, st, "ana"), dmAccount(t, st, "bob"), dmAccount(t, st, "cyd")
	now := time.Now()
	dmSay(t, st, ana, bob, "old", now.Add(-48*time.Hour), 10)
	dmSay(t, st, bob, ana, "new", now.Add(-time.Hour), 10)
	dmSay(t, st, cyd, bob, "Cyd's", now, 10)
	if n, err := st.DeleteDirectMessagesBefore(ctx, now.Add(-24*time.Hour)); err != nil || n != 1 {
		t.Fatalf("the sweep: %d %v", n, err)
	}
	if got := dmBodies(t, st, ana, bob, store.DirectQuery{Limit: 10}); !sameBodies(got, "new") {
		t.Errorf("after the sweep: %v", got)
	}
	if n, err := st.DeleteDirectMessagesOf(ctx, cyd); err != nil || n != 1 {
		t.Fatalf("deleting Cyd's: %d %v", n, err)
	}
	for _, who := range []int64{bob, cyd} {
		if list, _ := st.Correspondents(ctx, who); len(list) > 1 || (who == cyd && len(list) != 0) {
			t.Errorf("%d's correspondences: %+v", who, list)
		}
	}
	if got := dmBodies(t, st, ana, bob, store.DirectQuery{Limit: 10}); !sameBodies(got, "new") {
		t.Errorf("another pair after deleting Cyd's: %v", got)
	}
}

// The setting reads as 60 until set, and is refused outside 1 to 365.
func TestDirectMessages_TheSetting(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	if n, err := st.DMDays(ctx); err != nil || n != 60 {
		t.Fatalf("the default: %d %v", n, err)
	}
	for _, bad := range []int{0, -1, 366} {
		if err := st.SetDMDays(ctx, bad, time.Now()); !errors.Is(err, store.ErrSettingRange) {
			t.Errorf("%d days: %v", bad, err)
		}
	}
	for _, good := range []int{1, 365, 30} {
		if err := st.SetDMDays(ctx, good, time.Now()); err != nil {
			t.Fatalf("%d days: %v", good, err)
		}
		if n, _ := st.DMDays(ctx); n != good {
			t.Errorf("set %d, read %d", good, n)
		}
	}
}

// A database from before direct messages were stored gains their tables on
// start-up, and keeps what it had.
func TestOpen_ADatabaseFromBeforeDirectMessagesWereStored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "before.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ana := dmAccount(t, st, "ana")
	for _, stmt := range []string{`DROP TABLE direct_message_translations`, `DROP TABLE direct_messages`, `DROP TABLE server_settings`,
		`DROP TABLE direct_reads`, `ALTER TABLE friend_settings DROP COLUMN mail_messages`} {
		if _, err := st.DB().Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.Close()
	st, err = store.Open(path)
	if err != nil {
		t.Fatalf("opening a database from before: %v", err)
	}
	defer func() { _ = st.Close() }()
	bob := dmAccount(t, st, "bob")
	if _, err := st.AddDirectMessage(context.Background(), ana, bob, "hello", time.Now(), 10); err != nil {
		t.Fatalf("writing after the upgrade: %v", err)
	}
	if n, err := st.DMDays(context.Background()); err != nil || n != 60 {
		t.Errorf("the setting after the upgrade: %d %v", n, err)
	}
	if read, err := st.MarkDirectRead(context.Background(), bob, ana, 1<<40); err != nil || read.Unread != 0 || read.LastReadID == 0 {
		t.Errorf("reading after the upgrade: %+v %v", read, err)
	}
	if s, err := st.FriendSettings(context.Background(), bob); err != nil || s.MailMessages {
		t.Errorf("the friend settings after the upgrade: %+v %v", s, err)
	}
}

func dmUnread(t *testing.T, st *store.Store, reader, other int64) int {
	t.Helper()
	list, err := st.Correspondents(context.Background(), reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Account == other {
			return c.Unread
		}
	}
	return -1
}

// How far an account has read (ADR 0169): the other's messages after it are
// unread, a read never goes back nor past the latest message, and a hidden
// pair is neither read nor counted.
func TestDirectReads_UnreadIsTheOthersAfterTheLastRead(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	ana, bob := dmAccount(t, st, "ana"), dmAccount(t, st, "bob")
	now := time.Now()
	if read, err := st.MarkDirectRead(ctx, bob, ana, 5); err != nil || read != (store.DirectRead{}) {
		t.Errorf("reading a correspondence with nothing in it: %+v %v", read, err)
	}
	one := dmSay(t, st, ana, bob, "one", now, 10)
	dmSay(t, st, bob, ana, "mine", now, 10)
	three := dmSay(t, st, ana, bob, "three", now, 10)
	if n := dmUnread(t, st, bob, ana); n != 2 {
		t.Errorf("Bob's unread: %d, want 2", n)
	}
	if n := dmUnread(t, st, ana, bob); n != 1 {
		t.Errorf("Ana's unread: %d, want 1", n)
	}
	read, err := st.MarkDirectRead(ctx, bob, ana, one.ID)
	if err != nil || read.LastReadID != one.ID || read.Unread != 1 || read.LastID != three.ID {
		t.Errorf("read up to the first: %+v %v", read, err)
	}
	if read, _ := st.MarkDirectRead(ctx, bob, ana, 1<<40); read.LastReadID != three.ID || read.Unread != 0 {
		t.Errorf("read past the latest: %+v", read)
	}
	if read, _ := st.MarkDirectRead(ctx, bob, ana, one.ID); read.LastReadID != three.ID {
		t.Errorf("read back: %+v", read)
	}
	dmSay(t, st, ana, bob, "four", now, 10)
	if n := dmUnread(t, st, bob, ana); n != 1 {
		t.Errorf("after one more: %d, want 1", n)
	}
	if err := st.Block(ctx, ana, bob, now); err != nil {
		t.Fatal(err)
	}
	if read, err := st.MarkDirectRead(ctx, bob, ana, 1<<40); err != nil || read != (store.DirectRead{}) {
		t.Errorf("reading a hidden correspondence: %+v %v", read, err)
	}
}

// One mail is claimed for a correspondence until it is read again.
func TestDirectReads_OneMailUntilRead(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	ana, bob := dmAccount(t, st, "ana"), dmAccount(t, st, "bob")
	now := time.Now()
	m := dmSay(t, st, ana, bob, "one", now, 10)
	for i, want := range []bool{true, false, false} {
		if got, err := st.ClaimDirectMail(ctx, bob, ana, now); err != nil || got != want {
			t.Errorf("claim %d: %v %v, want %v", i, got, err, want)
		}
	}
	if n := dmUnread(t, st, bob, ana); n != 1 {
		t.Errorf("a claim reads nothing: %d unread", n)
	}
	if _, err := st.MarkDirectRead(ctx, bob, ana, m.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.ClaimDirectMail(ctx, bob, ana, now); !got {
		t.Error("no mail after reading")
	}
	if got, _ := st.ClaimDirectMail(ctx, ana, bob, now); !got {
		t.Error("the other way round is a correspondence of its own")
	}
	if _, err := st.DeleteDirectMessagesOf(ctx, ana); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM direct_reads`).Scan(&n); err != nil || n != 0 {
		t.Errorf("reads left after deleting an account's correspondences: %d %v", n, err)
	}
}
