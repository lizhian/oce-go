package vector

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lizhian/oce-go/internal/config"
)

func TestSlidingExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := New(nil, "test", 1, config.Vector{CacheMB: 1, CacheTTLMinutes: 30})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		content, path := key{1, false}, key{1, true}
		p.cache.add(&entry{key: content, size: 100})
		p.cache.add(&entry{key: path, size: 200})
		go p.RunExpiry(ctx)
		synctest.Wait()
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		p.slot <- struct{}{}
		renewed := p.cache.get(content, time.Now())
		<-p.slot
		if renewed == nil {
			t.Fatal("content expired early")
		}
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if s := p.Stats(); s.Used != 100 || s.Expirations != 1 || s.Evictions != 0 {
			t.Fatal(s)
		}
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		if s := p.Stats(); s.Used != 0 || s.Expirations != 2 {
			t.Fatal(s)
		}

		// Shutdown must not wait for a query holding the scan slot.
		p.slot <- struct{}{}
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		cancel()
		synctest.Wait()
		// Leave the slot occupied: synctest fails if the sweeper hasn't exited.
	})
}

func TestExpiryBeforeNextSweep(t *testing.T) {
	db, p := fixture(t)
	ctx := t.Context()
	p.Configure(config.Vector{CacheMB: 1, CacheTTLMinutes: 30})
	q := []float32{1, 0, 0, 0, 0}
	insert(t, p, 1, q)
	search := func() []Hit {
		t.Helper()
		result, err := p.Chunks.Search(ctx, q, []int64{1}, 1)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	want := search()
	p.cache.recent.Back().Value.(*entry).lastUsed = time.Now().Add(-30 * time.Minute)
	if got := search(); !slices.Equal(got, want) || len(got) != 1 {
		t.Fatal(got)
	}
	if s := p.Stats(); s.Hits != 0 || s.Misses != 2 || s.Expirations != 1 || s.Used == 0 {
		t.Fatal(s)
	}
	if n, _, err := db.VectorCounts(ctx, p.gen); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestChangeExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := config.Vector{CacheMB: 1}
		p := New(nil, "test", 1, cfg)
		k := key{file: 1}
		p.cache.add(&entry{key: k, size: 100})
		time.Sleep(24 * time.Hour)
		p.cache.expire(time.Now())
		if p.cache.get(k, time.Now()) == nil {
			t.Fatal("TTL=0 expired a cache entry")
		}
		cfg.CacheTTLMinutes = 30
		p.Configure(cfg)
		time.Sleep(15 * time.Minute)
		cfg.CacheTTLMinutes = 10
		p.Configure(cfg)
		if s := p.Stats(); s.Expirations != 1 || s.Used != 0 {
			t.Fatal(s)
		}
		p.cache.add(&entry{key: k, size: 100})
		time.Sleep(10 * time.Minute)
		cfg.CacheTTLMinutes = 0
		p.Configure(cfg)
		if s := p.Stats(); s.Expirations != 2 || s.Used != 0 {
			t.Fatal("revived expired entry", s)
		}
	})
}
