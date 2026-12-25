package engine

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/lizhian/oce-go/internal/chunking"
	"github.com/lizhian/oce-go/internal/models"
	"github.com/lizhian/oce-go/internal/queue"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/vector"
)

func (e *Engine) index(ctx context.Context, m *models.Client, id int64, rebuild bool) error {
	b, err := e.DB.Blob(ctx, id)
	if !rebuild && errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if b.Kind != "text" || b.Status == "deleting" || (!rebuild && b.Status != "pending") {
		return nil
	}
	src, err := e.DB.Source(ctx, id)
	if err != nil {
		return err
	}
	hits := store.Locate(b, e.chunker.Split(b.Path, src))
	if !m.Cfg.Embed.Enabled && len(hits) > 0 {
		return errDisabled
	}
	for batch := range slices.Chunk(hits, 64) {
		texts := make([]string, len(batch))
		for j, h := range batch {
			texts[j] = "File: " + h.Path + "\n\n" + h.Content
		}
		embeddings, err := m.Embed(ctx, texts)
		if err != nil {
			return err
		}
		entries := make([]vector.Entry, len(batch))
		for j, h := range batch {
			entries[j] = vector.Entry{ID: h.ID, File: id, Vector: embeddings[j]}
		}
		if err = e.Index.Chunks.Upsert(entries); err != nil {
			return err
		}
	}
	pending := e.pathsBuilt
	if pending && m.Cfg.Embed.Enabled {
		if err = e.indexPath(ctx, m, b); err != nil {
			if rebuild {
				return err
			}
			slog.Warn("path indexing deferred", "file_id", id, "err", err)
		} else {
			pending = false
		}
	}
	return e.DB.CommitChunks(ctx, e.gen.ID, b, hits, rebuild, pending)
}

var errDisabled = errors.New("embedding disabled")

func (e *Engine) indexPath(ctx context.Context, m *models.Client, b store.Blob) error {
	vec, err := m.Embed(ctx, []string{chunking.PathDocument(b.Path)})
	if err != nil {
		return err
	}
	return e.Index.Paths.Upsert([]vector.Entry{{ID: "path_" + b.Name, File: b.ID, Vector: vec[0]}})
}

func wait(ctx context.Context, t time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(t):
	}
}

func (e *Engine) work(ctx context.Context) {
	for ctx.Err() == nil {
		if e.State().Blocked != nil {
			wait(ctx, time.Second)
			continue
		}
		id, err := e.Queue.Take(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("queue read failed", "err", err)
			wait(ctx, time.Second)
			continue
		}
		state := e.State()
		err = e.index(ctx, state.Models, id, false)
		if ctx.Err() != nil {
			return
		}
		retry := false
		if err != nil && !errors.Is(err, errDisabled) {
			slog.Warn("index attempt failed", "id", id, "err", err)
			retry, err = e.DB.Failed(ctx, id, state.Settings.Worker.MaxRetries, err)
			if err != nil {
				slog.Warn("could not persist retry", "err", err)
			}
		}
		for ctx.Err() == nil {
			if err = e.Queue.Done(ctx, id); err == nil {
				break
			}
			slog.Warn("retrying queue acknowledgement", "err", err)
			wait(ctx, time.Second)
		}
		if retry {
			wait(ctx, time.Second)
			if _, err = e.Queue.Add(ctx, []int64{id}); err != nil {
				slog.Warn("deferred retry", "err", err)
			}
		}
	}
}

func (e *Engine) recover(ctx context.Context) {
	timer := time.NewTicker(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		state := e.State()
		if state.Blocked != nil || !state.Settings.Embed.Enabled {
			continue
		}
		ids, err := e.DB.Pending(ctx)
		if err == nil {
			_, err = e.Queue.Add(ctx, ids)
		}
		if err != nil && !errors.Is(err, queue.ErrFull) {
			slog.Warn("queue recovery failed", "err", err)
		}
		paths, err := e.DB.IDs(ctx, `SELECT id FROM blobs WHERE path_pending=1 AND status='ready'
			AND path_retries<? ORDER BY path_retries,updated,id LIMIT 20`, state.Settings.Worker.MaxRetries)
		if err != nil {
			continue
		}
		for _, id := range paths {
			if ctx.Err() != nil {
				return
			}
			b, err := e.DB.Blob(ctx, id)
			if err != nil || b.Status != "ready" {
				continue
			}
			vec, err := state.Models.Embed(ctx, []string{chunking.PathDocument(b.Path)})
			if err == nil {
				err = e.repairPath(ctx, id, vec[0])
			}
			if err != nil && ctx.Err() == nil {
				_, saveErr := e.DB.Write.ExecContext(ctx, `UPDATE blobs SET path_retries=path_retries+1
					WHERE id=? AND status='ready' AND path_pending=1`, id)
				slog.Warn("repair path index", "file_id", id, "err", errors.Join(err, saveErr))
			}
		}
	}
}

// GC may have removed this file while the model was running.
func (e *Engine) repairPath(ctx context.Context, id int64, v []float32) error {
	e.maintenance.Lock()
	defer e.maintenance.Unlock()
	b, err := e.DB.Blob(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || b.Status != "ready" || !b.PathPending {
		return err
	}
	if err = e.Index.Paths.Upsert([]vector.Entry{{ID: "path_" + b.Name, File: id, Vector: v}}); err != nil {
		return err
	}
	_, err = e.DB.Write.ExecContext(ctx, "UPDATE blobs SET path_pending=0,path_retries=0 WHERE id=?", id)
	return err
}
