package tokenusage

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

const (
	WasteFailed    = "failed"
	WasteCancelled = "cancelled"
	WasteRepeated  = "repeated"
	WasteCutShort  = "cut_short"

	WasteRepeatWindow   = 10 * time.Minute
	WasteRepeatMinInput = 1000
	WasteTopRows        = 10
	WasteTopSessions    = 20
)

// AnalyticsWaste is the spend of a window worth a look, because the request
// failed, was stopped, looks sent again, or was cut off. It is a place to
// look, not proof that the money was lost. A request is in one reason only.
type AnalyticsWaste struct {
	Period Period `json:"period"`
	// SpendUSD is the cost of every request in the window.
	SpendUSD decimal.Decimal `json:"spend_usd" swaggertype:"string" example:"120.5"`
	Requests int64           `json:"requests" example:"4812"`
	// WasteUSD is the sum of the reasons.
	WasteUSD      decimal.Decimal `json:"waste_usd" swaggertype:"string" example:"9.25"`
	WasteRequests int64           `json:"waste_requests" example:"61"`
	// Share is waste_usd ÷ spend_usd. Null without spend.
	Share *float64 `json:"share" example:"0.0768"`
	// Reasons always has the four reasons, in this order: failed, cancelled, repeated, cut_short.
	Reasons  []WasteRow `json:"reasons"`
	ByModel  []WasteRow `json:"by_model"`
	ByClient []WasteRow `json:"by_client"`
	// SessionsAvailable says whether this surface may name sessions.
	SessionsAvailable bool           `json:"sessions_available"`
	Sessions          []WasteSession `json:"sessions"`
}

type WasteRow struct {
	Key      string          `json:"key" example:"repeated"`
	Requests int64           `json:"requests"`
	CostUSD  decimal.Decimal `json:"cost_usd" swaggertype:"string"`
}

// WasteSession is a client session with waste in the window.
type WasteSession struct {
	// ClientSessionID is the id the client declared. It is a label.
	ClientSessionID string `json:"client_session_id"`
	ClientName      string `json:"client_name"`
	UserID          string `json:"user_id"`
	WasteRequests   int64  `json:"waste_requests"`
	// MainReason is the reason with the highest cost in this session.
	MainReason string          `json:"main_reason" example:"repeated"`
	WasteUSD   decimal.Decimal `json:"waste_usd" swaggertype:"string"`
	// SpendUSD is the cost of the whole session in the window.
	SpendUSD decimal.Decimal `json:"spend_usd" swaggertype:"string"`
	LastAt   time.Time       `json:"last_at"`
}

func (s *Service) GetAnalyticsWaste(ctx context.Context, q AnalyticsQuery, sessions bool) (*AnalyticsWaste, error) {
	out, err := s.repo.GetAnalyticsWaste(ctx, q, sessions)
	if err != nil {
		return nil, err
	}
	finalizeWaste(&out, sessions)
	out.Period = Period{StartDate: q.StartDate, EndDate: q.EndDate}
	return &out, nil
}

func finalizeWaste(w *AnalyticsWaste, sessions bool) {
	found := map[string]WasteRow{}
	for _, row := range w.Reasons {
		found[row.Key] = row
	}
	w.Reasons = make([]WasteRow, 0, 4)
	for _, key := range []string{WasteFailed, WasteCancelled, WasteRepeated, WasteCutShort} {
		row := found[key]
		row.Key = key
		w.Reasons = append(w.Reasons, row)
		w.WasteUSD = w.WasteUSD.Add(row.CostUSD)
		w.WasteRequests += row.Requests
	}
	if w.SpendUSD.IsPositive() {
		share, _ := w.WasteUSD.Div(w.SpendUSD).Round(6).Float64()
		w.Share = &share
	}
	if w.ByModel == nil {
		w.ByModel = []WasteRow{}
	}
	if w.ByClient == nil {
		w.ByClient = []WasteRow{}
	}
	w.SessionsAvailable = sessions
	if w.Sessions == nil {
		w.Sessions = []WasteSession{}
	}
}
