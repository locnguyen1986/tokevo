package creditgate

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/contract"
	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingceiling"
	"tokevo/core/internal/domain/billing/billingroute"
	"tokevo/core/internal/domain/billing/billingsettle"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/usage/analytics/pricing"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/handlers/inference/usagelimitguard"
	"tokevo/core/internal/infra/billing"
	middlewares "tokevo/core/internal/middleware"
)

type Deps struct {
	Coordinator *billingadmission.Coordinator

	Subjects billingadmission.SubjectResolver

	Catalog pricing.CatalogSource

	Enabled func() bool

	Authority func() bool

	Reserver billingadmission.LimitReserver

	Ceiling billingceiling.Config

	MaxImages   int64
	WebSearches int64

	MaxChoices int64

	Settler *billingsettle.Settler

	Usage          *usagetracking.Service
	PersistTimeout time.Duration

	Now func() time.Time
}

type Gate struct {
	deps Deps
	log  zerolog.Logger
}

func New(deps Deps, log zerolog.Logger) *Gate {
	if deps.Enabled == nil {
		deps.Enabled = func() bool { return false }
	}
	if deps.Authority == nil {
		deps.Authority = func() bool { return false }
	}
	if deps.MaxImages <= 0 {
		deps.MaxImages = 10
	}
	return &Gate{deps: deps, log: log.With().Str("component", "billing-credit-gate").Logger()}
}

type Request struct {
	Classification billingroute.Classification

	Dialect billingceiling.Dialect

	ModelKey string

	Catalog *pricing.Catalog

	Prices *OfferingPrices

	ProviderKey   string
	ProviderModel *string

	Units billingceiling.Units

	WebSearchEnabled bool

	RefuseChoicesAboveCap bool

	UnboundableReason string

	Limit billingadmission.LimitReserveRequest

	ClientRequestID *string

	ChargeExempt bool
}

type Ticket struct {
	ExecutionID uuid.UUID

	Decision billingadmission.Decision

	Quote billingceiling.Quote

	providerKey   string
	providerModel *string

	dialect billingceiling.Dialect
	units   billingceiling.Units

	servedSnapshot       []byte
	servedPricingVersion string

	shadow                bool
	shadowSnapshot        []byte
	shadowLegacySnapshot  []byte
	shadowProducerChanged bool
}

type shadowState struct {
	on              bool
	snapshot        []byte
	legacySnapshot  []byte
	producerChanged bool
}

func (s shadowState) carry(t Ticket, d billingceiling.Dialect) Ticket {
	if !s.on {
		return t
	}
	t.shadow, t.shadowSnapshot, t.shadowLegacySnapshot = true, s.snapshot, s.legacySnapshot
	t.shadowProducerChanged = s.producerChanged
	if t.dialect == "" {
		t.dialect = d
	}
	return t
}

func (t Ticket) RatingSnapshot() ([]byte, string) {
	if len(t.servedSnapshot) > 0 {
		return t.servedSnapshot, t.servedPricingVersion
	}
	return t.Quote.Snapshot, t.Quote.PricingVersion
}

func (t Ticket) Bypassed() bool { return t.Decision.Bypassed || t.Decision.Attempt == nil }

func (t Ticket) ReservationSettledByBilling() bool { return !t.Bypassed() }

func (t Ticket) ReservationGroupID() *string { return t.Decision.Limit.GroupID }

func (t Ticket) UsageExecutionID() *uuid.UUID {
	if t.ExecutionID == uuid.Nil {
		return nil
	}
	id := t.ExecutionID
	return &id
}

const ClientRequestIDHeader = "X-Client-Request-Id"

const maxClientRequestIDLen = 255

func clientRequestIDFrom(c *gin.Context) *string {
	if c == nil || c.Request == nil {
		return nil
	}
	v := strings.TrimSpace(c.GetHeader(ClientRequestIDHeader))
	if v == "" || len(v) > maxClientRequestIDLen {
		return nil
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return nil
		}
	}
	return &v
}

const GenerationIDHeader = "X-Tokevo-Execution-Id"

func publishGenerationID(c *gin.Context, t Ticket) {
	if c == nil || c.Writer == nil || c.Writer.Written() {
		return
	}
	if id := t.GenerationID(); id != "" {
		c.Writer.Header().Set(GenerationIDHeader, id)
	}
}

