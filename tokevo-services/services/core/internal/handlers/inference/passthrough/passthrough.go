package passthrough

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/shopspring/decimal"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingceiling"
	"tokevo/core/internal/domain/billing/billingroute"
	"tokevo/core/internal/domain/billing/billingsettle"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/price"
	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/credentialsource"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/handlers/inference/capturehook"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/handlers/inference/guardrailhook"
	"tokevo/core/internal/handlers/inference/requestprompthook"
	"tokevo/core/internal/handlers/inference/sessionroute"
	"tokevo/core/internal/handlers/inference/trafficguard"
	"tokevo/core/internal/handlers/inference/usagelimitguard"
	"tokevo/core/internal/handlers/inference/usagemeta"
	"tokevo/core/internal/infra/inference"
	middlewares "tokevo/core/internal/middleware"
)

type Forwarder interface {
	ForwardPassthrough(ctx context.Context, w http.ResponseWriter, req inference.PassthroughRequest) (int, *inference.PassthroughUsage, error)
}

type UsageRecorder func(status int, usage *inference.PassthroughUsage, ids UsageIdentity) bool

type UsageIdentity struct {
	Stream      bool
	ExecutionID *uuid.UUID

	ReservationGroupID *string

	CredentialSource string
	PoolCredentialID *int64

	ProviderPricing       *domainmodel.Pricing
	ShadowCostPricing     *domainmodel.Pricing
	ShadowCostUnavailable bool
	SellPricing           *domainmodel.Pricing
	Dialect               billingceiling.Dialect
	OrganizationID        *uint
	Gate                  *creditgate.Gate
	Ticket                creditgate.Ticket

	UpstreamModel string
	Source        string

	BYOK *BYOKMetering
}

type BYOKMetering struct {
	OrgCredentialID int64
	InternalPricing domainmodel.Pricing
	ListPricing     *domainmodel.Pricing
	PricingVersion  string
}

const orgKeyFallbackKey = "tokevo.byok.fallback"

func MarkOrgKeyFallback(c *gin.Context) {
	if c != nil {
		c.Set(orgKeyFallbackKey, true)
	}
}

func ResetOrgKeyFallback(c *gin.Context) {
	if c != nil {
		c.Set(orgKeyFallbackKey, false)
	}
}

func servedSource(c *gin.Context, cred *credentialsource.Credential) string {
	src := credentialsource.SourceOf(cred)
	if src == credentialsource.SourceProviderKey && c != nil && c.GetBool(orgKeyFallbackKey) {
		return string(credentialsource.SourceOrgKeyFallback)
	}
	return string(src)
}

func upstreamModelOf(adm Admission) string {
	if adm.UpstreamModel != "" {
		return adm.UpstreamModel
	}
	return adm.ModelKey
}

type Admission struct {
	Credential *credentialsource.Credential
	OnOutcome  func(status int, header http.Header, errorBody string)

	Gate *creditgate.Gate

	Limits *usagelimits.Service

	UserID         uint
	OrganizationID *uint

	ModelKey string

	ProviderModel *domainmodel.ProviderModel
	Provider      *domainmodel.Provider

	EstimatedInputTokens int64

	DeclaredMaxOutputTokens *int64

	Choices int64

	UnreadableCostField string

	RetryCredential func(status int, header http.Header, errorBody string) (*credentialsource.Credential, bool)

	AllowEmptyBody bool

	UpstreamModel string

	EnsureStreamUsage bool

	Classification *billingroute.Classification
	Source         string

	BYOK               *BYOKMetering
	AbandonOnRejection func(status int) bool
	RecordAbandoned    bool

	Images    int64
	ImagesCap int64

	AudioSeconds   int64
	AudioUnbounded string

	Output inference.ResponseFilter

	RewriteBody func(raw []byte, upstreamModel string) ([]byte, error)

	Screen func(raw []byte) (screenable []byte, apply func(screened []byte) ([]byte, error))
}

type AbandonedError struct {
	Status    int
	ErrorBody string
}

func (e *AbandonedError) Error() string {
	return fmt.Sprintf("the forward was abandoned after upstream %d", e.Status)
}

func largerLimit(a, b *int64) *int64 {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	case *b > *a:
		return b
	default:
		return a
	}
}

