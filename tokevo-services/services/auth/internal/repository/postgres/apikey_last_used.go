package postgres

import (
	"context"
	"sync"
	"time"
)

const lastUsedMaxKeys = 65536

type lastUsedDebouncer struct {
	mu      sync.Mutex
	stamped map[string]time.Time
	max     int
}

func newLastUsedDebouncer(max int) *lastUsedDebouncer {
	if max <= 0 {
		max = lastUsedMaxKeys
	}
	return &lastUsedDebouncer{stamped: make(map[string]time.Time), max: max}
}

func (d *lastUsedDebouncer) claim(key string, now time.Time, interval time.Duration) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if at, ok := d.stamped[key]; ok && now.Sub(at) < interval && !now.Before(at) {
		return false
	}
	if _, ok := d.stamped[key]; !ok && len(d.stamped) >= d.max {
		d.evictLocked(now, interval)
	}
	d.stamped[key] = now
	return true
}

func (d *lastUsedDebouncer) forget(key string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.stamped, key)
}

func (d *lastUsedDebouncer) evictLocked(now time.Time, interval time.Duration) {
	for k, at := range d.stamped {
		if now.Sub(at) >= interval || now.Before(at) {
			delete(d.stamped, k)
		}
	}
	if len(d.stamped) >= d.max {
		d.stamped = make(map[string]time.Time, d.max)
	}
}

func (s *Store) touchAPIKeyLastUsed(ctx context.Context, keyID string) {
	if keyID == "" {
		return
	}
	interval := s.lastUsedInterval
	if interval <= 0 || s.lastUsed == nil {
		_, _ = s.db.ExecContext(ctx, "UPDATE api_keys SET last_used_at = now() WHERE id = $1", keyID)
		return
	}
	if !s.lastUsed.claim(keyID, time.Now(), interval) {
		return
	}
	if _, err := s.db.ExecContext(ctx, `
UPDATE api_keys SET last_used_at = now()
WHERE id = $1
  AND (last_used_at IS NULL OR last_used_at < now() - ($2::double precision * interval '1 second'))`,
		keyID, interval.Seconds()); err != nil {
		s.lastUsed.forget(keyID)
	}
}
