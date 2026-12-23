package auth

import (
	"sync"
	"time"
)

const (
	apiKeyCacheTTL = 60 * time.Second

	apiKeyCacheMaxEntries = 1024
)

type cachedAPIKey struct {
	value     string
	expiresAt time.Time
}

type apiKeyCache struct {
	mu      sync.RWMutex
	entries map[string]cachedAPIKey
	ttl     time.Duration
	maxSize int
	now     func() time.Time
}

func newAPIKeyCache(ttl time.Duration, maxSize int) *apiKeyCache {
	return &apiKeyCache{
		entries: make(map[string]cachedAPIKey),
		ttl:     ttl,
		maxSize: maxSize,
		now:     time.Now,
	}
}

func (c *apiKeyCache) get(key string) (string, bool) {
	if c == nil {
		return "", false
	}

	c.mu.RLock()
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok {
		return "", false
	}

	if c.expired(entry) {
		c.mu.Lock()
		if cur, still := c.entries[key]; still && c.expired(cur) {
			delete(c.entries, key)
		}
		c.mu.Unlock()
		return "", false
	}

	return entry.value, true
}

func (c *apiKeyCache) set(key, value string) {
	if c == nil {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.entries[key]; !exists && len(c.entries) >= c.maxSize {
		c.evictLocked()
	}
	c.entries[key] = cachedAPIKey{value: value, expiresAt: c.now().Add(c.ttl)}
}

func (c *apiKeyCache) delete(key string) {
	if c == nil {
		return
	}

	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}

func (c *apiKeyCache) expired(entry cachedAPIKey) bool {
	return !c.now().Before(entry.expiresAt)
}

func (c *apiKeyCache) evictLocked() {
	for k, entry := range c.entries {
		if c.expired(entry) {
			delete(c.entries, k)
		}
	}
	if len(c.entries) < c.maxSize {
		return
	}

	var oldestKey string
	var oldestExp time.Time
	first := true
	for k, entry := range c.entries {
		if first || entry.expiresAt.Before(oldestExp) {
			oldestKey, oldestExp, first = k, entry.expiresAt, false
		}
	}
	if !first {
		delete(c.entries, oldestKey)
	}
}
