package realtime

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingceiling"
	"tokevo/core/internal/domain/billing/billingroute"
	"tokevo/core/internal/domain/billing/billingsettle"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/price"
	"tokevo/core/internal/domain/catalog/pricesource"
	"tokevo/core/internal/domain/catalog/routingcost"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/handlers/inference/usagelimitguard"
	"tokevo/core/internal/handlers/inference/usagemeta"
)

const (
	sourceTurn          = "realtime"
	sourceTranscription = "realtime_transcribe"
	sourceSpeech        = "speech"
)

const outputSlack = 64

const fallbackInputBound = 128000

type pricedModel struct {
	key           string
	upstream      string
	providerModel *domainmodel.ProviderModel
	provider      *domainmodel.Provider
}

func (m pricedModel) providerName() string {
	if m.provider == nil {
		return ""
	}
	return m.provider.DisplayName
}

func (m pricedModel) contextBound() int64 {
	if pm := m.providerModel; pm != nil && pm.TokenLimits != nil && pm.TokenLimits.ContextLength > 0 {
		return int64(pm.TokenLimits.ContextLength)
	}
	return fallbackInputBound
}

func (m pricedModel) outputCap(configured int) int {
	limit := configured
	if pm := m.providerModel; pm != nil && pm.TokenLimits != nil && pm.TokenLimits.MaxCompletionTokens > outputSlack {
		if max := pm.TokenLimits.MaxCompletionTokens - outputSlack; limit > max {
			limit = max
		}
	}
	if limit < 1 {
		limit = 1
	}
	return limit
}

type meter struct {
	c         *gin.Context
	gate      *creditgate.Gate
	limits    *usagelimits.Service
	userID    uint
	orgID     *uint
	sessionID string
	turnKind  billingroute.Producer
	observe   func(*ticket, settledUsage)
	refuse    func(creditgate.Request) error
	meta      *usagemeta.Meta
}

type ticket struct {
	m        *meter
	model    pricedModel
	source   string
	t        creditgate.Ticket
	estimate int64
	opened   time.Time

	mu          sync.Mutex
	done        bool
	dispatching chan struct{}
	dispatched  bool
}

const dispatchWait = 30 * time.Second

func (tk *ticket) awaitDispatch() bool {
	tk.mu.Lock()
	ch := tk.dispatching
	tk.mu.Unlock()
	if ch == nil {
		return false
	}
	select {
	case <-ch:
	case <-time.After(dispatchWait):
		log.Error().Str("session", tk.m.sessionID).Str("model", tk.model.key).
			Msg("[realtime] a dispatch did not return in time; settling the turn as dispatched")
		return true
	}
	return tk.dispatched
}

func (m *meter) openTurn(ctx context.Context, model pricedModel, outputCap int) (*ticket, error) {
	return m.openBoundedTurn(ctx, model, model.contextBound(), outputCap, sourceTurn)
}

func (m *meter) openBoundedTurn(ctx context.Context, model pricedModel, input int64, outputCap int, source string) (*ticket, error) {
	maxOut := int64(outputCap + outputSlack)
	req := creditgate.Request{
		Classification: billingroute.MustLookupProducer(m.turnKind),
		Dialect:        billingceiling.DialectRealtime,
		ModelKey:       model.key,
		Catalog:        creditgate.CatalogOf(model.providerModel, nil),
		ProviderKey:    model.providerName(),
		Units: billingceiling.Units{
			InputTokens:     input,
			MaxOutputTokens: &maxOut,
			Requests:        1,
		},
		Limit: m.limitRequest(model, source, input),
	}
	return m.open(ctx, model, source, req, input)
}

func (m *meter) openTranscription(ctx context.Context, model pricedModel, seconds int64) (*ticket, error) {
	if seconds < 1 {
		seconds = 1
	}
	req := creditgate.Request{
		Classification: billingroute.MustLookupProducer(billingroute.ProducerRealtimeTranscription),
		Dialect:        billingceiling.DialectTranscription,
		ModelKey:       model.key,
		Catalog:        creditgate.CatalogOf(model.providerModel, nil),
		ProviderKey:    model.providerName(),
		Units:          billingceiling.Units{AudioInputSeconds: seconds, Requests: 1},
		Limit:          m.limitRequest(model, sourceTranscription, 0),
	}
	return m.open(ctx, model, sourceTranscription, req, 0)
}

