package billing

import (
	"context"
	"strconv"
	"time"
)

const (
	DisputeDiscoveryOverlap     = 24 * time.Hour
	DisputeDiscoveryWindowStart = 7 * 24 * time.Hour
	DisputeDiscoveryWindowFloor = time.Hour
)

type DiscoveredDispute struct {
	Facts     ProviderDisputeFacts
	UpdatedAt time.Time
}

type DisputeDiscovery struct {
	Disputes []DiscoveredDispute
	Failures []DisputeDiscoveryFailure
	Complete bool
	Pages    int
}

type DisputeDiscoveryFailure struct {
	DisputeID string
	Err       error
}

type DisputeDiscoverer interface {
	DiscoverDisputes(ctx context.Context, from, to time.Time) (DisputeDiscovery, error)
}

type DisputeDiscoveryWatermark struct {
	Provider   ProviderName
	UpdatedAt  time.Time
	Window     time.Duration
	AdvancedAt *time.Time
}

type DisputeDiscoveryStore interface {
	ReadDisputeDiscoveryWatermark(ctx context.Context, provider ProviderName) (DisputeDiscoveryWatermark, bool, error)
	PutDisputeDiscoveryWatermark(ctx context.Context, wm DisputeDiscoveryWatermark) error
}

const EventTypeDisputeDiscovered = "tokevo.dispute.discovered"

type DisputeDiscoveredPayload struct {
	DisputeID       string    `json:"dispute_id"`
	PaymentIntentID string    `json:"payment_intent_id,omitempty"`
	ChargeID        string    `json:"charge_id,omitempty"`
	Status          string    `json:"status,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
	Source          string    `json:"source"`
}

func DisputeDiscoveryEventID(provider ProviderName, disputeID string, updatedAt time.Time) string {
	return ProviderKey(provider, "discovery:"+disputeID+":"+strconv.FormatInt(updatedAt.UnixMilli(), 10))
}

type ReconcileCandidate struct {
	SessionID       string
	PaymentIntentID string
}

func (c ReconcileCandidate) Empty() bool { return c.SessionID == "" && c.PaymentIntentID == "" }

type BindProviderCustomerCommand struct {
	SubjectID  string
	Provider   ProviderName
	CustomerID string
	Actor      string
	OnBehalfOf string
	Reason     string
	Now        time.Time
}

type ProviderCustomerBinder interface {
	BindParkedProviderCustomer(ctx context.Context, cmd BindProviderCustomerCommand) error
}