func Forward(
	ctx context.Context,
	c *gin.Context,
	fwd Forwarder,
	provider *domainmodel.Provider,
	path string,
	record UsageRecorder,
	adm Admission,
) (bool, error) {
	if fwd == nil || provider == nil {
		return false, nil
	}
	if trafficguard.ExemptedAsUnknownModel(c) {
		log.Error().Str("provider", provider.DisplayName).Str("path", path).
			Msg("[passthrough] request exempted from traffic-guard as an unknown model reached a forward; refusing")
		inferencemetrics.ObserveReject(inferencemetrics.StageGuard, trafficlimit.RefusalCode(trafficguard.ErrUnknownModelForward))
		trafficguard.WriteError(c, trafficguard.ErrUnknownModelForward)
		return true, nil
	}

	raw, ok := middlewares.RawBody(c)
	if !ok && !adm.AllowEmptyBody {
		log.Warn().
			Str("provider", provider.DisplayName).
			Str("path", path).
			Msg("[passthrough] no raw body captured; nothing to forward")
		return false, nil
	}

	shape := shapeOf(c, raw)
	adm.DeclaredMaxOutputTokens = largerLimit(adm.DeclaredMaxOutputTokens, shape.MaxOutputTokens)
	adm.Choices = shape.Choices
	adm.UnreadableCostField = shape.Unreadable
	if shape.LookAlikeKey != "" {
		return true, platformerrors.NewError(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeValidation,
			"unknown field "+strconv.Quote(shape.LookAlikeKey)+": model, stream and stream_options are lower case", nil,
			"6b1f0c3e-8a72-4d59-9e34-d27c5a80f1b6")
	}
	if adm.EnsureStreamUsage && shape.StreamNotBoolean {
		return true, platformerrors.NewError(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeValidation,
			"stream must be a boolean", nil, "2c7e4f9a-5d13-4b86-a0e2-91c3d85b6f47")
	}
	c.Set(usagemeta.ClientSessionKey, usagemeta.BodySession(c, raw))

	screenInput, applyScreen := raw, func(screened []byte) ([]byte, error) { return screened, nil }
	if adm.Screen != nil {
		screenInput, applyScreen = adm.Screen(raw)
	}
	screenModel := shape.Model
	if screenModel == "" {
		screenModel = adm.ModelKey
	}
	screenStart := time.Now()
	guard := guardrailhook.Screen(c, capturehook.OrgOf(c, adm.OrganizationID), screenInput, path, screenModel)
	if guard.Handled {
		middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionGuardrailInput, inferencemetrics.OutcomeRejected, screenStart)
		return true, nil
	}
	middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionGuardrailInput, inferencemetrics.OutcomeOK, screenStart)
	if !bytes.Equal(guard.Body, screenInput) || adm.Screen == nil {
		protected, applyErr := applyScreen(guard.Body)
		if applyErr != nil {
			return true, platformerrors.NewError(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeValidation,
				"the screened request could not be applied to the body", applyErr, "d4b8e7c2-1a3f-4c5e-8b9d-2e6f7a8c9b0d")
		}
		raw = protected
	}
	requestprompthook.Observe(c, capturehook.OrgOf(c, adm.OrganizationID), adm.UserID, raw)
	outputFilter := adm.Output
	upstreamHeader := c.Request.Header
	if guard.Output != nil {
		outputFilter = inference.ChainFilters(adm.Output, guard.Output)
		upstreamHeader = upstreamHeader.Clone()
		upstreamHeader.Set("Accept-Encoding", "identity")
	}

	body := raw
	switch {
	case adm.RewriteBody != nil:
		if adm.UpstreamModel != "" {
			rewritten, rewriteErr := adm.RewriteBody(raw, adm.UpstreamModel)
			if rewriteErr != nil {
				return true, platformerrors.NewError(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeValidation,
					"request body could not be rewritten for the provider", rewriteErr, "a3c9f0e1-7b2d-4e8f-9a16-5d4c3b2a1f0e")
			}
			body = rewritten
		}
	case adm.UpstreamModel != "" || adm.EnsureStreamUsage:
		rewritten, rewriteErr := RewriteBody(raw, adm.UpstreamModel, adm.EnsureStreamUsage)
		if rewriteErr != nil {
			return true, platformerrors.NewError(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeValidation,
				"request body must be a single JSON object", rewriteErr, "6f1c2d3e-4a5b-4c6d-8e9f-0a1b2c3d4e5f")
		}
		body = rewritten
	}

	var capacityLease *trafficlimit.Lease
	tokens := trafficguard.ReservationFor(c, path, raw, body)
	if limiter, ok := fwd.(interface {
		ReservePassthrough(context.Context, *domainmodel.Provider, *credentialsource.Credential, int64, string) (*credentialsource.Credential, *trafficlimit.Lease, error)
	}); ok {
		var capacityErr error
		capacityStart := time.Now()
		adm.Credential, capacityLease, capacityErr = limiter.ReservePassthrough(ctx, provider, adm.Credential, tokens, upstreamModelOf(adm))
		middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionProviderCapacity, trafficguard.CapacityOutcome(capacityErr), capacityStart)
		if capacityErr != nil {
			if adm.AbandonOnRejection != nil && adm.AbandonOnRejection(http.StatusTooManyRequests) {
				return true, &AbandonedError{Status: http.StatusTooManyRequests}
			}
			inferencemetrics.ObserveReject(inferencemetrics.StageCooldown, trafficlimit.RefusalCode(capacityErr))
			trafficguard.WriteError(c, capacityErr)
			return true, nil
		}
		defer capacityLease.Release()
	}
	ticket, admitErr := admitForward(ctx, c, path, adm, body)
	if admitErr != nil {
		return true, admitErr
	}

	upstreamReached := false
	usageRecorded := false
	defer func() {
		if usageRecorded {
			return
		}
		group := ticket.ReservationGroupID()
		switch reservationExitFor(ticket, upstreamReached) {
		case reservationCancelled:
		case reservationLeftToSettlement:
			return
		case reservationFinalizedAtEstimate:
			usagelimitguard.FinalizeGroup(context.Background(), adm.Limits, group,
				usagelimits.Amount{Requests: 1, TotalTokens: adm.EstimatedInputTokens})
			return
		}
		usagelimitguard.CancelGroup(context.Background(), adm.Limits, group)
		adm.Gate.AbandonBeforeDispatch(context.Background(), ticket,
			"the passthrough forward was never issued")
	}()

	var (
		status int
		usage  *inference.PassthroughUsage
	)
	pending := capturehook.Begin(c, capturehook.OrgOf(c, adm.OrganizationID), shape.Model, adm.UpstreamModel)
	defer pending.Release()
	dispatchStart := time.Now()
	dispatched := false
	err := dispatch(ctx, adm, ticket, func(ctx context.Context) error {
		if !dispatched {
			dispatched = true
			if adm.Gate != nil {
				middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionBillingDispatch, inferencemetrics.OutcomeOK, dispatchStart)
			}
			middlewares.ObserveAdmissionDispatch(c)
		}
		var callErr error
		status, usage, callErr = fwd.ForwardPassthrough(ctx, c.Writer, inference.PassthroughRequest{
			Provider:        provider,
			CapacityLease:   capacityLease,
			CapacityTokens:  tokens,
			Path:            path,
			Body:            body,
			Header:          upstreamHeader,
			Method:          c.Request.Method,
			Credential:      adm.Credential,
			Model:           upstreamModelOf(adm),
			ResponseHeader:  executionHeader(ticket),
			RetryCredential: adm.RetryCredential,
			CaptureBody:     pending.CaptureBytes(),
			Stream:          shape.Stream,
			SessionKey:      sessionroute.EndpointKey(c),

			AbandonOnRejection: adm.AbandonOnRejection,
			Output:             outputFilter,
			OnUsage: func(u inference.PassthroughUsage) {
				adm.Gate.RecordProgress(ctx, ticket, creditgate.SettleOutcome{
					UsageKnown:   true,
					PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens,
					CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens, CacheWrite1hTokens: u.CacheWrite1hTokens,
				})
			},
		})
		upstreamReached = callErr == nil
		return callErr
	})
	if !dispatched && err != nil && adm.Gate != nil {
		middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionBillingDispatch, inferencemetrics.OutcomeError, dispatchStart)
	}
	recordAbandoned := func(status int, errorBody string) {
		if !adm.RecordAbandoned || record == nil {
			return
		}
		usageRecorded = record(status, &inference.PassthroughUsage{
			DurationMs: int(time.Since(dispatchStart).Milliseconds()),
			ErrorClass: "fallback",
			ErrorBody:  errorBody,
		}, UsageIdentity{
			Stream:                shape.Stream,
			ExecutionID:           ticket.UsageExecutionID(),
			CredentialSource:      servedSource(c, adm.Credential),
			PoolCredentialID:      poolCredentialID(adm.Credential),
			OrganizationID:        adm.OrganizationID,
			ProviderPricing:       providerPricingOf(adm.ProviderModel),
			ShadowCostPricing:     shadowCostOf(adm.ProviderModel),
			ShadowCostUnavailable: shadowCostUnavailable(adm.ProviderModel),
			SellPricing:           sellPricingOf(adm.ProviderModel),
			Dialect:               costDialect(adm),
			ReservationGroupID:    ticket.ReservationGroupID(),
			Gate:                  adm.Gate,
			Ticket:                ticket,
			UpstreamModel:         adm.UpstreamModel,
			Source:                adm.Source,
		})
	}
	var abandoned *inference.AbandonedError
	if errors.As(err, &abandoned) {
		if adm.OnOutcome != nil {
			adm.OnOutcome(abandoned.Status, abandoned.Header, abandoned.ErrorBody)
		}
		recordAbandoned(abandoned.Status, abandoned.ErrorBody)
		return true, &AbandonedError{Status: abandoned.Status, ErrorBody: abandoned.ErrorBody}
	}
	var committed *inference.CommittedStreamError
	if err != nil && !errors.As(err, &committed) && c.Request.Context().Err() == nil && adm.AbandonOnRejection != nil && adm.AbandonOnRejection(http.StatusBadGateway) {
		log.Warn().Err(err).Str("provider", provider.DisplayName).Msg("[passthrough] forward failed; handing back for fallback")
		if adm.OnOutcome != nil {
			adm.OnOutcome(http.StatusBadGateway, nil, "")
		}
		recordAbandoned(http.StatusBadGateway, "")
		return true, &AbandonedError{Status: http.StatusBadGateway}
	}
	if err != nil {
		var committed *inference.CommittedStreamError
		streamStarted := errors.As(err, &committed)
		log.Error().Err(err).
			Str("provider", provider.DisplayName).
			Str("path", path).
			Bool("stream_started", streamStarted).
			Msg("[passthrough] forward failed")
		if !streamStarted {
			for name, values := range executionHeader(ticket) {
				for _, v := range values {
					c.Writer.Header().Set(name, v)
				}
			}
		}
		if record != nil {
			record(http.StatusBadGateway, &inference.PassthroughUsage{
				DurationMs: int(time.Since(dispatchStart).Milliseconds()),
			}, UsageIdentity{
				Stream:                shape.Stream,
				ExecutionID:           ticket.UsageExecutionID(),
				CredentialSource:      servedSource(c, adm.Credential),
				PoolCredentialID:      poolCredentialID(adm.Credential),
				OrganizationID:        adm.OrganizationID,
				UpstreamModel:         adm.UpstreamModel,
				Source:                adm.Source,
				ProviderPricing:       providerPricingOf(adm.ProviderModel),
				ShadowCostPricing:     shadowCostOf(adm.ProviderModel),
				ShadowCostUnavailable: shadowCostUnavailable(adm.ProviderModel),
				SellPricing:           sellPricingOf(adm.ProviderModel),
				Dialect:               costDialect(adm),
				BYOK:                  adm.BYOK,
			})
		}
		failed := usage
		if failed == nil {
			failed = &inference.PassthroughUsage{DurationMs: int(time.Since(dispatchStart).Milliseconds()), ErrorClass: "transport_error"}
		}
		pending.Finish(c, capturehook.Forward{Route: c.Request.URL.Path, Raw: raw, ForwardedModel: adm.UpstreamModel,
			IncludeUsageForced: adm.EnsureStreamUsage && shape.Stream, Status: status, Usage: captureUsage(failed),
			ExecutionID: ticket.UsageExecutionID(), Stream: shape.Stream, Provider: provider.DisplayName,
			CredentialSource: servedSource(c, adm.Credential)})
		if streamStarted {
			return true, nil
		}
		return true, &ForwardError{Cause: err}
	}

	served := adm.Credential
	if usage != nil && adm.RetryCredential != nil {
		served = usage.Credential
	}
	if adm.OnOutcome != nil && status > 0 {
		var hdr http.Header
		var errBody string
		if usage != nil {
			hdr = usage.ResponseHeader
			errBody = usage.ErrorBody
		}
		adm.OnOutcome(status, hdr, errBody)
	}
	if record != nil {
		usageRecorded = record(status, usage, UsageIdentity{
			Stream:                shape.Stream,
			ExecutionID:           ticket.UsageExecutionID(),
			CredentialSource:      servedSource(c, served),
			PoolCredentialID:      poolCredentialID(served),
			BYOK:                  adm.BYOK,
			OrganizationID:        adm.OrganizationID,
			ProviderPricing:       providerPricingOf(adm.ProviderModel),
			ShadowCostPricing:     shadowCostOf(adm.ProviderModel),
			ShadowCostUnavailable: shadowCostUnavailable(adm.ProviderModel),
			SellPricing:           sellPricingOf(adm.ProviderModel),
			Dialect:               costDialect(adm),
			ReservationGroupID:    ticket.ReservationGroupID(),
			Gate:                  adm.Gate,
			Ticket:                ticket,
			UpstreamModel:         adm.UpstreamModel,
			Source:                adm.Source,
		})
	}
	pending.Finish(c, capturehook.Forward{
		Route:              c.Request.URL.Path,
		Raw:                raw,
		ForwardedModel:     adm.UpstreamModel,
		IncludeUsageForced: adm.EnsureStreamUsage && shape.Stream,
		Status:             status,
		Usage:              captureUsage(usage),
		ExecutionID:        ticket.UsageExecutionID(),
		Stream:             shape.Stream,
		Provider:           provider.DisplayName,
		CredentialSource:   servedSource(c, served),
	})
	return true, nil
}

