// Package monitoring keeps instrumentation out of the query critical path.
// A bounded buffer absorbs slow SQLite writes and drops excess telemetry.
package monitoring

import (
	"context"
	"database/sql"
	"encoding/json"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/models"
	"github.com/lizhian/oce-go/internal/retrieval"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/process"
)

type Call struct {
	Method   string
	Endpoint string
	Status   int
	Latency  float64
}
type Resource struct {
	TS            time.Time `json:"ts"`
	Memory        uint64    `json:"mem_rss_bytes"`
	MemoryPercent float32   `json:"mem_percent"`
	CPU           float64   `json:"cpu_percent"`
	DiskFree      uint64    `json:"disk_free_bytes"`
	DiskTotal     uint64    `json:"disk_total_bytes"`
	DiskData      int64     `json:"disk_data_bytes"`
}

type event struct {
	when  int64
	kind  string
	value any
}
type Recorder struct {
	db      *store.DB
	cfg     config.Monitoring
	dir     string
	ch      chan event
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	Dropped atomic.Uint64
}

func Start(db *store.DB, c config.Config) *Recorder {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Recorder{db: db, cfg: c.Monitoring, dir: c.Dir, cancel: cancel}
	if r.cfg.Enabled {
		r.ch = make(chan event, r.cfg.FlushMaxBuffer)
		r.wg.Go(func() { r.run(ctx) })
		r.wg.Go(func() { r.sample(ctx) })
	}
	return r
}
func (r *Recorder) Close() { r.cancel(); r.wg.Wait() }
func (r *Recorder) send(kind string, v any) {
	if r.ch == nil {
		return
	}
	select {
	case r.ch <- event{time.Now().UnixMilli(), kind, v}:
	default:
		r.Dropped.Add(1)
	}
}
func (r *Recorder) Token(u models.Usage) { r.send("token", u) }
func (r *Recorder) API(c Call)           { r.send("api", c) }
func (r *Recorder) Search(a retrieval.Audit) {
	if r.cfg.RetrievalAuditEnabled {
		r.send("search", a)
	}
}

func (r *Recorder) flush(batch []event) {
	if len(batch) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := r.db.Tx(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, "INSERT INTO metrics(ts,kind,data) VALUES(?,?,?)")
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, e := range batch {
			raw, err := json.Marshal(e.value)
			if err != nil {
				return err
			}
			if _, err = stmt.ExecContext(ctx, e.when, e.kind, string(raw)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		r.Dropped.Add(uint64(len(batch)))
		slog.Warn("metrics write failed", "err", err)
	}
}
func interval(seconds float64) time.Duration {
	return max(time.Millisecond, time.Duration(seconds*float64(time.Second)))
}
func (r *Recorder) run(ctx context.Context) {
	timer := time.NewTicker(interval(r.cfg.FlushIntervalSeconds))
	defer timer.Stop()
	clean := time.NewTicker(interval(r.cfg.CleanupIntervalSeconds))
	defer clean.Stop()
	var batch []event
	for {
		select {
		case e := <-r.ch:
			batch = append(batch, e)
			if len(batch) < r.cfg.FlushMaxBuffer {
				continue
			}
		case <-timer.C:
		case <-clean.C:
			_, err := r.db.Write.ExecContext(ctx, "DELETE FROM metrics WHERE ts<?", time.Now().AddDate(0, 0, -r.cfg.RetentionDays).UnixMilli())
			if err != nil && ctx.Err() == nil {
				slog.Warn("metrics retention failed", "err", err)
			}
		case <-ctx.Done():
			for len(r.ch) > 0 {
				batch = append(batch, <-r.ch)
			}
			r.flush(batch)
			return
		}
		r.flush(batch)
		batch = nil
	}
}

func Bytes(path string) int64 {
	var size int64
	filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, e := entry.Info(); e == nil {
				size += info.Size()
			}
		}
		return nil
	})
	return size
}
func (r *Recorder) sample(ctx context.Context) {
	p, err := process.NewProcess(int32(os.Getpid()))
	if err != nil {
		return
	}
	timer := time.NewTicker(interval(r.cfg.ResourceSampleIntervalSeconds))
	defer timer.Stop()
	for {
		usage, de := disk.UsageWithContext(ctx, r.dir)
		mem, me := p.MemoryInfoWithContext(ctx)
		if de == nil && me == nil && usage != nil && mem != nil {
			cpu, _ := p.PercentWithContext(ctx, 0)
			pct, _ := p.MemoryPercentWithContext(ctx)
			r.send("resource", Resource{time.Now().UTC(), mem.RSS, pct, cpu, usage.Free, usage.Total, Bytes(r.dir)})
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}
