package database

import (
	"log/slog"
	"testing"
)

// setupTestDatabase gives each test its own database and closes it during cleanup.
func setupTestDatabase(t *testing.T, logger *slog.Logger) *Database {
	t.Helper()
	db, err := OpenDatabase(":memory:", logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
