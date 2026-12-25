package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/vector"
)

type checkMode int

const (
	onStartup checkMode = iota
	offlineCheck
	beforeActivation
)

// inventory runs with no concurrent writers. A crash can leave uncommitted
// vectors for pending files. They aren't searchable and will be overwritten
// on replay. Missing records referenced by SQLite cannot be ignored.
func inventory(ctx context.Context, db *store.DB, gen string, pair *vector.Pair, paths bool, mode checkMode) error {
	type collection struct {
		name  string
		index *vector.Index
		query string
		args  []any
	}
	entries := []collection{
		{"chunk", pair.Chunks, "SELECT id,file_id FROM blob_chunks WHERE gen=?", []any{gen}},
	}
	if paths {
		query := "SELECT 'path_'||name,id FROM blobs WHERE kind='text' AND status!='deleting'"
		if mode != beforeActivation {
			query += " AND status='ready' AND path_pending=0"
		}
		entries = append(entries, collection{"path", pair.Paths, query, nil})
	}
	for _, part := range entries {
		var want uint64
		if err := db.Read.QueryRowContext(ctx, "SELECT count(*) FROM ("+part.query+")", part.args...).Scan(&want); err != nil {
			return err
		}
		got, err := part.index.Count()
		if err != nil {
			return err
		}
		if got < want || (mode == beforeActivation && got != want) {
			return fmt.Errorf("expected %d %s vectors, got %d; run reindex", want, part.name, got)
		}
		if mode == onStartup {
			continue
		}
		rows, err := db.Read.QueryContext(ctx, part.query, part.args...)
		if err != nil {
			return err
		}
		if err = verifyOwners(rows, part.index); err != nil {
			return fmt.Errorf("verify %s (run reindex): %w", part.name, err)
		}
		fmt.Printf("Verified %d %s vectors (%d uncommitted)\n", want, part.name, got-want)
	}
	return nil
}

func verifyOwners(rows *sql.Rows, index *vector.Index) error {
	defer rows.Close()
	const batch = 512
	keys := make([]string, 0, batch)
	owners := make(map[string]int64, batch)
	for rows.Next() {
		var id string
		var file int64
		if err := rows.Scan(&id, &file); err != nil {
			return err
		}
		keys = append(keys, id)
		owners[id] = file
		if len(keys) == batch {
			if err := index.Verify(keys, owners); err != nil {
				return err
			}
			keys = keys[:0]
			clear(owners)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return index.Verify(keys, owners)
}

func Check(ctx context.Context, db *store.DB, c config.Config) error {
	gen, err := db.Active(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		fmt.Println("No index yet")
		return nil
	}
	if err != nil {
		return err
	}
	p := fingerprint(c)
	if gen.Config != store.Manifest(p) {
		return ErrReindex
	}
	pair, err := vector.Open(filepath.Join(c.Dir, "vectors"), gen.ID, p.vectorConfig(), false)
	if err != nil {
		return err
	}
	return errors.Join(inventory(ctx, db, gen.ID, pair, p.Paths, offlineCheck), pair.Close())
}
