package monitoring

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/lizhian/oce-go/internal/vector"
)

func (r *Recorder) Inventory(ctx context.Context, gen string) (object, error) {
	out := object{}
	db := r.db.Read
	var total, size, retry, pending int64
	err := db.QueryRowContext(ctx, `SELECT count(*),coalesce(sum(size),0),count(*) FILTER(WHERE retries>0),count(*) FILTER(WHERE status='pending') FROM blobs WHERE status!='deleting'`).Scan(&total, &size, &retry, &pending)
	if err != nil {
		return nil, err
	}
	out["blob_total"] = total
	out["blob_content_bytes"] = size
	out["blob_retrying"] = retry
	out["staging_rows"] = pending
	err = db.QueryRowContext(ctx, `SELECT count(*),coalesce(sum(length(CAST(content AS BLOB))),0)
 FROM chunks WHERE hash IN (SELECT hash FROM blob_chunks WHERE gen=?)`, gen).Scan(&total, &size)
	if err != nil {
		return nil, err
	}
	out["chunk_total"] = total
	out["chunk_content_bytes"] = size
	// Only committed, embedded occurrences are published in blob_chunks.
	out["chunk_pending_embed"] = 0
	for name, table := range map[string]string{"blob_chunk_links": "blob_chunks", "symbol_total": "symbol_occurrences"} {
		if err = db.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE gen=?", gen).Scan(&total); err != nil {
			return nil, err
		}
		out[name] = total
	}
	now := time.Now().UTC()
	var week, month int64
	err = db.QueryRowContext(ctx, "SELECT count(*),count(*) FILTER(WHERE updated<?),count(*) FILTER(WHERE updated<?) FROM chains", now.AddDate(0, 0, -7).UnixMilli(), now.AddDate(0, 0, -30).UnixMilli()).Scan(&total, &week, &month)
	if err != nil {
		return nil, err
	}
	out["chain_total"] = total
	out["chain_stale_7d"] = week
	out["chain_stale_30d"] = month
	for _, query := range []struct {
		name, sql string
		args      []any
	}{
		{"blob_by_status", "SELECT status,count(*) FROM blobs WHERE status!='deleting'", nil},
		{"blob_by_language", "SELECT coalesce(nullif(language,''),'unknown'),count(*) FROM blobs WHERE status!='deleting'", nil},
		{"chunk_by_type", `SELECT kind,count(*) FROM chunks WHERE hash IN (SELECT hash FROM blob_chunks WHERE gen=?)`, []any{gen}},
		{"symbol_by_kind", `SELECT CASE WHEN endpoint THEN 'endpoint' ELSE 'definition' END,count(*) FROM symbol_occurrences WHERE gen=?`, []any{gen}},
	} {
		rows, err := db.QueryContext(ctx, query.sql+" GROUP BY 1 ORDER BY 2 DESC,1", query.args...)
		if err != nil {
			return nil, err
		}
		list := []object{}
		for rows.Next() {
			var key string
			var count int
			if err = rows.Scan(&key, &count); err != nil {
				rows.Close()
				return nil, err
			}
			list = append(list, object{"key": key, "count": count})
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, err
		}
		out[query.name] = list
	}
	return out, nil
}

func (r *Recorder) Storage(ctx context.Context, gen string, cache vector.CacheStats, dim int) (object, error) {
	var total, vectorBytes int64
	tables := []object{}
	for _, name := range []string{"model_credentials", "blobs", "sources", "chunks", "blob_chunks", "chains", "chain_members", "symbol_occurrences", "chunk_vectors", "path_vectors", "vector_staging", "metrics", "generations"} {
		var count, size int64
		if err := r.db.Read.QueryRowContext(ctx, "SELECT count(*) FROM "+name).Scan(&count); err != nil {
			return nil, err
		}
		err := r.db.Read.QueryRowContext(ctx, `SELECT coalesce(sum(pgsize),0) FROM dbstat WHERE name IN (SELECT name FROM sqlite_master WHERE tbl_name=?)`, name).Scan(&size)
		if err != nil {
			// Some SQLite builds omit dbstat. Estimate payload, excluding page overhead.
			payload := map[string]string{"chunk_vectors": "length(data)", "path_vectors": "length(data)", "vector_staging": "length(data)", "sources": "length(body)", "chunks": "length(CAST(content AS BLOB))", "model_credentials": "length(config)", "metrics": "length(data)"}[name]
			if payload == "" {
				payload = "64"
			}
			if e := r.db.Read.QueryRowContext(ctx, "SELECT coalesce(sum("+payload+"),0) FROM "+name).Scan(&size); e != nil {
				return nil, e
			}
		}
		if name == "chunk_vectors" || name == "path_vectors" {
			vectorBytes += size
		}
		total += size
		tables = append(tables, object{"table": name, "bytes": size, "rows": count, "approximate": err != nil})
	}
	dirs, err := os.ReadDir(r.dir)
	if err != nil {
		return nil, err
	}
	files := []object{}
	var disk int64
	for _, entry := range dirs {
		if !entry.IsDir() && !entry.Type().IsRegular() {
			continue
		}
		size := Bytes(filepath.Join(r.dir, entry.Name()))
		files = append(files, object{"name": entry.Name(), "bytes": size})
		disk += size
	}
	items := []object{}
	stats := object{"mode": "lite", "file_bytes": vectorBytes, "error": nil}
	stats["cache"] = cache
	chunks, paths, err := r.db.VectorCounts(ctx, gen)
	if err != nil {
		return nil, err
	}
	for i, count := range []int64{chunks, paths} {
		items = append(items, object{"name": []string{"oce_chunks", "oce_paths"}[i], "rows": count, "est_bytes": count * int64(dim) * 4})
	}
	stats["collections"] = items
	return object{"dialect": "sqlite", "tables": tables, "total_table_bytes": total, "data_dir": r.dir, "data_files": files, "data_dir_total_bytes": disk, "vector": stats}, nil
}
