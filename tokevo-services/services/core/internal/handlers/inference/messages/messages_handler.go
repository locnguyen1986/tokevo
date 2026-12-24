package messages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"tokevo/core/internal/domain/catalog/routingcost"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/billing/billingroute"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/claudepool"
	"tokevo/core/internal/domain/routing/credentialsource"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/routing/orgcredential"
	"tokevo/core/internal/domain/usage/usagetracking"
	modelhandler "tokevo/core/internal/handlers/catalog/models"
	"tokevo/core/internal/handlers/inference/byokroute"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/handlers/inference/modelroute"
	"tokevo/core/internal/handlers/inference/passthrough"
	"tokevo/core/internal/handlers/inference/unknownmodel"
	usagelimitguard "tokevo/core/internal/handlers/inference/usagelimitguard"
	"tokevo/core/internal/infra/inference"
	middlewares "tokevo/core/internal/middleware"
	messagesrequests "tokevo/core/internal/requests/messages"
	"tokevo/core/internal/responses"
)

type providerResolver interface {
	SelectProviderModelForModelPublicID(ctx context.Context, modelPublicID string) (*domainmodel.ProviderModel, *domainmodel.Provider, error)
}

type MessagesHandler struct {
	forwarder        passthrough.Forwarder
	resolver         providerResolver
	usageTrackingSvc *usagetracking.Service
	usageLimitSvc    *usagelimits.Service

	creditGate  *creditgate.Gate
	claudePool  *claudepool.Service
	modelRouter modelroute.Router
	byok        byokroute.Router
	virtual     modelroute.VirtualModels
}

func NewMessagesHandler(
	inferenceProvider *inference.InferenceProvider,
	providerHandler *modelhandler.ProviderHandler,
	usageTrackingSvc *usagetracking.Service,
	usageLimitSvc *usagelimits.Service,
	creditGate *creditgate.Gate,
	claudePool *claudepool.Service,
	modelRouter *modelrouter.Router,
	byok *orgcredential.Service,
	virtualModels *domainmodel.VirtualModelService,
) *MessagesHandler {
	h := &MessagesHandler{
		forwarder:        inferenceProvider,
		resolver:         providerHandler,
		usageTrackingSvc: usageTrackingSvc,
		usageLimitSvc:    usageLimitSvc,
		creditGate:       creditGate,
		claudePool:       claudePool,
		modelRouter:      modelroute.Of(modelRouter),
	}
	if byok != nil {
		h.byok = byok
	}
	if virtualModels != nil {
		h.virtual = virtualModels
	}
	return h
}

func (h *MessagesHandler) CreateMessage(ctx context.Context, c *gin.Context, userID uint) error {
	return h.forward(ctx, c, userID, "/messages", true)
}

func (h *MessagesHandler) CountTokens(ctx context.Context, c *gin.Context, userID uint) error {
	return h.forward(ctx, c, userID, "/messages/count_tokens", false)
}

func (h *MessagesHandler) forward(ctx context.Context, c *gin.Context, userID uint, path string, billable bool) error {
	if middlewares.RawBodyTooLarge(c) {
		return h.writeErrorResponse(c, http.StatusRequestEntityTooLarge, "request_too_large",
			fmt.Sprintf("request body must be at most %d bytes", middlewares.MaxRawBodyBytes), "")
	}
	raw, ok := middlewares.RawBody(c)
	if !ok || len(raw) == 0 {
		return h.writeErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "request body is required", "")
	}

	var req messagesrequests.AnthropicMessagesRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return h.writeErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Invalid request body: "+err.Error(), "")
	}
	ctx = routingcost.WithRequest(ctx, raw)
	c.Request = c.Request.WithContext(ctx)
	model := strings.TrimSpace(req.Model)
	if model == "" {
		return h.writeErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "model is required", "")
	}
	resolveStart := time.Now()
	chain, err := modelroute.Plan(ctx, c, modelroute.ChainRequest{
		Requested: model, Dialect: modelrouter.DialectMessages, UserID: userID, Generates: billable,
		Virtual: h.virtual, Router: h.modelRouter,
		Resolve: func(ctx context.Context, id string) (*domainmodel.ProviderModel, *domainmodel.Provider, error) {
			return h.resolve(ctx, c, id)
		},
	})
	if err != nil {
		passthrough.ObserveModelResolution(c, resolveStart, inferencemetrics.OutcomeRejected)
		inferencemetrics.ObserveReject(inferencemetrics.StageModel, inferencemetrics.CodeModelRoutingFailed)
		return h.writeRouteError(c, err, model)
	}
	served := model
	handled := true
	err = chain.Run(ctx, c, func(a modelroute.Attempt) error {
		attemptReq := req
		attemptReq.Model = a.Model
		var attemptErr error
		if chain.Virtual != nil {
			served = a.Model
			handled, attemptErr = h.serveCandidate(ctx, c, userID, path, billable, attemptReq, a)
			return attemptErr
		}
		served, handled, attemptErr = h.serve(ctx, c, userID, path, billable, attemptReq, a, resolveStart)
		return attemptErr
	})
	var answered *answeredError
	if errors.As(err, &answered) {
		return answered.err
	}
	var routeErr *modelroute.Error
	if errors.As(err, &routeErr) {
		return h.writeRouteError(c, err, model)
	}
	return h.forwardResult(c, handled, err, served)
}

