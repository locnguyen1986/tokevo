package shedlock

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	billingdatabase "tokevo/billing/internal/infrastructure/database"
	"tokevo/contract/dbutil"
)

const testDBEnv = "TOKEVO_BILLING_TEST_DB_DSN"

func newTestLock(t *testing.T, owner string) (*Lock, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv(testDBEnv)
	if dsn == "" {
		t.Skip(testDBEnv + " not set; skipping the DB-backed lease test")
	}
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	schema := "billing_lock_" + hex.EncodeToString(raw)
	ctx := context.Background()
	if err := billingdatabase.RunMigrations(ctx, billingdatabase.Config{DSN: dsn, Schema: schema}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	bound, berr := dbutil.WithSearchPath(dsn, schema)
	if berr != nil {
		t.Fatal(berr)
	}
	pool, err := pgxpool.New(ctx, bound)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		clean, cerr := pgxpool.New(context.Background(), dsn)
		if cerr != nil {
			return
		}
		defer clean.Close()
		_, _ = clean.Exec(context.Background(), fmt.Sprintf(`DROP SCHEMA IF EXISTS %q CASCADE`, schema))
	})
	l, err := New(pool, owner)
	if err != nil {
		t.Fatal(err)
	}
	return l, pool
}

var lockNow = time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)

func TestOnlyOneHolderAtATime(t *testing.T) {
	a, pool := newTestLock(t, "replica-a")
	b, err := New(pool, "replica-b")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	got, err := a.Acquire(ctx, "job", time.Minute, lockNow)
	if err != nil || !got {
		t.Fatalf("first acquire = (%v, %v), want (true, nil)", got, err)
	}
	got, err = b.Acquire(ctx, "job", time.Minute, lockNow)
	if err != nil {
		t.Fatalf("a contended acquire must not error: %v", err)
	}
	if got {
		t.Fatal("two replicas hold the same lease")
	}
	got, err = b.Acquire(ctx, "other-job", time.Minute, lockNow)
	if err != nil || !got {
		t.Fatalf("a different lease must be available: (%v, %v)", got, err)
	}
}

func TestExpiredLeaseIsReclaimable(t *testing.T) {
	a, pool := newTestLock(t, "doomed")
	b, _ := New(pool, "survivor")
	ctx := context.Background()

	if got, _ := a.Acquire(ctx, "job", 30*time.Second, lockNow); !got {
		t.Fatal("first acquire failed")
	}
	if got, _ := b.Acquire(ctx, "job", time.Minute, lockNow.Add(29*time.Second)); got {
		t.Fatal("a live lease was stolen")
	}
	if got, err := b.Acquire(ctx, "job", time.Minute, lockNow.Add(30*time.Second)); err != nil || !got {
		t.Fatalf("an expired lease must be reclaimable: (%v, %v)", got, err)
	}
	var owner string
	if err := pool.QueryRow(ctx, `SELECT locked_by FROM shedlock WHERE name = 'job'`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if owner != "survivor" {
		t.Errorf("locked_by = %q, want survivor", owner)
	}
}

func TestReleaseHoldsForAtLeastFor(t *testing.T) {
	a, pool := newTestLock(t, "replica-a")
	b, _ := New(pool, "replica-b")
	ctx := context.Background()

	if got, _ := a.Acquire(ctx, "job", time.Minute, lockNow); !got {
		t.Fatal("acquire failed")
	}
	finished := lockNow.Add(200 * time.Millisecond)
	if err := a.Release(ctx, "job", 30*time.Second, lockNow, finished); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.Acquire(ctx, "job", time.Minute, finished); got {
		t.Fatal("a released lease became immediately re-runnable; atLeastFor did nothing")
	}
	if got, err := b.Acquire(ctx, "job", time.Minute, lockNow.Add(30*time.Second)); err != nil || !got {
		t.Fatalf("the hold must lapse after atLeastFor: (%v, %v)", got, err)
	}
}

func TestReleaseOfALongRunningJobIsImmediate(t *testing.T) {
	a, pool := newTestLock(t, "replica-a")
	b, _ := New(pool, "replica-b")
	ctx := context.Background()

	if got, _ := a.Acquire(ctx, "job", 10*time.Minute, lockNow); !got {
		t.Fatal("acquire failed")
	}
	finished := lockNow.Add(5 * time.Minute)
	if err := a.Release(ctx, "job", 30*time.Second, lockNow, finished); err != nil {
		t.Fatal(err)
	}
	if got, err := b.Acquire(ctx, "job", time.Minute, finished); err != nil || !got {
		t.Fatalf("a long job's lease must be immediately available on release: (%v, %v)", got, err)
	}
}

func TestReleaseIsOwnershipChecked(t *testing.T) {
	a, pool := newTestLock(t, "stale")
	b, _ := New(pool, "current")
	ctx := context.Background()

	if got, _ := a.Acquire(ctx, "job", time.Second, lockNow); !got {
		t.Fatal("acquire failed")
	}
	takeover := lockNow.Add(time.Second)
	if got, _ := b.Acquire(ctx, "job", 10*time.Minute, takeover); !got {
		t.Fatal("takeover failed")
	}
	if err := a.Release(ctx, "job", time.Second, lockNow, takeover); err != nil {
		t.Fatal(err)
	}
	var third *Lock
	third, _ = New(pool, "opportunist")
	if got, _ := third.Acquire(ctx, "job", time.Minute, takeover.Add(time.Second)); got {
		t.Fatal("a stale release shortened the current holder's lease")
	}
}

func TestReleaseIsFencedToItsOwnAcquisition(t *testing.T) {
	a, pool := newTestLock(t, "same-host")
	ctx := context.Background()

	if got, _ := a.Acquire(ctx, "job", time.Second, lockNow); !got {
		t.Fatal("acquire failed")
	}
	retake := lockNow.Add(time.Second)
	if got, _ := a.Acquire(ctx, "job", 10*time.Minute, retake); !got {
		t.Fatal("re-acquire failed")
	}
	if err := a.Release(ctx, "job", time.Second, lockNow, retake); err != nil {
		t.Fatal(err)
	}

	other, err := New(pool, "another-host")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := other.Acquire(ctx, "job", time.Minute, retake.Add(time.Second)); got {
		t.Fatal("a stale release from the same host shortened the live lease")
	}
	if err := a.Release(ctx, "job", time.Second, retake, retake.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got, err := other.Acquire(ctx, "job", time.Minute, retake.Add(2*time.Minute)); err != nil || !got {
		t.Fatalf("the current holder's release must free the lease: (%v, %v)", got, err)
	}
}

func TestGuardedRunsExactlyOneOfManyRacers(t *testing.T) {
	_, pool := newTestLock(t, "unused")
	ctx := context.Background()
	now := func() time.Time { return lockNow }

	const racers = 6
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		ran     int
		errsOut []error
	)
	start := make(chan struct{})
	for i := 0; i < racers; i++ {
		l, err := New(pool, fmt.Sprintf("replica-%d", i))
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func(l *Lock) {
			defer wg.Done()
			<-start
			did, err := l.Guarded(ctx, "job", time.Minute, time.Minute, now, func(context.Context) error {
				mu.Lock()
				ran++
				mu.Unlock()
				return nil
			})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errsOut = append(errsOut, err)
			}
			_ = did
		}(l)
	}
	close(start)
	wg.Wait()

	for _, err := range errsOut {
		t.Errorf("a racer errored: %v", err)
	}
	if ran != 1 {
		t.Errorf("%d of %d racers ran the job, want exactly 1", ran, racers)
	}
}

