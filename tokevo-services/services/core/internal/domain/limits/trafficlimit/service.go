package trafficlimit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

type Limit struct {
	Concurrent int64 `json:"concurrent"`
	RPM        int64 `json:"rpm"`
	TPM        int64 `json:"tpm"`
}
type Policy struct {
	Organization Limit            `json:"organization"`
	User         Limit            `json:"user"`
	Team         Limit            `json:"team"`
	Key          Limit            `json:"key"`
	Provider     Limit            `json:"provider"`
	Account      Limit            `json:"account"`
	Overrides    map[string]Limit `json:"overrides"`
	Enforce      Enforcement      `json:"enforce"`
}

type Enforcement struct {
	DisableCooldown    bool `json:"disable_cooldown"`
	DisableConcurrency bool `json:"disable_concurrency"`
	DisableRate        bool `json:"disable_rate"`
}

const (
	MaxConcurrent = 1_000_000
	MaxRPM        = 10_000_000
	MaxTPM        = 1_000_000_000_000
	MaxOverrides  = 500
)

const (
	MinCooldown = time.Second
	MaxCooldown = 15 * time.Minute
)

func DefaultPolicy() Policy {
	return Policy{
		Organization: Limit{32, 600, 0},
		User:         Limit{8, 120, 0},
		Team:         Limit{16, 300, 0},
		Key:          Limit{4, 60, 0},
		Provider:     Limit{16, 600, 0},
		Account:      Limit{4, 60, 0},
	}
}

