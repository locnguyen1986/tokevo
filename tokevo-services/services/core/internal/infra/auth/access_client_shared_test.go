package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Callers that join one request to auth keep their own patience and their own
// minimum version.
func TestAccessClientSharesOneFetchFairly(t *testing.T) {
	var hits, version atomic.Int64
	version.Store(7)
	arrived, release := make(chan struct{}, 4), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		answer := version.Load()
		arrived <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"scope_ids": []uint{10}, "rbac_version": answer})
	}))
	defer server.Close()
	client := newTestAccessClient(server.URL)
	ask := func(ctx context.Context, minVersion int64) <-chan error {
		done := make(chan error, 1)
		go func() {
			access, err := client.ScopeAccess(ctx, 42, "team", "team.board.read", minVersion)
			if err == nil && access.Version < minVersion {
				err = errors.New("answered with an older version")
			}
			done <- err
		}()
		return done
	}

	first, hangUp := context.WithCancel(context.Background())
	left := ask(first, 7)
	<-arrived
	joined := ask(context.Background(), 7)
	version.Store(8)
	newer := ask(context.Background(), 8) // a grant made after the request began
	time.Sleep(50 * time.Millisecond)     // let both join

	hangUp()
	if err := <-left; !errors.Is(err, context.Canceled) {
		t.Fatalf("the caller that hung up: %v", err)
	}
	close(release)
	if err := <-joined; err != nil {
		t.Fatalf("a caller that joined: %v", err)
	}
	if err := <-newer; err != nil {
		t.Fatalf("a caller with a newer version: %v", err)
	}
	if n := hits.Load(); n != 2 {
		t.Fatalf("%d requests, want 2", n)
	}
}
