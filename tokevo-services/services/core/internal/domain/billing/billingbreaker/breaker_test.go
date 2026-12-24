package billingbreaker_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billingbreaker"
	"tokevo/core/internal/domain/billing/billingroute"
)

type fakeStore struct {
	rows    map[string]billingbreaker.State
	getErr  error
	tripErr error
	gets    int
}

func newStore() *fakeStore { return &fakeStore{rows: map[string]billingbreaker.State{}} }

func (s *fakeStore) Trip(_ context.Context, k billingbreaker.Key, at time.Time, excess decimal.Decimal, reason string) (billingbreaker.State, error) {
	if s.tripErr != nil {
		return billingbreaker.State{}, s.tripErr
	}
	st, ok := s.rows[k.String()]
	if !ok {
		st = billingbreaker.State{
			Key: k, TrippedAt: at, LastOverageAt: at, Overages: 1,
			ExcessTotal: excess, Reason: reason,
		}
	} else {
		st.LastOverageAt = at
		st.Overages++
		st.ExcessTotal = st.ExcessTotal.Add(excess)
		st.ClearedAt, st.ClearedBy = nil, nil
	}
	s.rows[k.String()] = st
	return st, nil
}

func (s *fakeStore) Get(_ context.Context, k billingbreaker.Key) (billingbreaker.State, bool, error) {
	s.gets++
	if s.getErr != nil {
		return billingbreaker.State{}, false, s.getErr
	}
	st, ok := s.rows[k.String()]
	return st, ok, nil
}

