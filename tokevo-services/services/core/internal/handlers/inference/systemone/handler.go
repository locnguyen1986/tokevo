package systemone

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/billing/billingroute"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/routingcost"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/usagetracking"
	modelhandler "tokevo/core/internal/handlers/catalog/models"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/handlers/inference/passthrough"
	"tokevo/core/internal/handlers/inference/unknownmodel"
	usagelimitguard "tokevo/core/internal/handlers/inference/usagelimitguard"
	"tokevo/core/internal/infra/inference"
	middlewares "tokevo/core/internal/middleware"
)

const Path = domainmodel.JevSystemOnePath

type providerResolver interface {
	SelectProviderModelForModelPublicID(ctx context.Context, modelPublicID string) (*domainmodel.ProviderModel, *domainmodel.Provider, error)
}

type Handler struct {
	forwarder        passthrough.Forwarder
	resolver         providerResolver
	usageTrackingSvc *usagetracking.Service
	usageLimitSvc    *usagelimits.Service
	creditGate       *creditgate.Gate
}

func NewHandler(
	inferenceProvider *inference.InferenceProvider,
	providerHandler *modelhandler.ProviderHandler,
	usageTrackingSvc *usagetracking.Service,
	usageLimitSvc *usagelimits.Service,
	creditGate *creditgate.Gate,
) *Handler {
	return &Handler{
		forwarder:        inferenceProvider,
		resolver:         providerHandler,
		usageTrackingSvc: usageTrackingSvc,
		usageLimitSvc:    usageLimitSvc,
		creditGate:       creditGate,
	}
}

func (h *Handler) Evaluate(ctx context.Context, c *gin.Context, userID uint) error {
	if middlewares.RawBodyTooLarge(c) {
		return h.writeError(c, http.StatusRequestEntityTooLarge, "request_too_large",
			fmt.Sprintf("request body must be at most %d bytes", middlewares.MaxRawBodyBytes), "")
	}
	raw, ok := middlewares.RawBody(c)
	if !ok || len(raw) == 0 {
		return h.writeError(c, http.StatusBadRequest, "invalid_request_error", "request body is required", "")
	}
	if !passthrough.IsJSONObjectRequest(c, raw) {
		return h.writeError(c, http.StatusBadRequest, "invalid_request_error", "request body must be a JSON object", "")
	}
	model := strings.TrimSpace(passthrough.ModelOfRequest(c, raw))
	if model == "" {
		return h.writeError(c, http.StatusBadRequest, "invalid_request_error", "model is required", "")
	}
	ctx = routingcost.WithRequest(ctx, raw)
	c.Request = c.Request.WithContext(ctx)

	providerModel, provider, err := h.resolve(ctx, c, model)
	if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		log.Error().Err(err).Str("model", model).Msg("[systemone] model resolution failed")
		return h.writeError(c, http.StatusInternalServerError, "api_error", "Could not resolve the model", model)
	}
	if err != nil || providerModel == nil || provider == nil {
		unknownmodel.Note(c, model)
		return h.writeError(c, http.StatusNotFound, "not_found_error", fmt.Sprintf("Model not found: %s", model), model)
	}
	if provider.Kind != domainmodel.ProviderJev {
		return h.writeError(c, http.StatusBadRequest, "invalid_request_error",
			fmt.Sprintf("model %s is served by a %s provider, not a Jev (System One) provider", model, provider.Kind), model)
	}
	if providerModel.ModelPublicID != "" {
		model = providerModel.ModelPublicID
	}
	upstream := strings.TrimSpace(providerModel.ProviderOriginalModelID)
	limitSubject := usagelimitguard.ResolveSubject(ctx, c, h.usageLimitSvc, userID)
	classification := billingroute.MustLookup(http.MethodPost, "/v1/systemone")
	adm := passthrough.Admission{
		UpstreamModel:        upstream,
		Source:               "proxy",
		UserID:               userID,
		OrganizationID:       limitSubject.OrganizationID,
		ModelKey:             model,
		ProviderModel:        providerModel,
		Provider:             provider,
		EstimatedInputTokens: passthrough.EstimateBodyTokens(c),
		Classification:       &classification,
		Gate:                 h.creditGate,
		Limits:               h.usageLimitSvc,
	}
	record := func(status int, usage *inference.PassthroughUsage, ids passthrough.UsageIdentity) bool {
		return passthrough.RecordUsage(c, h.usageTrackingSvc, h.usageLimitSvc, userID, model,
			provider.DisplayName, status, usage, ids)
	}

	handled, err := passthrough.Forward(ctx, c, h.forwarder, provider, Path, record, adm)
	if !handled {
		return h.writeError(c, http.StatusInternalServerError, "api_error", "request was not forwarded", model)
	}
	if err == nil {
		return nil
	}
	if creditgate.IsAdmissionRefusal(err) {
		return err
	}
	var forwardErr *passthrough.ForwardError
	if errors.As(err, &forwardErr) {
		_ = h.writeError(c, http.StatusBadGateway, "api_error", forwardErr.ClientMessage(), model)
		return err
	}
	status := statusOf(err)
	_ = h.writeError(c, status, errorTypeFor(status), err.Error(), model)
	return err
}

func (h *Handler) resolve(ctx context.Context, c *gin.Context, model string) (*domainmodel.ProviderModel, *domainmodel.Provider, error) {
	pm, provider, err := h.resolver.SelectProviderModelForModelPublicID(ctx, model)
	if err == nil && pm != nil && provider != nil {
		return pm, provider, nil
	}
	if normalized := normalizeJevModelID(model); normalized != model {
		log.Debug().Str("requested_model", model).Str("normalized_model", normalized).
			Msg("retrying model selection with Jev model normalization")
		return h.resolver.SelectProviderModelForModelPublicID(ctx, normalized)
	}
	return pm, provider, err
}

func ModelLookups(model string) []string {
	if normalized := normalizeJevModelID(model); normalized != model {
		return []string{model, normalized}
	}
	return []string{model}
}

func normalizeJevModelID(modelID string) string {
	trimmed := strings.TrimSpace(modelID)
	lower := strings.ToLower(trimmed)
	if trimmed == "" || strings.HasPrefix(lower, "jev/") {
		return trimmed
	}
	if strings.HasPrefix(lower, "jev-") {
		return "jev/" + trimmed
	}
	return trimmed
}

func (h *Handler) writeError(c *gin.Context, statusCode int, errorType, message, model string) error {
	log.Error().
		Int("status_code", statusCode).
		Str("error_type", errorType).
		Str("message", message).
		Str("model", model).
		Str("path", c.FullPath()).
		Str("method", c.Request.Method).
		Str("client_ip", c.ClientIP()).
		Msg("[systemone] returning error to client")
	if statusCode < 400 {
		statusCode = http.StatusInternalServerError
	}
	c.JSON(statusCode, gin.H{
		"detail": gin.H{
			"error_type": errorType,
			"message":    message,
		},
	})
	return fmt.Errorf("%s: %s", errorType, message)
}

func errorTypeFor(status int) string {
	switch {
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return "authentication_error"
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
