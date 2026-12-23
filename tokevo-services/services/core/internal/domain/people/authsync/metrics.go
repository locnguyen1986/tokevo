package authsync

import (
	"github.com/prometheus/client_golang/prometheus"
)

var (
	queueStalled = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "tokevo_auth_sync_queue_stalled",
		Help: "1 while the auth-sync outbox head event cannot be delivered (every event behind it is also blocked), 0 otherwise.",
	})

	stalledAgeSeconds = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "tokevo_auth_sync_stalled_event_age_seconds",
		Help: "Age of the blocked auth-sync head event, in seconds since it was enqueued. 0 when the queue is not stalled.",
	})

	eventsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_auth_sync_events_total",
		Help: "Auth-sync outbox events finalized, by outcome (sent, rejected).",
	}, []string{"outcome"})
)

func PrometheusCollectors() []prometheus.Collector {
	return []prometheus.Collector{
		queueStalled,
		stalledAgeSeconds,
		eventsTotal,
	}
}

func ObserveDispatch(result DispatchResult) {
	if !result.Ran {
		return
	}
	if result.Sent > 0 {
		eventsTotal.WithLabelValues("sent").Add(float64(result.Sent))
	}
	if result.Rejected > 0 {
		eventsTotal.WithLabelValues("rejected").Add(float64(result.Rejected))
	}
	if result.Stalled == nil {
		queueStalled.Set(0)
		stalledAgeSeconds.Set(0)
		return
	}
	queueStalled.Set(1)
	stalledAgeSeconds.Set(result.Stalled.Age.Seconds())
}