func (s *fakeStore) ListTripped(_ context.Context, limit int) ([]billingbreaker.State, error) {
	var out []billingbreaker.State
	for _, st := range s.rows {
		if st.Tripped() {
			out = append(out, st)
		}
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (s *fakeStore) Clear(_ context.Context, k billingbreaker.Key, at time.Time, by string) (bool, error) {
	st, ok := s.rows[k.String()]
	if !ok || !st.Tripped() {
		return false, nil
	}
	st.ClearedAt, st.ClearedBy = &at, &by
	s.rows[k.String()] = st
	return true, nil
}

func mustTripped(t *testing.T, b *billingbreaker.Breaker, k billingbreaker.Key) bool {
	t.Helper()
	tripped, err := b.Tripped(context.Background(), k)
	require.NoError(t, err)
	return tripped
}

func key() billingbreaker.Key {
	return billingbreaker.Key{
		Producer:       billingroute.ProducerChatCompletions,
		Provider:       "anthropic",
		PricingVersion: "pv1-deadbeefdeadbeef",
	}
}

func newBreaker(store billingbreaker.Repository, now *time.Time) *billingbreaker.Breaker {
	clock := func() time.Time { return *now }
	return billingbreaker.New(store, clock, time.Nanosecond, zerolog.New(io.Discard))
}

func TestBreaker_FirstOverageTripsAndSubsequentAdmissionsAreRefused(t *testing.T) {
	now := time.Now()
	store := newStore()
	b := newBreaker(store, &now)
	ctx := context.Background()

	require.False(t, mustTripped(t, b, key()), "nothing is tripped before an overage")

	st, err := b.Trip(ctx, key(), decimal.RequireFromString("0.25"), "rated 1.25 over a 1.00 ceiling")
	require.NoError(t, err)
	require.True(t, st.Tripped())
	require.Equal(t, int64(1), st.Overages)

	now = now.Add(time.Millisecond)
	require.True(t, mustTripped(t, b, key()), "the triple must now fail closed")

	other := key()
	other.PricingVersion = "pv1-0000000000000000"
	require.False(t, mustTripped(t, b, other))

	otherProvider := key()
	otherProvider.Provider = "openai"
	require.False(t, mustTripped(t, b, otherProvider))
}

func TestBreaker_TrippedAtIsWriteOnce(t *testing.T) {
	now := time.Now()
	store := newStore()
	b := newBreaker(store, &now)
	ctx := context.Background()

	first, err := b.Trip(ctx, key(), decimal.RequireFromString("0.10"), "first")
	require.NoError(t, err)

	now = now.Add(time.Hour)
	second, err := b.Trip(ctx, key(), decimal.RequireFromString("0.40"), "second")
	require.NoError(t, err)

	require.True(t, first.TrippedAt.Equal(second.TrippedAt), "tripped_at must not move")
	require.True(t, second.LastOverageAt.After(first.LastOverageAt))
	require.Equal(t, int64(2), second.Overages)
	require.Equal(t, "0.5", second.ExcessTotal.String(), "the excesses accumulate")
	require.Equal(t, "first", second.Reason, "the first description is kept")
}

func TestBreaker_RefusesToTripOnANonPositiveExcess(t *testing.T) {
	now := time.Now()
	store := newStore()
	b := newBreaker(store, &now)
	ctx := context.Background()

	for _, excess := range []string{"0", "-0.01"} {
		_, err := b.Trip(ctx, key(), decimal.RequireFromString(excess), "under the ceiling")
		require.Error(t, err, "excess %s must not trip", excess)
		require.Contains(t, err.Error(), "AZ-28j")
	}
	require.False(t, mustTripped(t, b, key()))
	require.Empty(t, store.rows)
}

func TestBreaker_RefusesAPartialKey(t *testing.T) {
	now := time.Now()
	b := newBreaker(newStore(), &now)
	ctx := context.Background()

	for name, k := range map[string]billingbreaker.Key{
		"no producer":        {Provider: "anthropic", PricingVersion: "pv1-x"},
		"no provider":        {Producer: billingroute.ProducerChatCompletions, PricingVersion: "pv1-x"},
		"no pricing version": {Producer: billingroute.ProducerChatCompletions, Provider: "anthropic"},
		"blank provider":     {Producer: billingroute.ProducerChatCompletions, Provider: "  ", PricingVersion: "pv1-x"},
	} {
		_, err := b.Trip(ctx, k, decimal.RequireFromString("1"), "x")
		require.Errorf(t, err, "%s must be refused", name)
		require.True(t, errors.Is(err, billingbreaker.ErrIncompleteKey), "%s", name)

		_, err = b.Tripped(ctx, k)
		require.Errorf(t, err, "%s: querying a partial key must be an error", name)
		require.True(t, errors.Is(err, billingbreaker.ErrIncompleteKey), "%s", name)
	}
}

func TestBreaker_ClearRequiresAnActorAndKeepsTheRow(t *testing.T) {
	now := time.Now()
	store := newStore()
	b := newBreaker(store, &now)
	ctx := context.Background()

	_, err := b.Trip(ctx, key(), decimal.RequireFromString("0.25"), "overage")
	require.NoError(t, err)

	_, err = b.Clear(ctx, key(), "   ")
	require.Error(t, err, "an unattributed clear is a review nobody performed")

	now = now.Add(time.Millisecond)
	cleared, err := b.Clear(ctx, key(), "ops@example.com")
	require.NoError(t, err)
	require.True(t, cleared)

	now = now.Add(time.Millisecond)
	require.False(t, mustTripped(t, b, key()), "admissions resume after a review")
	require.Len(t, store.rows, 1, "the row is retained as the audit trail")

	cleared, err = b.Clear(ctx, key(), "ops@example.com")
	require.NoError(t, err)
	require.False(t, cleared)

	now = now.Add(time.Millisecond)
	st, err := b.Trip(ctx, key(), decimal.RequireFromString("0.05"), "again")
	require.NoError(t, err)
	require.True(t, st.Tripped())
}

func TestBreaker_AbsenceAdmitsButUnknownFailsClosed(t *testing.T) {
	ctx := context.Background()
	now := time.Now()

	unconfigured := billingbreaker.New(nil, func() time.Time { return now }, 0, zerolog.New(io.Discard))
	tripped, err := unconfigured.Tripped(ctx, key())
	require.NoError(t, err, "an unconfigured store is an absence of state, not an unknown")
	require.False(t, tripped)

	_, err = unconfigured.Trip(ctx, key(), decimal.RequireFromString("1"), "x")
	require.Error(t, err, "a trip with nowhere to go must be reported, not swallowed")

	broken := newStore()
	broken.getErr = errors.New("connection reset")
	b := newBreaker(broken, &now)

	_, err = b.Tripped(ctx, key())
	require.Error(t, err,
		"an unreadable breaker is UNKNOWN state, and the admission must fail closed")

	broken.tripErr = errors.New("connection reset")
	_, err = b.Trip(ctx, key(), decimal.RequireFromString("1"), "x")
	require.Error(t, err)
}

func TestBreaker_CachesTheAnswer(t *testing.T) {
	now := time.Now()
	store := newStore()
	b := billingbreaker.New(store, func() time.Time { return now }, time.Minute, zerolog.New(io.Discard))
	ctx := context.Background()

	for i := 0; i < 20; i++ {
		require.False(t, mustTripped(t, b, key()))
	}
	require.Equal(t, 1, store.gets, "20 admissions, one store read")

	now = now.Add(2 * time.Minute)
	require.False(t, mustTripped(t, b, key()))
	require.Equal(t, 2, store.gets)

	_, err := b.Trip(ctx, key(), decimal.RequireFromString("1"), "overage")
	require.NoError(t, err)
	require.True(t, mustTripped(t, b, key()))
	require.Equal(t, 2, store.gets, "the trip primed the cache, so no extra read")
}

func TestBreaker_ListTrippedIsTheOpsSurface(t *testing.T) {
	now := time.Now()
	store := newStore()
	b := newBreaker(store, &now)
	ctx := context.Background()

	_, err := b.Trip(ctx, key(), decimal.RequireFromString("0.25"), "overage")
	require.NoError(t, err)

	tripped, err := b.ListTripped(ctx, 0)
	require.NoError(t, err)
	require.Len(t, tripped, 1)
	require.Equal(t, key(), tripped[0].Key)

	now = now.Add(time.Millisecond)
	_, err = b.Clear(ctx, key(), "ops@example.com")
	require.NoError(t, err)

	tripped, err = b.ListTripped(ctx, 0)
	require.NoError(t, err)
	require.Empty(t, tripped, "a cleared breaker is history, not a live refusal")
}
