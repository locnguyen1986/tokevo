package requestprompt

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strconv"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/people/organization"
)

type Capture struct {
	EventID        string
	OrganizationID uint
	UserID         uint
	SessionRowID   string
	OccurredAt     time.Time
	Prompt         string
}

type Store interface {
	StagePrompts(ctx context.Context, captures []Capture) error
}

type FeatureChecker interface {
	FeatureEnabled(ctx context.Context, orgID uint, key string) (bool, error)
}

const (
	switchTTL      = time.Minute
	maxInFlight    = 32
	writeTimeout   = 5 * time.Second
	seenGeneration = 1 << 16
)

type Service struct {
	store Store
	orgs  FeatureChecker
	log   zerolog.Logger
	now   func() time.Time
	slots chan struct{}

	mu       sync.Mutex
	switches map[uint]switchEntry

	seenMu sync.Mutex
	seen   map[string]struct{}
	older  map[string]struct{}
}

type switchEntry struct {
	on      bool
	expires time.Time
}

func NewService(store Store, orgs FeatureChecker, log zerolog.Logger) *Service {
	return &Service{store: store, orgs: orgs, log: log, now: time.Now,
		slots: make(chan struct{}, maxInFlight), switches: map[uint]switchEntry{},
		seen: map[string]struct{}{}, older: map[string]struct{}{}}
}

func (s *Service) Available() bool {
	return s != nil && s.store != nil && s.orgs != nil
}

func (s *Service) Enabled(ctx context.Context, orgID uint) bool {
	if !s.Available() || orgID == 0 {
		return false
	}
	now := s.now()
	s.mu.Lock()
	e, ok := s.switches[orgID]
	s.mu.Unlock()
	if ok && now.Before(e.expires) {
		return e.on
	}
	on, err := s.orgs.FeatureEnabled(ctx, orgID, organization.FeatureInsightsPromptSummaries)
	if err != nil {
		return false
	}
	s.mu.Lock()
	s.switches[orgID] = switchEntry{on: on, expires: now.Add(switchTTL)}
	s.mu.Unlock()
	return on
}

func (s *Service) Stage(captures []Capture) {
	if !s.Available() || len(captures) == 0 {
		return
	}
	captures = s.unseen(captures)
	if len(captures) == 0 {
		return
	}
	select {
	case s.slots <- struct{}{}:
	default:
		s.forget(captures)
		s.log.Debug().Int("prompts", len(captures)).Msg("request prompt staging saturated; prompts dropped")
		return
	}
	go func() {
		defer func() { <-s.slots }()
		ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
		defer cancel()
		if err := s.store.StagePrompts(ctx, captures); err != nil {
			s.forget(captures)
			s.log.Warn().Err(err).Int("prompts", len(captures)).Msg("request prompt staging failed; prompts dropped")
		}
	}()
}

func (s *Service) unseen(captures []Capture) []Capture {
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	out := captures[:0:0]
	for _, c := range captures {
		_, inSeen := s.seen[c.EventID]
		_, inOlder := s.older[c.EventID]
		if inSeen || inOlder {
			continue
		}
		if len(s.seen) >= seenGeneration {
			s.older, s.seen = s.seen, make(map[string]struct{}, seenGeneration)
		}
		s.seen[c.EventID] = struct{}{}
		out = append(out, c)
	}
	return out
}

func (s *Service) forget(captures []Capture) {
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	for _, c := range captures {
		delete(s.seen, c.EventID)
		delete(s.older, c.EventID)
	}
}

func EventID(sessionRowID string, index int, text string) string {
	h := sha256.New()
	for _, field := range []string{"request-prompt/v1", sessionRowID, strconv.Itoa(index), text} {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(field)))
		h.Write(n[:])
		h.Write([]byte(field))
	}
	return hex.EncodeToString(h.Sum(nil))
}
