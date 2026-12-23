package crontab

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// Intervals that do not divide an hour, and those over an hour, run at the
// distance they name.
func TestRunEveryKeepsTheInterval(t *testing.T) {
	for _, interval := range []time.Duration{time.Minute, 45 * time.Minute, 24 * time.Hour} {
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			ctx, cancel := context.WithTimeout(t.Context(), 3*interval+time.Second)
			defer cancel()
			var runs []time.Duration
			runEvery(ctx, interval, func() { runs = append(runs, time.Since(start)) })
			if len(runs) != 3 || runs[0] != interval || runs[1] != 2*interval || runs[2] != 3*interval {
				t.Fatalf("interval %s ran at %v", interval, runs)
			}
		})
	}
}