const (
	BudgetRemainingHeader = "X-Tokevo-Budget-Remaining"
	BudgetResetHeader     = "X-Tokevo-Budget-Reset"
)

func publishBudgetHeadroom(c *gin.Context, h *billingadmission.BudgetHeadroom) {
	if h == nil || c == nil || c.Writer == nil || c.Writer.Written() {
		return
	}
	c.Writer.Header().Set(BudgetRemainingHeader, h.RemainingUSD.StringFixed(6))
	if !h.ResetAt.IsZero() {
		c.Writer.Header().Set(BudgetResetHeader, h.ResetAt.UTC().Format(time.RFC3339))
	}
}

func (t Ticket) GenerationID() string {
	if t.ExecutionID == uuid.Nil {
		return ""
	}
	return t.ExecutionID.String()
}

func (t Ticket) ClampMaxOutputTokens() (int64, bool) {
	if t.Bypassed() || t.Quote.EffectiveMaxOutputTokens <= 0 {
		return 0, false
	}
	return t.Quote.EffectiveMaxOutputTokens, t.Quote.MustApplyMaxOutputTokens
}

func (t Ticket) ClampChoices() (int64, bool) {
	if t.Bypassed() || t.Quote.ChoicesPricedCount <= 0 {
		return 0, false
	}
	return t.Quote.ChoicesPricedCount, true
}

func (g *Gate) Admit(ctx context.Context, c *gin.Context, req Request) (Ticket, error) {
	req.Limit.TeamID = nil
	if c != nil && c.Request != nil {
		req.Limit.TeamID = usagetracking.PrincipalTeamID(c.Request.Context())
	}
	usagelimitguard.ApplyAgentTags(c, &req.Limit.Agent, &req.Limit.Tags, &req.Limit.MalformedTagKeys)
	ticket, err := g.admit(ctx, c, req)
	if err == nil {
		publishGenerationID(c, ticket)
		publishBudgetHeadroom(c, ticket.Decision.Limit.Headroom)
		return ticket, nil
	}
	if _, isRefusal := Refused(err); isRefusal {
		return Ticket{}, err
	}
	var breach *usagelimits.LimitExceededError
	if errors.As(err, &breach) {
		return Ticket{}, err
	}
	g.log.Error().Err(err).
		Str("producer", string(req.Classification.Producer)).
		Msg("admission failed for an infrastructure reason; answering 503 rather than letting " +
			"the producer's error ladder turn it into a success")
	return Ticket{}, &RefusalError{Refusal: lookup(billingadmission.CodeBillingUnavailable,
		"admission could not be completed: "+err.Error())}
}

func (g *Gate) admit(ctx context.Context, c *gin.Context, req Request) (Ticket, error) {
	if g == nil || g.deps.Coordinator == nil {
		return Ticket{
			ExecutionID: uuid.New(),
			Decision:    billingadmission.Decision{Proceed: true, Bypassed: true},
		}, nil
	}
	if req.Classification.Producer == "" {
		return Ticket{}, fmt.Errorf("creditgate: a gated request must carry its route " +
			"classification (AT-41)")
	}

	if req.ClientRequestID == nil {
		req.ClientRequestID = clientRequestIDFrom(c)
	}

	shadow := g.observeShadowAdmission(req)
	t, err := g.admitPriced(ctx, c, req)
	if err != nil {
		return t, err
	}
	return shadow.carry(t, req.Dialect), nil
}

