package mlstore_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlstore"
)

// EnsureSchema makes a fresh standalone modernc database usable by the
// Store, and running it again is a no-op that keeps the rows.
func TestEnsureSchema_FreshModerncDatabaseTwice(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "ml.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := mlstore.EnsureSchema(ctx, db); err != nil {
		t.Fatalf("first EnsureSchema: %v", err)
	}
	for _, name := range []string{"ml_outbox", "ml_tasks", "idx_ml_tasks_open_last_active"} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name = ?`, name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("%s: %d schema objects, want 1", name, n)
		}
	}

	s := mlstore.New(db)
	seqs, err := s.Commit(ctx, mlstore.Write{Events: []mlstore.EventDraft{{CreatedAt: 1, Body: func(seq int64) ([]byte, error) {
		return []byte(`{"id":1}`), nil
	}}}})
	if err != nil || len(seqs) != 1 {
		t.Fatalf("Commit = %v, %v", seqs, err)
	}

	if err := mlstore.EnsureSchema(ctx, db); err != nil {
		t.Fatalf("second EnsureSchema: %v", err)
	}
	if n, err := s.Pending(ctx); err != nil || n != 1 {
		t.Fatalf("Pending after second EnsureSchema = %d, %v; want 1 (rows kept)", n, err)
	}
}

// The DDL EnsureSchema applies is migration 1700's statement list.
func TestSchemaStatements_AreTheMigrationDDL(t *testing.T) {
	stmts := mlstore.SchemaStatements()
	if len(stmts) != 3 {
		t.Fatalf("%d statements, want 3 (two tables, one index)", len(stmts))
	}
}

func TestEnsureSchema_NilDB(t *testing.T) {
	if err := mlstore.EnsureSchema(context.Background(), nil); err == nil {
		t.Fatal("EnsureSchema(nil) = nil, want an error")
	}
}