type answeredError struct{ err error }

func (e *answeredError) Error() string { return e.err.Error() }

func (h *MessagesHandler) writeRouteError(c *gin.Context, err error, model string) error {
	var routeErr *modelroute.Error
	if errors.As(err, &routeErr) {
		return h.writeErrorResponse(c, routeErr.Status, anthropicErrorType(routeErr.Status), routeErr.Message, model)
	}
	return h.writeErrorResponse(c, http.StatusServiceUnavailable, "api_error", err.Error(), model)
}

func (h *MessagesHandler) serveCandidate(ctx context.Context, c *gin.Context, userID uint, path string, billable bool,
	req messagesrequests.AnthropicMessagesRequest, attempt modelroute.Attempt) (bool, error) {
	providerModel, provider, err := h.resolve(ctx, c, attempt.Model)
	if err != nil || providerModel == nil || provider == nil {
		return true, &modelroute.Error{Status: http.StatusServiceUnavailable, Message: attempt.Model + ": the model is not available", Err: err}
	}
	return forwardAttempt(h, ctx, c, userID, path, billable, attempt.Model, req, providerModel, provider,
		usagelimitguard.ResolveSubject(ctx, c, h.usageLimitSvc, userID), attemptOptions{abandon: attempt.Abandon})
}

func (h *MessagesHandler) serve(ctx context.Context, c *gin.Context, userID uint, path string, billable bool,
	req messagesrequests.AnthropicMessagesRequest, attempt modelroute.Attempt, resolveStart time.Time) (string, bool, error) {
	model := attempt.Model
	providerModel, provider, err := h.resolve(ctx, c, model)
	limitSubject := usagelimitguard.ResolveSubject(ctx, c, h.usageLimitSvc, userID)
	var discoveryErr error
	if (providerModel == nil || provider == nil) && (err == nil || platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound)) &&
		MayDiscoverModel(model) {
		if refresher, ok := h.resolver.(interface{ RefreshNativeModels(context.Context) error }); ok {
			discoveryErr = refresher.RefreshNativeModels(ctx)
			providerModel, provider, err = h.resolve(ctx, c, model)
		}
	}

	dialect := orgcredential.DialectMessages
	if !billable {
		dialect = orgcredential.DialectCountTokens
	}
	platformRoutable := err == nil && providerModel != nil && provider != nil
	passthrough.ObserveModelResolution(c, resolveStart, passthrough.ModelResolutionOutcome(err, platformRoutable))
	byokModel := byokroute.CatalogID(model, dialect)
	if platformRoutable && providerModel.ModelPublicID != "" {
		byokModel = providerModel.ModelPublicID
	}
	route, keyUnavailable := byokroute.Lookup(ctx, h.byok, c, limitSubject, byokModel, dialect, platformRoutable)
	if keyUnavailable {
		return byokModel, true, &answeredError{h.writeErrorResponse(c, http.StatusServiceUnavailable, byokroute.ErrorType, byokroute.UnavailableMessage, byokModel)}
	}
	if route != nil {
		handled, ferr := h.forwardOrgKey(ctx, c, userID, path, billable, byokModel, route, limitSubject)
		switch byokroute.After(c, route, ferr) {
		case byokroute.Served:
			return byokModel, handled, ferr
		case byokroute.FallBack:
		case byokroute.Unavailable:
			return byokModel, true, &answeredError{h.writeErrorResponse(c, http.StatusServiceUnavailable, byokroute.ErrorType, byokroute.UnavailableMessage, byokModel)}
		}
	}

	if (providerModel == nil || provider == nil) && discoveryErr != nil {
		return model, true, &answeredError{h.writeErrorResponse(c, http.StatusServiceUnavailable, "api_error",
			"Claude model discovery is temporarily unavailable; existing configured models remain usable", model)}
	}
	if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		log.Error().Err(err).Str("model", model).Msg("[messages] model resolution failed")
		return model, true, &answeredError{h.writeErrorResponse(c, http.StatusInternalServerError, "api_error", "Could not resolve the model", model)}
	}
	if err != nil || providerModel == nil || provider == nil {
		unknownmodel.Note(c, model)
		return model, true, &answeredError{h.writeErrorResponse(c, http.StatusNotFound, "not_found_error", fmt.Sprintf("Model not found: %s", model), model)}
	}
	if providerModel.ModelPublicID != "" {
		model = providerModel.ModelPublicID
	}

	handled, err := forwardAttempt(h, ctx, c, userID, path, billable, model, req, providerModel, provider, limitSubject,
		attemptOptions{abandon: attempt.Abandon})
	return model, handled, err
}

