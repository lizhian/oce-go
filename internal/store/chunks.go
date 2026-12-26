package store

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/lizhian/oce-go/internal/chunking"
)

func Locate(b Blob, chunks []chunking.Chunk) []Hit {
	// Multiple AST windows can resolve to the same capped source lines.
	// Collapse occurrences before both embedding and insertion, as in SQL OCE.
	seen := make(map[string]bool, len(chunks))
	hits := make([]Hit, 0, len(chunks))
	for _, c := range chunks {
		h := Hash(c.Content)
		id := Hash(fmt.Sprintf("%s\n%s\n%d:%d", b.Name, h, c.Start, c.End))
		if seen[id] {
			continue
		}
		seen[id] = true
		hits = append(hits, Hit{ID: id, File: b.ID, Name: b.Name, Hash: h, Path: b.Path, Content: c.Content, Start: c.Start, End: c.End})
	}
	return hits
}

// CommitChunks publishes metadata, vectors and readiness atomically.
func (d *DB) CommitChunks(ctx context.Context, gen string, b Blob, hits []Hit, vectors *VectorBatch, rebuild, pathPending bool) error {
	if vectors.count != len(hits) {
		return fmt.Errorf("got %d vectors for %d chunks", vectors.count, len(hits))
	}
	symbols := make([]map[string]bool, len(hits))
	for i, h := range hits {
		symbols[i] = chunking.Symbols(h.Content)
	}
	return d.Tx(ctx, func(tx *sql.Tx) error {
		if !rebuild {
			var pending bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM blobs WHERE id=? AND status='pending')", b.ID).Scan(&pending); err != nil || !pending {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM blob_chunks WHERE gen=? AND file_id=?", gen, b.ID); err != nil {
			return err
		}
		for i, h := range hits {
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO chunks(hash,content,kind) VALUES(?,?,?)", h.Hash, h.Content, chunking.ChunkType(b.Language)); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO blob_chunks(gen,file_id,id,hash,start,end) VALUES(?,?,?,?,?,?)", gen, b.ID, h.ID, h.Hash, h.Start, h.End); err != nil {
				return err
			}
			for symbol, endpoint := range symbols[i] {
				if _, err := tx.ExecContext(ctx, "INSERT INTO symbol_occurrences(gen,symbol,endpoint,chunk_id,file_id) VALUES(?,?,?,?,?)", gen, symbol, endpoint, h.ID, b.ID); err != nil {
					return err
				}
			}
		}
		if err := vectors.save(ctx, tx, gen, b.ID); err != nil {
			return err
		}
		if rebuild {
			return nil
		}
		_, err := tx.ExecContext(ctx, `UPDATE blobs SET status='ready',error='',updated=?,path_pending=? WHERE id=? AND status='pending'`, time.Now().UnixMilli(), pathPending, b.ID)
		return err
	})
}

func (d *DB) Failed(ctx context.Context, id int64, limit int, cause error) (bool, error) {
	var retry bool
	err := d.Write.QueryRowContext(ctx, `UPDATE blobs SET retries=retries+1,
 status=CASE WHEN retries+1>=? THEN 'error' ELSE 'pending' END,error=?,updated=?
 WHERE id=? AND status='pending' RETURNING status='pending'`, limit, cause.Error(), time.Now().UnixMilli(), id).Scan(&retry)
	return retry, err
}

const hitCols = `bc.id,bc.file_id,b.name,bc.hash,b.path,c.content,bc.start,bc.end`
const hitFrom = ` FROM blob_chunks bc JOIN blobs b ON b.id=bc.file_id JOIN chunks c ON c.hash=bc.hash `

type readQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readHits(ctx context.Context, q readQuery, query string, params ...any) ([]Hit, error) {
	rows, err := q.QueryContext(ctx, query, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []Hit
	for rows.Next() {
		var h Hit
		if err = rows.Scan(&h.ID, &h.File, &h.Name, &h.Hash, &h.Path, &h.Content, &h.Start, &h.End, &h.Score); err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

// Drive the joins from the short ranked list. Without CROSS JOIN SQLite can
// scan the whole generation and run json_each once per chunk.
func (d *DB) Hits(ctx context.Context, gen string, ids []string) ([]Hit, error) {
	return readHits(ctx, d.Read, "SELECT "+hitCols+`,0 FROM json_each(?) j
 CROSS JOIN blob_chunks bc ON bc.id=j.value AND bc.gen=?
 CROSS JOIN blobs b ON b.id=bc.file_id
 CROSS JOIN chunks c ON c.hash=bc.hash
 WHERE b.status='ready' ORDER BY j.key`, jsonArray(ids), gen)
}

func (d *DB) FirstByPath(ctx context.Context, gen string, names []string) ([]Hit, error) {
	return readHits(ctx, d.Read, "SELECT "+hitCols+`,0 FROM json_each(?) j
 CROSS JOIN blobs b ON b.name=j.value
 CROSS JOIN blob_chunks bc ON bc.gen=? AND bc.id=(SELECT id FROM blob_chunks WHERE gen=? AND file_id=b.id ORDER BY start LIMIT 1)
 CROSS JOIN chunks c ON c.hash=bc.hash
 WHERE b.status='ready' ORDER BY j.key`, jsonArray(names), gen, gen)
}

func (d *DB) Exact(ctx context.Context, gen string, scope []int64, symbols []string, k int) ([]Hit, error) {
	if len(symbols) == 0 || len(scope) == 0 {
		return nil, nil
	}
	conn, err := d.Read.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	// The temporary scope is private to this pooled connection. Always clear it
	// after a cancelled query as the same connection may serve another workspace.
	if _, err = conn.ExecContext(ctx, "CREATE TEMP TABLE IF NOT EXISTS oce_scope(id INTEGER PRIMARY KEY)"); err != nil {
		return nil, err
	}
	defer conn.ExecContext(context.Background(), "DELETE FROM oce_scope")
	if _, err = conn.ExecContext(ctx, "DELETE FROM oce_scope"); err != nil {
		return nil, err
	}
	if _, err = conn.ExecContext(ctx, "INSERT INTO oce_scope SELECT value FROM json_each(?)", jsonArray(scope)); err != nil {
		return nil, err
	}
	// Upstream SQLite uses the covering (identifier, blob_name, content_hash)
	// index. Make its tie order explicit before deduplication and scoring.
	rows, err := readHits(ctx, conn, "SELECT "+hitCols+`,CASE WHEN s.endpoint THEN 1.0 ELSE 0.95 END`+hitFrom+`
 JOIN symbol_occurrences s ON bc.id=s.chunk_id AND bc.gen=s.gen
 JOIN oce_scope scope ON scope.id=s.file_id WHERE s.gen=? AND s.symbol IN (SELECT value FROM json_each(?)) AND b.status='ready'
 ORDER BY s.symbol,b.name,bc.hash,bc.start,bc.end LIMIT ?`, gen, jsonArray(symbols), k*20)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := rows[:0]
	for _, h := range rows {
		if !seen[h.Hash] {
			seen[h.Hash] = true
			out = append(out, h)
		}
	}
	slices.SortStableFunc(out, func(a, b Hit) int { return cmp.Compare(b.Score, a.Score) })
	return out[:min(k, len(out))], nil
}
