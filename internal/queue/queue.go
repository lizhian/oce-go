// Package queue schedules SQLite-backed embedding jobs. A job remains in the
// durable pending set until all of its content vectors have been written.
package queue

import (
	"context"
	"errors"
	"sync"
)

type Queue interface {
	Add(context.Context, []int64) (int, error)
	Take(context.Context) (int64, error)
	Done(context.Context, int64) error
	Snapshot(context.Context) (int, map[int64]bool, error)
	Reset(context.Context, []int64, bool, bool) (removed, added int, err error)
	Close() error
}

func Open(ctx context.Context, url, name string) (Queue, error) {
	if url != "" {
		return openRedis(ctx, url, name)
	}
	return &memory{pending: map[int64]bool{}, notify: make(chan struct{}, 1)}, nil
}

var ErrFull = errors.New("queue capacity reached, remaining work will be recovered from SQLite")

const capacity = 8192

type memory struct {
	mu      sync.Mutex
	pending map[int64]bool
	waiting []int64
	notify  chan struct{}
}

func (m *memory) signal() {
	if len(m.waiting) > 0 {
		select {
		case m.notify <- struct{}{}:
		default:
		}
	}
}
func (m *memory) Add(_ context.Context, ids []int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	defer m.signal()
	n := 0
	for _, id := range ids {
		if m.pending[id] {
			continue
		}
		if len(m.waiting) >= capacity {
			return n, ErrFull
		}
		m.pending[id] = true
		m.waiting = append(m.waiting, id)
		n++
	}
	return n, nil
}
func (m *memory) Take(ctx context.Context) (int64, error) {
	for {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-m.notify:
		}
		m.mu.Lock()
		if len(m.waiting) > 0 {
			id := m.waiting[0]
			m.waiting = m.waiting[1:]
			m.signal()
			m.mu.Unlock()
			return id, nil
		}
		m.mu.Unlock()
	}
}
func (m *memory) Done(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pending, id)
	return nil
}
func (m *memory) Snapshot(_ context.Context) (int, map[int64]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[int64]bool, len(m.pending))
	for id := range m.pending {
		out[id] = true
	}
	return len(m.waiting), out, nil
}

// Reset is only allowed while consumers are stopped.
func (m *memory) Reset(ctx context.Context, ids []int64, purge, requeue bool) (int, int, error) {
	valid := map[int64]bool{}
	for _, id := range ids {
		valid[id] = true
	}
	m.mu.Lock()
	prev := len(m.pending)
	kept := m.waiting[:0]
	for _, id := range m.waiting {
		if !purge && valid[id] {
			kept = append(kept, id)
		} else {
			delete(m.pending, id)
		}
	}
	m.waiting = kept
	removed := prev - len(m.pending)
	m.mu.Unlock()
	if !requeue {
		return removed, 0, nil
	}
	n, err := m.Add(ctx, ids)
	return removed, n, err
}
func (m *memory) Close() error { return nil }
