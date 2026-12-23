package modelrouter

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type slowClassifier struct {
	latency   time.Duration
	answer    *Classification
	err       error
	ignoreCtx bool

	calls     atomic.Int64
	cancelled atomic.Int64
}

func (s *slowClassifier) Classify(ctx context.Context, _ ClassifyRequest) (*Classification, error) {
	s.calls.Add(1)
	if s.ignoreCtx {
		time.Sleep(s.latency)
	} else {
		select {
		case <-time.After(s.latency):
		case <-ctx.Done():
			s.cancelled.Add(1)
			return nil, ctx.Err()
		}
	}
	if s.err != nil {
		return nil, s.err
	}
	a := *s.answer
	return &a, nil
}

func burst(r *Router, n int, org uint, ask string) ([]time.Duration, []*Decision) {
	return staggered(r, n, 0, org, ask)
}

func staggered(r *Router, n int, gap time.Duration, org uint, ask string) ([]time.Duration, []*Decision) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	lat := make([]time.Duration, n)
	decisions := make([]*Decision, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			time.Sleep(time.Duration(i) * gap)
			t0 := time.Now()
			d, _ := r.Route(context.Background(), Request{Subject: Subject{OrganizationID: org, UserID: uint(i + 1)}, Dialect: DialectChat, Body: chatBody(ask)})
			lat[i] = time.Since(t0)
			decisions[i] = d
		}()
	}
	close(start)
	wg.Wait()
	return lat, decisions
}

func percentile(lat []time.Duration, p float64) time.Duration {
	s := append([]time.Duration(nil), lat...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[int(p*float64(len(s)-1))]
}

func BenchmarkRoute_ConcurrentIdenticalMisses(b *testing.B) {
	for _, n := range []int{1, 8, 32} {
		b.Run(fmt.Sprintf("burst=%d", n), func(b *testing.B) {
			var calls int64
			var all []time.Duration
			for i := 0; b.Loop(); i++ {
				cls := &slowClassifier{latency: 120 * time.Millisecond, answer: classified("balanced", 0.8)}
				r, _ := newTestRouter(validPolicy(), nil, resolverWith("mock/small", "mock/medium", "mock/large"), nil)
				r.classifier = cls
				lat, _ := burst(r, n, 7, fmt.Sprintf("write a function %d", i))
				calls += cls.calls.Load()
				all = append(all, lat...)
			}
			b.ReportMetric(float64(calls)/float64(b.N), "classifier_calls/burst")
			b.ReportMetric(float64(percentile(all, 0.5).Microseconds())/1000, "p50_ms")
			b.ReportMetric(float64(percentile(all, 0.95).Microseconds())/1000, "p95_ms")
		})
	}
}

func BenchmarkRoute_StaggeredIdenticalMisses(b *testing.B) {
	const n = 12
	var calls int64
	var all []time.Duration
	for i := 0; b.Loop(); i++ {
		cls := &slowClassifier{latency: 120 * time.Millisecond, answer: classified("balanced", 0.8)}
		r, _ := newTestRouter(validPolicy(), nil, resolverWith("mock/small", "mock/medium", "mock/large"), nil)
		r.classifier = cls
		lat, _ := staggered(r, n, 10*time.Millisecond, 7, fmt.Sprintf("write a function %d", i))
		calls += cls.calls.Load()
		all = append(all, lat...)
	}
	b.ReportMetric(float64(calls)/float64(b.N), "classifier_calls/burst")
	b.ReportMetric(float64(percentile(all, 0.5).Microseconds())/1000, "p50_ms")
	b.ReportMetric(float64(percentile(all, 0.95).Microseconds())/1000, "p95_ms")
}

func BenchmarkRoute_SlowClassifierBudget(b *testing.B) {
	var all []time.Duration
	for i := 0; b.Loop(); i++ {
		cls := &slowClassifier{latency: 3 * time.Second, ignoreCtx: true, answer: classified("fast", 0.9)}
		p := validPolicy()
		p.ClassifierTimeout = MinClassifierTimeout
		r, _ := newTestRouter(p, nil, resolverWith("mock/small", "mock/medium", "mock/large"), nil)
		r.classifier = cls
		lat, _ := burst(r, 1, 7, fmt.Sprintf("ask %d", i))
		all = append(all, lat...)
	}
	b.ReportMetric(float64(percentile(all, 0.5).Microseconds())/1000, "p50_ms")
	b.ReportMetric(float64(percentile(all, 0.95).Microseconds())/1000, "p95_ms")
}
