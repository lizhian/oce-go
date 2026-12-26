package vector

import "container/list"

// In addition to payload including IDs, charge for a list node, map entry,
// slice headers and allocation overhead. This is not a process RSS limit.
const (
	entryBytes = 192
	blockBytes = 64
)

type key struct {
	file  int64
	paths bool
}
type entry struct {
	key    key
	blocks [][]byte
	size   int64
}
type CacheStats struct {
	Capacity  int64  `json:"capacity_bytes"`
	Used      int64  `json:"used_bytes"`
	Hits      uint64 `json:"hits"`
	Misses    uint64 `json:"misses"`
	Evictions uint64 `json:"evictions"`
}
type cache struct {
	items  map[key]*list.Element
	recent list.List
	stats  CacheStats
}

func (c *cache) get(k key) *entry {
	if e := c.items[k]; e != nil {
		c.recent.MoveToFront(e)
		c.stats.Hits++
		return e.Value.(*entry)
	}
	c.stats.Misses++
	return nil
}
func (c *cache) remove(e *list.Element) {
	v := c.recent.Remove(e).(*entry)
	delete(c.items, v.key)
	c.stats.Used -= v.size
}
func (c *cache) trim() {
	for c.stats.Used > c.stats.Capacity {
		c.remove(c.recent.Back())
		c.stats.Evictions++
	}
}
func (c *cache) add(v *entry) {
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
func (p *Pair) Resize(mb int) {
	p.slot <- struct{}{}
	defer func() { <-p.slot }()
	c := &p.cache
	c.stats.Capacity = int64(mb) << 20
	c.trim()
	if c.items == nil || mb == 0 {
		c.items = make(map[key]*list.Element)
	}
}
func (p *Pair) Stats() CacheStats {
	p.slot <- struct{}{}
	defer func() { <-p.slot }()
	return p.cache.stats
}
