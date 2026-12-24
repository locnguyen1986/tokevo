package infrastructure

import (
	"fmt"
	"sync"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/infra/database/repository/limits/trafficlimitrepo"
)

type livePolicy struct {
	mu     sync.RWMutex
	raw    string
	parsed trafficlimit.Policy
}

func (l *livePolicy) get() trafficlimit.Policy {
	raw := ""
	if cfg := config.Runtime(); cfg != nil {
		raw = cfg.InferenceTrafficPolicy
	}

	l.mu.RLock()
	if raw == l.raw {
		p := l.parsed
		l.mu.RUnlock()
		return p
	}
	l.mu.RUnlock()

	parsed, err := trafficlimit.ParsePolicy(raw)
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.raw = raw
		return l.parsed
	}
	l.raw, l.parsed = raw, parsed
	return parsed
}

func ProvideTrafficLimit(db *gorm.DB, cfg *config.Config) (*trafficlimit.Service, error) {
	seed, err := trafficlimit.ParsePolicy(cfg.InferenceTrafficPolicy)
	if err != nil {
		return nil, fmt.Errorf("INFERENCE_TRAFFIC_POLICY: %w", err)
	}
	live := &livePolicy{raw: cfg.InferenceTrafficPolicy, parsed: seed}
	return trafficlimit.NewLive(trafficlimitrepo.New(db), live.get, uuid.NewString), nil
}
