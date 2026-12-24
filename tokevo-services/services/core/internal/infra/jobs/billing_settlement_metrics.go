package jobs

import "time"

type SettlementMetrics interface {
	ChargeOutboxLag(pending int64, oldest time.Duration, deadLettered int64)

	UncertainBacklog(n int64)

	ReconcileState(inconsistent, undelivered int64)

	CyclePanic(loop string)

	BreakerWorkPending(n int64)
}

type noSettlementMetrics struct{}

func (noSettlementMetrics) ChargeOutboxLag(int64, time.Duration, int64) {}
func (noSettlementMetrics) UncertainBacklog(int64)                      {}
func (noSettlementMetrics) ReconcileState(int64, int64)                 {}
func (noSettlementMetrics) BreakerWorkPending(int64)                    {}
func (noSettlementMetrics) CyclePanic(string)                           {}

func settlementMetricsOr(m SettlementMetrics) SettlementMetrics {
	if m == nil {
		return noSettlementMetrics{}
	}
	return m
}
