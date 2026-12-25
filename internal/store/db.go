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

func init() {
	migrations.Register(func(app core.App) error {
		_, err := app.DB().NewQuery("ALTER TABLE chunks ADD COLUMN kind TEXT NOT NULL DEFAULT 'unknown'").Execute()
		return err
	}, nil, "1798156801_chunk_kind.go")
}
