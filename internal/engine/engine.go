// Package engine coordinates a single logical workspace service. The live
// configuration and model transports change together, never field by field.
package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lizhian/oce-go/internal/chunking"
	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/models"
	"github.com/lizhian/oce-go/internal/monitoring"
	"github.com/lizhian/oce-go/internal/native"
	"github.com/lizhian/oce-go/internal/queue"
	"github.com/lizhian/oce-go/internal/retrieval"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/vector"
)

var ErrReindex = errors.New("embedding space or chunk settings changed; stop the service and run oce-go reindex")
var ErrCredential = errors.New("invalid saved model configuration; correct it in admin and reload")

type State struct {
	Settings   config.Config
	saved      config.Overrides
	Models     *models.Client
	Generation int
	Blocked    error
}
type Engine struct {
	DB          *store.DB
	Queue       queue.Queue
	Metrics     *monitoring.Recorder
	Index       *vector.Pair
	gen         store.Generation
	chunker     chunking.Chunker
	live        atomic.Pointer[State]
	configure   sync.RWMutex
	maintenance sync.Mutex
	worker      sync.WaitGroup
	cancel      context.CancelFunc
	pathsBuilt  bool
	base        config.Config
}

type profile struct {
	Model, EndpointHash, Instruction string
	Dimensions                       int
	MaxInputChars, InputOverlapChars int
	Chunk                            config.Chunking
	Paths                            bool
	Format                           string
}

func fingerprint(c config.Config) profile {
	return profile{
		Model: c.Embed.Model, EndpointHash: store.Hash(c.Embed.Endpoint), Instruction: c.Embed.QueryInstruction,
		Dimensions:    c.Embed.Dimensions,
		MaxInputChars: c.Embed.MaxInputChars, InputOverlapChars: c.Embed.InputOverlapChars,
		Chunk: c.Chunk, Paths: c.Search.PathIndexEnabled, Format: vectorFormat,
	}
}

const vectorFormat = "cast-1.14.3-sqlite-fp32-v1"

// Open expects the caller to hold the exclusive data directory lock.
func Open(ctx context.Context, base config.Config, db *store.DB, libs *native.Libraries) (*Engine, error) {
	c, saved, err := db.LoadSettings(ctx, base)
	if err != nil {
		return nil, err
	}
	e := &Engine{base: base, DB: db, chunker: chunking.Chunker{Settings: c.Chunk, Languages: libs.Languages}, pathsBuilt: c.Search.PathIndexEnabled}
	e.Metrics = monitoring.Start(db, c)
	ok := false
	defer func() {
		if !ok {
			e.Close()
		}
	}()
	rows, err := db.Credentials(ctx)
	if err != nil {
		return nil, err
	}
	m, err := models.New(c, rows, e.Metrics.Token)
	state := &State{Settings: c, saved: saved}
	if err != nil {
		// A stale saved credential should never force a manual database edit.
		// Keep administration available but don't issue any model calls.
		state.Blocked = fmt.Errorf("%w: %v", ErrCredential, err)
		m, err = models.New(c, nil, e.Metrics.Token)
		if err != nil {
			return nil, err
		}
	}
	state.Models = m
	var stored profile
	e.gen, err = db.Active(ctx)
	create := errors.Is(err, sql.ErrNoRows)
	if create {
		stored = fingerprint(m.Cfg)
		e.gen, err = db.BeginGeneration(ctx, store.Manifest(stored))
	} else if err == nil {
		if err = json.Unmarshal([]byte(e.gen.Config), &stored); err != nil {
			return nil, err
		}
	}
	if err != nil {
		return nil, err
	}
	if !create && stored.Format != vectorFormat {
		var populated bool
		if err = db.Read.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM blobs WHERE kind='text')").Scan(&populated); err != nil {
			return nil, err
		}
		if populated {
			return nil, fmt.Errorf("legacy vector storage detected; back up your data before rebuilding (embedding charges may apply): %w", ErrReindex)
		}
		stored = fingerprint(m.Cfg)
		e.gen.Config = store.Manifest(stored)
		if _, err = db.Write.ExecContext(ctx, "UPDATE generations SET config=? WHERE id=?", e.gen.Config, e.gen.ID); err != nil {
			return nil, err
		}
	}
	e.Index = vector.New(db, e.gen.ID, stored.Dimensions, c.Vector)
	if create {
		if err = db.Activate(ctx, e.gen, false); err != nil {
			return nil, err
		}
	}
	if state.Blocked == nil {
		state.Blocked = e.compatible(ctx, m.Cfg)
		if state.Blocked != nil && !errors.Is(state.Blocked, ErrReindex) {
			return nil, state.Blocked
		}
	}
	if state.Blocked != nil {
		slog.Warn(state.Blocked.Error())
	}
	e.live.Store(state)
	var instance string
	if err = db.Read.QueryRowContext(ctx, "SELECT queue_id FROM instance").Scan(&instance); err != nil {
		return nil, err
	}
	e.Queue, err = queue.Open(ctx, c.RedisURL, c.QueueName+":"+instance)
	if err != nil {
		return nil, fmt.Errorf("open queue: %w", err)
	}
	if err = e.resumeDeletes(ctx); err != nil {
		return nil, err
	}
	if err = inventory(ctx, db, e.gen.ID, stored, onStartup); err != nil {
		return nil, err
	}
	pending, err := db.Pending(ctx)
	if err != nil {
		return nil, err
	}
	if _, _, err = e.Queue.Reset(ctx, pending, false, c.Worker.Enabled); err != nil && !errors.Is(err, queue.ErrFull) {
		return nil, err
	}
	workers, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	e.worker.Go(func() { e.Index.RunExpiry(workers) })
	if c.Worker.Enabled {
		for range min(c.Worker.Concurrency, c.Embed.MaxConcurrency) {
			e.worker.Go(func() { e.work(workers) })
		}
		e.worker.Go(func() { e.recover(workers) })
	}
	ok = true
	return e, nil
}

