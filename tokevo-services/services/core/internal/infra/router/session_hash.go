package router

import (
	"hash/fnv"
	"math"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog/log"

	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/routing/sessionrouting"
)

const LoadFactor = 1.25

type inflight struct {
	mu     sync.Mutex
	counts map[string]*int64
}

func (f *inflight) counter(providerID, url string) *int64 {
	key := providerID + "\x00" + url
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.counts == nil {
		f.counts = make(map[string]*int64)
	}
	c, ok := f.counts[key]
	if !ok {
		c = new(int64)
		f.counts[key] = c
	}
	return c
}

func score(key sessionrouting.Key, url string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(key[:])
	_, _ = h.Write([]byte(url))
	x := h.Sum64()
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31
	return x
}

func loadBound(total int64, n int) int64 {
	return int64(math.Ceil(LoadFactor * float64(total+1) / float64(n)))
}

func (r *RoundRobinRouter) Pick(providerID string, endpoints model.EndpointList, key sessionrouting.Key) (string, func(), error) {
	noop := func() {}
	if key.IsZero() || len(endpoints) <= 1 {
		url, err := r.NextEndpoint(providerID, endpoints)
		if err != nil || url == "" {
			return url, noop, err
		}
		return url, r.track(providerID, url), nil
	}
	healthy := endpoints.GetHealthy()
	if len(healthy) == 0 {
		return endpoints[0].URL, noop, model.ErrNoHealthyEndpoints
	}
	if len(healthy) == 1 {
		return healthy[0].URL, r.track(providerID, healthy[0].URL), nil
	}
	url, rank := r.rendezvous(providerID, healthy, key)
	log.Debug().
		Str("provider_id", providerID).
		Str("endpoint_url", url).
		Str("session_key", key.Short()).
		Int("rank", rank).
		Int("healthy_count", len(healthy)).
		Msg("selected endpoint for session")
	return url, r.track(providerID, url), nil
}

func (r *RoundRobinRouter) rendezvous(providerID string, healthy model.EndpointList, key sessionrouting.Key) (string, int) {
	type ranked struct {
		url   string
		score uint64
		load  int64
	}
	cands := make([]ranked, len(healthy))
	var total int64
	for i, ep := range healthy {
		load := atomic.LoadInt64(r.load.counter(providerID, ep.URL))
		cands[i] = ranked{url: ep.URL, score: score(key, ep.URL), load: load}
		total += load
	}
	for i := 1; i < len(cands); i++ {
		for j := i; j > 0 && (cands[j].score > cands[j-1].score ||
			(cands[j].score == cands[j-1].score && cands[j].url < cands[j-1].url)); j-- {
			cands[j], cands[j-1] = cands[j-1], cands[j]
		}
	}
	bound := loadBound(total, len(cands))
	for i, c := range cands {
		if c.load+1 <= bound {
			return c.url, i
		}
	}
	return cands[0].url, 0
}

func (r *RoundRobinRouter) track(providerID, url string) func() {
	c := r.load.counter(providerID, url)
	atomic.AddInt64(c, 1)
	var once sync.Once
	return func() { once.Do(func() { atomic.AddInt64(c, -1) }) }
}

func (r *RoundRobinRouter) InFlight(providerID, url string) int64 {
	return atomic.LoadInt64(r.load.counter(providerID, url))
}
