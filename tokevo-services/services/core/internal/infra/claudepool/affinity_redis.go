package claudepool

import (
	"context"
	"errors"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"

	"tokevo/core/internal/domain/routing/claudepool"
)

type RedisAffinityStore struct {
	client  goredis.UniversalClient
	local   *claudepool.MemoryAffinityStore
	timeout time.Duration
	writes  chan struct{}
}

const maxAffinityWritesInFlight = 64

const RedisAffinityPrefix = "tokevo:claudepool:affinity:v1:"

const redisAffinityTimeout = 25 * time.Millisecond

func NewRedisAffinityStore(client goredis.UniversalClient) *RedisAffinityStore {
	if client == nil {
		return nil
	}
	return &RedisAffinityStore{client: client, local: claudepool.NewMemoryAffinityStore(), timeout: redisAffinityTimeout,
		writes: make(chan struct{}, maxAffinityWritesInFlight)}
}

func (s *RedisAffinityStore) Get(ctx context.Context, key string) (int64, bool) {
	cctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	v, err := s.client.Get(cctx, RedisAffinityPrefix+key).Result()
	if errors.Is(err, goredis.Nil) {
		return s.local.Get(ctx, key)
	}
	if err != nil {
		log.Debug().Err(err).Msg("[claudepool] affinity read from redis failed; using this replica's copy")
		return s.local.Get(ctx, key)
	}
	id, perr := strconv.ParseInt(v, 10, 64)
	if perr != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func (s *RedisAffinityStore) Set(ctx context.Context, key string, credID int64, ttl time.Duration) {
	s.local.Set(ctx, key, credID, ttl)
	select {
	case s.writes <- struct{}{}:
	default:
		log.Debug().Msg("[claudepool] affinity writes to redis backed up; kept on this replica only")
		return
	}
	go func() {
		defer func() { <-s.writes }()
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.timeout)
		defer cancel()
		if err := s.client.Set(cctx, RedisAffinityPrefix+key, strconv.FormatInt(credID, 10), ttl).Err(); err != nil {
			log.Debug().Err(err).Msg("[claudepool] affinity write to redis failed; kept on this replica only")
		}
	}()
}

var _ claudepool.AffinityStore = (*RedisAffinityStore)(nil)