func captureUsage(u *inference.PassthroughUsage) *capturehook.Usage {
	if u == nil {
		return nil
	}
	return &capturehook.Usage{Found: u.Found, UpstreamStatus: u.UpstreamStatus, ErrorClass: u.ErrorClass,
		FinishReason: u.FinishReason, ErrorBody: u.ErrorBody, Model: u.Model, PromptTokens: u.PromptTokens,
		CompletionTokens: u.CompletionTokens, CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
		CacheWrite1hTokens: u.CacheWrite1hTokens, DurationMs: u.DurationMs, FirstByteMs: u.FirstByteMs,
		ResponseHeader: u.ResponseHeader, BodyHead: u.BodyHead}
}

func executionHeader(ticket creditgate.Ticket) http.Header {
	id := ticket.UsageExecutionID()
	if id == nil {
		return nil
	}
	return http.Header{ExecutionIDHeader: []string{id.String()}}
}

const ExecutionIDHeader = "X-Tokevo-Execution-Id"

func GateRequest(adm Admission, body []byte) creditgate.Request {
	return forwardGateRequest(adm, body)
}

var admitForward = admit

func admit(ctx context.Context, c *gin.Context, _ string, adm Admission, body []byte) (creditgate.Ticket, error) {
	if adm.Gate == nil {
		return creditgate.Ticket{}, nil
	}
	return adm.Gate.Admit(ctx, c, forwardGateRequest(adm, body))
}

