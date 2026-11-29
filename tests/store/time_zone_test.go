package store_test

// A player's time zone (ADR 0171): the one chosen, else the browser's, else UTC.

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/noderunner/bingle/internal/store"
)

func TestAccount_TheZoneChosenElseTheBrowsersElseUTC(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()
	id := dmAccount(t, st, "ana")
	read := func() store.Account {
		t.Helper()
		a, err := st.AccountByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	if a := read(); a.ZoneName() != "" || a.MailZone() != time.UTC {
		t.Errorf("with neither: %q %v", a.ZoneName(), a.MailZone())
	}
	if err := st.SetAccountBrowserTimeZone(ctx, id, "Australia/Sydney"); err != nil {
		t.Fatal(err)
	}
	if a := read(); a.BrowserTimeZone != "Australia/Sydney" || a.MailZone().String() != "Australia/Sydney" {
		t.Errorf("with the browser's: %+v %v", a, a.MailZone())
	}
	if err := st.SetAccountTimeZone(ctx, id, "Europe/Paris"); err != nil {
		t.Fatal(err)
	}
	if a := read(); a.TimeZone != "Europe/Paris" || a.ZoneName() != "Europe/Paris" || a.MailZone().String() != "Europe/Paris" {
		t.Errorf("with one chosen: %+v %v", a, a.MailZone())
	}
	if err := st.SetAccountTimeZone(ctx, id, ""); err != nil {
		t.Fatal(err)
	}
	if a := read(); a.MailZone().String() != "Australia/Sydney" {
		t.Errorf("back to automatic: %v", a.MailZone())
	}
}

// A database from before time zones were kept gains their columns on start-up,
// and its accounts have none: their mail is in UTC.
func TestOpen_ADatabaseFromBeforeTimeZonesWereKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "before.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id := dmAccount(t, st, "ana")
	for _, stmt := range []string{`ALTER TABLE accounts DROP COLUMN time_zone`, `ALTER TABLE accounts DROP COLUMN browser_time_zone`} {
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
	a, err := st.AccountByID(context.Background(), id)
	if err != nil {
		t.Fatalf("reading an account after the upgrade: %v", err)
	}
	if a.TimeZone != "" || a.BrowserTimeZone != "" || a.MailZone() != time.UTC {
		t.Errorf("after the upgrade: %+v", a)
	}
	if err := st.SetAccountTimeZone(context.Background(), id, "Asia/Tokyo"); err != nil {
		t.Fatalf("writing after the upgrade: %v", err)
	}
}
