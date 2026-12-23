package model

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const ResolutionCacheTTL = 30 * time.Second

const resolutionCacheMaxEntries = 4096

const resolutionCacheMaxKeyBytes = 512

var catalogVersion atomic.Uint64

func NoteCatalogWrite() { catalogVersion.Add(1) }

func CatalogVersion() uint64 { return catalogVersion.Load() }

type ResolutionMiss int

const (
	ResolutionFound ResolutionMiss = iota
	ResolutionNoModel
	ResolutionNoActiveProvider
)

type Resolution struct {
	Miss       ResolutionMiss
	Candidates []*ProviderModel
	Providers  map[uint]*Provider
}

func (r Resolution) Found() bool { return r.Miss == ResolutionFound && len(r.Candidates) > 0 }

type resolutionKey struct {
	lookup          string
	includeInactive bool
}

type resolutionEntry struct {
	res     Resolution
	version uint64
	expires time.Time
}

type ResolutionCache struct {
	ttl        time.Duration
	maxEntries int
	now        func() time.Time

	mu      sync.Mutex
	entries map[resolutionKey]resolutionEntry
}

func NewResolutionCache() *ResolutionCache {
	return newResolutionCache(ResolutionCacheTTL, resolutionCacheMaxEntries, time.Now)
}

func newResolutionCache(ttl time.Duration, maxEntries int, now func() time.Time) *ResolutionCache {
	return &ResolutionCache{ttl: ttl, maxEntries: maxEntries, now: now, entries: map[resolutionKey]resolutionEntry{}}
}

func (c *ResolutionCache) Get(lookup string, includeInactive bool) (Resolution, bool) {
	if c == nil {
		return Resolution{}, false
	}
	key := resolutionKey{lookup: strings.TrimSpace(lookup), includeInactive: includeInactive}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return Resolution{}, false
	}
	if e.version != CatalogVersion() || !c.now().Before(e.expires) {
		delete(c.entries, key)
		return Resolution{}, false
	}
	return e.res, true
}

func (c *ResolutionCache) Put(lookup string, includeInactive bool, version uint64, res Resolution) {
	if c == nil {
		return
	}
	lookup = strings.TrimSpace(lookup)
	if lookup == "" || len(lookup) > resolutionCacheMaxKeyBytes || version != CatalogVersion() {
		return
	}
	key := resolutionKey{lookup: lookup, includeInactive: includeInactive}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; !exists && len(c.entries) >= c.maxEntries {
		c.evictLocked()
	}
	c.entries[key] = resolutionEntry{res: res, version: version, expires: c.now().Add(c.ttl)}
}

func (c *ResolutionCache) evictLocked() {
	now, version := c.now(), CatalogVersion()
	for k, e := range c.entries {
		if e.version != version || !now.Before(e.expires) {
			delete(c.entries, k)
		}
	}
	if len(c.entries) >= c.maxEntries {
		c.entries = make(map[resolutionKey]resolutionEntry, c.maxEntries)
	}
}

func (c *ResolutionCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

type resolutionMemo struct {
	mu      sync.Mutex
	entries map[resolutionKey]Resolution
}

type resolutionMemoKey struct{}

func WithResolutionMemo(ctx context.Context) context.Context {
	if _, ok := ctx.Value(resolutionMemoKey{}).(*resolutionMemo); ok {
		return ctx
	}
	return context.WithValue(ctx, resolutionMemoKey{}, &resolutionMemo{entries: map[resolutionKey]Resolution{}})
}

func MemoizedResolution(ctx context.Context, lookup string, includeInactive bool) (Resolution, bool) {
	m, ok := ctx.Value(resolutionMemoKey{}).(*resolutionMemo)
	if !ok {
		return Resolution{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	res, found := m.entries[resolutionKey{lookup: strings.TrimSpace(lookup), includeInactive: includeInactive}]
	return res, found
}

func MemoizeResolution(ctx context.Context, lookup string, includeInactive bool, res Resolution) {
	m, ok := ctx.Value(resolutionMemoKey{}).(*resolutionMemo)
	if !ok {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[resolutionKey{lookup: strings.TrimSpace(lookup), includeInactive: includeInactive}] = res
}