func (e *Engine) Close() error {
	if e.cancel != nil {
		e.cancel()
		e.worker.Wait()
	}
	var err error
	if e.Queue != nil {
		err = e.Queue.Close()
	}
	if e.Metrics != nil {
		e.Metrics.Close()
	}
	return err
}
func (e *Engine) State() *State    { return e.live.Load() }
func (e *Engine) ActiveID() string { return e.gen.ID }
func (e *Engine) compatible(ctx context.Context, c config.Config) error {
	fp := fingerprint(c)
	if store.Manifest(fp) == e.gen.Config {
		return nil
	}
	// A new service can be configured from the admin panel before its first
	// upload. No embeddings exist to invalidate, but dimensions must still match.
	var prev profile
	if err := json.Unmarshal([]byte(e.gen.Config), &prev); err != nil {
		return err
	}
	if prev.Dimensions == fp.Dimensions {
		res, err := e.DB.Write.ExecContext(ctx, `UPDATE generations SET config=? WHERE id=? AND NOT EXISTS (SELECT 1 FROM blobs WHERE kind='text')`, store.Manifest(fp), e.gen.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			e.gen.Config = store.Manifest(fp)
			return nil
		}
	}
	return ErrReindex
}
func (e *Engine) Reload(ctx context.Context) error {
	e.configure.Lock()
	defer e.configure.Unlock()
	next := *e.State()
	rows, err := e.DB.Credentials(ctx)
	if err != nil {
		return err
	}
	next.Models, err = models.New(next.Settings, rows, e.Metrics.Token)
	if err != nil {
		return err
	}
	if err = next.Models.Ready(); err != nil {
		return err
	}
	cfg := next.Models.Cfg
	cfg.Search.PathIndexEnabled = e.pathsBuilt
	if err = e.compatible(ctx, cfg); err != nil {
		return err
	}
	next.Blocked = nil
	e.live.Store(&next)
	return nil
}
func (e *Engine) Patch(ctx context.Context, patch config.Hot) (*State, error) {
	e.configure.Lock()
	defer e.configure.Unlock()
	next := *e.State()
	c, err := next.Settings.Patched(patch, e.pathsBuilt)
	if err != nil {
		return nil, err
	}
	rows, err := e.DB.Credentials(ctx)
	if err != nil {
		return nil, err
	}
	m, err := models.New(c, rows, e.Metrics.Token)
	if err != nil {
		return nil, err
	}
	check := m.Cfg
	check.Search.PathIndexEnabled = e.pathsBuilt
	if err = e.compatible(ctx, check); err != nil {
		return nil, err
	}
	next.Models = m
	next.Generation++
	next.Settings = c
	e.live.Store(&next)
	return &next, nil
}

