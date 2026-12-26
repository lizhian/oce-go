package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type Generation struct{ ID, Config string }

// InterruptBuilds runs with the exclusive data lock, before a service or
// offline build starts. An incomplete generation must never become active.
func (d *DB) InterruptBuilds(ctx context.Context) error {
	if _, err := d.Write.ExecContext(ctx, "DELETE FROM vector_staging"); err != nil {
		return err
	}
	_, err := d.Write.ExecContext(ctx, "UPDATE generations SET state='failed' WHERE active=0 AND state='building'")
	return err
}

func (d *DB) Active(ctx context.Context) (Generation, error) {
	var g Generation
	err := d.Read.QueryRowContext(ctx, "SELECT id,config FROM generations WHERE active=1").Scan(&g.ID, &g.Config)
	return g, err
}
func (d *DB) BeginGeneration(ctx context.Context, cfg string) (Generation, error) {
	g := Generation{uuid.NewString(), cfg}
	_, err := d.Write.ExecContext(ctx, "INSERT INTO generations(id,config,created,state) VALUES(?,?,?,'building')", g.ID, cfg, time.Now().Unix())
	return g, err
}
func (d *DB) Activate(ctx context.Context, g Generation, rebuilt bool) error {
	return d.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE generations SET active=0,state='retired' WHERE active=1"); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "UPDATE generations SET active=1,state='current' WHERE id=? AND state='building'", g.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return sql.ErrNoRows
		}
		if rebuilt {
			_, err = tx.ExecContext(ctx, `UPDATE blobs SET status='ready',error='',retries=0,path_pending=0,path_retries=0,updated=? WHERE kind='text' AND status!='deleting'`, time.Now().UnixMilli())
		}
		return err
	})
}

func Manifest(v any) string { data, _ := json.Marshal(v); return string(data) }
