package unknownmodel

import (
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	"tokevo/core/internal/domain/routing/inferencemetrics"
)

const SampleInterval = time.Minute

const MaxLoggedModelBytes = 128

const samplerMaxKeys = 4096

func Note(c *gin.Context, model string) {
	note(c, model, inferencemetrics.UnknownModelHandler)
}

func NoteReplayed(c *gin.Context, model string) {
	note(c, model, inferencemetrics.UnknownModelReplayed)
}

const notedKey = "tokevo.unknown_model_noted"

func Noted(c *gin.Context) bool { return c != nil && c.GetBool(notedKey) }

func note(c *gin.Context, model, answeredBy string) {
	inferencemetrics.ObserveReject(inferencemetrics.StageModel, inferencemetrics.CodeModelNotFound)
	path := ""
	if c != nil {
		c.Set(notedKey, true)
		path = c.FullPath()
	}
	inferencemetrics.ObserveUnknownModel(inferencemetrics.EndpointFamily(path), answeredBy)
	defaultSampler.record(c, path, model, answeredBy, time.Now())
}

var defaultSampler = newSampler(SampleInterval, samplerMaxKeys)

type samplerEntry struct {
	last       time.Time
	suppressed int
}

type sampler struct {
	interval time.Duration
	max      int
	mu       sync.Mutex
	entries  map[string]*samplerEntry
	emit     func(line logLine)
}

type logLine struct {
	Path          string
	Model         string
	ModelBytes    int
	OrgID         int64
	UserID        int64
	PrincipalType string
	APIKeyID      string
	AnsweredBy    string
	Suppressed    int
}

func newSampler(interval time.Duration, max int) *sampler {
	return &sampler{interval: interval, max: max, entries: map[string]*samplerEntry{}, emit: writeLog}
}

func (s *sampler) record(c *gin.Context, path, model, answeredBy string, now time.Time) {
	var principal contract.Principal
	if c != nil {
		if ar, ok := contract.AuthorizedRequestFromContext(c); ok {
			principal = ar.Principal
		}
	}
	key := "anonymous"
	switch {
	case principal.APIKeyID != "":
		key = "k:" + principal.APIKeyID
	case principal.ID > 0:
		key = "u:" + strconv.FormatInt(principal.ID, 10)
	}
	suppressed, ok := s.allow(key, now)
	if !ok {
		return
	}
	s.emit(logLine{
		Path:          path,
		Model:         Truncate(model, MaxLoggedModelBytes),
		ModelBytes:    len(model),
		OrgID:         principal.OrgID,
		UserID:        principal.ID,
		PrincipalType: string(principal.Type),
		APIKeyID:      principal.APIKeyID,
		AnsweredBy:    answeredBy,
		Suppressed:    suppressed,
	})
}

func (s *sampler) allow(key string, now time.Time) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[key]
	if ok && now.Sub(e.last) < s.interval && !now.Before(e.last) {
		e.suppressed++
		return 0, false
	}
	if !ok {
		if len(s.entries) >= s.max {
			s.evictLocked(now)
		}
		e = &samplerEntry{}
		s.entries[key] = e
	}
	suppressed := e.suppressed
	e.last, e.suppressed = now, 0
	return suppressed, true
}

func (s *sampler) evictLocked(now time.Time) {
	for k, e := range s.entries {
		if now.Sub(e.last) >= s.interval {
			delete(s.entries, k)
		}
	}
	if len(s.entries) >= s.max {
		s.entries = make(map[string]*samplerEntry, s.max)
	}
}

func writeLog(l logLine) {
	log.Warn().
		Str("path", l.Path).
		Str("model", l.Model).
		Int("model_bytes", l.ModelBytes).
		Int64("org_id", l.OrgID).
		Int64("user_id", l.UserID).
		Str("principal_type", l.PrincipalType).
		Str("api_key_id", l.APIKeyID).
		Str("answered_by", l.AnsweredBy).
		Int("suppressed_since_last", l.Suppressed).
		Msg("[inference] unknown model requested (sampled: at most one line per credential per minute)")
}

func Truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
