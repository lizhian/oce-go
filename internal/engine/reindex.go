package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/lizhian/oce-go/internal/chunking"
	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/models"
	"github.com/lizhian/oce-go/internal/native"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/vector"
)

// Reindex builds into a fresh generation while the process owns the data
// lock. A failed build cannot change the active pointer or checkpoint chains.
func Reindex(ctx context.Context, c config.Config, db *store.DB, lib *native.Libraries) error {
	if !c.Embed.Enabled {
		return errDisabled
	}
	rows, err := db.Credentials(ctx)
	if err != nil {
		return err
	}
	m, err := models.New(c, rows, nil)
	if err != nil {
		return err
	}
	if err = m.Ready(); err != nil {
		return err
	}
	ids, err := db.IDs(ctx, "SELECT id FROM blobs WHERE kind='text' AND status!='deleting' ORDER BY id")
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return errors.New("no stored text files to reindex")
	}
	slog.Info("reindexing retained sources; embedding provider charges may apply", "files", len(ids))
	for _, id := range ids {
		if _, err = db.Source(ctx, id); err != nil {
			return err
		}
	}
	p := fingerprint(m.Cfg)
	g, err := db.BeginGeneration(ctx, store.Manifest(p))
	if err != nil {
		return err
	}
	dir := filepath.Join(c.Dir, "vectors")
	pair, err := vector.Open(dir, g.ID, p.vectorConfig(), true)
	if err != nil {
		return err
	}
	e := Engine{DB: db, Index: pair, gen: g, chunker: chunking.Chunker{Settings: c.Chunk, Languages: lib.Languages}, pathsBuilt: p.Paths}
	for i, id := range ids {
		if err = e.index(ctx, m, id, true); err != nil {
			return errors.Join(fmt.Errorf("file %d: %w", id, err), pair.Close())
		}
		if (i+1)%100 == 0 {
			slog.Info("reindex progress", "indexed", i+1, "files", len(ids))
		}
	}
	if err = pair.Close(); err != nil {
		return err
	}
	check, err := vector.Open(dir, g.ID, p.vectorConfig(), false)
	if err != nil {
		return err
	}
	var count int
	err = db.Read.QueryRowContext(ctx, "SELECT count(*) FROM blob_chunks WHERE gen=?", g.ID).Scan(&count)
	chunks, ce := check.Chunks.Count()
	paths, pe := check.Paths.Count()
	if err = errors.Join(err, ce, pe, check.Close()); err != nil {
		return err
	}
	if int(chunks) != count || p.Paths && int(paths) != len(ids) {
		return fmt.Errorf("reindex inventory mismatch: %d/%d chunks, %d paths", chunks, count, paths)
	}
	if err = db.Activate(ctx, g, true); err != nil {
		return err
	}
	slog.Info("index activated", "generation", g.ID, "chunks", count, "files", len(ids))
	return nil
}
