package app_test

import (
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// openServerDB opens the database a running server also writes to. Unlike a plain
// sql.Open, its connection waits for a lock as the server's own do, so a bot's write
// in the background cannot fail the test with SQLITE_BUSY.
func openServerDB(path string) (*sql.DB, error) {
	return sql.Open("sqlite", path+"?_pragma=busy_timeout(10000)")
}

func TestOpenServerDBWaitsForALock(t *testing.T) {
	path := t.TempDir() + "/lock.db"
	holder, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(0)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Close() }()
	if _, err := holder.Exec(`CREATE TABLE t (n INTEGER)`); err != nil {
		t.Fatal(err)
	}
	hold := func() {
		tx, err := holder.Begin()
		if err != nil {
			t.Fatal(err)
		}
		go func() { time.Sleep(time.Second); _ = tx.Commit() }()
	}

	plain, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = plain.Close() }()
	hold()
	if _, err := plain.Exec(`INSERT INTO t VALUES (1)`); err == nil {
		t.Fatal("a plain connection waited for the lock; the test proves nothing")
	}
	time.Sleep(1200 * time.Millisecond)

	waiting, err := openServerDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = waiting.Close() }()
	hold()
	if _, err := waiting.Exec(`INSERT INTO t VALUES (2)`); err != nil {
		t.Fatalf("the helper's connection did not wait: %v", err)
	}
}
