package modelgate

import (
	"bytes"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

const DefaultRejectTTL = domainmodel.ResolutionCacheTTL

const (
	rejectMaxEntries    = 2048
	rejectMaxBodyBytes  = 2048
	rejectMaxModelBytes = 256
)

type rejectScope struct {
	path string
	org  uint
}

type rejectEntry struct {
	status      int
	contentType string
	body        []byte
	version     uint64
	expires     time.Time
}

type rejectCache struct {
	ttl time.Duration
	now func() time.Time

	mu     sync.RWMutex
	scopes map[rejectScope]map[string]*rejectEntry
	size   int
}

func newRejectCache(ttl time.Duration, now func() time.Time) *rejectCache {
	if ttl <= 0 {
		return nil
	}
	if now == nil {
		now = time.Now
	}
	return &rejectCache{ttl: ttl, now: now, scopes: map[rejectScope]map[string]*rejectEntry{}}
}

func (rc *rejectCache) hasScope(path string, org uint) bool {
	if rc == nil {
		return false
	}
	rc.mu.RLock()
	defer rc.mu.RUnlock()
	return len(rc.scopes[rejectScope{path, org}]) > 0
}

func (rc *rejectCache) get(path string, org uint, model string) (*rejectEntry, bool) {
	rc.mu.RLock()
	e, ok := rc.scopes[rejectScope{path, org}][model]
	rc.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if e.version != domainmodel.CatalogVersion() || !rc.now().Before(e.expires) {
		rc.drop(path, org, model)
		return nil, false
	}
	return e, true
}

func (rc *rejectCache) put(path string, org uint, model string, e *rejectEntry) {
	if rc == nil || model == "" || len(model) > rejectMaxModelBytes || len(e.body) > rejectMaxBodyBytes {
		return
	}
	if e.version != domainmodel.CatalogVersion() {
		return
	}
	e.expires = rc.now().Add(rc.ttl)
	scope := rejectScope{path, org}
	rc.mu.Lock()
	defer rc.mu.Unlock()
	models := rc.scopes[scope]
	if _, exists := models[model]; !exists {
		if rc.size >= rejectMaxEntries {
			rc.evictLocked()
			models = rc.scopes[scope]
		}
		if models == nil {
			models = map[string]*rejectEntry{}
			rc.scopes[scope] = models
		}
		rc.size++
	}
	models[model] = e
}

func (rc *rejectCache) drop(path string, org uint, model string) {
	scope := rejectScope{path, org}
	rc.mu.Lock()
	defer rc.mu.Unlock()
	models := rc.scopes[scope]
	if _, ok := models[model]; !ok {
		return
	}
	delete(models, model)
	rc.size--
	if len(models) == 0 {
		delete(rc.scopes, scope)
	}
}

func (rc *rejectCache) evictLocked() {
	now, version := rc.now(), domainmodel.CatalogVersion()
	for scope, models := range rc.scopes {
		for model, e := range models {
			if e.version != version || !now.Before(e.expires) {
				delete(models, model)
				rc.size--
			}
		}
		if len(models) == 0 {
			delete(rc.scopes, scope)
		}
	}
	if rc.size >= rejectMaxEntries {
		rc.scopes = map[rejectScope]map[string]*rejectEntry{}
		rc.size = 0
	}
}

func (rc *rejectCache) len() int {
	if rc == nil {
		return 0
	}
	rc.mu.RLock()
	defer rc.mu.RUnlock()
	return rc.size
}

type recordingWriter struct {
	gin.ResponseWriter
	body     bytes.Buffer
	overflow bool
}

func (w *recordingWriter) keep(n int) bool {
	if w.overflow {
		return false
	}
	if w.body.Len()+n > rejectMaxBodyBytes {
		w.overflow = true
		w.body.Reset()
		return false
	}
	return true
}

func (w *recordingWriter) Write(b []byte) (int, error) {
	if w.keep(len(b)) {
		w.body.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

func (w *recordingWriter) WriteString(s string) (int, error) {
	if w.keep(len(s)) {
		w.body.WriteString(s)
	}
	return w.ResponseWriter.WriteString(s)
}

func recordableContentType(before, after http.Header) (string, bool) {
	for k, v := range after {
		if k == "Content-Type" {
			continue
		}
		if old, ok := before[k]; !ok || !equalValues(old, v) {
			return "", false
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			return "", false
		}
	}
	return after.Get("Content-Type"), true
}

func equalValues(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
