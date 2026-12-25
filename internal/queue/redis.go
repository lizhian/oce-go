package queue

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

type backend struct {
	client *redis.Client
	key    string
}

func openRedis(ctx context.Context, url, name string) (*backend, error) {
	cfg, err := redis.ParseURL(url)
	if err != nil {
		return nil, errors.New("invalid REDIS_URL")
	}
	cfg.ContextTimeoutEnabled = true
	r := &backend{redis.NewClient(cfg), name}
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
		v, err := r.client.BRPopLPush(ctx, r.key, r.key+":processing", time.Second).Result()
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
func (r *backend) Done(ctx context.Context, id int64) error {
	_, err := r.client.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.LRem(ctx, r.key+":processing", 1, id)
		p.SRem(ctx, r.key+":pending", id)
		return nil
	})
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