func costDialect(adm Admission) billingceiling.Dialect {
	switch {
	case adm.Images > 0:
		return billingceiling.DialectImages
	case adm.AudioSeconds > 0:
		return billingceiling.DialectTranscription
	}
	return billingceiling.DialectPassthrough
}

func forwardGateRequest(adm Admission, body []byte) creditgate.Request {
	classification := billingroute.MustLookupProducer(billingroute.ProducerPassthrough)
	if adm.Classification != nil {
		classification = *adm.Classification
	}
	if adm.Images > 0 {
		return imagesGateRequest(adm, classification)
	}
	if adm.AudioSeconds > 0 {
		return transcriptionGateRequest(adm, classification)
	}
	return creditgate.Request{
		Classification: classification,
		Dialect:        billingceiling.DialectPassthrough,
		ModelKey:       adm.ModelKey,
		Catalog:        creditgate.CatalogOf(adm.ProviderModel, nil),
		Prices:         creditgate.OfferingPricesOf(adm.ProviderModel),
		ProviderKey:    providerKeyOf(adm.Provider),
		Units: billingceiling.Units{
			InputBytes:      int64(len(body)),
			InputTokens:     adm.EstimatedInputTokens,
			MaxOutputTokens: adm.DeclaredMaxOutputTokens,
			Choices:         adm.Choices,
			Requests:        1,
		},
		RefuseChoicesAboveCap: true,
		UnboundableReason:     unreadableFieldReason(adm.UnreadableCostField),
		ChargeExempt:          adm.BYOK != nil,
		Limit: billingadmission.LimitReserveRequest{
			UserID:              adm.UserID,
			OrganizationID:      adm.OrganizationID,
			Provider:            providerKeyOf(adm.Provider),
			Model:               strings.ToLower(adm.ModelKey),
			Source:              sourceOf(adm.Source),
			EstimatedInputToks:  adm.EstimatedInputTokens,
			EstimatedOutputToks: 0,
		},
	}
}

