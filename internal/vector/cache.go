package vector

import (
	"container/list"
	"context"
	"time"

	"github.com/lizhian/oce-go/internal/config"
)

// In addition to payload including IDs, charge for a list node, map entry,
// slice headers and allocation overhead. This is not a process RSS limit.
const (
	entryBytes = 216
	blockBytes = 64
)

type key struct {
	file  int64
	paths bool
}
type entry struct {
	lastUsed time.Time
	key      key
	blocks   [][]byte
	size     int64
}
type CacheStats struct {
	TTLMinutes  int    `json:"ttl_minutes"`
	Expirations uint64 `json:"expirations"`
	Capacity    int64  `json:"capacity_bytes"`
	Used        int64  `json:"used_bytes"`
	Hits        uint64 `json:"hits"`
	Misses      uint64 `json:"misses"`
	Evictions   uint64 `json:"evictions"`
}
type cache struct {
	items  map[key]*list.Element
	recent list.List
	stats  CacheStats
}

func (c *cache) get(k key, now time.Time) *entry {
	if e := c.items[k]; e != nil {
		c.recent.MoveToFront(e)
		c.stats.Hits++
		v := e.Value.(*entry)
		v.lastUsed = now
		return v
	}
	c.stats.Misses++
	return nil
}
func (c *cache) remove(e *list.Element) {
	v := c.recent.Remove(e).(*entry)
	delete(c.items, v.key)
	c.stats.Used -= v.size
}

// Every hit moves to the front, so all expired entries form a suffix.
func (c *cache) expire(now time.Time) {
	ttl := time.Duration(c.stats.TTLMinutes) * time.Minute
	if ttl == 0 {
		return
	}
	for e := c.recent.Back(); e != nil; e = c.recent.Back() {
		if now.Sub(e.Value.(*entry).lastUsed) < ttl {
			return
		}
		c.remove(e)
		c.stats.Expirations++
	}
}

func (c *cache) trim() {
	for c.stats.Used > c.stats.Capacity {
		c.remove(c.recent.Back())
		c.stats.Evictions++
	}
}
func (c *cache) add(v *entry) {
	v.lastUsed = time.Now()
	c.items[v.key] = c.recent.PushFront(v)
	c.stats.Used += v.size
	c.trim()
}

// Invalidation joins the same queue as loads. Once it returns an older
// reader can no longer put an obsolete block back into the cache.
func (p *Pair) Invalidate(files ...int64) {
	p.slot <- struct{}{}
	defer func() { <-p.slot }()
	for _, file := range files {
		for _, path := range []bool{false, true} {
			if e := p.cache.items[key{file, path}]; e != nil {
				p.cache.remove(e)
			}
		}
	}
}
func (p *Pair) Configure(cfg config.Vector) {
	p.slot <- struct{}{}
	defer func() { <-p.slot }()
	c := &p.cache
	// Apply shorter lifetimes immediately. Extending or disabling expiry
	// must not revive entries that already expired under the old policy.
	now := time.Now()
	c.expire(now)
	c.stats.TTLMinutes = cfg.CacheTTLMinutes
	c.expire(now)
	c.stats.Capacity = int64(cfg.CacheMB) << 20
	c.trim()
	if c.items == nil || cfg.CacheMB == 0 {
		c.items = make(map[key]*list.Element)
	}
}

// RunExpiry reclaims idle files even if no queries arrive. It shares the
// scan slot and can stop while a long-running search still owns that slot.
func (p *Pair) RunExpiry(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			select {
			case <-ctx.Done():
				return
			case p.slot <- struct{}{}:
				p.cache.expire(time.Now())
				<-p.slot
			}
		}
	}
}

func (p *Pair) Stats() CacheStats {
	p.slot <- struct{}{}
	defer func() { <-p.slot }()
	return p.cache.stats
}
