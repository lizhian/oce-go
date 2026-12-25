package queue

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMemory(t *testing.T) { check(t, "") }
func TestRedis(t *testing.T) {
	url := os.Getenv("OCE_TEST_REDIS_URL")
	if url == "" {
		t.Skip("set OCE_TEST_REDIS_URL to a disposable Redis")
	}
	check(t, url)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	r, err := openRedis(ctx, url, "oce-go:test:"+uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer r.Reset(ctx, nil, true, false)
	if _, err := r.Add(ctx, []int64{10, 11}); err != nil {
		t.Fatal(err)
	}
	if id, err := r.Take(ctx); err != nil || id != 10 {
		t.Fatal(id, err)
	}
	// Simulate the server completing the move, but dropping the response.
	if err := r.client.BRPopLPush(ctx, r.key, r.key+":processing", time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	r.disconnected.Store(true)
	if id, err := r.Take(ctx); err != nil || id != 11 {
		t.Fatal(id, err)
	}
	if n, p, err := r.Snapshot(ctx); err != nil || n != 0 || len(p) != 2 {
		t.Fatal(n, p, err)
	}
}
func check(t *testing.T, url string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	q, err := Open(ctx, url, "oce-go:test:"+uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if n, err := q.Add(ctx, []int64{2, 1, 2}); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	id, err := q.Take(ctx)
	if id != 2 || err != nil {
		t.Fatal(id, err)
	}
	if n, err := q.Add(ctx, []int64{2}); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	if n, p, err := q.Snapshot(ctx); err != nil || n != 1 || len(p) != 2 {
		t.Fatal(n, p, err)
	}
	if err = q.Done(ctx, id); err != nil {
		t.Fatal(err)
	}
	if r, a, err := q.Reset(ctx, []int64{3}, false, true); err != nil || r != 1 || a != 1 {
		t.Fatal(r, a, err)
	}
	if r, a, err := q.Reset(ctx, nil, true, false); err != nil || r != 1 || a != 0 {
		t.Fatal(r, a, err)
	}
}
