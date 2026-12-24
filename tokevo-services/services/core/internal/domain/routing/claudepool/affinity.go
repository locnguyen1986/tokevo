package claudepool

import (
	"context"
	"strings"
	"sync"
	"time"
)

type AffinityStore interface {
	Get(ctx context.Context, key string) (int64, bool)
	Set(ctx context.Context, key string, credID int64, ttl time.Duration)
}

type MemoryAffinityStore struct {
	mu      sync.Mutex
	entries map[string]affinityEntry
	now     func() time.Time
}

type affinityEntry struct {
	credID  int64
	expires time.Time
}

func NewMemoryAffinityStore() *MemoryAffinityStore {
	return &MemoryAffinityStore{entries: make(map[string]affinityEntry), now: time.Now}
}

const maxMemoryAffinityEntries = 4096

func (a *MemoryAffinityStore) Get(_ context.Context, key string) (int64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	e, ok := a.entries[key]
	if !ok {
		return 0, false
	}
	if a.now().After(e.expires) {
		delete(a.entries, key)
		return 0, false
	}
	return e.credID, true
}

func (a *MemoryAffinityStore) Set(_ context.Context, key string, credID int64, ttl time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if len(a.entries) > maxMemoryAffinityEntries {
		for k, e := range a.entries {
			if now.After(e.expires) {
				delete(a.entries, k)
			}
		}
	}
	a.entries[key] = affinityEntry{credID: credID, expires: now.Add(ttl)}
}

func (a *MemoryAffinityStore) SetClock(now func() time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

func legacyAffinityKey(userID uint, model string) string {
	return "u:" + itoa(uint64(userID)) + "|" + strings.ToLower(model)
}

func reorderByAffinity(candidates []*Credential, id int64) []*Credential {
	for i, c := range candidates {
		if c.ID == id {
			if i == 0 {
				return candidates
			}
			return append([]*Credential{c}, append(candidates[:i:i], candidates[i+1:]...)...)
		}
	}
	return candidates
}
