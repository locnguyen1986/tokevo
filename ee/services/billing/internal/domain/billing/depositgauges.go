package billing

import (
	"context"
	"time"
)

type DepositGaugeReader interface {
	DepositGauges(ctx context.Context) (DepositGaugeSnapshot, error)
}

type DepositGaugeSnapshot struct {
	Nonterminal     int
	OldestCreatedAt time.Time
	Parked          int
	OldestParkedAt  time.Time
}
