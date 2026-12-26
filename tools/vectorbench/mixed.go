package main

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/lizhian/oce-go/internal/store"
	"math"
	"strconv"
	"time"

	"github.com/lizhian/oce-go/internal/vector"
	"golang.org/x/sync/errgroup"
)

// Search the stable prefix while repeatedly updating and removing a disjoint
// batch whose scores would dominate an unfiltered result. All operations go
// through the same SQLite tables used by the service.
func exercise(ctx context.Context, db *store.DB, p *vector.Pair, files []int64, queries [][]float32, truth map[int][][]vector.Hit) error {
	checked := 0
	ties := 0
	const epsilon = 2e-6 // FP32 cosine distance vs. the independent FP64 reduction
	for size, answers := range truth {
		for j, v := range queries[:min(3, len(queries))] {
			hits, err := p.Chunks.Search(ctx, v, files[:size], top)
			if err != nil {
				return err
			}
			if len(hits) != top {
				return fmt.Errorf("exact top-k returned %d results", len(hits))
			}
			seen := map[string]bool{}
			for k, hit := range hits {
				id, err := strconv.ParseInt(hit.ID, 16, 64)
				if err != nil || id < 0 || file(int(id)) > int64(size) || seen[hit.ID] {
					return fmt.Errorf("invalid exact result %q", hit.ID)
				}
				seen[hit.ID] = true
				score := exact(nil, int(id), v, sample(int(id)))[0].Score
				if math.Abs(hit.Score-score) > epsilon || math.Abs(score-answers[j][k].Score) > epsilon {
					return fmt.Errorf("exact rank discrepancy at files=%d, query=%d, rank=%d: %v vs %v", size, j, k+1, hit, answers[j][k])
				}
				if hit.ID != answers[j][k].ID {
					ties++
				}
			}
			checked++
		}
	}
	const rounds, width, readers = 24, 64, 4
	group, run := errgroup.WithContext(ctx)
	started := time.Now()
	for r := range readers {
		group.Go(func() error {
			for i := range rounds {
				got, err := p.Chunks.Search(run, queries[(r+i)%len(queries)], files, top)
				if err != nil {
					return err
				}
				if len(got) != top {
					return fmt.Errorf("concurrent query length %d", len(got))
				}
				for _, h := range got {
					id, err := strconv.ParseInt(h.ID, 16, 64)
					if err != nil || file(int(id)) > int64(len(files)) {
						return fmt.Errorf("unscoped result: %s", h.ID)
					}
				}
			}
			return nil
		})
	}
	group.Go(func() error {
		for i := range rounds {
			if err := run.Err(); err != nil {
				return err
			}
			fileID := int64(len(files) + 1 + i)
			entries := make([][]float32, width)
			for j := range entries {
				entries[j] = queries[j%len(queries)]
			}
			if err := db.Tx(run, func(tx *sql.Tx) error { return insert(run, tx, fileID, 30000000+i*width, entries) }); err != nil {
				return err
			}
			if hits, err := p.Chunks.Search(run, queries[0], []int64{fileID}, top); err != nil || len(hits) != top {
				return fmt.Errorf("probe search: %d hits, %v", len(hits), err)
			}
			if _, err := db.Write.ExecContext(run, "DELETE FROM blobs WHERE id=?", fileID); err != nil {
				return err
			}
			p.Invalidate(fileID)

		}
		return nil
	})
	if err := group.Wait(); err != nil {
		return err
	}
	for _, idx := range []*vector.Index{p.Chunks, p.Paths} {
		removed := make([]int64, rounds)
		for j := range removed {
			removed[j] = int64(len(files) + 1 + j)
		}
		got, err := idx.Search(ctx, queries[0], removed, top)
		if err != nil {
			return err
		}
		if len(got) > 0 {
			return fmt.Errorf("deleted vectors remain visible: %d", len(got))
		}
	}
	write(record{"rows": len(files) * 10, "checked_exact_top30": checked, "roundoff_ties": ties, "epsilon": epsilon, "mixed_queries": readers * rounds,
		"temporary_vectors": rounds * (width + 1), "deleted_files": rounds, "mixed_s": time.Since(started).Seconds(), "failures": 0})
	return nil
}