func (g *Gate) admitPriced(ctx context.Context, c *gin.Context, req Request) (Ticket, error) {
	if req.ChargeExempt {
		if quote, err := g.quote(req); err == nil && quote.Boundable() {
			req.Limit.EstimatedCostUSD = &quote.Amount
		}
		req.Limit.OrgKey = true
		reserveStart := time.Now()
		t, err := g.bypass(ctx, req)
		observeLimitReserve(c, reserveStart, err)
		return t, err
	}

	if !g.deps.Enabled() {
		reserveStart := time.Now()
		t, err := g.bypass(ctx, req)
		observeLimitReserve(c, reserveStart, err)
		return t, err
	}

	quote, err := g.quote(req)
	catalogUnavailable := errors.Is(err, errCatalogUnavailable)
	if err != nil && !catalogUnavailable {
		return Ticket{}, err
	}
	if quote.Boundable() {
		req.Limit.EstimatedCostUSD = &quote.Amount
	}

	subject, credential, err := g.principal(ctx, c)
	if err != nil {
		return g.unattributable(ctx, req, quote, err)
	}

	authorizeStart := time.Now()
	dec, err := g.deps.Coordinator.Admit(ctx, billingadmission.AdmitRequest{
		BillingSubjectID:       subject,
		CredentialID:           credential,
		ClientRequestID:        req.ClientRequestID,
		Classification:         req.Classification,
		MaxAmount:              quote.Amount,
		CostIsBoundable:        quote.Boundable(),
		UnboundableReason:      quote.Problem,
		UnboundableIsTransient: catalogUnavailable,
		PricingVersion:         quote.PricingVersion,
		Limit:                  req.Limit,
		FreeModel:              quote.Free(),
		ProviderKey:            req.ProviderKey,
	})
	observeCreditAuthorize(c, authorizeStart, dec, err)
	if err != nil {
		return Ticket{}, err
	}
	switch {
	case dec.LimitExceeded():
		return Ticket{}, dec.Limit.Err
	case !dec.Proceed:
		if dec.Refusal != nil {
			g.log.Warn().Str("event", "billing_admission_refused").
				Str("request_id", middlewares.RequestIDFromContext(c)).
				Str("billing_subject_id", subject).Str("model", req.ModelKey).
				Str("code", dec.Refusal.Code).Str("reason", dec.Refusal.Detail).
				Msg("billing admission refused")
		}
		return Ticket{}, &RefusalError{Refusal: dec.Refusal}
	case dec.Bypassed:
		reserveStart := time.Now()
		t, err := g.reserveForBypass(ctx, req, dec.ExecutionID)
		observeLimitReserve(c, reserveStart, err)
		return t, err
	}

	return Ticket{
		ExecutionID:   dec.ExecutionID,
		Decision:      dec,
		Quote:         quote,
		providerKey:   req.ProviderKey,
		providerModel: req.ProviderModel,
		dialect:       req.Dialect,
		units:         quote.PricedUnits(),
	}, nil
}

func (g *Gate) bypass(ctx context.Context, req Request) (Ticket, error) {
	return g.reserveForBypass(ctx, req, g.deps.Coordinator.MintExecutionID())
}

func (g *Gate) reserveForBypass(ctx context.Context, req Request, executionID uuid.UUID) (Ticket, error) {
	t := Ticket{
		ExecutionID: executionID,
		Decision:    billingadmission.Decision{Proceed: true, Bypassed: true},
	}
	if g.deps.Reserver == nil {
		return t, nil
	}
	res, err := g.deps.Reserver.Reserve(ctx, req.Limit)
	if err != nil {
		return Ticket{}, err
	}
	if !res.Allowed {
		if res.Err != nil {
			return Ticket{}, res.Err
		}
		return Ticket{}, fmt.Errorf("creditgate: the usage-limit reservation was refused " +
			"without a typed reason")
	}
	t.Decision.Limit = res
	return t, nil
}

func (g *Gate) quote(req Request) (billingceiling.Quote, error) {
	cat, ok, err := g.catalogFor(req)
	var floor decimal.Decimal
	var ref *billingceiling.PriceRef
	if p := req.Prices; p != nil && p.Authoritative {
		floor = g.holdFloor(req, p.Holds)
		r := p.Ref
		ref = &r
	}
	return g.quoteCatalog(req, cat, ok, err, floor, ref, true)
}

func (g *Gate) holdFloor(req Request, holds []pricing.Catalog) decimal.Decimal {
	floor := decimal.Zero
	for _, hold := range holds {
		q, err := g.quoteCatalog(req, hold, hold.Priced(), nil, decimal.Zero, nil, false)
		if err == nil && q.Outcome == billingceiling.OutcomePriced && q.Amount.GreaterThan(floor) {
			floor = q.Amount
		}
	}
	return floor
}

func (g *Gate) shadowQuote(req Request) (hold, served billingceiling.Quote) {
	p := req.Prices
	ref := p.Ref
	served, _ = g.quoteCatalog(req, p.Catalog, p.Catalog.Priced(), nil, decimal.Zero, &ref, false)
	if p.Prospective == nil {
		hold, _ = g.quoteCatalog(req, p.Catalog, p.Catalog.Priced(), nil, g.holdFloor(req, p.Holds), &ref, false)
		return hold, served
	}
	hold, _ = g.quoteCatalog(req, *p.Prospective, p.Prospective.Priced(), nil, g.holdFloor(req, p.Holds), nil, false)
	return hold, served
}

