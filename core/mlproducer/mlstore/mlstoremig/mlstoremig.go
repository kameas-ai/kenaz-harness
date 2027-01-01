// Package mlstoremig registers the ml-producer migration block (1700,
// mlstore.SchemaSQL) with the harness migrator. It is split from mlstore
// so mlstore stays free of core/storage for non-harness producers.
package mlstoremig

import (
	"context"

	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlstore"
	"github.com/kameas-ai/kenaz-harness/core/storage/migrations"
)

// Migrations returns the migration set owned by the ml-producer mission.
func Migrations() []migrations.Migration {
	return []migrations.Migration{
		{
			ID:            mlstore.MigrationIDInit,
			Version:       1700,
			OwningMission: mlstore.MigrationOwner,
			UpSource:      mlstore.SchemaSQL,
			Up: func(ctx context.Context, tx migrations.WriteTx) error {
				for _, stmt := range mlstore.SchemaStatements() {
					if _, err := tx.Exec(ctx, stmt); err != nil {
						return err
					}
				}
				return nil
			},
			// Down is best-effort: the outbox is unsent, consent-gated
			// telemetry and the task table is rebuildable bookkeeping.
			Down: func(ctx context.Context, tx migrations.WriteTx) error {
				for _, stmt := range []string{
					"DROP INDEX IF EXISTS idx_ml_tasks_open_last_active",
					"DROP TABLE IF EXISTS ml_tasks",
					"DROP TABLE IF EXISTS ml_outbox",
				} {
					if _, err := tx.Exec(ctx, stmt); err != nil {
						return err
					}
				}
				return nil
			},
		},
	}
}

// RegisterMigrations registers every migration returned by Migrations()
// with reg (called from core/storage/sqlite.Open).
func RegisterMigrations(reg *migrations.Registry) error {
	for _, m := range Migrations() {
		if err := reg.Register(m); err != nil {
			return err
		}
	}
	return nil
}
