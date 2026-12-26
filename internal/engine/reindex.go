package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/lizhian/oce-go/internal/chunking"
	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/models"
	"github.com/lizhian/oce-go/internal/native"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/vector"
	"github.com/shirou/gopsutil/v4/disk"
)

// Reindex builds into a fresh generation while the process owns the data
// lock. A failed build cannot change the active pointer or checkpoint chains.
func Reindex(ctx context.Context, c config.Config, db *store.DB, lib *native.Libraries) (err error) {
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
	p := fingerprint(m.Cfg)
	if err = preflight(ctx, db, c.Dir, p, ids); err != nil {
		return err
	}
	probe, err := m.Query(ctx, "oce-go index verification")
	if err != nil {
		return err
	}
	g, err := db.BeginGeneration(ctx, store.Manifest(p))
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, db.InterruptBuilds(context.WithoutCancel(ctx)))
		}
	}()
	e := Engine{DB: db, gen: g, chunker: chunking.Chunker{Settings: c.Chunk, Languages: lib.Languages}, pathsBuilt: p.Paths}
	for i, id := range ids {
		if err = e.index(ctx, m, id, true); err != nil {
			return fmt.Errorf("file %d: %w", id, err)
		}
		if (i+1)%100 == 0 {
			slog.Info("reindex progress", "indexed", i+1, "files", len(ids))
		}
	}
	if err = inventory(ctx, db, g.ID, p, beforeActivation); err != nil {
		return err
	}
	if err = probeIndex(ctx, db, g.ID, vector.New(db, g.ID, p.Dimensions, config.Vector{}), probe); err != nil {
		return err
	}
	if err = db.Activate(ctx, g, true); err != nil {
		return err
	}
	slog.Info("index activated", "generation", g.ID, "files", len(ids))
	return nil
}

// Estimate from the previous generation. The WAL and temporary files
// require additional space. A new chunking profile can change the row count.
func preflight(ctx context.Context, db *store.DB, dir string, p profile, ids []int64) error {
	var chunks uint64
	if err := db.Read.QueryRowContext(ctx, "SELECT count(*) FROM blob_chunks WHERE gen=(SELECT id FROM generations WHERE active=1)").Scan(&chunks); err != nil {
		return err
	}
	usage, err := disk.UsageWithContext(ctx, dir)
	if err != nil {
		return err
	}
	if p.Paths {
		chunks += uint64(len(ids))
	}
	estimate := chunks * uint64(p.Dimensions) * 4
	slog.Info("reindexing retained sources; embedding provider charges may apply",
		"files", len(ids), "estimated_fp32_bytes", estimate, "free_bytes", usage.Free)
	if usage.Free < estimate {
		return errors.New("insufficient free space for estimated FP32 vectors")
	}
	for _, id := range ids {
		if _, err := db.Source(ctx, id); err != nil {
			return fmt.Errorf("verify source %d: %w", id, err)
		}
	}
	return nil
}

func probeIndex(ctx context.Context, db *store.DB, gen string, pair *vector.Pair, probe []float32) error {
	var sample int64
	err := db.Read.QueryRowContext(ctx, "SELECT file_id FROM blob_chunks WHERE gen=? LIMIT 1", gen).Scan(&sample)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	hits, err := pair.Chunks.Search(ctx, probe, []int64{sample}, 1)
	if err != nil {
		return err
	}
	if len(hits) == 0 {
		return errors.New("reopened index did not return a match for the verification probe")
	}
	return nil
}

// Optimize runs on demand after a bulk sync without re-embedding any files.
func Optimize(ctx context.Context, db *store.DB) error {
	gen, err := db.Active(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("no active index to optimize")
	}
	if err != nil {
		return err
	}
	var p profile
	if err = json.Unmarshal([]byte(gen.Config), &p); err != nil {
		return err
	}
	if p.Format != vectorFormat {
		return ErrReindex
	}
	if _, err = db.Write.ExecContext(ctx, "PRAGMA optimize"); err != nil {
		return err
	}
	return inventory(ctx, db, gen.ID, p, offlineCheck)
}