func (e *Engine) Upload(ctx context.Context, items []store.Upload, checkpoint string) ([]string, error) {
	// Serialize first ingestion against a model change on an empty database.
	e.configure.RLock()
	state := e.State()
	if state.Blocked != nil {
		e.configure.RUnlock()
		return nil, state.Blocked
	}
	names, ids, err := e.DB.Ingest(ctx, items)
	e.configure.RUnlock()
	if err != nil {
		return nil, err
	}
	if state.Settings.Worker.Enabled {
		if _, err := e.Queue.Add(ctx, ids); err != nil {
			slog.Warn("committed uploads will be rescheduled from SQLite", "err", err)
		}
	} else {
		for _, id := range ids {
			if err := e.index(ctx, state.Models, id, false); err != nil && !errors.Is(err, errDisabled) {
				return nil, err
			}
		}
	}
	if checkpoint != "" {
		_, err = e.DB.Checkpoint(ctx, store.Scope{Checkpoint: checkpoint, Added: names})
	}
	return names, err
}

type Result struct {
	Text   string `json:"formatted_retrieval"`
	Millis int64  `json:"codebase_retrieval_elapsed_ms"`
	Tokens int64  `json:"codebase_retrieval_total_tokens"`
}

func (e *Engine) Retrieve(ctx context.Context, query string, scope store.Scope) (Result, error) {
	start := time.Now()
	ctx, counter := models.Meter(ctx)
	files, err := e.DB.Resolve(ctx, scope)
	if err != nil {
		return Result{}, err
	}
	state := e.State()
	if state.Blocked != nil {
		return Result{}, state.Blocked
	}
	s := retrieval.Searcher{DB: e.DB, Index: e.Index, Gen: e.gen.ID, Models: state.Models}
	hits, a, err := s.Search(ctx, query, files)
	if err != nil {
		return Result{}, err
	}
	e.Metrics.Search(a)
	return Result{retrieval.Format(hits), time.Since(start).Milliseconds(), counter.Load()}, nil
}

type DebugHit struct {
	Rank    int     `json:"rank"`
	ID      string  `json:"id"`
	Name    string  `json:"blob_name"`
	Path    string  `json:"path"`
	Start   int     `json:"start"`
	End     int     `json:"end"`
	Score   float64 `json:"score"`
	Content string  `json:"content"`
}

type DebugResult struct {
	Query  string               `json:"query"`
	Scope  int                  `json:"scope_size"`
	Millis int64                `json:"elapsed_ms"`
	Tokens int64                `json:"total_tokens"`
	Intent string               `json:"intent"`
	Source string               `json:"intent_source"`
	Reason string               `json:"intent_decision_reason"`
	Boost  bool                 `json:"path_boosted"`
	Stages map[string]float64   `json:"stages"`
	Trace  retrieval.DebugTrace `json:"trace"`
	Hits   []DebugHit           `json:"hits"`
	Text   string               `json:"formatted_retrieval"`
}

// DebugRetrieve executes a diagnostic retrieval without recording search metrics.
func (e *Engine) DebugRetrieve(ctx context.Context, query, chain string, opts retrieval.DebugOptions) (DebugResult, error) {
	start := time.Now()
	state := e.State()
	if state.Blocked != nil {
		return DebugResult{}, state.Blocked
	}
	files, err := e.DB.ReadyFiles(ctx, chain)
	if err != nil {
		return DebugResult{}, err
	}
	ctx, counter := models.Meter(ctx)
	s := retrieval.Searcher{DB: e.DB, Index: e.Index, Gen: e.gen.ID, Models: state.Models}
	hits, a, trace, err := s.SearchDebug(ctx, query, files, opts)
	if err != nil {
		return DebugResult{}, err
	}
	items := make([]DebugHit, len(hits))
	for i, h := range hits {
		items[i] = DebugHit{
			Rank:    i + 1,
			ID:      h.ID,
			Name:    h.Name,
			Path:    h.Path,
			Start:   h.Start,
			End:     h.End,
			Score:   h.Score,
			Content: h.Content,
		}
	}
	return DebugResult{
		Query:  query,
		Scope:  a.Scope,
		Millis: time.Since(start).Milliseconds(),
		Tokens: counter.Load(),
		Intent: a.Intent,
		Source: a.Source,
		Reason: a.Reason,
		Boost:  a.PathBoosted,
		Stages: a.Stages,
		Trace:  trace,
		Hits:   items,
		Text:   retrieval.Format(hits),
	}, nil
}
