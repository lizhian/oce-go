// Package vector keeps the two embedded Zvec collections independent of the
// application's SQL metadata. Only numeric, database-assigned file IDs ever
// reach the filter parser.
package vector

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	z "github.com/zvec-ai/zvec-go"
)

type Config struct {
	Dimensions   int
	M            int
	Construction int
}
type Entry struct {
	ID     string
	File   int64
	Vector []float32
}
type Hit struct {
	ID    string
	Score float64
}

type Index struct {
	mu         sync.RWMutex
	collection *z.Collection
	dim        int
}

type Pair struct{ Chunks, Paths *Index }

func Init(lib string) error {
	if err := os.Setenv("ZVEC_LIBRARY_PATH", lib); err != nil {
		return err
	}
	if z.IsInitialized() {
		return nil
	}
	cfg := z.NewConfigData()
	if cfg == nil {
		return z.Initialize(nil)
	}
	defer cfg.Destroy()
	if err := cfg.SetConsoleLog(z.LogLevelError); err != nil {
		return err
	}
	if err := cfg.SetQueryThreadCount(4); err != nil {
		return err
	}
	if err := cfg.SetOptimizeThreadCount(2); err != nil {
		return err
	}
	return z.Initialize(cfg)
}

func Shutdown() error { return z.Shutdown() }

func Open(dir, gen string, cfg Config, create bool) (*Pair, error) {
	chunks, err := open(dir, "chunks", gen, cfg, create)
	if err != nil {
		return nil, fmt.Errorf("chunks: %w", err)
	}
	paths, err := open(dir, "paths", gen, Config{cfg.Dimensions, 16, 256}, create)
	if err != nil {
		chunks.Close()
		return nil, fmt.Errorf("paths: %w", err)
	}
	return &Pair{chunks, paths}, nil
}
func (p *Pair) Close() error { return errors.Join(p.Chunks.Close(), p.Paths.Close()) }
func (p *Pair) Delete(file int64) error {
	return errors.Join(p.Chunks.Delete(file), p.Paths.Delete(file))
}

func open(dir, name, gen string, cfg Config, create bool) (*Index, error) {
	path := filepath.Join(dir, name, gen)
	if !create {
		c, err := z.Open(path, nil)
		if err != nil {
			return nil, err
		}
		schema, err := c.GetSchema()
		if err != nil {
			c.Close()
			return nil, err
		}
		defer schema.Destroy()
		field := schema.GetField("embedding")
		if field == nil || int(field.GetDimension()) != cfg.Dimensions {
			c.Close()
			return nil, errors.New("unexpected embedding dimension")
		}
		return &Index{collection: c, dim: cfg.Dimensions}, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	s := z.NewCollectionSchema(name)
	defer s.Destroy()
	invert, err := z.NewInvertIndexParams(true, false)
	if err != nil {
		return nil, err
	}
	defer invert.Destroy()
	file := z.NewFieldSchema("file_id", z.DataTypeInt64, false, 0)
	defer file.Destroy()
	if err = file.SetIndexParams(invert); err != nil {
		return nil, err
	}
	if err = s.AddField(file); err != nil {
		return nil, err
	}
	hnsw, err := z.NewHNSWIndexParams(z.MetricTypeCosine, cfg.M, cfg.Construction)
	if err != nil {
		return nil, err
	}
	defer hnsw.Destroy()
	field := z.NewFieldSchema("embedding", z.DataTypeVectorFP32, false, uint32(cfg.Dimensions))
	defer field.Destroy()
	if err = field.SetIndexParams(hnsw); err != nil {
		return nil, err
	}
	if err = s.AddField(field); err != nil {
		return nil, err
	}
	c, err := z.CreateAndOpen(path, s, nil)
	if err != nil {
		return nil, err
	}
	return &Index{collection: c, dim: cfg.Dimensions}, nil
}
func (i *Index) Close() error {
	i.mu.Lock()
	defer i.mu.Unlock()
	return errors.Join(i.collection.Flush(), i.collection.Close())
}
func (i *Index) Count() (uint64, error) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	s, err := i.collection.GetStats()
	if err != nil {
		return 0, err
	}
	return s.DocCount, nil
}
func (i *Index) Optimize() error { i.mu.Lock(); defer i.mu.Unlock(); return i.collection.Optimize() }