func ParsePolicy(raw string) (Policy, error) {
	p := DefaultPolicy()
	if strings.TrimSpace(raw) != "" {
		d := json.NewDecoder(strings.NewReader(raw))
		d.DisallowUnknownFields()
		if err := d.Decode(&p); err != nil {
			return p, err
		}
		var extra any
		if err := d.Decode(&extra); err != io.EOF {
			return p, fmt.Errorf("traffic policy must be one JSON object")
		}
	}
	for _, l := range append([]Limit{p.Organization, p.User, p.Team, p.Key, p.Provider, p.Account}, values(p.Overrides)...) {
		if l.Concurrent < 0 || l.RPM < 0 || l.TPM < 0 {
			return p, fmt.Errorf("traffic limits cannot be negative")
		}
		if l.Concurrent > MaxConcurrent {
			return p, fmt.Errorf("concurrent limit %d exceeds the maximum of %d", l.Concurrent, MaxConcurrent)
		}
		if l.RPM > MaxRPM {
			return p, fmt.Errorf("rpm limit %d exceeds the maximum of %d", l.RPM, MaxRPM)
		}
		if l.TPM > MaxTPM {
			return p, fmt.Errorf("tpm limit %d exceeds the maximum of %d", l.TPM, MaxTPM)
		}
	}
	for key := range p.Overrides {
		if len(key) > 256 || !strings.Contains(key, ":") {
			return p, fmt.Errorf("invalid traffic override key")
		}
	}
	if len(p.Overrides) > MaxOverrides {
		return p, fmt.Errorf("at most %d traffic overrides are allowed", MaxOverrides)
	}
	return p, nil
}
func values(m map[string]Limit) []Limit {
	out := make([]Limit, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

type Bucket struct {
	Key         string
	Limit       Limit
	Enforcement Enforcement
}

func (b Bucket) CountsTokens() bool { return b.Limit.TPM > 0 }

func (b Bucket) EnforcesTokenBound() bool {
	return !b.Enforcement.DisableRate && b.Limit.TPM > 0
}

type Refusal struct {
	Code       string
	RetryAfter int
}

func (r *Refusal) Error() string { return r.Code }

var ErrUnavailable = errors.New("traffic capacity unavailable")
var ErrUnbounded = errors.New("an explicit token bound is required by the traffic policy")

const LeaseTTL = 90 * time.Second

type Repository interface {
	Acquire(context.Context, string, []Bucket, int64, time.Duration) error
	Renew(context.Context, string, time.Duration) error
	Release(context.Context, string) error
	Cooldown(context.Context, []string, time.Duration) error
}
type Service struct {
	repo   Repository
	policy func() Policy
	newID  func() string
}

func New(repo Repository, policy Policy, newID func() string) *Service {
	return NewLive(repo, func() Policy { return policy }, newID)
}

func NewLive(repo Repository, source func() Policy, newID func() string) *Service {
	if source == nil {
		source = func() Policy { return DefaultPolicy() }
	}
	return &Service{repo: repo, policy: source, newID: newID}
}
func (s *Service) Bucket(kind, id string) Bucket {
	key := kind + ":" + id
	policy := s.policy()
	var l Limit
	switch kind {
	case "organization":
		l = policy.Organization
	case "user":
		l = policy.User
	case "team":
		l = policy.Team
	case "key":
		l = policy.Key
	case "provider":
		l = policy.Provider
	case "account":
		l = policy.Account
	}
	if override, ok := policy.Overrides[key]; ok {
		l = override
	}
	return Bucket{Key: key, Limit: l, Enforcement: policy.Enforce}
}
func (s *Service) Acquire(ctx context.Context, buckets []Bucket, tokens int64) (*Lease, error) {
	if s == nil {
		return nil, nil
	}
	for _, b := range buckets {
		if b.EnforcesTokenBound() && tokens < 0 {
			return nil, ErrUnbounded
		}
	}
	if tokens < 0 {
		tokens = 0
	}
	if tokens > 1_000_000_000 {
		return nil, ErrUnbounded
	}
	id := s.newID()
	dbctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := s.repo.Acquire(dbctx, id, buckets, tokens, LeaseTTL); err != nil {
		var r *Refusal
		if errors.As(err, &r) {
			return nil, r
		}
		return nil, ErrUnavailable
	}
	return &Lease{service: s, id: id}, nil
}

func ClampCooldown(d time.Duration) time.Duration {
	if d < MinCooldown {
		return MinCooldown
	}
	if d > MaxCooldown {
		return MaxCooldown
	}
	return d
}

func RefusalCode(err error) string {
	if errors.Is(err, ErrUnbounded) {
		return "traffic_token_bound_required"
	}
	var refusal *Refusal
	if errors.As(err, &refusal) {
		return refusal.Code
	}
	return "traffic_capacity_unavailable"
}

func (s *Service) Cooldown(ctx context.Context, buckets []Bucket, d time.Duration) error {
	if s == nil {
		return nil
	}
	d = ClampCooldown(d)
	keys := make([]string, len(buckets))
	for i, b := range buckets {
		keys[i] = b.Key
	}
	dbctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	return s.repo.Cooldown(dbctx, keys, d)
}

type Lease struct {
	service *Service
	id      string
	once    sync.Once
	stop    chan struct{}
	done    chan struct{}
}
type failureSignals struct{}

func DetachedContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	detached, cancel := context.WithCancel(context.WithoutCancel(ctx))
	go func() {
		select {
		case <-ctx.Done():
		case <-detached.Done():
			return
		}
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-timer.C:
			cancel()
		case <-detached.Done():
		}
	}()
	signals, _ := ctx.Value(failureSignals{}).([]<-chan struct{})
	for _, signal := range signals {
		go func(ch <-chan struct{}) {
			select {
			case <-ch:
				cancel()
			case <-detached.Done():
			}
		}(signal)
	}
	return detached, cancel
}

func (l *Lease) KeepAlive(ctx context.Context) (context.Context, context.CancelFunc) {
	failed := make(chan struct{})
	signals, _ := ctx.Value(failureSignals{}).([]<-chan struct{})
	signals = append(append([]<-chan struct{}(nil), signals...), failed)
	ctx = context.WithValue(ctx, failureSignals{}, signals)
	ctx, cancel := context.WithCancel(ctx)
	if l == nil {
		return ctx, cancel
	}
	l.stop = make(chan struct{})
	l.done = make(chan struct{})
	go func() { //nolint:gosec // G118: renewals must outlive the request context so a cancel cannot starve the lease
		defer close(l.done)
		tick := time.NewTicker(20 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-l.stop:
				return
			case <-tick.C:
				dbctx, done := context.WithTimeout(context.Background(), 3*time.Second)
				err := l.service.repo.Renew(dbctx, l.id, LeaseTTL)
				done()
				if err != nil {
					close(failed)
					cancel()
					return
				}
			}
		}
	}()
	return ctx, cancel
}
func (l *Lease) Release() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		if l.stop != nil {
			close(l.stop)
			<-l.done
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = l.service.repo.Release(ctx, l.id)
	})
}
