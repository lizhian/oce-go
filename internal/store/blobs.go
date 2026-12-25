package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/lizhian/oce-go/internal/chunking"
)

type Upload struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}
type Blob struct {
	ID                                 int64
	Name, Path, Language, Kind, Status string
	Retries                            int
	PathPending                        bool
}

func Hash(text string) string { sum := sha256.Sum256([]byte(text)); return hex.EncodeToString(sum[:]) }
func jsonArray[T any](items []T) string {
	if len(items) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(items)
	return string(b)
}

var ErrDeleting = errors.New("file is being removed, retry upload")

// Ingest commits the durable pending state before the caller notifies the queue.
// Existing ready/pending records are only touched, not overwritten.
func (d *DB) Ingest(ctx context.Context, items []Upload) (names []string, pending []int64, err error) {
	names = make([]string, len(items))
	type source struct {
		kind, hash string
		compressed []byte
	}
	sources := make([]source, len(items))
	for n, item := range items {
		names[n] = Hash(item.Path + item.Content)
		kind := chunking.Kind(item.Path, item.Content)
		sources[n].kind = kind
		if kind != "text" {
			continue
		}
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		if _, err = w.Write([]byte(item.Content)); err != nil {
			return nil, nil, err
		}
		if err = w.Close(); err != nil {
			return nil, nil, err
		}
		sources[n] = source{kind, Hash(item.Content), buf.Bytes()}
	}
	now := time.Now().UnixMilli()
	err = d.Tx(ctx, func(tx *sql.Tx) error {
		for n, item := range items {
			src := sources[n]
			status := "ready"
			if src.kind == "text" {
				status = "pending"
				if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO sources VALUES(?,?,?)", src.hash, len(item.Content), src.compressed); err != nil {
					return err
				}
			}
			var id int64
			err := tx.QueryRowContext(ctx, `INSERT INTO blobs(name,path,source,size,kind,language,last_seen,status,updated)
 VALUES(?,?,nullif(?,''),?,?,?,?,?,?)
 ON CONFLICT(name) DO UPDATE SET last_seen=excluded.last_seen,
 path_retries=0,
 retries=CASE WHEN status='error' THEN 0 ELSE retries END,
 error=CASE WHEN status='error' THEN '' ELSE error END,
 updated=CASE WHEN status='error' THEN excluded.updated ELSE updated END,
 status=CASE WHEN status='error' THEN excluded.status ELSE status END
 RETURNING id,status`, names[n], item.Path, src.hash, len(item.Content), src.kind, chunking.Language(item.Path), now, status, now).Scan(&id, &status)
			if err != nil {
				return err
			}
			if status == "deleting" {
				return ErrDeleting
			}
			if status == "pending" {
				pending = append(pending, id)
			}
		}
		return nil
	})
	return
}

func (d *DB) Blob(ctx context.Context, id int64) (Blob, error) {
	var b Blob
	err := d.Read.QueryRowContext(ctx, `SELECT id,name,path,language,kind,status,retries,path_pending FROM blobs WHERE id=?`, id).Scan(&b.ID, &b.Name, &b.Path, &b.Language, &b.Kind, &b.Status, &b.Retries, &b.PathPending)
	return b, err
}
func (d *DB) Source(ctx context.Context, id int64) (string, error) {
	var data []byte
	var size int64
	var hash, name, path string
	err := d.Read.QueryRowContext(ctx, "SELECT s.hash,s.size,s.body,b.name,b.path FROM sources s JOIN blobs b ON b.source=s.hash WHERE b.id=?", id).
		Scan(&hash, &size, &data, &name, &path)
	if err != nil {
		return "", err
	}
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, size+1))
	if err != nil {
		return "", err
	}
	text := string(raw)
	if int64(len(raw)) != size || Hash(text) != hash || Hash(path+text) != name {
		return "", fmt.Errorf("source integrity check failed for file %d", id)
	}
	return text, nil
}

func (d *DB) Missing(ctx context.Context, names []string) (unknown, nonindexed []string, err error) {
	unknown = []string{}
	nonindexed = []string{}
	rows, err := d.Read.QueryContext(ctx, `SELECT f.value,coalesce(b.status,'') FROM json_each(?) f
 LEFT JOIN blobs b ON b.name=f.value ORDER BY f.key`, jsonArray(names))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name, status string
		if err = rows.Scan(&name, &status); err != nil {
			return nil, nil, err
		}
		switch status {
		case "", "deleting":
			unknown = append(unknown, name)
		case "ready":
		default:
			nonindexed = append(nonindexed, name)
		}
	}
	return unknown, nonindexed, rows.Err()
}

func (d *DB) IDs(ctx context.Context, query string, args ...any) ([]int64, error) {
	rows, err := d.Read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
func (d *DB) Pending(ctx context.Context) ([]int64, error) {
	return d.IDs(ctx, "SELECT id FROM blobs WHERE status='pending' ORDER BY updated,id")
}
