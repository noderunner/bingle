package testdb_test

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/tests/testdb"
)

// objects is what a database's schema holds: each table and index as SQLite keeps it.
func objects(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query(`SELECT type || ' ' || name, COALESCE(sql, '') FROM sqlite_schema`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var name, text string
		if err := rows.Scan(&name, &text); err != nil {
			t.Fatal(err)
		}
		out[name] = text
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// A copy is what store.Open makes of an empty file, and each test's is its own.
func TestACopyIsWhatANewDatabaseIs(t *testing.T) {
	fresh, err := store.Open(filepath.Join(t.TempDir(), "fresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fresh.Close() }()
	a, b := testdb.Path(t), testdb.Path(t)
	if a == b {
		t.Fatalf("two databases share the file %s", a)
	}
	copied, err := store.Open(a)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = copied.Close() }()
	want, got := objects(t, fresh.DB()), objects(t, copied.DB())
	if len(want) == 0 || !reflect.DeepEqual(got, want) {
		t.Errorf("the copy's schema differs: %d objects, want %d", len(got), len(want))
	}
}
