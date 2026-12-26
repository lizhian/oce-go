// Command vectorbench measures the real embedded index against an independent
// exhaustive cosine ranking. All inputs are deterministic, synthetic and local.
package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/vector"
	"github.com/shirou/gopsutil/v4/process"
)

const dims = 1024
const top = 30

type record map[string]any

func write(v record) {
	if err := json.NewEncoder(os.Stdout).Encode(v); err != nil {
		log.Fatal(err)
	}
}
func sample(id int) []float32 {
	// Mix a shared topic vector with independent per-occurrence noise.
	center := rand.New(rand.NewPCG(13, uint64(id%512)))
	noise := rand.New(rand.NewPCG(91, uint64(id)))
	v := make([]float32, dims)
	norm := 0.0
	for j := range v {
		x := center.Float64() - .5 + .55*(noise.Float64()-.5)
		v[j] = float32(x)
		norm += x * x
	}
	for j := range v {
		v[j] /= float32(math.Sqrt(norm))
	}
	return v
}
func file(id int) int64 { return int64(id/10 + 1) }
func key(id int) string { return fmt.Sprintf("%064x", id) }
func exact(best []vector.Hit, id int, q, v []float32) []vector.Hit {
	var dot float64
	for j, x := range v {
		dot += float64(x) * float64(q[j])
	}
	if len(best) == top && dot <= best[top-1].Score {
		return best
	}
	n, _ := slices.BinarySearchFunc(best, dot, func(a vector.Hit, b float64) int { return cmp.Compare(b, a.Score) })
	best = slices.Insert(best, n, vector.Hit{ID: key(id), Score: dot})
	return best[:min(top, len(best))]
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	sizes := flag.String("sizes", "10000,50000,100000", "ascending multiples of 10")
	queries := flag.Int("queries", 12, "independent query vectors")
	iterations := flag.Int("n", 32, "timed queries per concurrency level")
	cache := flag.Int("cache", 256, "shared cache capacity in MiB")
	mixed := flag.Bool("mixed", false, "include exact checks and concurrent writes, deletions and reads")
	flag.Parse()
	if *cache < 0 || *queries < 1 || *iterations < 1 {
		return fmt.Errorf("positive queries and n required")
	}
	root, err := os.MkdirTemp("", "oce-go-bench-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	dir := filepath.Join(root, "pb_data")
	db, err := store.Open(dir)
	if err != nil {
		return err
	}
	defer func() {
		if db != nil {
			db.Close()
		}
	}()
	if _, err = db.Write.Exec("INSERT INTO generations VALUES('bench','{}',0,'current',1)"); err != nil {
		return err
	}
	proc, err := process.NewProcess(int32(os.Getpid()))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var peak atomic.Uint64
	go func() {
		for ctx.Err() == nil {
			if mem, err := proc.MemoryInfo(); err == nil {
				peak.Store(max(peak.Load(), mem.RSS))
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	}()
	vectors := make([][]float32, *queries)
	truth := make([][]vector.Hit, len(vectors))
	for i := range vectors {
		vectors[i] = sample(20_000_000 + i*71)
	}
	write(record{"system": runtime.GOOS + "/" + runtime.GOARCH, "go": runtime.Version(), "dim": dims, "queries": len(vectors), "cache_mb": *cache})
	count := 0
	truthByScope := map[int][][]vector.Hit{}
	for _, size := range strings.Split(*sizes, ",") {
		target, err := strconv.Atoi(size)
		if err != nil || target < top || target <= count || target%10 != 0 {
			return fmt.Errorf("invalid size: %s", size)
		}
		start := time.Now()
		var writes time.Duration
		for count < target {
			var batch [][]float32
			for len(batch) < 500 && count < target {
				v := sample(count)
				batch = append(batch, v)
				for j, q := range vectors {
					truth[j] = exact(truth[j], count, q, v)
				}
				count++
				if count == 10000 || count == 100000 || count == 500000 || count == target {
					copyTruth := make([][]vector.Hit, len(truth))
					for k, v := range truth {
						copyTruth[k] = slices.Clone(v)
					}
					truthByScope[count/10] = copyTruth
				}
			}
			before := time.Now()
			err = db.Tx(ctx, func(tx *sql.Tx) error {
				for offset := 0; offset < len(batch); offset += 10 {
					id := count - len(batch) + offset
					if err := insert(ctx, tx, file(id), id, batch[offset:offset+10]); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
			writes += time.Since(before)
			if count%10000 == 0 {
				log.Printf("stored %d chunks, sampled peak RSS %d MiB", count, peak.Load()>>20)
			}
		}
		if err = db.Close(); err != nil {
			return err
		}
		before := time.Now()
		db, err = store.Open(dir)
		if err != nil {
			return err
		}
		pair := vector.New(db, "bench", dims, config.Vector{CacheMB: *cache, CacheTTLMinutes: 30})
		reopen := time.Since(before)
		var disk int64
		filepath.Walk(dir, func(_ string, info os.FileInfo, e error) error {
			if e == nil && !info.IsDir() {
				disk += info.Size()
			}
			return e
		})
		files := make([]int64, target/10)
		for j := range files {
			files[j] = int64(j + 1)
		}
		before = time.Now()
		if _, err = pair.Chunks.Search(ctx, vectors[0], files, top); err != nil {
			return err
		}
		write(record{"rows": count, "path_rows": count / 10, "wall_s": time.Since(start).Seconds(), "upsert_s": writes.Seconds(), "reopen_ms": reopen.Milliseconds(), "first_query_ms": time.Since(before).Milliseconds(), "disk_bytes": disk, "peak_rss": peak.Load()})
		for _, size := range slices.Sorted(maps.Keys(truthByScope)) {
			answers := truthByScope[size]
			if answers == nil {
				continue
			}
			recall10, recall30 := 0, 0
			for j, q := range vectors {
				got, err := pair.Chunks.Search(ctx, q, files[:size], top)
				if err != nil {
					return err
				}
				for pos, h := range got {
					id, err := strconv.ParseInt(h.ID, 16, 64)
					if err != nil || file(int(id)) > int64(size) {
						return fmt.Errorf("scope violation: %s", h.ID)
					}
					for rank, a := range answers[j] {
						if h.ID == a.ID {
							recall30++
							if rank < 10 && pos < 10 {
								recall10++
							}
						}
					}
				}
			}
			write(record{"rows": count, "files": size, "recall10": float64(recall10) / float64(*queries*10), "recall30": float64(recall30) / float64(*queries*30)})
		}
		for _, n := range []int{1, 3} {
			samples := make([]float64, *iterations)
			var g sync.WaitGroup
			var failures atomic.Int32
			start := time.Now()
			for worker := range n {
				g.Go(func() {
					for j := worker; j < *iterations; j += n {
						begin := time.Now()
						hits, e := pair.Chunks.Search(ctx, vectors[j%len(vectors)], files, top)
						if e != nil || len(hits) != top {
							failures.Add(1)
						}
						samples[j] = float64(time.Since(begin)) / 1e6
					}
				})
			}
			g.Wait()
			slices.Sort(samples)
			at := func(p float64) float64 { return samples[int(math.Round(p*float64(len(samples)-1)))] }
			write(record{"rows": count, "cache": pair.Stats(), "parallel": n, "n": *iterations, "failures": failures.Load(), "p50_ms": at(.5), "p95_ms": at(.95), "p99_ms": at(.99), "qps": float64(*iterations) / time.Since(start).Seconds(), "peak_rss": peak.Load()})
			if failures.Load() > 0 {
				return fmt.Errorf("query failures")
			}
		}
		if *mixed {
			if err := exercise(ctx, db, pair, files, vectors, truthByScope); err != nil {
				return err
			}
		}
	}
	return nil
}

// Populate only the tables accessed by vector search, outside the timed reads.
func insert(ctx context.Context, tx *sql.Tx, fileID int64, first int, vs [][]float32) error {
	name := key(first)
	if _, err := tx.ExecContext(ctx, `INSERT INTO blobs(id,name,path,size,kind,language,status,last_seen,updated)
 VALUES(?,?,'bench',0,'text','go','ready',0,0)`, fileID, name); err != nil {
		return err
	}
	ids := make([]string, len(vs))
	for j := range ids {
		ids[j] = key(first + j)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO chunk_vectors VALUES('bench',?,0,?,?)", fileID, len(vs), vector.Pack(ids, vs)); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO path_vectors VALUES('bench',?,?)", fileID, vector.Pack([]string{name}, [][]float32{sample(40_000_000 + first)}))
	return err
}
