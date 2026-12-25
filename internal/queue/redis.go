package queue

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

type backend struct {
	client       *redis.Client
	key          string
	claims       sync.RWMutex
	active       sync.Map
	disconnected atomic.Bool
}

func openRedis(ctx context.Context, url, name string) (*backend, error) {
	cfg, err := redis.ParseURL(url)
	if err != nil {
		return nil, errors.New("invalid REDIS_URL")
	}
	cfg.ContextTimeoutEnabled = true
	// A blind retry of a blocking pop after losing the reply can claim a
	// second job. Recover the processing list before the next pop instead.
	cfg.MaxRetries = -1
	r := &backend{client: redis.NewClient(cfg), key: name}
	if err = r.client.Ping(ctx).Err(); err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

var push = redis.NewScript(`
local count=0
for _,v in ipairs(ARGV) do
 if redis.call("sadd",KEYS[2],v)==1 then
  redis.call("lpush",KEYS[1],v)
  count=count+1
 end
end
return count`)

func (r *backend) Add(ctx context.Context, ids []int64) (int, error) {
	total := 0
	for group := range slices.Chunk(ids, 1000) {
		args := make([]any, len(group))
		for n, id := range group {
			args[n] = id
		}
		n, err := push.Run(ctx, r.client, []string{r.key, r.key + ":pending"}, args...).Int()
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}
func (r *backend) Take(ctx context.Context) (int64, error) {
	for ctx.Err() == nil {
		if r.disconnected.Load() {
			if err := r.recoverClaims(ctx); err != nil {
				return 0, err
			}
		}
		r.claims.RLock()
		v, err := r.client.BRPopLPush(ctx, r.key, r.key+":processing", time.Second).Result()
		if err == nil {
			r.active.Store(v, true)
		} else if !errors.Is(err, redis.Nil) {
			r.disconnected.Store(true)
		}
		r.claims.RUnlock()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			return 0, err
		}
		return strconv.ParseInt(v, 10, 64)
	}
	return 0, ctx.Err()
}

var returnClaim = redis.NewScript(`
if redis.call("lrem",KEYS[2],1,ARGV[1]) == 1 then
 redis.call("rpush",KEYS[1],ARGV[1])
end
return 1`)

// The data-directory lock guarantees one set of consumers. After a lost
// reply only entries not held by a local worker may be handed out again.
func (r *backend) recoverClaims(ctx context.Context) error {
	r.claims.Lock()
	defer r.claims.Unlock()
	processing := r.key + ":processing"
	items, err := r.client.LRange(ctx, processing, 0, -1).Result()
	if err != nil {
		return err
	}
	for _, id := range items {
		if _, busy := r.active.Load(id); busy {
			continue
		}
		if err := returnClaim.Run(ctx, r.client, []string{r.key, processing}, id).Err(); err != nil {
			return err
		}
	}
	r.disconnected.Store(false)
	return nil
}

func (r *backend) Done(ctx context.Context, id int64) error {
	r.claims.RLock()
	defer r.claims.RUnlock()
	_, err := r.client.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.LRem(ctx, r.key+":processing", 1, id)
		p.SRem(ctx, r.key+":pending", id)
		return nil
	})
	if err == nil {
		r.active.Delete(strconv.FormatInt(id, 10))
	}
	return err
}
func (r *backend) Snapshot(ctx context.Context) (int, map[int64]bool, error) {
	p := r.client.TxPipeline()
	size := p.LLen(ctx, r.key)
	members := p.SMembers(ctx, r.key+":pending")
	if _, err := p.Exec(ctx); err != nil {
		return 0, nil, err
	}
	pending := map[int64]bool{}
	for _, s := range members.Val() {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 0, nil, err
		}
		pending[id] = true
	}
	return int(size.Val()), pending, nil
}
func (r *backend) Reset(ctx context.Context, ids []int64, purge, requeue bool) (int, int, error) {
	_, old, err := r.Snapshot(ctx)
	if err != nil {
		return 0, 0, err
	}
	kept := make([]int64, 0, len(ids))
	removed := len(old)
	added := 0
	for _, id := range ids {
		if !purge && old[id] {
			kept = append(kept, id)
			removed--
		} else if requeue {
			kept = append(kept, id)
			added++
		}
	}
	// Rebuild the index and lists from SQLite in one transaction, including
	// abandoned processing items. Redis is scoped to this instance.
	_, err = r.client.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.Del(ctx, r.key, r.key+":processing", r.key+":pending")
		for group := range slices.Chunk(kept, 1000) {
			args := make([]any, len(group))
			for n, id := range group {
				args[n] = id
			}
			p.LPush(ctx, r.key, args...)
			p.SAdd(ctx, r.key+":pending", args...)
		}
		return nil
	})
	return removed, added, err
}
func (r *backend) Close() error { return r.client.Close() }
