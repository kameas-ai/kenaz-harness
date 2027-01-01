package mlcore

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlstore"
)

// openTestDB opens a standalone modernc database with the outbox schema,
// the way a non-harness producer would (no harness migrator).
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "ml.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := mlstore.EnsureSchema(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}