func imagesGateRequest(adm Admission, classification billingroute.Classification) creditgate.Request {
	unboundable := unreadableFieldReason(adm.UnreadableCostField)
	if unboundable == "" && adm.ImagesCap > 0 && adm.Images > adm.ImagesCap {
		unboundable = fmt.Sprintf("this request asks for %d images and the body is forwarded byte-for-byte, "+
			"so the count cannot be reduced to the %d images one request may produce", adm.Images, adm.ImagesCap)
	}
	return creditgate.Request{
		Classification: classification,
		Dialect:        billingceiling.DialectImages,
		ModelKey:       adm.ModelKey,
		Catalog:        creditgate.CatalogOf(adm.ProviderModel, nil),
		Prices:         creditgate.OfferingPricesOf(adm.ProviderModel),
		ProviderKey:    providerKeyOf(adm.Provider),
		Units: billingceiling.Units{
			InputTokens: adm.EstimatedInputTokens,
			Images:      adm.Images,
			Requests:    1,
		},
		UnboundableReason: unboundable,
		ChargeExempt:      adm.BYOK != nil,
		Limit: billingadmission.LimitReserveRequest{
			UserID:              adm.UserID,
			OrganizationID:      adm.OrganizationID,
			Provider:            providerKeyOf(adm.Provider),
			Model:               strings.ToLower(adm.ModelKey),
			Source:              sourceOf(adm.Source),
			EstimatedInputToks:  adm.EstimatedInputTokens,
			EstimatedOutputToks: 0,
		},
	}
}

func transcriptionGateRequest(adm Admission, classification billingroute.Classification) creditgate.Request {
	return creditgate.Request{
		Classification: classification,
		Dialect:        billingceiling.DialectTranscription,
		ModelKey:       adm.ModelKey,
		Catalog:        creditgate.CatalogOf(adm.ProviderModel, nil),
		Prices:         creditgate.OfferingPricesOf(adm.ProviderModel),
		ProviderKey:    providerKeyOf(adm.Provider),
		Units: billingceiling.Units{
			AudioInputSeconds: adm.AudioSeconds,
			Requests:          1,
		},
		UnboundableReason: firstNonEmpty(adm.AudioUnbounded, unreadableFieldReason(adm.UnreadableCostField)),
		ChargeExempt:      adm.BYOK != nil,
		Limit: billingadmission.LimitReserveRequest{
			UserID:         adm.UserID,
			OrganizationID: adm.OrganizationID,
			Provider:       providerKeyOf(adm.Provider),
			Model:          strings.ToLower(adm.ModelKey),
			Source:         sourceOf(adm.Source),
		},
	}
}

type reservationExit int

const (
	reservationCancelled reservationExit = iota
	reservationFinalizedAtEstimate
	reservationLeftToSettlement
)

func reservationExitFor(ticket creditgate.Ticket, upstreamReached bool) reservationExit {
	switch {
	case !upstreamReached:
		return reservationCancelled
	case ticket.ReservationSettledByBilling():
		return reservationLeftToSettlement
	default:
		return reservationFinalizedAtEstimate
	}
}

func dispatch(ctx context.Context, adm Admission, ticket creditgate.Ticket, fn func(context.Context) error) error {
	if adm.Gate == nil {
		return fn(ctx)
	}
	return adm.Gate.Dispatch(ctx, ticket, func(ctx context.Context, _ uuid.UUID) error {
		return fn(ctx)
	})
}

