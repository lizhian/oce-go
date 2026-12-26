package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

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

// The data directory lock excludes concurrent writers. Startup checks counts;
// an offline check reads every block, keeping only one file's IDs in memory.
func inventory(ctx context.Context, db *store.DB, gen string, p profile, mode checkMode) error {
	var checkPath func([]byte, string) error
	if mode != onStartup {
		checkPath = func(data []byte, name string) error {
			if len(data) != 64+4*p.Dimensions {
				return errors.New("invalid path vector length; run reindex")
			}
			return vector.VerifyBlock(data, p.Dimensions, map[string]bool{name: true})
		}
	}
	if err := db.CheckVectors(ctx, gen, p.Paths, mode == beforeActivation, checkPath); err != nil {
		return err
	}
	if mode == onStartup {
		return nil
	}
	files, err := db.IDs(ctx, "SELECT DISTINCT file_id FROM blob_chunks WHERE gen=? ORDER BY file_id", gen)
	if err != nil {
		return err
	}
	var prev int64
	var expected map[string]bool
	err = db.ScanVectors(ctx, gen, false, files, func(file int64, n int, data []byte) error {
		if file != prev {
			if len(expected) != 0 {
				return fmt.Errorf("missing vectors for file %d", prev)
			}
			prev = file
			expected = map[string]bool{}
			rows, err := db.Read.QueryContext(ctx, "SELECT id FROM blob_chunks WHERE gen=? AND file_id=?", gen, file)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id string
				if err = rows.Scan(&id); err != nil {
					return err
				}
				expected[id] = true
			}
			if err = rows.Err(); err != nil {
				return err
			}
		}
		if len(data) != n*(64+4*p.Dimensions) {
			return fmt.Errorf("invalid vector length for file %d", file)
		}
		return vector.VerifyBlock(data, p.Dimensions, expected)
	})
	if err != nil {
		return fmt.Errorf("verify chunks (run reindex): %w", err)
	}
	if len(expected) != 0 {
		return fmt.Errorf("missing vectors for file %d", prev)
	}
	chunks, paths, err := db.VectorCounts(ctx, gen)
	if err == nil {
		fmt.Printf("Verified %d chunk vectors and %d path vectors\n", chunks, paths)
	}
	return err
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
	return inventory(ctx, db, gen.ID, p, offlineCheck)
}
