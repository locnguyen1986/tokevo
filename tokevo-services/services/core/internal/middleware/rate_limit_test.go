package middlewares

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestRateLimiterConsumesAndBlocks(t *testing.T) {
	rl := newRateLimiter(60)
	now := time.Now()

	for i := 0; i < 60; i++ {
		if rl.take("k", now) > 0 {
			t.Fatalf("request %d within burst was blocked", i+1)
		}
	}
	if wait := rl.take("k", now); wait != time.Second {
		t.Fatalf("a request past the burst waits %s, want 1s", wait)
	}
	if rl.take("k", now.Add(time.Second)) > 0 {
		t.Fatal("request after a 1s refill should be allowed")
	}
}

func TestRateLimiterSweepEvictsIdleFullBuckets(t *testing.T) {
	rl := newRateLimiter(60)
	now := time.Now()

	rl.take("active", now)
	rl.take("idle", now.Add(-10*time.Minute))

	if len(rl.buckets) != 2 {
		t.Fatalf("expected 2 buckets before sweep, got %d", len(rl.buckets))
	}

	rl.sweep(now, rateSweepInterval)

	if _, ok := rl.buckets["idle"]; ok {
		t.Error("idle, fully-refilled bucket should have been evicted")
	}
	if _, ok := rl.buckets["active"]; !ok {
		t.Error("recently-used bucket should have been kept")
	}
	if len(rl.buckets) != 1 {
		t.Fatalf("expected 1 bucket after sweep, got %d", len(rl.buckets))
	}
}

func TestRateLimiterSweepKeepsIdleDrainedBucket(t *testing.T) {
	rl := newRateLimiter(600)
	base := time.Now()

	for i := 0; i < 600; i++ {
		rl.take("k", base)
	}
	if rl.take("k", base) == 0 {
		t.Fatal("bucket should be drained")
	}

	rl.sweep(base.Add(10*time.Second), 5*time.Second)
	if _, ok := rl.buckets["k"]; !ok {
		t.Fatal("a drained (not-yet-refilled) bucket must not be evicted")
	}
}

func TestRateLimiterConcurrentAllowAndSweep(t *testing.T) {
	rl := newRateLimiter(1000)

	stop := make(chan struct{})
	var sweeper sync.WaitGroup
	sweeper.Add(1)
	go func() {
		defer sweeper.Done()
		for {
			select {
			case <-stop:
				return
			default:
				rl.sweep(time.Now(), time.Millisecond)
			}
		}
	}()

	var workers sync.WaitGroup
	for g := 0; g < 8; g++ {
		workers.Add(1)
		go func(id int) {
			defer workers.Done()
			for i := 0; i < 2000; i++ {
				rl.take(fmt.Sprintf("k%d-%d", id, i%64), time.Now())
			}
		}(g)
	}

	workers.Wait()
	close(stop)
	sweeper.Wait()
}