func observeRealtimeLegacy() {
	if pricesource.Current().Mode() == pricesource.Shadow {
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageHold, inferencemetrics.PriceResultRealtimeLegacy)
	}
}

func (m *meter) limitRequest(model pricedModel, source string, input int64) billingadmission.LimitReserveRequest {
	return billingadmission.LimitReserveRequest{
		UserID:             m.userID,
		OrganizationID:     m.orgID,
		Provider:           model.providerName(),
		Model:              strings.ToLower(model.key),
		Source:             source,
		EstimatedInputToks: input,
	}
}

func (m *meter) open(ctx context.Context, model pricedModel, source string, req creditgate.Request, estimate int64) (*ticket, error) {
	observeRealtimeLegacy()
	if m.refuse != nil {
		if err := m.refuse(req); err != nil {
			return nil, err
		}
	}
	t, err := m.gate.Admit(ctx, m.c, req)
	if err != nil {
		return nil, err
	}
	return &ticket{m: m, model: model, source: source, t: t, estimate: estimate, opened: time.Now()}, nil
}

func (tk *ticket) dispatch(ctx context.Context, send func() error) error {
	ch := make(chan struct{})
	tk.mu.Lock()
	tk.dispatching = ch
	tk.mu.Unlock()
	err := tk.m.gate.Dispatch(ctx, tk.t, func(context.Context, uuid.UUID) error { return send() })
	tk.dispatched = err == nil
	close(ch)
	return err
}

type settledUsage struct {
	known   bool
	turn    turnUsage
	seconds int64
	outcome billingsettle.Outcome
	status  string
	reason  string
}

func (tk *ticket) settle(ctx context.Context, u settledUsage) {
	if tk == nil || !tk.claimDone() {
		return
	}
	if tk.m.observe != nil {
		tk.m.observe(tk, u)
	}
	if !tk.awaitDispatch() {
		tk.abandonLocked(ctx, "the generation was never started upstream")
		return
	}
	event := tk.event(u)
	obs := creditgate.SettleOutcome{
		Outcome:         u.outcome,
		ServingProvider: tk.model.providerName(),
		UsageKnown:      u.known,
		Usage:           event,
	}
	if u.known {
		obs.PromptTokens = int(u.turn.TextInput)
		obs.CompletionTokens = int(u.turn.TextOutput)
		obs.CacheReadTokens = int(u.turn.TextCached)
		obs.AudioInputTokens = u.turn.AudioInput
		obs.AudioCacheReadTokens = u.turn.AudioCached
		obs.AudioOutputTokens = u.turn.AudioOutput
		obs.ImageInputTokens = u.turn.ImageInput
		obs.ImageCacheReadTokens = u.turn.ImageCached
		obs.AudioInputSeconds = u.seconds
	}
	report, err := tk.m.gate.Settle(ctx, tk.t, obs)
	if err != nil {
		log.Error().Err(err).Str("session", tk.m.sessionID).Str("model", tk.model.key).
			Msg("[realtime] could not settle the generation synchronously; the finalizer will resolve it")
	}
	if report.LimitSettled {
		return
	}
	group := tk.t.ReservationGroupID()
	if u.known {
		usagelimitguard.FinalizeActualGroup(context.WithoutCancel(ctx), tk.m.limits, group, event.TotalTokens, event.CostUSD)
		return
	}
	usagelimitguard.FinalizeGroup(context.WithoutCancel(ctx), tk.m.limits, group,
		usagelimits.Amount{Requests: 1, TotalTokens: tk.estimate})
}

func (tk *ticket) abandon(ctx context.Context, reason string) {
	if tk == nil || !tk.claimDone() {
		return
	}
	tk.abandonLocked(ctx, reason)
}

func (tk *ticket) claimDone() bool {
	tk.mu.Lock()
	defer tk.mu.Unlock()
	if tk.done {
		return false
	}
	tk.done = true
	return true
}

