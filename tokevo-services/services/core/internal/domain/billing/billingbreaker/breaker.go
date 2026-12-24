package billingbreaker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/billing/billingroute"
)

type Key struct {
	Producer billingroute.Producer

	Provider string

	PricingVersion string
}

func (k Key) Valid() bool {
	return k.Producer != "" && strings.TrimSpace(k.Provider) != "" && strings.TrimSpace(k.PricingVersion) != ""
}

func (k Key) String() string {
	return fmt.Sprintf("%s|%s|%s", k.Producer, k.Provider, k.PricingVersion)
}

var ErrIncompleteKey = errors.New(
	"billingbreaker: a breaker key needs a producer, a provider and a pricing version; a " +
		"partial key would either trip routes that were never mispriced or trip nothing at all")

type State struct {
	Key Key

	TrippedAt time.Time

	Overages int64

	LastOverageAt time.Time

	ExcessTotal decimal.Decimal

	Reason string

	ClearedAt *time.Time
	ClearedBy *string
}

func (s State) Tripped() bool { return !s.TrippedAt.IsZero() && s.ClearedAt == nil }

type Repository interface {
	Trip(ctx context.Context, k Key, at time.Time, excess decimal.Decimal, reason string) (State, error)

	Get(ctx context.Context, k Key) (State, bool, error)

	ListTripped(ctx context.Context, limit int) ([]State, error)

	Clear(ctx context.Context, k Key, at time.Time, by string) (bool, error)
}

type Breaker struct {
	repo  Repository
	clock func() time.Time
	ttl   time.Duration
	log   zerolog.Logger

	mu    sync.RWMutex
	cache map[Key]cacheEntry
}

type cacheEntry struct {
	tripped bool
	until   time.Time
}

const DefaultCacheTTL = 5 * time.Second

func New(repo Repository, clock func() time.Time, ttl time.Duration, log zerolog.Logger) *Breaker {
	if clock == nil {
		clock = time.Now
	}
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	return &Breaker{
		repo:  repo,
		clock: clock,
		ttl:   ttl,
		log:   log.With().Str("component", "billing-overage-breaker").Logger(),
		cache: map[Key]cacheEntry{},
	}
}

func (b *Breaker) Trip(ctx context.Context, k Key, excess decimal.Decimal, reason string) (State, error) {
	if b == nil || b.repo == nil {
		return State{}, fmt.Errorf("billingbreaker: no breaker store is configured, so the AZ-29 " +
			"trip cannot be recorded; a mispriced route would keep serving")
	}
	if !k.Valid() {
		return State{}, fmt.Errorf("%w: got %s", ErrIncompleteKey, k)
	}
	if !excess.IsPositive() {
		return State{}, fmt.Errorf(
			"billingbreaker: refusing to trip %s on a non-positive excess of %s; AZ-28j keys the "+
				"breaker on a genuine ceiling overage, and an under-ceiling record must trip nothing",
			k, excess)
	}
	now := b.clock()
	st, err := b.repo.Trip(ctx, k, now, excess, reason)
	if err != nil {
		return State{}, fmt.Errorf("billingbreaker: record the overage on %s: %w", k, err)
	}
	b.remember(k, st.Tripped(), now)
	b.log.Error().
		Str("event", TripEvent).
		Str("alert", "page").
		Str("producer", string(k.Producer)).
		Str("provider", k.Provider).
		Str("pricing_version", k.PricingVersion).
		Str("excess", excess.String()).
		Str("excess_total", st.ExcessTotal.String()).
		Int64("overages", st.Overages).
		Time("tripped_at", st.TrippedAt).
		Str("reason", reason).
		Msg("overage circuit breaker tripped: this pricing version is invalidated and subsequent " +
			"ENFORCED admissions on the triple fail closed until reviewed (AZ-29)")
	return st, nil
}

const TripEvent = "billing_overage_breaker_tripped"

func (b *Breaker) Tripped(ctx context.Context, k Key) (bool, error) {
	if b == nil || b.repo == nil {
		return false, nil
	}
	if !k.Valid() {
		return false, fmt.Errorf("%w: got %s", ErrIncompleteKey, k)
	}
	now := b.clock()
	b.mu.RLock()
	entry, ok := b.cache[k]
	b.mu.RUnlock()
	if ok && now.Before(entry.until) {
		return entry.tripped, nil
	}
	st, found, err := b.repo.Get(ctx, k)
	if err != nil {
		b.log.Error().Err(err).
			Str("producer", string(k.Producer)).
			Str("provider", k.Provider).
			Str("pricing_version", k.PricingVersion).
			Msg("could not read the overage breaker; failing the admission closed rather than " +
				"admitting against a pricing version that may be invalidated")
		return false, fmt.Errorf("billingbreaker: read %s: %w", k, err)
	}
	tripped := found && st.Tripped()
	b.remember(k, tripped, now)
	return tripped, nil
}

func (b *Breaker) Clear(ctx context.Context, k Key, by string) (bool, error) {
	if b == nil || b.repo == nil {
		return false, fmt.Errorf("billingbreaker: no breaker store is configured")
	}
	if !k.Valid() {
		return false, fmt.Errorf("%w: got %s", ErrIncompleteKey, k)
	}
	if strings.TrimSpace(by) == "" {
		return false, fmt.Errorf("billingbreaker: clearing a tripped breaker requires an actor; " +
			"an unattributed clear is a review nobody performed")
	}
	now := b.clock()
	cleared, err := b.repo.Clear(ctx, k, now, by)
	if err != nil {
		return false, fmt.Errorf("billingbreaker: clear %s: %w", k, err)
	}
	if cleared {
		b.remember(k, false, now)
		b.log.Warn().
			Str("producer", string(k.Producer)).
			Str("provider", k.Provider).
			Str("pricing_version", k.PricingVersion).
			Str("cleared_by", by).
			Msg("overage circuit breaker cleared by review; ENFORCED admissions on the triple resume")
	}
	return cleared, nil
}

func (b *Breaker) ListTripped(ctx context.Context, limit int) ([]State, error) {
	if b == nil || b.repo == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 100
	}
	return b.repo.ListTripped(ctx, limit)
}

func (b *Breaker) Invalidate() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.cache = map[Key]cacheEntry{}
	b.mu.Unlock()
}

func (b *Breaker) remember(k Key, tripped bool, now time.Time) {
	b.mu.Lock()
	if b.cache == nil {
		b.cache = map[Key]cacheEntry{}
	}
	b.cache[k] = cacheEntry{tripped: tripped, until: now.Add(b.ttl)}
	b.mu.Unlock()
}