func providerKeyOf(p *domainmodel.Provider) string {
	if p == nil {
		return ""
	}
	return p.DisplayName
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func unreadableFieldReason(field string) string {
	if field == "" {
		return ""
	}
	return fmt.Sprintf(
		"this request's %q field could not be read as a number, and the body is forwarded "+
			"byte-for-byte — so the provider may honour a value this gateway cannot bound",
		field)
}

type bodyShape struct {
	MaxOutputTokens *int64
	Choices         int64

	Model            string
	Stream           bool
	StreamNotBoolean bool
	LookAlikeKey     string

	Unreadable string

	ClientSession string
}

func parseBodyShape(raw []byte) bodyShape {
	var session bodySessionScan
	out := walkBodyShape(raw, &session)
	out.ClientSession = session.result()
	return out
}

func walkBodyShape(raw []byte, session *bodySessionScan) bodyShape {
	dec := json.NewDecoder(bytes.NewReader(raw))
	open, err := dec.Token()
	if err != nil {
		return bodyShape{}
	}
	if d, ok := open.(json.Delim); !ok || d != '{' {
		return bodyShape{}
	}

	out := bodyShape{}

	for dec.More() {
		keyTok, keyErr := dec.Token()
		if keyErr != nil {
			out.Unreadable = malformedBody
			return out
		}
		key, _ := keyTok.(string)
		var value json.RawMessage
		if valErr := dec.Decode(&value); valErr != nil {
			out.Unreadable = malformedBody
			return out
		}
		session.observe(key, value)

		switch key {
		case "model":
			var m string
			if json.Unmarshal(value, &m) != nil {
				m = ""
			}
			out.Model = m
			continue
		case "stream":
			out.Stream = string(value) == "true"
			if !out.Stream && string(value) != "false" && string(value) != "null" {
				out.StreamNotBoolean = true
			}
			continue
		}

		if key != "stream_options" &&
			(strings.EqualFold(key, "model") || strings.EqualFold(key, "stream") || strings.EqualFold(key, "stream_options")) {
			out.LookAlikeKey = key
			continue
		}

		folded := foldCostField(key)
		switch folded {
		case "max_tokens", "max_completion_tokens", "max_output_tokens":
			n, ok := count(value)
			if !ok {
				out.Unreadable = folded
				continue
			}
			if n <= 0 {
				continue
			}
			if out.MaxOutputTokens == nil || n > *out.MaxOutputTokens {
				limit := n
				out.MaxOutputTokens = &limit
			}
		case "n":
			n, ok := count(value)
			if !ok {
				out.Unreadable = "n"
				continue
			}
			if n > out.Choices {
				out.Choices = n
			}
		}
	}

	closing, closeErr := dec.Token()
	if closeErr != nil {
		out.Unreadable = malformedBody
		return out
	}
	if d, ok := closing.(json.Delim); !ok || d != '}' {
		out.Unreadable = malformedBody
		return out
	}
	if _, tailErr := dec.Token(); tailErr != io.EOF {
		out.Unreadable = malformedBody
		return out
	}
	return out
}

type bodySessionScan struct {
	fromMetadata, cacheKey string
	done                   bool
}

func (s *bodySessionScan) observe(key string, value json.RawMessage) {
	if s.done {
		return
	}
	switch {
	case strings.EqualFold(key, "prompt_cache_key"):
		var v string
		if json.Unmarshal(value, &v) == nil {
			if id, ok := usagemeta.Label(v, usagemeta.MaxClientSessionIDLength); ok {
				s.cacheKey = id
			}
		}
	case strings.EqualFold(key, "metadata"):
		s.fromMetadata = usagemeta.SessionFromMetadata(value)
	}
	if s.fromMetadata != "" && s.cacheKey != "" {
		s.done = true
	}
}

func (s *bodySessionScan) result() string {
	if s.fromMetadata != "" {
		return s.fromMetadata
	}
	return s.cacheKey
}

const bodyShapeKey = "tokevo.passthrough.body_shape"

type bodyShapeMemo struct {
	raw   []byte
	shape bodyShape
}

func sameBytes(a, b []byte) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

func shapeOf(c *gin.Context, raw []byte) bodyShape {
	if c == nil {
		return parseBodyShape(raw)
	}
	if v, ok := c.Get(bodyShapeKey); ok {
		if m, ok := v.(*bodyShapeMemo); ok && sameBytes(m.raw, raw) {
			return m.shape
		}
	}
	shape := parseBodyShape(raw)
	c.Set(bodyShapeKey, &bodyShapeMemo{raw: raw, shape: shape})
	if captured, ok := middlewares.RawBody(c); ok && sameBytes(captured, raw) {
		usagemeta.RememberBodySession(c, shape.ClientSession)
	}
	return shape
}

const jsonObjectKey = "tokevo.passthrough.is_json_object"

type jsonObjectMemo struct {
	raw []byte
	ok  bool
}

func IsJSONObjectRequest(c *gin.Context, raw []byte) bool {
	if c == nil {
		return IsJSONObject(raw)
	}
	if v, ok := c.Get(jsonObjectKey); ok {
		if m, ok := v.(*jsonObjectMemo); ok && sameBytes(m.raw, raw) {
			return m.ok
		}
	}
	ok := IsJSONObject(raw)
	c.Set(jsonObjectKey, &jsonObjectMemo{raw: raw, ok: ok})
	return ok
}

func ModelOfRequest(c *gin.Context, raw []byte) string {
	return shapeOf(c, raw).Model
}

const malformedBody = "<malformed body>"

func foldCostField(key string) string {
	for _, name := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens", "n"} {
		if strings.EqualFold(key, name) {
			return name
		}
	}
	return ""
}

func count(v json.RawMessage) (int64, bool) {
	if len(v) == 0 || string(v) == "null" {
		return 0, true
	}
	if v[0] == '"' {
		return 0, false
	}
	var num json.Number
	if err := json.Unmarshal(v, &num); err != nil {
		return 0, false
	}
	if n, err := num.Int64(); err == nil {
		return n, true
	}

	if !safeToEvaluate(string(num)) {
		return 0, false
	}
	r, ok := new(big.Rat).SetString(string(num))
	if !ok {
		return 0, false
	}
	if !r.IsInt() {
		return 0, false
	}
	q := new(big.Int).Quo(r.Num(), r.Denom())
	if !q.IsInt64() {
		return 0, false
	}
	return q.Int64(), true
}

const (
	maxNumberLiteral  = 40
	maxNumberExponent = 100
)

func safeToEvaluate(lit string) bool {
	if len(lit) > maxNumberLiteral {
		return false
	}
	i := strings.IndexAny(lit, "eE")
	if i < 0 {
		return true
	}
	exp := strings.TrimLeft(strings.TrimLeft(lit[i+1:], "+-"), "0")
	if exp == "" {
		return true
	}
	if len(exp) > 3 {
		return false
	}
	n, err := strconv.Atoi(exp)
	return err == nil && n <= maxNumberExponent
}