func (tk *ticket) abandonLocked(ctx context.Context, reason string) {
	bg := context.WithoutCancel(ctx)
	usagelimitguard.CancelGroup(bg, tk.m.limits, tk.t.ReservationGroupID())
	tk.m.gate.AbandonBeforeDispatch(bg, tk.t, reason)
}

func (tk *ticket) event(u settledUsage) usagetracking.UsageEvent {
	status := 200
	reported := u.known
	e := usagetracking.UsageEvent{
		UserID:           tk.m.userID,
		OrganizationID:   tk.m.orgID,
		Model:            tk.model.key,
		Provider:         tk.model.providerName(),
		RoutingTarget:    tk.model.upstream,
		Source:           tk.source,
		Stream:           true,
		ExecutionID:      tk.t.UsageExecutionID(),
		RecordTokenUsage: true,
		Status:           &status,
		UsageReported:    &reported,
		FinishReason:     u.status,
		TeamID:           usagetracking.PrincipalTeamID(tk.m.c.Request.Context()),
	}
	if u.reason != "" {
		e.FinishReason = u.reason
	}
	if !u.known && e.FinishReason == "" {
		e.FinishReason = "usage_not_reported"
	}
	if u.outcome == billingsettle.OutcomeProviderErrorAfterWork {
		e.ErrorClass = "upstream_error"
	}
	if u.outcome == billingsettle.OutcomeClientDisconnect {
		e.ErrorClass = "client_cancelled"
	}
	d := int(time.Since(tk.opened).Milliseconds())
	e.DurationMS = &d
	if u.known {
		e.InputTokens = int(u.turn.TextInput + u.turn.AudioInput + u.turn.ImageInput)
		e.CacheReadTokens = int(u.turn.TextCached + u.turn.AudioCached + u.turn.ImageCached)
		e.OutputTokens = int(u.turn.TextOutput + u.turn.AudioOutput)
		e.TotalTokens = e.InputTokens + e.CacheReadTokens + e.OutputTokens
		if cost, ok := rateLines(tk.model.providerModel, u); ok {
			e.CostUSD = cost
			e.HasExplicitCost = true
			e.ProviderCostUSD = &cost
		}
	}
	turnID := uuid.NewString()
	if e.ExecutionID != nil {
		turnID = e.ExecutionID.String()
	}
	e.RequestID = &turnID
	var meta usagemeta.Meta
	if tk.m.meta != nil {
		meta = *tk.m.meta
	} else if tk.m.c != nil {
		meta = usagemeta.Collect(tk.m.c)
	}
	meta.Apply(&e)
	if meta.RequestID != nil {
		e.UpstreamRequestID = usagemeta.UpstreamRequestID(nil, *meta.RequestID)
	}
	e.ClientSessionID = &tk.m.sessionID
	return e
}

func rateLines(pm *domainmodel.ProviderModel, u settledUsage) (decimal.Decimal, bool) {
	if pm == nil || len(pm.Pricing.Lines) == 0 {
		return decimal.Zero, false
	}
	q := routingcost.Calculate(price.Charged(pm.Pricing), price.Units{
		domainmodel.Per1KPromptTokens:         u.turn.TextInput,
		domainmodel.Per1KCacheReadTokens:      u.turn.TextCached,
		domainmodel.Per1KCompletionTokens:     u.turn.TextOutput,
		domainmodel.Per1KAudioInputTokens:     u.turn.AudioInput,
		domainmodel.Per1KAudioCacheReadTokens: u.turn.AudioCached,
		domainmodel.Per1KAudioOutputTokens:    u.turn.AudioOutput,
		domainmodel.Per1KImageInputTokens:     u.turn.ImageInput,
		domainmodel.Per1KImageCacheReadTokens: u.turn.ImageCached,
		domainmodel.Per1KAudioInputSeconds:    u.seconds,
	})
	if q.Completeness == "unknown" {
		return decimal.Zero, false
	}
	return q.Amount, true
}

func outcomeOf(status string) billingsettle.Outcome {
	switch status {
	case "failed":
		return billingsettle.OutcomeProviderErrorAfterWork
	case "cancelled":
		return billingsettle.OutcomeClientDisconnect
	default:
		return billingsettle.OutcomeProviderSuccess
	}
}
