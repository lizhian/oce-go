// Package store owns the SQLite state in PocketBase's primary database.
// PocketBase's single-writer pool is also used for all OCE mutations.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"os"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

//go:embed schema.sql
var schema string

func init() {
	migrations.Register(func(app core.App) error {
		_, err := app.DB().NewQuery(schema).Execute()
		return err
	}, nil, "1798156800_oce.go")
	migrations.Register(func(app core.App) error {
		_, err := app.DB().NewQuery("ALTER TABLE chunks ADD COLUMN kind TEXT NOT NULL DEFAULT 'unknown'").Execute()
		return err
	}, nil, "1798156801_chunk_kind.go")
	migrations.Register(func(app core.App) error {
		// Early checkouts already created the table without the endpoint flag.
		var count int
		if err := app.DB().NewQuery("SELECT count(*) FROM pragma_table_info('symbol_occurrences') WHERE name='endpoint'").Row(&count); err != nil || count != 0 {
			return err
		}
		_, err := app.DB().NewQuery("ALTER TABLE symbol_occurrences ADD COLUMN endpoint INTEGER NOT NULL DEFAULT 0").Execute()
		return err
	}, nil, "1798156802_symbol_endpoint.go")
	migrations.Register(func(app core.App) error {
		// Container instances often share the same absolute directory name.
		_, err := app.DB().NewQuery("CREATE TABLE instance AS SELECT lower(hex(randomblob(16))) AS queue_id").Execute()
		return err
	}, nil, "1798156803_instance.go")
	migrations.Register(func(app core.App) error {
		_, err := app.DB().NewQuery(`ALTER TABLE blobs ADD COLUMN path_retries INTEGER NOT NULL DEFAULT 0;
			CREATE INDEX pending_paths ON blobs(path_retries,updated) WHERE path_pending=1 AND status='ready'`).Execute()
		return err
	}, nil, "1798156804_path_retries.go")
	migrations.Register(func(app core.App) error {
		_, err := app.DB().NewQuery(`CREATE TABLE workspace_labels (
			chain TEXT PRIMARY KEY REFERENCES chains(id) ON DELETE CASCADE,
			project TEXT NOT NULL, branch TEXT NOT NULL, worktree TEXT NOT NULL,
			bound_version INTEGER NOT NULL
		) WITHOUT ROWID`).Execute()
		return err
	}, nil, "1798156805_workspace_labels.go")
	migrations.Register(func(app core.App) error {
		_, err := app.DB().NewQuery(`CREATE TABLE setting_overrides (
			key TEXT PRIMARY KEY, value TEXT NOT NULL
		) WITHOUT ROWID`).Execute()
		return err
	}, nil, "1798156806_setting_overrides.go")
	migrations.Register(func(app core.App) error {
		_, err := app.DB().NewQuery(vectorSchema).Execute()
		return err
	}, nil, "1798156807_vectors.go")
}

type DB struct {
	App         *core.BaseApp
	Read, Write *sql.DB
}

func Open(dir string) (*DB, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: dir, DataMaxOpenConns: 8, DataMaxIdleConns: 4})
	if err := app.Bootstrap(); err != nil {
		app.ClearBootstrap()
		return nil, err
	}
	if err := app.RunAppMigrations(); err != nil {
		app.ClearBootstrap()
		return nil, err
	}
	return &DB{app, app.ConcurrentDB().(*dbx.DB).DB(), app.NonconcurrentDB().(*dbx.DB).DB()}, nil
}
func (d *DB) Close() error { return d.App.ClearBootstrap() }
func (d *DB) Tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
