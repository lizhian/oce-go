package monitoring

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"
	"time"

	"github.com/lizhian/oce-go/internal/models"
	"github.com/lizhian/oce-go/internal/retrieval"
)

type object = map[string]any
type point[T any] struct {
	ts   time.Time
	data T
}

func read[T any](ctx context.Context, r *Recorder, kind string, hours int) ([]point[T], error) {
	rows, err := r.db.Read.QueryContext(ctx, `SELECT ts,data FROM metrics WHERE kind=? AND ts>=? ORDER BY ts,id`, kind, time.Now().Add(-time.Hour*time.Duration(hours)).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []point[T]
	for rows.Next() {
		var ts int64
		var raw string
		var value T
		if err = rows.Scan(&ts, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &value); err != nil {
			return nil, err
		}
		out = append(out, point[T]{time.UnixMilli(ts).UTC(), value})
	}
	return out, rows.Err()
}
func group[T any, K comparable](items []point[T], key func(point[T]) K, fn func(K, []point[T]) object) []object {
	var order []K
	groups := map[K][]point[T]{}
	for _, item := range items {
		k := key(item)
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], item)
	}
	out := make([]object, 0, len(order))
	for _, k := range order {
		out = append(out, fn(k, groups[k]))
	}
	return out
}
func bucket(ts time.Time, unit string) time.Time {
	if unit == "day" {
		return ts.Truncate(24 * time.Hour)
	}
	return ts.Truncate(time.Hour)
}
func rate(total, count int) float64 {
	if count == 0 {
		return 0
	}
	return math.RoundToEven(float64(total)/float64(count)*10000) / 10000
}
func average(sum float64, n int) float64 {
	if n == 0 {
		return 0
	}
	return math.RoundToEven(sum/float64(n)*100) / 100
}
func stats(items []int) (avg float64, p50, p95, maximum int) {
	n := len(items)
	if n == 0 {
		return
	}
	slices.Sort(items)
	var total float64
	for _, x := range items {
		total += float64(x)
	}
	return average(total, n), items[int(math.RoundToEven(.50*float64(n-1)))], items[int(math.RoundToEven(.95*float64(n-1)))], items[n-1]
}
func calls(items []point[Call]) object {
	failed := 0
	latencies := make([]int, len(items))
	for i, x := range items {
		latencies[i] = int(x.data.Latency)
		if x.data.Status >= 400 {
			failed++
		}
	}
	avg, p50, p95, maximum := stats(latencies)
	return object{"count": len(items), "error_count": failed, "avg_latency_ms": avg, "p50_latency_ms": p50, "p95_latency_ms": p95, "max_latency_ms": maximum}
}
func tokenStats(items []point[models.Usage]) object {
	var prompt, completion int
	for _, x := range items {
		prompt += x.data.Prompt
		completion += x.data.Completion
	}
	return object{"kind": items[0].data.Kind, "calls": len(items), "prompt_tokens": prompt, "completion_tokens": completion, "total_tokens": prompt + completion}
}
func (r *Recorder) Stats(ctx context.Context, hours int) (object, error) {
	api, err := read[Call](ctx, r, "api", hours)
	if err != nil {
		return nil, err
	}
	usage, err := read[models.Usage](ctx, r, "token", hours)
	if err != nil {
		return nil, err
	}
	queries, err := read[retrieval.Audit](ctx, r, "search", hours)
	if err != nil {
		return nil, err
	}
	resources, err := read[Resource](ctx, r, "resource", hours)
	if err != nil {
		return nil, err
	}
	var latest *Resource
	if len(resources) > 0 {
		latest = &resources[len(resources)-1].data
	}
	total := 0
	tokens := group(usage, func(x point[models.Usage]) string { return x.data.Kind }, func(_ string, list []point[models.Usage]) object {
		row := tokenStats(list)
		total += row["total_tokens"].(int)
		return row
	})
	empty := 0
	for _, x := range queries {
		if x.data.Hits == 0 {
			empty++
		}
	}
	return object{"window_hours": hours, "api_calls": calls(api), "tokens": tokens, "tokens_total": total, "retrieval": object{"count": len(queries), "empty_count": empty, "empty_rate": rate(empty, len(queries))}, "resource": latest}, nil
}
func (r *Recorder) Calls(ctx context.Context, hours int, unit string) (object, error) {
	data, err := read[Call](ctx, r, "api", hours)
	if err != nil {
		return nil, err
	}
	buckets := group(data, func(p point[Call]) time.Time { return bucket(p.ts, unit) }, func(t time.Time, v []point[Call]) object {
		row := calls(v)
		row["ts"] = t
		return row
	})
	endpoints := group(data, func(x point[Call]) [2]string { return [2]string{x.data.Endpoint, x.data.Method} }, func(k [2]string, v []point[Call]) object {
		row := calls(v)
		delete(row, "p50_latency_ms")
		delete(row, "max_latency_ms")
		row["error_rate"] = rate(row["error_count"].(int), len(v))
		row["endpoint"] = k[0]
		row["method"] = k[1]
		return row
	})
	sortByCount(endpoints)
	failures := slices.DeleteFunc(data, func(x point[Call]) bool { return x.data.Status < 400 })
	errors := group(failures, func(x point[Call]) int { return x.data.Status }, func(k int, v []point[Call]) object {
		return object{"status_code": k, "error_type": nil, "count": len(v), "last_ts": v[len(v)-1].ts}
	})
	return object{"window_hours": hours, "bucket": unit, "buckets": buckets, "endpoints": endpoints, "errors": errors}, nil
}
func (r *Recorder) Tokens(ctx context.Context, hours int, unit string) (object, error) {
	data, err := read[models.Usage](ctx, r, "token", hours)
	if err != nil {
		return nil, err
	}
	type key struct {
		when time.Time
		kind string
	}
	total := 0
	buckets := group(data, func(p point[models.Usage]) key { return key{bucket(p.ts, unit), p.data.Kind} }, func(k key, v []point[models.Usage]) object {
		row := tokenStats(v)
		row["ts"] = k.when
		total += row["total_tokens"].(int)
		return row
	})
	byModel := group(data, func(p point[models.Usage]) [2]string { return [2]string{p.data.Model, p.data.Kind} }, func(k [2]string, v []point[models.Usage]) object {
		row := tokenStats(v)
		row["model"] = k[0]
		row["avg_tokens_per_call"] = average(float64(row["total_tokens"].(int)), len(v))
		return row
	})
	creds := group(data, func(p point[models.Usage]) int64 { return p.data.CredentialID }, func(k int64, v []point[models.Usage]) object {
		var id any
		if k > 0 {
			id = k
		}
		return object{"credential_id": id, "total_tokens": tokenStats(v)["total_tokens"], "calls": len(v)}
	})
	for _, list := range [][]object{byModel, creds} {
		slices.SortStableFunc(list, func(a, b object) int { return cmp.Compare(b["total_tokens"].(int), a["total_tokens"].(int)) })
	}
	return object{"window_hours": hours, "bucket": unit, "buckets": buckets, "models": byModel, "credentials": creds, "tokens_total": total}, nil
}
func sortByCount(items []object) {
	slices.SortStableFunc(items, func(a, b object) int { return cmp.Compare(b["count"].(int), a["count"].(int)) })
}
func (r *Recorder) Resources(ctx context.Context, hours int, unit string) (object, error) {
	data, err := read[Resource](ctx, r, "resource", hours)
	if err != nil {
		return nil, err
	}
	buckets := group(data, func(p point[Resource]) time.Time { return bucket(p.ts, unit) }, func(t time.Time, v []point[Resource]) object {
		var cpu, maxCPU, mem float64
		var rss uint64
		for _, p := range v {
			x := p.data
			cpu += x.CPU
			maxCPU = max(maxCPU, x.CPU)
			mem += float64(x.MemoryPercent)
			rss = max(rss, x.Memory)
		}
		last := v[len(v)-1].data
		return object{"ts": t, "avg_cpu_percent": average(cpu, len(v)), "max_cpu_percent": maxCPU, "avg_mem_percent": average(mem, len(v)), "max_mem_rss_bytes": rss, "disk_data_bytes": last.DiskData, "disk_free_bytes": last.DiskFree}
	})
	var disk uint64
	growth := 0.0
	var left any
	if len(data) > 0 {
		first, last := data[0].data, data[len(data)-1].data
		disk = last.DiskTotal
		if dt := last.TS.Sub(first.TS).Hours() / 24; dt > 0 {
			growth = math.Round(float64(last.DiskData-first.DiskData)/dt*100) / 100
			if growth > 0 {
				left = math.Round(float64(last.DiskFree)/growth*10) / 10
			}
		}
	}
	return object{"window_hours": hours, "bucket": unit, "buckets": buckets, "disk_total_bytes": disk, "disk_growth_bytes_per_day": growth, "disk_days_until_full": left}, nil
}
