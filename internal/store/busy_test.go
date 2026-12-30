package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// Another process may be using the file, such as the server while the command line opens it.
func TestOpenWaitsForALockedDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lg.db")
	other, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.SetMaxOpenConns(1)
	for _, stmt := range []string{"CREATE TABLE t (id INTEGER)", "BEGIN EXCLUSIVE"} {
		if _, err := other.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	released := make(chan error, 1)
	time.AfterFunc(200*time.Millisecond, func() {
		_, err := other.Exec("COMMIT")
		released <- err
	})

	db, err := Open(path)
	if commitErr := <-released; commitErr != nil {
		t.Fatal(commitErr)
	}
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
}