type attemptOptions struct {
	abandon func(status int) bool
}

var forwardAttempt = (*MessagesHandler).forwardPlatform

var errNativeRouteMismatch = errors.New("Native Claude route points at a different model; correct the provider configuration") //nolint:staticcheck // ST1005: this is the client's message

func (h *MessagesHandler) forwardPlatform(ctx context.Context, c *gin.Context, userID uint, path string, billable bool,
	model string, req messagesrequests.AnthropicMessagesRequest, providerModel *domainmodel.ProviderModel,
	provider *domainmodel.Provider, limitSubject usagelimits.Subject, opts attemptOptions) (bool, error) {
	upstream := domainmodel.UpstreamModelID(providerModel)
	if domainmodel.NativeModelsEnabled(provider) && strings.HasPrefix(strings.TrimPrefix(model, "anthropic/"), "claude-") &&
		strings.TrimPrefix(model, "anthropic/") != upstream {
		return true, errNativeRouteMismatch
	}

	sess := h.beginPool(ctx, c, provider, providerModel, req, userID, limitSubject)

	adm := passthrough.Admission{
		UpstreamModel:        upstream,
		Source:               "proxy",
		UserID:               userID,
		OrganizationID:       limitSubject.OrganizationID,
		ModelKey:             model,
		ProviderModel:        providerModel,
		Provider:             provider,
		EstimatedInputTokens: passthrough.EstimateBodyTokens(c),
		Credential:           sess.Credential(),
	}
	if sess != nil {
		observedFinal := false
		adm.OnOutcome = func(status int, header http.Header, errorBody string) {
			if observedFinal {
				return
			}
			sess.Observe(ctx, claudepool.ObservationFromResponse(status, header, errorBody))
		}
		adm.RetryCredential = func(status int, header http.Header, errorBody string) (*credentialsource.Credential, bool) {
			obs := claudepool.ObservationFromResponse(status, header, errorBody)
			sess.Observe(ctx, obs)
			next, ok := sess.Next(ctx, obs)
			if !ok {
				observedFinal = true
			} else if !c.Writer.Written() {
				c.Header(credentialSourceHeader, string(credentialsource.SourceOf(next)))
			}
			return next, ok
		}
	}
	var record passthrough.UsageRecorder
	if billable {
		classification := billingroute.MustLookup("POST", "/v1/messages")
		adm.Classification = &classification
		adm.Gate = h.creditGate
		adm.Limits = h.usageLimitSvc
		record = func(status int, usage *inference.PassthroughUsage, ids passthrough.UsageIdentity) bool {
			return passthrough.RecordUsage(c, h.usageTrackingSvc, h.usageLimitSvc, userID, model,
				provider.DisplayName, status, usage, ids)
		}
	}

	if opts.abandon != nil {
		adm.AbandonOnRejection = opts.abandon
		adm.RecordAbandoned = true
	}
	return passthrough.Forward(ctx, c, h.forwarder, provider, path, record, adm)
}

func (h *MessagesHandler) forwardOrgKey(ctx context.Context, c *gin.Context, userID uint, path string, billable bool,
	model string, route *orgcredential.Route, subject usagelimits.Subject) (bool, error) {
	orgID := byokroute.OrgID(c, subject)
	adm := byokroute.Configure(ctx, c, h.byok, route, passthrough.Admission{
		Source:               "proxy",
		UserID:               userID,
		OrganizationID:       &orgID,
		ModelKey:             model,
		EstimatedInputTokens: passthrough.EstimateBodyTokens(c),
	})
	var record passthrough.UsageRecorder
	if billable {
		classification := billingroute.MustLookup("POST", "/v1/messages")
		adm.Classification = &classification
		adm.Gate = h.creditGate
		adm.Limits = h.usageLimitSvc
		record = func(status int, usage *inference.PassthroughUsage, ids passthrough.UsageIdentity) bool {
			return passthrough.RecordUsage(c, h.usageTrackingSvc, h.usageLimitSvc, userID, model,
				route.Alias, status, usage, ids)
		}
	}
	return passthrough.Forward(ctx, c, h.forwarder, adm.Provider, path, record, adm)
}

