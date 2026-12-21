// Package testdb gives a test a new database without paying for a new schema.
//
// store.Open on an empty file makes every table and then adds, one by one, the
// columns older databases lack, and SQLite reads the whole schema again after
// each. That is most of what starting a server costs a test, and hundreds of
// tests start one. So the first test of a process that asks makes the schema,
// and every test gets a copy of that file.
package testdb

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/noderunner/bingle/internal/store"
)

// schema is an empty database as store.Open leaves one, made once a process.
var schema = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "bingle-testdb-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "schema.db")
	st, err := store.Open(path)
	if err != nil {
		return nil, err
	}
	// Closing the last connection writes the log back into the file.
	if err := st.Close(); err != nil {
		return nil, err
	}
	if _, err := os.Stat(path + "-wal"); err == nil {
		return nil, fmt.Errorf("%s-wal is left: the file alone is not the whole database", path)
	}
	return os.ReadFile(path)
})

// Path is the file of a new, empty database of the test's own, which store.Open
// and app.New open as they do a server's.
func Path(t testing.TB) string {
	t.Helper()
	data, err := schema()
	if err != nil {
		t.Fatalf("making the tests' empty database: %v", err)
	}
	path := filepath.Join(t.TempDir(), "test.db")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