func TestGuardedReturnsTheJobsError(t *testing.T) {
	l, pool := newTestLock(t, "replica")
	ctx := context.Background()
	now := func() time.Time { return lockNow }
	sentinel := errors.New("the job failed")

	ran, err := l.Guarded(ctx, "job", time.Minute, time.Second, now, func(context.Context) error {
		return sentinel
	})
	if !ran {
		t.Fatal("the job should have run")
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("Guarded swallowed the job's error: %v", err)
	}
	var until time.Time
	if err := pool.QueryRow(ctx, `SELECT lock_until FROM shedlock WHERE name = 'job'`).Scan(&until); err != nil {
		t.Fatal(err)
	}
	if !until.Equal(lockNow.Add(time.Second)) {
		t.Errorf("lock_until = %s, want the atLeastFor hold from acquisition", until)
	}
}

func TestGuardedReleasesEvenWhenTheContextIsCancelled(t *testing.T) {
	l, pool := newTestLock(t, "replica")
	now := func() time.Time { return lockNow }
	ctx, cancel := context.WithCancel(context.Background())

	ran, err := l.Guarded(ctx, "job", 10*time.Minute, time.Second, now, func(context.Context) error {
		cancel()
		return context.Canceled
	})
	if !ran {
		t.Fatal("the job should have run")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	var until time.Time
	if qerr := pool.QueryRow(context.Background(),
		`SELECT lock_until FROM shedlock WHERE name = 'job'`).Scan(&until); qerr != nil {
		t.Fatal(qerr)
	}
	if until.After(lockNow.Add(time.Minute)) {
		t.Errorf("lock_until = %s: the release used the cancelled context and the lease is still held", until)
	}
}

func TestNewRejectsAMissingPool(t *testing.T) {
	if _, err := New(nil, "x"); err == nil {
		t.Fatal("a nil pool must be refused")
	}
	l, _ := newTestLock(t, "")
	if l.Owner() == "" {
		t.Error("an empty owner must fall back to something identifiable")
	}
}

func TestAcquireValidatesItsArguments(t *testing.T) {
	l, _ := newTestLock(t, "replica")
	ctx := context.Background()
	if _, err := l.Acquire(ctx, "", time.Minute, lockNow); err == nil {
		t.Error("an empty lock name must be refused")
	}
	for _, d := range []time.Duration{0, -time.Minute} {
		if _, err := l.Acquire(ctx, "job", d, lockNow); err == nil {
			t.Errorf("a %s lease must be refused", d)
		}
	}
}