func (h *MessagesHandler) forwardResult(c *gin.Context, handled bool, err error, model string) error {
	if !handled {
		return h.writeErrorResponse(c, http.StatusInternalServerError, "api_error", "request was not forwarded", model)
	}
	if err == nil {
		return nil
	}
	if creditgate.IsAdmissionRefusal(err) {
		return err
	}
	var forwardErr *passthrough.ForwardError
	if errors.As(err, &forwardErr) {
		clientMsg := forwardErr.ClientMessage()
		_ = h.writeErrorResponse(c, http.StatusBadGateway, "api_error", clientMsg, model)
		return err
	}
	if errors.Is(err, errNativeRouteMismatch) {
		_ = h.writeErrorResponse(c, http.StatusServiceUnavailable, "api_error", err.Error(), model)
		return err
	}
	status := statusOf(err)
	log.Warn().Err(err).Int("status", status).Msg("[messages] request refused before it was forwarded")
	_ = h.writeErrorResponse(c, status, anthropicErrorType(status), responses.ErrorText(err), model)
	return err
}

func anthropicErrorType(status int) string {
	switch {
	case status == http.StatusUnauthorized:
		return "authentication_error"
	case status == http.StatusForbidden:
		return "permission_error"
	case status == http.StatusNotFound:
		return "not_found_error"
	case status == http.StatusRequestEntityTooLarge:
		return "request_too_large"
	case status == http.StatusTooManyRequests:
		return "rate_limit_error"
	case status >= 500:
		return "api_error"
	default:
		return "invalid_request_error"
	}
}

func (h *MessagesHandler) resolve(ctx context.Context, c *gin.Context, model string) (*domainmodel.ProviderModel, *domainmodel.Provider, error) {
	pm, provider, err := h.resolver.SelectProviderModelForModelPublicID(ctx, model)
	if err == nil && pm != nil && provider != nil {
		return pm, provider, nil
	}
	if normalized := normalizeAnthropicModelID(model); normalized != model {
		log.Debug().Str("requested_model", model).Str("normalized_model", normalized).
			Msg("retrying model selection with Anthropic model normalization")
		return h.resolver.SelectProviderModelForModelPublicID(ctx, normalized)
	}
	return pm, provider, err
}

func ModelLookups(model string) []string {
	if normalized := normalizeAnthropicModelID(model); normalized != model {
		return []string{model, normalized}
	}
	return []string{model}
}

func MayDiscoverModel(model string) bool {
	return strings.HasPrefix(strings.TrimPrefix(model, "anthropic/"), "claude-")
}

func normalizeAnthropicModelID(modelID string) string {
	trimmed := strings.TrimSpace(modelID)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "anthropic/") {
		return trimmed
	}
	if strings.HasPrefix(lower, "claude-") {
		return "anthropic/" + trimmed
	}
	return trimmed
}

func (h *MessagesHandler) writeErrorResponse(c *gin.Context, statusCode int, errorType, message, model string) error {
	log.Error().
		Int("status_code", statusCode).
		Str("error_type", errorType).
		Str("message", message).
		Str("model", model).
		Str("path", c.FullPath()).
		Str("method", c.Request.Method).
		Str("client_ip", c.ClientIP()).
		Str("principal_type", principalTypeForLog(c)).
		Msg("[messages] returning error to client")
	if statusCode < 400 {
		statusCode = http.StatusInternalServerError
	}
	c.JSON(statusCode, gin.H{
		"type": "error",
		"error": gin.H{
			"type":    errorType,
			"message": message,
		},
	})
	return fmt.Errorf("%s: %s", errorType, message)
}

func statusOf(err error) int {
	switch {
	case platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound):
		return http.StatusNotFound
	case platformerrors.IsErrorType(err, platformerrors.ErrorTypeForbidden):
		return http.StatusForbidden
	case platformerrors.IsErrorType(err, platformerrors.ErrorTypeUnauthorized):
		return http.StatusUnauthorized
	default:
		return http.StatusBadRequest
	}
}

func principalTypeForLog(c *gin.Context) string {
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok {
		return "unknown"
	}
	if ar.Principal.Type == contract.PrincipalAPIKey {
		return "api_key"
	}
	return string(ar.Principal.Type)
}
