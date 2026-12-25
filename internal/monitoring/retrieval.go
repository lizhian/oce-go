package monitoring

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/lizhian/oce-go/internal/retrieval"
)

type audit = point[retrieval.Audit]

func searchSummary(v []audit) object {
	var empty, hits int
	times := make([]int, len(v))
	for i, x := range v {
		if x.data.Hits == 0 {
			empty++
		}
		hits += x.data.Hits
		times[i] = int(x.data.Latency)
	}
	avg, _, p95, _ := stats(times)
	return object{"count": len(v), "empty_count": empty, "empty_rate": rate(empty, len(v)), "avg_hit_count": average(float64(hits), len(v)), "avg_total_ms": avg, "p95_total_ms": p95}
}
func (r *Recorder) Retrieval(ctx context.Context, hours int, unit string) (object, error) {
	data, err := read[retrieval.Audit](ctx, r, "search", hours)
	if err != nil {
		return nil, err
	}
	buckets := group(data, func(x audit) time.Time { return bucket(x.ts, unit) }, func(t time.Time, v []audit) object {
		row := searchSummary(v)
		row["ts"] = t
		return row
	})
	intents := group(data, func(x audit) string { return x.data.Intent }, func(k string, v []audit) object {
		row := searchSummary(v)
		delete(row, "avg_hit_count")
		delete(row, "p95_total_ms")
		row["intent"] = nullable(k)
		n := 0
		for _, x := range v {
			if x.data.PathBoosted {
				n++
			}
		}
		row["path_boosted_count"] = n
		return row
	})
	sortByCount(intents)
	scopes := group(data, func(x audit) string {
		switch n := x.data.Scope; {
		case n <= 100:
			return "1-100"
		case n <= 1000:
			return "101-1000"
		case n <= 10000:
			return "1001-10000"
		default:
			return ">10000"
		}
	}, func(k string, v []audit) object {
		row := searchSummary(v)
		return object{"label": k, "count": len(v), "empty_rate": row["empty_rate"], "p95_total_ms": row["p95_total_ms"]}
	})
	times := map[string][]int{}
	for _, x := range data {
		for stage, t := range x.data.Stages {
			times[stage] = append(times[stage], int(t))
		}
	}
	stages := []object{}
	for _, name := range slices.Sorted(maps.Keys(times)) {
		avg, _, p95, maxMS := stats(times[name])
		stages = append(stages, object{"stage": name, "count": len(times[name]), "avg_ms": avg, "p95_ms": p95, "max_ms": maxMS})
	}
	return object{"window_hours": hours, "bucket": unit, "buckets": buckets, "stages": stages, "intents": intents, "scopes": scopes}, nil
}
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
func (r *Recorder) Details(ctx context.Context, hours, limit int, empty bool) (object, error) {
	data, err := read[retrieval.Audit](ctx, r, "search", hours)
	if err != nil {
		return nil, err
	}
	slices.Reverse(data)
	if empty {
		data = slices.DeleteFunc(data, func(x audit) bool { return x.data.Hits > 0 })
	} else {
		slices.SortStableFunc(data, func(a, b audit) int { return cmp.Compare(b.data.Latency, a.data.Latency) })
	}
	items := []object{}
	for _, p := range data[:min(limit, len(data))] {
		a := p.data
		items = append(items, object{"ts": p.ts, "source": "retrieval", "query_text": nullable(a.Query), "total_ms": int(a.Latency), "hit_count": a.Hits, "scope_size": a.Scope, "intent": nullable(a.Intent), "path_boosted": a.PathBoosted})
	}
	return object{"window_hours": hours, "items": items}, nil
}