func (g *Gate) observeShadowAdmission(req Request) shadowState {
	p := req.Prices
	if p == nil || p.Authoritative {
		return shadowState{}
	}
	legacy, err := g.quote(req)
	if err != nil {
		legacy = billingceiling.Quote{Outcome: billingceiling.OutcomeUnboundable}
	}
	hold, served := g.shadowQuote(req)
	observeShadowHold(legacy, hold)
	s := shadowState{on: true, producerChanged: p.ProducerChanged}
	if legacy.Boundable() {
		s.legacySnapshot = legacy.Snapshot
	}
	if served.Boundable() {
		s.snapshot = served.Snapshot
	}
	return s
}

func observeShadowHold(legacy, offering billingceiling.Quote) {
	switch {
	case legacy.Boundable() && offering.Boundable():
		inferencemetrics.ObservePriceShadowAmounts(inferencemetrics.PriceStageHold, legacy.Amount, offering.Amount)
	case legacy.Boundable():
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageHold, inferencemetrics.PriceResultOfferingUnpriced)
	case offering.Boundable():
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageHold, inferencemetrics.PriceResultLegacyUnpriced)
	default:
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageHold, inferencemetrics.PriceResultUnavailable)
	}
}

func (g *Gate) quoteCatalog(req Request, cat pricing.Catalog, ok bool, err error, floor decimal.Decimal, ref *billingceiling.PriceRef, logClamps bool) (billingceiling.Quote, error) {
	if err != nil {
		return billingceiling.Quote{
			Outcome:        billingceiling.OutcomeUnboundable,
			PricingVersion: billingceiling.PricingVersionOf(nil),
			Problem: "the price catalog could not be read, so the cost of this request " +
				"cannot be bounded",
		}, errCatalogUnavailable
	}
	if !ok {
		return billingceiling.Quote{
			Outcome:        billingceiling.OutcomeUnboundable,
			PricingVersion: billingceiling.PricingVersionOf(nil),
			Problem: fmt.Sprintf("model %q has no usable price in the catalog, so the cost of "+
				"this request cannot be bounded", req.ModelKey),
		}, nil
	}

	units := req.Units
	if units.Requests <= 0 {
		units.Requests = 1
	}
	if units.Choices <= 0 {
		units.Choices = 1
	}
	unboundable := req.UnboundableReason
	if g.deps.MaxChoices > 0 && units.Choices > g.deps.MaxChoices {
		if req.RefuseChoicesAboveCap {
			unboundable = fmt.Sprintf(
				"this request asks for %d completions and the configured per-request maximum "+
					"is %d; a byte-for-byte forwarded request cannot have its count reduced, so "+
					"it cannot be served at a bounded cost", units.Choices, g.deps.MaxChoices)
		} else {
			if logClamps {
				g.log.Warn().
					Int64("requested_choices", units.Choices).
					Int64("cap", g.deps.MaxChoices).
					Msg("clamping the completion count to the configured per-request cap; `n` " +
						"multiplies the billable output, so an unbounded count is an unbounded " +
						"cost (AZ-27)")
			}
			units.Choices = g.deps.MaxChoices
		}
	}
	if req.Dialect == billingceiling.DialectImages {
		if units.Images <= 0 {
			units.Images = 1
		}
		if units.Images > g.deps.MaxImages {
			if logClamps {
				g.log.Warn().
					Int64("requested_images", units.Images).
					Int64("cap", g.deps.MaxImages).
					Msg("clamping the image count to the configured per-request cap; an unbounded " +
						"count is an unbounded cost (AZ-27)")
			}
			units.Images = g.deps.MaxImages
		}
	}
	if req.WebSearchEnabled && units.WebSearches <= 0 && g.deps.WebSearches > 0 {
		units.WebSearches = g.deps.WebSearches
	}

	quote := billingceiling.Compute(billingceiling.Input{
		Dialect: req.Dialect,
		Catalog: billingceiling.Catalog{
			Lines:               cat.Lines,
			MaxCompletionTokens: cat.MaxCompletionTokens,
			ContextLength:       cat.ContextLength,
		},
		Units:     units,
		Config:    g.deps.Ceiling,
		HoldFloor: floor,
		Ref:       ref,
	})
	if unboundable != "" && quote.Outcome == billingceiling.OutcomePriced {
		quote = billingceiling.Quote{
			Outcome:        billingceiling.OutcomeUnboundable,
			PricingVersion: quote.PricingVersion,
			Snapshot:       quote.Snapshot,
			Problem:        unboundable,
		}
	}
	return quote, nil
}