// Verify checks that each stored occurrence belongs to the expected file.
// Fetching only the scalar column keeps large offline checks bounded.
func (i *Index) Verify(ids []string, owners map[string]int64) error {
	i.mu.RLock()
	defer i.mu.RUnlock()
	docs, err := i.collection.Fetch(ids, &z.FetchOptions{OutputFields: []string{"file_id"}})
	if err != nil {
		return err
	}
	defer z.FreeDocs(docs)
	if len(docs) != len(ids) {
		return fmt.Errorf("found %d of %d expected vectors", len(docs), len(ids))
	}
	for _, doc := range docs {
		file, err := doc.GetInt64Field("file_id")
		if err != nil {
			return err
		}
		if want, ok := owners[doc.GetPK()]; !ok || file != want {
			return errors.New("vector file ownership mismatch")
		}
	}
	return nil
}

func (i *Index) Delete(file int64) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.collection.DeleteByFilter("file_id = " + strconv.FormatInt(file, 10))
}
func (i *Index) Upsert(entries []Entry) error {
	docs := make([]*z.Doc, 0, len(entries))
	defer func() {
		for _, d := range docs {
			d.Destroy()
		}
	}()
	for _, e := range entries {
		if len(e.Vector) != i.dim {
			return fmt.Errorf("vector dimension %d, want %d", len(e.Vector), i.dim)
		}
		d := z.NewDoc()
		docs = append(docs, d)
		d.SetPK(e.ID)
		if err := d.AddInt64Field("file_id", e.File); err != nil {
			return err
		}
		if err := d.AddVectorFP32Field("embedding", e.Vector); err != nil {
			return err
		}
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	result, err := i.collection.Upsert(docs)
	if err != nil {
		return err
	}
	if result.ErrorCount != 0 || int(result.SuccessCount) != len(docs) {
		return fmt.Errorf("wrote %d of %d vectors", result.SuccessCount, len(docs))
	}
	return nil
}

// Search takes a unique scope resolved from SQLite. An empty scope never
// queries Zvec, whose empty filter would mean "all documents".
func (i *Index) Search(ctx context.Context, v []float32, files []int64, k, ef int, exact bool) ([]Hit, error) {
	if len(files) == 0 || k <= 0 {
		return nil, nil
	}
	if len(v) != i.dim {
		return nil, fmt.Errorf("query dimension %d, want %d", len(v), i.dim)
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	var hits []Hit
	for part := range slices.Chunk(files, 20000) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		group, err := i.search(v, part, k, max(ef, k*2), exact)
		if err != nil {
			return nil, err
		}
		hits = append(hits, group...)
	}
	slices.SortFunc(hits, func(a, b Hit) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return hits[:min(k, len(hits))], nil
}
func (i *Index) search(v []float32, files []int64, k, ef int, exact bool) ([]Hit, error) {
	var b strings.Builder
	b.WriteString("file_id in (")
	for n, f := range files {
		if n > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatInt(f, 10))
	}
	b.WriteByte(')')
	q := z.NewSearchQuery()
	defer q.Destroy()
	p := z.NewHNSWQueryParams(ef, 0, exact, false)
	defer p.Destroy()
	if err := errors.Join(q.SetFieldName("embedding"), q.SetQueryVector(v), q.SetTopK(k), q.SetFilter(b.String()), q.SetHNSWParams(p)); err != nil {
		return nil, err
	}
	docs, err := i.collection.Query(q)
	if err != nil {
		return nil, err
	}
	hits := make([]Hit, len(docs))
	for n, d := range docs {
		hits[n] = Hit{ID: d.GetPK(), Score: 1 - float64(d.GetScore())}
		d.Destroy()
	}
	return hits, nil
}
