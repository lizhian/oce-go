package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// Blocks are bounded batches of (64-byte occurrence ID, little-endian FP32)
// records. File and generation keys keep scope filtering independent of BLOBs.
const vectorSchema = `
CREATE TABLE chunk_vectors (
 gen TEXT NOT NULL REFERENCES generations(id) ON DELETE CASCADE,
 file_id INTEGER NOT NULL REFERENCES blobs(id) ON DELETE CASCADE,
 part INTEGER NOT NULL, n INTEGER NOT NULL CHECK(n BETWEEN 1 AND 64),
 data BLOB NOT NULL, PRIMARY KEY(gen,file_id,part)
);
CREATE INDEX chunk_vectors_owner ON chunk_vectors(file_id,gen,n);
CREATE TABLE path_vectors (
 gen TEXT NOT NULL REFERENCES generations(id) ON DELETE CASCADE,
 file_id INTEGER NOT NULL REFERENCES blobs(id) ON DELETE CASCADE,
 data BLOB NOT NULL, PRIMARY KEY(gen,file_id)
);
CREATE INDEX path_vectors_owner ON path_vectors(file_id);
CREATE TABLE vector_staging (
 token TEXT NOT NULL, part INTEGER NOT NULL, n INTEGER NOT NULL, data BLOB NOT NULL,
 PRIMARY KEY(token,part)
);
DELETE FROM setting_overrides WHERE key IN ('ZVEC_HNSW_M','ZVEC_HNSW_EF_CONSTRUCTION','ZVEC_HNSW_EF_SEARCH');
`

type block struct {
	n    int
	data []byte
}

// VectorBatch belongs to a single indexing attempt. Large files spill into
// SQLite outside the final transaction. A cancelled attempt is never searchable.
type VectorBatch struct {
	blocks       []block
	bytes, count int
	token        string
	Path         []byte
}

func (d *DB) AddVectors(ctx context.Context, v *VectorBatch, n int, data []byte) error {
	v.count += n
	if v.token == "" && v.bytes+len(data) <= 8<<20 {
		v.blocks = append(v.blocks, block{n, data})
		v.bytes += len(data)
		return nil
	}
	if v.token == "" {
		v.token = uuid.NewString()
	}
	_, err := d.Write.ExecContext(ctx, "INSERT INTO vector_staging VALUES(?,?,?,?)", v.token, v.count-n, n, data)
	return err
}

func (d *DB) DiscardVectors(ctx context.Context, v *VectorBatch) error {
	if v.token == "" {
		return nil
	}
	_, err := d.Write.ExecContext(ctx, "DELETE FROM vector_staging WHERE token=?", v.token)
	return err
}

func (v *VectorBatch) save(ctx context.Context, tx *sql.Tx, gen string, file int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM chunk_vectors WHERE gen=? AND file_id=?", gen, file); err != nil {
		return err
	}
	part := 0
	for _, b := range v.blocks {
		if _, err := tx.ExecContext(ctx, "INSERT INTO chunk_vectors VALUES(?,?,?,?,?)", gen, file, part, b.n, b.data); err != nil {
			return err
		}
		part += b.n
	}
	if v.token != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO chunk_vectors
 SELECT ?,?,part,n,data FROM vector_staging WHERE token=?`, gen, file, v.token); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM vector_staging WHERE token=?", v.token); err != nil {
			return err
		}
	}
	if v.Path != nil {
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO path_vectors VALUES(?,?,?)", gen, file, v.Path)
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM path_vectors WHERE gen=? AND file_id=?", gen, file)
	return err
}

func (d *DB) RepairPath(ctx context.Context, gen string, file int64, data []byte) error {
	return d.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE blobs SET path_pending=0,path_retries=0 WHERE id=? AND status='ready' AND path_pending=1", file)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO path_vectors VALUES(?,?,?)", gen, file, data)
		return err
	})
}

// ScanVectors visits one file at a time in ID order. The byte slice is only
// valid until the callback returns. An empty list always means an empty scope.
func (d *DB) ScanVectors(ctx context.Context, gen string, paths bool, files []int64, visit func(int64, int, []byte) error) error {
	if len(files) == 0 {
		return nil
	}
	q, order := "SELECT file_id,n,data FROM chunk_vectors WHERE gen=? AND ", " ORDER BY file_id,part"
	if paths {
		q, order = "SELECT file_id,1,data FROM path_vectors WHERE gen=? AND ", " ORDER BY file_id"
	}
	// A contiguous run can use one range seek. Never widen a sparse scope.
	contiguous := true
	for j, id := range files {
		if id != files[0]+int64(j) {
			contiguous = false
			break
		}
	}
	var rows *sql.Rows
	var err error
	if contiguous {
		rows, err = d.Read.QueryContext(ctx, q+"file_id BETWEEN ? AND ?"+order, gen, files[0], files[len(files)-1])
	} else {
		rows, err = d.Read.QueryContext(ctx, q+"file_id IN (SELECT value FROM json_each(?))"+order, gen, jsonArray(files))
	}
	if err != nil {
		return err
	}
	defer rows.Close()
	var file int64
	var n int
	var data sql.RawBytes
	for rows.Next() {
		if err = rows.Scan(&file, &n, &data); err != nil {
			return err
		}
		if err = visit(file, n, data); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (d *DB) VectorCounts(ctx context.Context, gen string) (chunks, paths int64, err error) {
	err = d.Read.QueryRowContext(ctx, `SELECT
 (SELECT coalesce(sum(n),0) FROM chunk_vectors WHERE gen=?),
 (SELECT count(*) FROM path_vectors WHERE gen=?)`, gen, gen).Scan(&chunks, &paths)
	return
}

// CheckVectors first compares per-file cardinalities without reading the
// payload. The offline pass also checks the exact occurrence IDs and values.
func (d *DB) CheckVectors(ctx context.Context, gen string, paths, building bool, check func([]byte, string) error) error {
	var mismatch int64
	pathCond := "b.status='ready' AND b.path_pending=0"
	if building {
		pathCond = "b.status!='deleting'"
	}
	err := d.Read.QueryRowContext(ctx, `SELECT b.id FROM blobs b WHERE
 (SELECT count(*) FROM blob_chunks WHERE gen=? AND file_id=b.id)
 != (SELECT coalesce(sum(n),0) FROM chunk_vectors WHERE gen=? AND file_id=b.id)
 OR (b.kind='text' AND ? AND `+pathCond+`) != EXISTS(SELECT 1 FROM path_vectors WHERE gen=? AND file_id=b.id)
 LIMIT 1`, gen, gen, paths, gen).Scan(&mismatch)
	if err == nil {
		return fmt.Errorf("vector count mismatch for file %d; run reindex", mismatch)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if check == nil {
		return nil
	}
	rows, err := d.Read.QueryContext(ctx, `SELECT v.data,b.name FROM path_vectors v JOIN blobs b ON b.id=v.file_id WHERE v.gen=?`, gen)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var data sql.RawBytes
		var name string
		if err = rows.Scan(&data, &name); err != nil {
			return err
		}
		if err = check(data, name); err != nil {
			return err
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return nil
}
