package serviceauth

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	pkgdelegation "tokevo/contract/authz/delegation"
)

type SnapshotRevocation struct {
	load       func(context.Context) ([]string, error)
	refresh    time.Duration
	staleAfter time.Duration
	timeout    time.Duration
	now        func() time.Time

	mu       sync.RWMutex
	revoked  map[string]struct{}
	lastOK   time.Time
	lastErr  error
	stopOnce sync.Once
	stop     chan struct{}
	done     chan struct{}
}

type SnapshotRevocationConfig struct {
	Load       func(context.Context) ([]string, error)
	Refresh    time.Duration
	StaleAfter time.Duration
	Timeout    time.Duration

	now func() time.Time
}

func NewSnapshotRevocation(ctx context.Context, cfg SnapshotRevocationConfig) (*SnapshotRevocation, error) {
	if cfg.Load == nil {
		return nil, errors.New("serviceauth: SnapshotRevocation needs a Load function")
	}
	if cfg.Refresh <= 0 {
		cfg.Refresh = 2 * time.Second
	}
	if cfg.StaleAfter <= 0 {
		cfg.StaleAfter = 30 * time.Second
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 3 * time.Second
	}
	if cfg.StaleAfter <= cfg.Refresh {
		return nil, fmt.Errorf("serviceauth: StaleAfter (%s) must exceed Refresh (%s), or the snapshot is stale the moment it is built", cfg.StaleAfter, cfg.Refresh)
	}
	if cfg.now == nil {
		cfg.now = time.Now
	}

	s := &SnapshotRevocation{
		load:       cfg.Load,
		refresh:    cfg.Refresh,
		staleAfter: cfg.StaleAfter,
		timeout:    cfg.Timeout,
		now:        cfg.now,
		revoked:    map[string]struct{}{},
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
	}
	if err := s.reload(ctx); err != nil {
		return nil, fmt.Errorf("serviceauth: initial revocation load failed, refusing to start: %w", err)
	}
	return s, nil
}

func (s *SnapshotRevocation) Start() {
	go func() {
		defer close(s.done)
		t := time.NewTicker(s.refresh)
		defer t.Stop()
		for {
			select {
			case <-s.stop:
				return
			case <-t.C:
				_ = s.reload(context.Background())
			}
		}
	}()
}

func (s *SnapshotRevocation) Close() {
	s.stopOnce.Do(func() {
		close(s.stop)
		<-s.done
	})
}

func (s *SnapshotRevocation) reload(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	jtis, err := s.load(ctx)
	if err != nil {
		s.mu.Lock()
		s.lastErr = err
		s.mu.Unlock()
		return err
	}
	next := make(map[string]struct{}, len(jtis))
	for _, j := range jtis {
		if j != "" {
			next[j] = struct{}{}
		}
	}
	s.mu.Lock()
	s.revoked = next
	s.lastOK = s.now()
	s.lastErr = nil
	s.mu.Unlock()
	return nil
}

func (s *SnapshotRevocation) IsRevoked(jti string) (bool, error) {
	if jti == "" {
		return false, errors.New("serviceauth: empty jti")
	}
	s.mu.RLock()
	age := s.now().Sub(s.lastOK)
	_, revoked := s.revoked[jti]
	lastErr := s.lastErr
	s.mu.RUnlock()

	if revoked {
		return true, nil
	}
	if age > s.staleAfter {
		if lastErr != nil {
			return false, fmt.Errorf("%w: snapshot %s old: %w", pkgdelegation.ErrRevocationUnavailable, age.Truncate(time.Second), lastErr)
		}
		return false, fmt.Errorf("%w: snapshot %s old", pkgdelegation.ErrRevocationUnavailable, age.Truncate(time.Second))
	}
	return false, nil
}

func (s *SnapshotRevocation) Healthy() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.now().Sub(s.lastOK) <= s.staleAfter
}

var _ pkgdelegation.RevocationChecker = (*SnapshotRevocation)(nil)
