package mlstoremig

import (
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlstore"
)

// The migrator and mlstore.EnsureSchema share one DDL constant.
func TestMigration1700_UsesSchemaSQL(t *testing.T) {
	ms := Migrations()
	if len(ms) != 1 || ms[0].Version != 1700 || ms[0].ID != mlstore.MigrationIDInit {
		t.Fatalf("Migrations() = %+v", ms)
	}
	if ms[0].UpSource != mlstore.SchemaSQL {
		t.Fatal("migration 1700 UpSource is not mlstore.SchemaSQL")
	}
}
