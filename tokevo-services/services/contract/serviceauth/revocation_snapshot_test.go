package serviceauth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	pkgdelegation "tokevo/contract/authz/delegation"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newTestSnapshot(t *testing.T, clock *fakeClock, load func(context.Context) ([]string, error)) *SnapshotRevocation {
	t.Helper()
	s, err := NewSnapshotRevocation(context.Background(), SnapshotRevocationConfig{
		Load:       load,
		Refresh:    time.Second,
		StaleAfter: 10 * time.Second,
		now:        clock.now,
	})
	if err != nil {
		t.Fatalf("NewSnapshotRevocation: %v", err)
	}
	return s
}

func TestSnapshotAnswersFromTheLoadedSet(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	s := newTestSnapshot(t, clock, func(context.Context) ([]string, error) {
		return []string{"revoked-jti"}, nil
	})

	if revoked, err := s.IsRevoked("revoked-jti"); err != nil || !revoked {
		t.Fatalf("revoked jti: got (%v, %v), want (true, nil)", revoked, err)
	}
	if revoked, err := s.IsRevoked("some-other-jti"); err != nil || revoked {
		t.Fatalf("live jti: got (%v, %v), want (false, nil)", revoked, err)
	}
}

func TestFirstLoadFailureRefusesToStart(t *testing.T) {
	_, err := NewSnapshotRevocation(context.Background(), SnapshotRevocationConfig{
		Load: func(context.Context) ([]string, error) { return nil, errors.New("database is down") },
	})
	if err == nil {
		t.Fatal("a failed initial load must refuse to construct the checker")
	}
}

func TestStaleSnapshotFailsClosed(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	var fail bool
	var mu sync.Mutex
	s := newTestSnapshot(t, clock, func(context.Context) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			return nil, errors.New("database is down")
		}
		return nil, nil
	})

	if _, err := s.IsRevoked("j1"); err != nil {
		t.Fatalf("fresh snapshot: %v", err)
	}

	mu.Lock()
	fail = true
	mu.Unlock()
	clock.advance(11 * time.Second)
	_ = s.reload(context.Background())

	revoked, err := s.IsRevoked("j1")
	if err == nil {
		t.Fatal("a stale snapshot must not answer 'not revoked'")
	}
	if revoked {
		t.Fatal("the boolean must stay false; the error is what carries the refusal")
	}
	if !errors.Is(err, pkgdelegation.ErrRevocationUnavailable) {
		t.Fatalf("error must wrap ErrRevocationUnavailable so the verifier fails closed, got %v", err)
	}
}

func TestStaleSnapshotStillReportsKnownRevocations(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	s := newTestSnapshot(t, clock, func(context.Context) ([]string, error) {
		return []string{"revoked-jti"}, nil
	})
	clock.advance(time.Hour)

	if revoked, err := s.IsRevoked("revoked-jti"); err != nil || !revoked {
		t.Fatalf("stale snapshot, known revocation: got (%v, %v), want (true, nil)", revoked, err)
	}
}

func TestEmptyJTIIsRefused(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	s := newTestSnapshot(t, clock, func(context.Context) ([]string, error) { return nil, nil })
	if _, err := s.IsRevoked(""); err == nil {
		t.Fatal("an empty jti must be refused")
	}
}

func TestRecoveryClearsStaleness(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	var fail bool
	var mu sync.Mutex
	s := newTestSnapshot(t, clock, func(context.Context) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			return nil, errors.New("down")
		}
		return []string{"r1"}, nil
	})

	mu.Lock()
	fail = true
	mu.Unlock()
	clock.advance(11 * time.Second)
	_ = s.reload(context.Background())
	if _, err := s.IsRevoked("live"); err == nil {
		t.Fatal("expected the snapshot to be stale")
	}

	mu.Lock()
	fail = false
	mu.Unlock()
	if err := s.reload(context.Background()); err != nil {
		t.Fatalf("recovery reload: %v", err)
	}
	if _, err := s.IsRevoked("live"); err != nil {
		t.Fatalf("after recovery: %v", err)
	}
	if revoked, _ := s.IsRevoked("r1"); !revoked {
		t.Fatal("the recovered snapshot must carry the reloaded set")
	}
	if !s.Healthy() {
		t.Fatal("Healthy must report true once a refresh has succeeded")
	}
}

func TestRefreshMustBeShorterThanStaleness(t *testing.T) {
	_, err := NewSnapshotRevocation(context.Background(), SnapshotRevocationConfig{
		Load:       func(context.Context) ([]string, error) { return nil, nil },
		Refresh:    30 * time.Second,
		StaleAfter: 10 * time.Second,
	})
	if err == nil {
		t.Fatal("StaleAfter <= Refresh must be rejected at construction")
	}
}

func TestStartRefreshesInBackground(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	var mu sync.Mutex
	set := []string{}
	s, err := NewSnapshotRevocation(context.Background(), SnapshotRevocationConfig{
		Load: func(context.Context) ([]string, error) {
			mu.Lock()
			defer mu.Unlock()
			return append([]string(nil), set...), nil
		},
		Refresh:    5 * time.Millisecond,
		StaleAfter: time.Hour,
		now:        clock.now,
	})
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	s.Start()
	defer s.Close()

	mu.Lock()
	set = []string{"added-later"}
	mu.Unlock()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if revoked, _ := s.IsRevoked("added-later"); revoked {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("background refresh did not pick up the new revocation")
}
