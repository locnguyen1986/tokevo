package model

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"
)

type DiscoveredModel struct {
	ID                        uint
	ProviderID                uint
	UpstreamModelID           string
	Raw                       json.RawMessage
	ReportedPrice             *Pricing
	ReportedLimits            *TokenLimits
	SuggestedModelPublicID    *string
	ProviderModelID           *uint
	FirstSeenAt               time.Time
	LastSeenAt                time.Time
	IgnoredAt                 *time.Time
	AcknowledgedCostVersionID *uint
}

type InboxView string

const (
	InboxViewNew          InboxView = "new"
	InboxViewPriceChanged InboxView = "price_changed"
	InboxViewGone         InboxView = "gone"
)

func (v InboxView) Valid() bool {
	return v == InboxViewNew || v == InboxViewPriceChanged || v == InboxViewGone
}

const GoneAfterMissedSyncs = 2

type InboxRow struct {
	DiscoveredModel
	MissedSyncs      int
	PausedAt         *time.Time
	EffectiveCost    *CostVersion
	NewestSyncedCost *CostVersion
}

type DiscoveryRepository interface {
	Upsert(ctx context.Context, rows []DiscoveredModel) error
	ListByProvider(ctx context.Context, providerID uint) ([]DiscoveredModel, error)
	ListSightings(ctx context.Context, providerID uint, q SightingQuery) ([]DiscoveredModel, error)
	FindByID(ctx context.Context, id uint) (*DiscoveredModel, error)
	ListView(ctx context.Context, view InboxView, providerID *uint) ([]InboxRow, error)
	SetMapped(ctx context.Context, id, providerModelID uint) (bool, error)
	MapIfOpen(ctx context.Context, id, providerModelID uint) (bool, error)
	UnmapOffering(ctx context.Context, providerModelID uint) error
	SetIgnored(ctx context.Context, id uint) (bool, error)
	SetAcknowledgedCost(ctx context.Context, id, costVersionID uint) error
}

type SightingQuery struct {
	OfferingIDs []uint
	UpstreamIDs []string
	ModelKeys   []string
}

func (q SightingQuery) Empty() bool {
	return len(q.OfferingIDs) == 0 && len(q.UpstreamIDs) == 0 && len(q.ModelKeys) == 0
}

const MaxDiscoveredRawBytes = 65536

func CapDiscoveredRaw(providerID uint, upstreamModelID string, raw json.RawMessage, storedSize int) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	if !json.Valid(raw) {
		log.Warn().Uint("provider_id", providerID).Str("upstream_model_id", upstreamModelID).Int("bytes", len(raw)).
			Msg("model discovery: raw payload is not valid JSON; stored a marker instead")
		return json.RawMessage(fmt.Sprintf(`{"invalid_json":true,"bytes":%d}`, len(raw)))
	}
	if len(raw) > MaxDiscoveredRawBytes || storedSize > MaxDiscoveredRawBytes {
		log.Warn().Uint("provider_id", providerID).Str("upstream_model_id", upstreamModelID).
			Int("bytes", len(raw)).Int("stored_bytes", storedSize).
			Msg("model discovery: raw payload over the size cap; stored a marker instead")
		return json.RawMessage(fmt.Sprintf(`{"truncated":true,"bytes":%d}`, len(raw)))
	}
	return raw
}
