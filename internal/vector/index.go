// Package vector performs exact cosine search over file-scoped SQLite blocks.
package vector

import (
	"cmp"
	"container/heap"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/store"
)

const idBytes = 64

// Limit each stored block to 64 vectors and at most one MiB.
func BlockSize(dim int) int { return min(64, (1<<20)/(idBytes+4*dim)) }

// Pack writes normalized vectors with their occurrence IDs (blob names for paths).
func Pack(ids []string, vectors [][]float32) []byte {
	data := make([]byte, 0, len(ids)*(idBytes+4*len(vectors[0])))
	for j, id := range ids {
		data = append(data, id...)
		for _, x := range vectors[j] {
			data = binary.LittleEndian.AppendUint32(data, math.Float32bits(x))
		}
	}
	return data
}

type Hit struct {
	ID    string
	Score float64
}

// The worst candidate is the root. Resolve equal scores by ascending ID,
// independently of the order of cache hits and SQL rows.
type ranking []Hit

func (r ranking) Len() int           { return len(r) }
func (r ranking) Less(i, j int) bool { return compare(r[i], r[j]) > 0 }
func (r ranking) Swap(i, j int)      { r[i], r[j] = r[j], r[i] }
func (r *ranking) Push(x any)        { *r = append(*r, x.(Hit)) }
func (r *ranking) Pop() any          { a := *r; *r = a[:len(a)-1]; return a[len(a)-1] }
func compare(a, b Hit) int {
	if c := cmp.Compare(b.Score, a.Score); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}

func value(b []byte) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(b)) }
func dot(q []float32, b []byte) float64 {
	var a, c, d, e float32
	for len(q) >= 4 {
		_ = b[15]
		a += q[0] * value(b)
		c += q[1] * value(b[4:])
		d += q[2] * value(b[8:])
		e += q[3] * value(b[12:])
		b = b[16:]
		q = q[4:]
	}
	for _, x := range q {
		a += x * value(b)
		b = b[4:]
	}
	return float64(a + c + d + e)
}

func (r *ranking) scan(data []byte, q []float32, k int) error {
	stride := idBytes + 4*len(q)
	for len(data) > 0 {
		score := dot(q, data[idBytes:stride])
		if math.IsNaN(score) || math.IsInf(score, 0) {
			return errors.New("non-finite stored vector; run reindex")
		}
		score = max(-1, min(1, score))
		if len(*r) < k {
			heap.Push(r, Hit{string(data[:idBytes]), score})
		} else if score > (*r)[0].Score || score == (*r)[0].Score && string(data[:idBytes]) < (*r)[0].ID {
			(*r)[0] = Hit{string(data[:idBytes]), score}
			heap.Fix(r, 0)
		}
		data = data[stride:]
	}
	return nil
}

// Pair owns one generation. Both channels share a single byte budget and
// scan slot, bounding simultaneous database reads even with query expansion.
type Pair struct {
	Chunks, Paths *Index
	gen           string
	db            *store.DB
	dim           int
	slot          chan struct{}
	cache         cache
}
type Index struct {
	pair  *Pair
	paths bool
}

func New(db *store.DB, gen string, dim int, cfg config.Vector) *Pair {
	p := &Pair{db: db, gen: gen, dim: dim, slot: make(chan struct{}, 1)}
	p.Chunks = &Index{pair: p}
	p.Paths = &Index{pair: p, paths: true}
	p.Configure(cfg)
	return p
}

// Search accepts the unique, ready file IDs resolved for this request.
// No cache entry can enlarge the allowed scope.
func (i *Index) Search(ctx context.Context, q []float32, files []int64, k int) ([]Hit, error) {
	if len(files) == 0 || k <= 0 {
		return nil, nil
	}
	p := i.pair
	if len(q) != p.dim {
		return nil, fmt.Errorf("query dimension %d, want %d", len(q), p.dim)
	}
	select {
	case p.slot <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-p.slot }()
	// Use one timestamp for the whole lookup pass. Expired files must miss
	// even between periodic sweeps.
	now := time.Now()
	p.cache.expire(now)
	r := make(ranking, 0, k)
	missing := make([]int64, 0, len(files))
	var charged int64
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry := p.cache.get(key{file, i.paths}, now)
		if entry == nil {
			missing = append(missing, file)
			continue
		}
		charged += entry.size
		for _, b := range entry.blocks {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := r.scan(b, q, k); err != nil {
				return nil, err
			}
		}
	}
	// Admit at most one cacheful per query, counting existing hits first.
	// A large scan can reuse hot entries without continuously evicting them.
	var current *entry
	var last int64
	err := p.db.ScanVectors(ctx, p.gen, i.paths, missing, func(file int64, n int, data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(data) != n*(idBytes+4*p.dim) {
			return fmt.Errorf("invalid vector block for file %d; run reindex", file)
		}
		if file != last {
			if current != nil {
				p.cache.add(current)
			}
			last = file
			current = &entry{key: key{file, i.paths}, size: entryBytes}
			charged += entryBytes
		}
		if err := r.scan(data, q, k); err != nil {
			return err
		}
		if current != nil {
			size := int64(len(data)) + blockBytes
			// Stream very large files instead of building a second cache-sized
			// temporary entry. Only complete files can enter the LRU.
			if charged+size > p.cache.stats.Capacity || current.size+size > 8<<20 {
				current = nil
				return nil
			}
			block := slices.Clone(data)
			size = int64(cap(block)) + blockBytes
			charged += size
			if charged > p.cache.stats.Capacity {
				current = nil
				return nil
			}
			current.blocks = append(current.blocks, block)
			current.size += size
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if current != nil {
		p.cache.add(current)
	}
	slices.SortFunc(r, compare)
	if i.paths {
		for n := range r {
			r[n].ID = "path_" + r[n].ID
		}
	}
	return r, ctx.Err()
}

// VerifyBlock checks ownership, uniqueness and the encoded unit vectors.
// Called only for offline checks and before activating a rebuilt generation.
func VerifyBlock(data []byte, dim int, expected map[string]bool) error {
	stride := idBytes + 4*dim
	if len(data)%stride != 0 {
		return errors.New("invalid vector block length")
	}
	for len(data) > 0 {
		id := string(data[:idBytes])
		if !expected[id] {
			return fmt.Errorf("unexpected or duplicate vector %q", id)
		}
		delete(expected, id)
		var norm float64
		for b := data[idBytes:stride]; len(b) > 0; b = b[4:] {
			x := float64(value(b))
			norm += x * x
		}
		if math.IsNaN(norm) || math.Abs(norm-1) > 1e-5 {
			return fmt.Errorf("invalid vector norm for %s", id)
		}
		data = data[stride:]
	}
	return nil
}