func (g *Gate) catalogFor(req Request) (pricing.Catalog, bool, error) {
	if p := req.Prices; p != nil && p.Authoritative {
		return p.Catalog, p.Catalog.Priced(), nil
	}
	if req.Catalog != nil && req.Catalog.Priced() {
		return *req.Catalog, true, nil
	}
	if g.deps.Catalog == nil || req.ModelKey == "" {
		return pricing.Catalog{}, false, nil
	}
	return g.deps.Catalog.LookupCatalog(req.ModelKey)
}

func (g *Gate) principal(ctx context.Context, c *gin.Context) (subject, credential string, err error) {
	if c == nil {
		return "", "", fmt.Errorf("creditgate: no request context, so no verified principal")
	}
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok {
		return "", "", fmt.Errorf("creditgate: no verified principal on the request")
	}
	credential = credentialID(ar.Principal)
	if subject = strings.TrimSpace(ar.Principal.BillingSubjectID); subject != "" {
		return subject, credential, nil
	}
	return "", credential, g.unboundPayer(ctx, ar.Principal)
}

func (g *Gate) unboundPayer(_ context.Context, p contract.Principal) error {
	if p.OrgID > 0 {
		g.log.Warn().
			Str("event", "billing.payer_claim_absent").
			Str("principal", credentialID(p)).
			Int64("organization_id", p.OrgID).
			Msg("this principal carries a numeric organization but no signed billing-subject " +
				"claim, so it is not an admissible payer for that organization (auth emits an empty " +
				"subject when the active membership is gone). Paid requests are refused " +
				"principal_provisioning under AUTHORITY; core no longer derives the payer from the " +
				"numeric claim (BS-3/PB-8/PB-9)")
	}
	return fmt.Errorf("%w: the delegation token carries no %s claim",
		billing.ErrSubjectUnresolvable, billingcontract.ClaimBillingSubjectID)
}

func credentialID(p contract.Principal) string {
	t := string(p.Type)
	if t == "" {
		t = string(contract.PrincipalUnknown)
	}
	return t + ":" + strconv.FormatInt(p.ID, 10)
}

func (g *Gate) unattributable(ctx context.Context, req Request, quote billingceiling.Quote, cause error) (Ticket, error) {
	authority := g.deps.Authority()
	free := quote.Free()

	if !errors.Is(cause, billing.ErrSubjectUnresolvable) {
		g.log.Error().Err(cause).
			Str("producer", string(req.Classification.Producer)).
			Msg("no verified principal to resolve a billing subject from; refusing rather than " +
				"treating a missing identity as an unbound principal")
		return Ticket{}, &RefusalError{Refusal: lookup(billingadmission.CodeBillingUnavailable,
			"this request's billing subject could not be established")}
	}

	if !authority || free {
		g.log.Warn().Err(cause).
			Str("producer", string(req.Classification.Producer)).
			Bool("authority", authority).
			Bool("free_model", free).
			Msg("proceeding unbilled: this credential carries no billing subject, and the plan " +
				"§4.7 / PB-3 unbound-principal row admits it without an attempt row")
		return g.reserveForBypass(ctx, req, g.deps.Coordinator.MintExecutionID())
	}

	g.log.Warn().Err(cause).
		Str("producer", string(req.Classification.Producer)).
		Msg("refusing a paid request from a credential with no billing subject (A0 PP-2)")
	return Ticket{}, &RefusalError{Refusal: principalProvisioning(
		"this credential is not bound to a billing subject, so a paid request cannot be attributed")}
}

type ProviderCall func(ctx context.Context, requestKey uuid.UUID) error

func (g *Gate) Dispatch(ctx context.Context, t Ticket, fn ProviderCall) error {
	if fn == nil {
		return fmt.Errorf("creditgate: Dispatch needs a provider call")
	}
	if g == nil || g.deps.Coordinator == nil {
		return fn(ctx, uuid.New())
	}
	plan := billingadmission.ProviderPlan{
		ProviderKey:     t.providerKey,
		ProviderModel:   t.providerModel,
		PricingVersion:  t.Quote.PricingVersion,
		PricingSnapshot: t.Quote.Snapshot,
	}
	if plan.ProviderKey == "" {
		plan.ProviderKey = "unresolved"
	}
	return g.deps.Coordinator.Dispatch(ctx, t.Decision, plan,
		func(ctx context.Context, key billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			err := fn(ctx, key.Key)
			return billingadmission.ProviderContact{
				ProviderKey:   plan.ProviderKey,
				ProviderModel: plan.ProviderModel,
			}, err
		})
}

