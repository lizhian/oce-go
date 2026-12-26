package engine

import (
	"context"
	"database/sql"
	"time"
)

type GCResult struct {
	Dry           bool `json:"dry_run"`
	TTL           int  `json:"ttl_days"`
	ExpiredChains int  `json:"expired_chains"`
	ExpiredBlobs  int  `json:"expired_blobs"`
	Deletable     int  `json:"deletable_blobs"`
	Skipped       int  `json:"skipped_inflight"`
	DeletedChains int  `json:"deleted_chains"`
	DeletedBlobs  int  `json:"deleted_blobs"`
}

func (e *Engine) GC(ctx context.Context, dry bool, ttl, limit int) (GCResult, error) {
	e.maintenance.Lock()
	defer e.maintenance.Unlock()
	out := GCResult{Dry: dry, TTL: ttl}
	_, inflight, err := e.Queue.Snapshot(ctx)
	if err != nil {
		return out, err
	}
	threshold := time.Now().UTC().AddDate(0, 0, -ttl).UnixMilli()
	err = e.DB.Tx(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM chains WHERE updated<?", threshold).Scan(&out.ExpiredChains); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT id,status FROM blobs WHERE last_seen<? AND status!='deleting' ORDER BY last_seen,id LIMIT ?", threshold, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		var candidates []int64
		for rows.Next() {
			var id int64
			var status string
			if err = rows.Scan(&id, &status); err != nil {
				return err
			}
			out.ExpiredBlobs++
			// Pending work may not yet be present in the bounded in-memory queue.
			if inflight[id] || status == "pending" {
				out.Skipped++
				continue
			}
			candidates = append(candidates, id)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		out.Deletable = len(candidates)
		if dry {
			return nil
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM chains WHERE updated<?", threshold)
		if err != nil {
			return err
		}
		count, err := res.RowsAffected()
		if err != nil {
			return err
		}
		out.DeletedChains = int(count)
		for _, id := range candidates {
			if _, err = tx.ExecContext(ctx, "UPDATE blobs SET status='deleting' WHERE id=?", id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil || dry {
		return out, err
	}
	if err = e.resumeDeletes(ctx); err != nil {
		return out, err
	}
	out.DeletedBlobs = out.Deletable
	return out, nil
}

// Resume tombstones left by an interrupted GC, including pre-migration ones.
func (e *Engine) resumeDeletes(ctx context.Context) error {
	ids, err := e.DB.IDs(ctx, "SELECT id FROM blobs WHERE status='deleting'")
	if err != nil || len(ids) == 0 {
		return err
	}
	err = e.DB.Tx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, "DELETE FROM blobs WHERE id=? AND status='deleting'", id); err != nil {
				return err
			}
		}
		for _, q := range []string{
			"DELETE FROM chunks WHERE NOT EXISTS (SELECT 1 FROM blob_chunks WHERE hash=chunks.hash)",
			"DELETE FROM sources WHERE NOT EXISTS (SELECT 1 FROM blobs WHERE source=sources.hash)",
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		e.Index.Invalidate(ids...)
	}
	return err
}