func EstimateBodyTokens(c *gin.Context) int64 {
	raw, ok := middlewares.RawBody(c)
	if !ok || len(raw) == 0 {
		return 0
	}
	return usagelimits.EstimateJSONStringTokens(raw)
}

type ForwardError struct {
	Cause error
}

func (e *ForwardError) Error() string {
	if e == nil || e.Cause == nil {
		return "passthrough forward failed"
	}
	return fmt.Sprintf("passthrough forward failed: %v", e.Cause)
}

func (e *ForwardError) ClientMessage() string {
	return "upstream request failed"
}

func (e *ForwardError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

const UsageSource = "passthrough"

func RecordUsage(
	c *gin.Context,
	svc *usagetracking.Service,
	limits *usagelimits.Service,
	userID uint,
	model string,
	providerName string,
	status int,
	usage *inference.PassthroughUsage,
	ids UsageIdentity,
) bool {
	if usage == nil || !usage.Found {
		reported := false
		event := usagetracking.UsageEvent{
			Stream: ids.Stream, OrganizationID: ids.OrganizationID, TeamID: principalTeamOf(c),
			CredentialSource: ids.CredentialSource, PoolCredentialID: ids.PoolCredentialID,
			UserID: userID, Model: model, Provider: providerName, RoutingTarget: routingTargetOf(model, ids),
			ExecutionID: executionID(ids), RecordTokenUsage: true, Source: sourceOf(ids.Source),
			Status: &status, ErrorClass: usagetracking.ClassifyStatus(status), FinishReason: "usage_not_reported", UsageReported: &reported,
		}
		if usage != nil && usage.FinishReason != "" {
			event.FinishReason = usage.FinishReason
		}
		if usage != nil && usage.ErrorClass != "" {
			event.ErrorClass = usage.ErrorClass
		}
		applyBYOK(&event, ids.BYOK, ids.Dialect, nil)
		observeShadowCostUnavailable(ids.ShadowCostPricing)
		applyLatencyAndUpstream(&event, usage)
		if c != nil {
			usagemeta.Collect(c).Apply(&event)
			event.UpstreamRequestID = upstreamRequestIDOf(c, usage)
		}
		if ids.Gate != nil {
			report, err := ids.Gate.Settle(c.Request.Context(), ids.Ticket, creditgate.SettleOutcome{
				Outcome: passthroughOutcome(status, usage), ServingProvider: providerName, UsageKnown: false, Usage: event,
			})
			if err != nil {
				log.Error().Err(err).Msg("[passthrough] unknown-usage settlement pending")
			}
			return report.LimitSettled
		}
		if svc != nil {
			svc.Submit(event)
		}
		return false
	}

	if svc == nil && ids.Gate == nil {
		if !usage.Found {
			return false
		}
		usagelimitguard.FinalizeActualGroup(context.Background(), limits,
			ids.ReservationGroupID, usage.LimitTokens(), decimal.Zero)
		return true
	}
	errorClass := usagetracking.ClassifyStatus(status)
	if usage.ErrorClass != "" {
		errorClass = usage.ErrorClass
	}
	if !usage.Found && errorClass == "" {
		return false
	}
	statusVal := status
	reported := true
	event := usagetracking.UsageEvent{
		Stream:                       ids.Stream,
		UserID:                       userID,
		Model:                        model,
		Provider:                     providerName,
		ExecutionID:                  executionID(ids),
		RoutingTarget:                routingTargetOf(model, ids),
		InputTokens:                  usage.PromptTokens,
		OutputTokens:                 usage.CompletionTokens,
		CacheReadTokens:              usage.CacheReadTokens,
		CacheCreationTokens:          usage.CacheWriteTokens,
		CacheCreation1hTokens:        usage.CacheWrite1hTokens,
		TotalTokens:                  usage.LimitTokens(),
		Status:                       &statusVal,
		ErrorClass:                   errorClass,
		FinishReason:                 usage.FinishReason,
		UsageReported:                &reported,
		TeamID:                       usagetracking.PrincipalTeamID(c.Request.Context()),
		UsageLimitReservationGroupID: reservationFor(ids, usage),
		RecordTokenUsage:             true,
		Source:                       sourceOf(ids.Source),
	}
	event.CredentialSource = ids.CredentialSource
	event.PoolCredentialID = ids.PoolCredentialID
	event.OrganizationID = ids.OrganizationID
	cost, priced := RateUsage(ids.Dialect, ids.ProviderPricing, usage)
	if ids.ShadowCostUnavailable {
		observeShadowCostUnavailable(ids.ShadowCostPricing)
	} else {
		observeShadowCost(ids.Dialect, ids.ShadowCostPricing, cost, priced, usage)
	}
	if priced {
		event.ProviderCostUSD = &cost
	}
	if usage.AudioSeconds > 0 {
		if sell, ok := RateUsage(ids.Dialect, ids.SellPricing, usage); ok {
			event.CostUSD = sell
			event.HasExplicitCost = true
		}
	}
	applyBYOK(&event, ids.BYOK, ids.Dialect, usage)
	applyLatencyAndUpstream(&event, usage)
	if c != nil {
		usagemeta.Collect(c).Apply(&event)
		event.UpstreamRequestID = upstreamRequestIDOf(c, usage)
	}
	if ids.Gate != nil {
		if usage.Inconsistent {
			log.Error().
				Int("prompt_tokens", usage.PromptTokens).
				Int("completion_tokens", usage.CompletionTokens).
				Int("cache_read_tokens", usage.CacheReadTokens).
				Int("cache_write_tokens", usage.CacheWriteTokens).
				Int("cache_write_1h_tokens", usage.CacheWrite1hTokens).
				Str("contradiction", usage.Contradiction).
				Str("model", model).
				Str("provider", providerName).
				Msg("[passthrough] the upstream's usage report contradicts itself; settling " +
					"with NO rated figure (AT-28l, AT-39)")
		}
		report, err := ids.Gate.Settle(c.Request.Context(), ids.Ticket, creditgate.SettleOutcome{
			Outcome:            passthroughOutcome(status, usage),
			ServingProvider:    providerName,
			UsageKnown:         !usage.Inconsistent,
			PromptTokens:       usage.PromptTokens,
			CompletionTokens:   usage.CompletionTokens,
			CacheReadTokens:    usage.CacheReadTokens,
			CacheWriteTokens:   usage.CacheWriteTokens,
			CacheWrite1hTokens: usage.CacheWrite1hTokens,
			Images:             int64(usage.Images),
			AudioInputSeconds:  int64(usage.AudioSeconds),
			Usage:              event,
		})
		if err != nil {
			log.Error().Err(err).
				Msg("[passthrough] could not settle the forward synchronously; the attempt " +
					"stays resolvable and the finalizer will resolve it")
		}
		if report.LimitSettled {
			return true
		}
		usagelimitguard.FinalizeActualGroup(context.Background(), limits,
			ids.ReservationGroupID, event.TotalTokens, event.CostUSD)
		return true
	}
	if err := svc.Record(c.Request.Context(), event); err != nil {
		log.Warn().Err(err).Msg("[passthrough] failed to record token usage")
		usagelimitguard.FinalizeActualGroup(context.Background(), limits,
			ids.ReservationGroupID, event.TotalTokens, event.CostUSD)
	}
	return true
}

func applyBYOK(e *usagetracking.UsageEvent, m *BYOKMetering, dialect billingceiling.Dialect, usage *inference.PassthroughUsage) {
	if m == nil {
		return
	}
	id := m.OrgCredentialID
	e.OrgCredentialID = &id
	e.CredentialSource = string(credentialsource.SourceOrgKey)
	e.CostBasis = creditgate.CostBasisBYOKInternal
	if m.PricingVersion != "" {
		v := m.PricingVersion
		e.PricingVersion = &v
	}
	e.HasExplicitCost = true
	zero := decimal.Zero
	e.ProviderCostUSD = &zero
	e.CostUSD = decimal.Zero
	if usage == nil {
		return
	}
	internal := price.Charged(m.InternalPricing)
	if cost, ok := RateUsage(dialect, &internal, usage); ok {
		e.CostUSD = cost
	}
	if m.ListPricing != nil {
		listPrice := price.Charged(*m.ListPricing)
		if list, ok := RateUsage(dialect, &listPrice, usage); ok {
			e.ListCostUSD = &list
		}
	}
}

func executionID(ids UsageIdentity) *uuid.UUID {
	if ids.ExecutionID != nil {
		return ids.ExecutionID
	}
	return usagetracking.NewExecutionID()
}

func reservationFor(ids UsageIdentity, usage *inference.PassthroughUsage) *string {
	if usage == nil || !usage.Found {
		return nil
	}
	return ids.ReservationGroupID
}

func poolCredentialID(c *credentialsource.Credential) *int64 {
	if c == nil {
		return nil
	}
	return c.PoolCredentialID
}

func principalTeamOf(c *gin.Context) *uint {
	if c == nil {
		return nil
	}
	return usagetracking.PrincipalTeamID(c.Request.Context())
}

func sourceOf(source string) string {
	if source != "" {
		return source
	}
	return UsageSource
}

func routingTargetOf(model string, ids UsageIdentity) string {
	if ids.UpstreamModel != "" {
		return ids.UpstreamModel
	}
	return model
}

func upstreamRequestIDOf(c *gin.Context, usage *inference.PassthroughUsage) *string {
	var upstream http.Header
	if usage != nil && !usage.EarlyCommitted {
		upstream = usage.ResponseHeader
	}
	return usagemeta.UpstreamRequestID(upstream, middlewares.RequestIDFromContext(c))
}

func applyLatencyAndUpstream(e *usagetracking.UsageEvent, usage *inference.PassthroughUsage) {
	if e == nil || usage == nil {
		return
	}
	if usage.DurationMs > 0 {
		d := usage.DurationMs
		e.DurationMS = &d
	}
	if usage.FirstByteMs > 0 {
		f := usage.FirstByteMs
		e.TimeToFirstTokenMS = &f
	}
	if usage.UpstreamStatus > 0 {
		u := usage.UpstreamStatus
		e.UpstreamStatus = &u
	}
}

func passthroughOutcome(status int, usage *inference.PassthroughUsage) billingsettle.Outcome {
	if usage != nil && usage.ErrorClass == "client_cancelled" {
		return billingsettle.OutcomeClientDisconnect
	}
	if status >= 400 || (usage != nil && usage.ErrorClass != "") {
		return billingsettle.OutcomeProviderErrorAfterWork
	}
	return billingsettle.OutcomeProviderSuccess
}