var ErrFallbackExceedsHold = errors.New(
	"creditgate: the fallback provider's ceiling exceeds the authorization the attempt holds, " +
		"so contacting it would exceed the hold")

func (g *Gate) DispatchFallback(
	ctx context.Context,
	t *Ticket,
	fallback FallbackPlan,
	fn ProviderCall,
) error {
	if fn == nil {
		return fmt.Errorf("creditgate: DispatchFallback needs a provider call")
	}
	if t == nil {
		return fmt.Errorf("creditgate: DispatchFallback needs the ticket it is falling back on")
	}
	if g == nil || g.deps.Coordinator == nil {
		return fn(ctx, uuid.New())
	}
	providerKey := fallback.ProviderKey
	if providerKey == "" {
		providerKey = t.providerKey
	}

	plan := billingadmission.ProviderPlan{
		ProviderKey:     providerKey,
		ProviderModel:   fallback.ProviderModel,
		PricingVersion:  t.Quote.PricingVersion,
		PricingSnapshot: t.Quote.Snapshot,
		Fallback:        true,
	}
	if !t.Bypassed() {
		if fallback.Catalog == nil || !fallback.Catalog.Priced() {
			return fmt.Errorf("%w: the fallback provider's catalog was not supplied, so its "+
				"cost cannot be compared against the hold", ErrFallbackExceedsHold)
		}
		quote := billingceiling.Compute(billingceiling.Input{
			Dialect: t.dialect,
			Catalog: billingceiling.Catalog{
				Lines:               fallback.Catalog.Lines,
				MaxCompletionTokens: fallback.Catalog.MaxCompletionTokens,
				ContextLength:       fallback.Catalog.ContextLength,
			},
			Units: t.units,
			Config: billingceiling.Config{
				InputSafetyBasisPoints: billingceiling.NoInputSafetyMargin,
			},
		})
		if !quote.Boundable() {
			return fmt.Errorf("%w: the fallback provider's cost cannot be bounded: %s",
				ErrFallbackExceedsHold, quote.Problem)
		}
		if held := t.Decision.Attempt.AuthorizedAmount; held != nil && quote.Amount.GreaterThan(*held) {
			g.log.Warn().
				Str("execution_id", t.ExecutionID.String()).
				Str("fallback_provider", providerKey).
				Str("fallback_ceiling", quote.Amount.String()).
				Str("authorized", held.String()).
				Msg("refusing the fallback: its ceiling exceeds the hold the attempt froze, so " +
					"contacting it would cost more than was authorized")
			return fmt.Errorf("%w: fallback ceiling %s against a hold of %s",
				ErrFallbackExceedsHold, quote.Amount, held)
		}
		plan.PricingVersion = quote.PricingVersion
		plan.PricingSnapshot = quote.Snapshot
	}

	t.servedSnapshot = plan.PricingSnapshot
	t.servedPricingVersion = plan.PricingVersion

	return g.deps.Coordinator.Dispatch(ctx, t.Decision, plan,
		func(ctx context.Context, key billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			err := fn(ctx, key.Key)
			return billingadmission.ProviderContact{
				ProviderKey:   providerKey,
				ProviderModel: fallback.ProviderModel,
			}, err
		})
}

type FallbackPlan struct {
	ProviderKey   string
	ProviderModel *string
	Catalog       *pricing.Catalog
}

func (g *Gate) AbandonBeforeDispatch(ctx context.Context, t Ticket, reason string) {
	if g == nil || g.deps.Coordinator == nil || t.Bypassed() {
		return
	}
	if err := g.deps.Coordinator.AbandonBeforeDispatch(ctx, t.Decision.Attempt,
		t.Decision.Limit, reason); err != nil && !errors.Is(err, context.Canceled) {
		g.log.Warn().Err(err).
			Str("execution_id", t.ExecutionID.String()).
			Str("reason", reason).
			Msg("could not compensate an admitted attempt that was never dispatched; the reaper " +
				"will pick it up from its pre-dispatch state")
	}
}
