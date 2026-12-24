package responses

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
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/routing/orgcredential"
	"tokevo/core/internal/domain/routing/responseroute"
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
	"tokevo/core/internal/responses"
)

type providerResolver interface {
	SelectProviderModelForModelPublicID(ctx context.Context, modelPublicID string) (*domainmodel.ProviderModel, *domainmodel.Provider, error)
}

type providerLookup interface {
	GetByID(ctx context.Context, providerID uint) (*domainmodel.Provider, error)
}

// ErrorResponse is the OpenAI-shaped error envelope this route writes for the
// failures it owns (unknown model, unknown response id, unreachable provider):
// `{"error":{"message","type","code"}}`, the object shape Responses clients
// decode. Provider errors are relayed as the provider sent them.
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody is the inner object of ErrorResponse.
type ErrorBody struct {
	Message string  `json:"message"`
	Type    string  `json:"type"`
	Code    *string `json:"code"`
	Param   *string `json:"param"`
}

func writeError(c *gin.Context, status int, message string, code string) {
	typ := "invalid_request_error"
	switch {
	case status == http.StatusUnauthorized:
		typ = "authentication_error"
	case status == http.StatusForbidden:
		typ = "permission_error"
	case status == http.StatusTooManyRequests:
		typ = "rate_limit_error"
	case status >= 500:
		typ = "server_error"
	}
	var codePtr *string
	if code != "" {
		codePtr = &code
	}
	c.JSON(status, ErrorResponse{Error: ErrorBody{Message: message, Type: typ, Code: codePtr}})
}

type ResponseHandler struct {
	forwarder        passthrough.Forwarder
	resolver         providerResolver
	providers        providerLookup
	routes           responseroute.Repository
	usageTrackingSvc *usagetracking.Service
	usageLimitSvc    *usagelimits.Service
	creditGate       *creditgate.Gate
	modelRouter      modelroute.Router
	byok             byokroute.Router
	virtual          modelroute.VirtualModels

	forward forwardFunc
}

type forwardFunc func(context.Context, *gin.Context, passthrough.Forwarder, *domainmodel.Provider, string, passthrough.UsageRecorder, passthrough.Admission) (bool, error)

func (h *ResponseHandler) forwardPassthrough() forwardFunc {
	if h.forward != nil {
		return h.forward
	}
	return passthrough.Forward
}

func NewResponseHandler(
	inferenceProvider *inference.InferenceProvider,
	providerHandler *modelhandler.ProviderHandler,
	providerService *domainmodel.ProviderService,
	routes responseroute.Repository,
	usageTrackingSvc *usagetracking.Service,
	usageLimitSvc *usagelimits.Service,
	creditGate *creditgate.Gate,
	modelRouter *modelrouter.Router,
	byok *orgcredential.Service,
	virtualModels *domainmodel.VirtualModelService,
) *ResponseHandler {
	h := &ResponseHandler{
		forwarder:        inferenceProvider,
		resolver:         providerHandler,
		providers:        providerService,
		routes:           routes,
		usageTrackingSvc: usageTrackingSvc,
		usageLimitSvc:    usageLimitSvc,
		creditGate:       creditGate,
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

// CreateResponse handles POST /v1/responses.
// @Summary Create a response
// @Description Forwards an OpenAI Responses API request to the provider that serves the requested model and relays the provider's response unchanged (JSON or SSE). The body is sent byte-for-byte except that `model` is replaced by the provider's own model id. The settled generation id is returned in the `X-Tokevo-Execution-Id` header. `model` is required; requests whose output length cannot be bounded for billing are refused 422 for billed organizations.
// @Tags Responses API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Produce text/event-stream
// @Param request body object true "OpenAI Responses request; forwarded as sent"
// @Success 200 {object} object "The provider's response, unchanged"
// @Failure 400 {object} ErrorResponse "Missing body or model"
// @Failure 404 {object} ErrorResponse "Unknown model"
// @Failure 422 {object} ErrorResponse "The request cannot be bounded for billing"
// @Failure 502 {object} ErrorResponse "The provider could not be reached"
// @Router /v1/responses [post]
func (h *ResponseHandler) CreateResponse(c *gin.Context) {
	ctx := c.Request.Context()
	user, ok := contract.AppUserFromContext(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "unauthorized", "")
		return
	}
	middlewares.CaptureRawBody(c)
	raw, ok := middlewares.RawBody(c)
	if !ok {
		writeError(c, http.StatusBadRequest, fmt.Sprintf("request body is required and must be at most %d bytes", middlewares.MaxRawBodyBytes), "invalid_request")
		return
	}
	ctx = routingcost.WithRequest(ctx, raw)
	c.Request = c.Request.WithContext(ctx)
	model := strings.TrimSpace(passthrough.ModelOfRequest(c, raw))
	if model == "" {
		writeError(c, http.StatusBadRequest, "model is required", "invalid_request")
		return
	}
	resolveStart := time.Now()
	chain, planErr := modelroute.Plan(ctx, c, modelroute.ChainRequest{
		Requested: model, Dialect: modelrouter.DialectResponses, UserID: user.ID, Generates: true,
		Stateful:     continuesProviderState(raw),
		Continuation: h.continuationOf(ctx, c, raw, model, user.ID),
		Virtual:      h.virtual, Router: h.modelRouter, Resolve: h.resolver.SelectProviderModelForModelPublicID,
	})
	if planErr != nil {
		passthrough.ObserveModelResolution(c, resolveStart, inferencemetrics.OutcomeRejected)
		inferencemetrics.ObserveReject(inferencemetrics.StageModel, inferencemetrics.CodeModelRoutingFailed)
		writeRouteError(c, planErr)
		return
	}
	handled := true
	err := chain.Run(ctx, c, func(a modelroute.Attempt) error {
		var serveErr error
		handled, serveErr = h.serve(ctx, c, raw, user.ID, a, resolveStart)
		return serveErr
	})
	if errors.Is(err, errAnswered) {
		return
	}
	h.finish(c, handled, err)
}

var errAnswered = errors.New("the handler already wrote the answer")

func writeRouteError(c *gin.Context, err error) {
	var re *modelroute.Error
	if errors.As(err, &re) {
		writeError(c, re.Status, re.Message, "model_routing_failed")
		return
	}
	writeError(c, http.StatusServiceUnavailable, err.Error(), "model_routing_failed")
}

func continuesProviderState(raw []byte) bool {
	var body struct {
		PreviousResponseID json.RawMessage `json:"previous_response_id"`
		Conversation       json.RawMessage `json:"conversation"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return false
	}
	set := func(v json.RawMessage) bool { return len(v) > 0 && string(v) != "null" && string(v) != `""` }
	return set(body.PreviousResponseID) || set(body.Conversation)
}

func (h *ResponseHandler) serve(ctx context.Context, c *gin.Context, raw []byte, userID uint, attempt modelroute.Attempt, resolveStart time.Time) (bool, error) {
	model := attempt.Model
	providerModel, provider, err := h.resolver.SelectProviderModelForModelPublicID(ctx, model)
	limitSubject := usagelimitguard.ResolveSubject(ctx, c, h.usageLimitSvc, userID)

	platformRoutable := err == nil && providerModel != nil && provider != nil
	passthrough.ObserveModelResolution(c, resolveStart, passthrough.ModelResolutionOutcome(err, platformRoutable))
	byokModel := model
	if platformRoutable {
		byokModel = passthrough.CanonicalModelKey(model, providerModel)
	}
	if prev := h.previousRoute(ctx, c, raw, userID); prev != nil && prev.OrgCredentialID != nil {
		byokroute.PreferCredential(c, *prev.OrgCredentialID)
	}
	route, keyUnavailable := byokroute.Lookup(ctx, h.byok, c, limitSubject, byokModel, orgcredential.DialectResponses, platformRoutable)
	if keyUnavailable {
		writeError(c, http.StatusServiceUnavailable, byokroute.UnavailableMessage, byokroute.ErrorType)
		return true, errAnswered
	}
	if route != nil {
		handled, ferr := h.forwardOrgKey(ctx, c, userID, byokModel, route, limitSubject)
		switch byokroute.After(c, route, ferr) {
		case byokroute.Served:
			return handled, ferr
		case byokroute.FallBack:
		case byokroute.Unavailable:
			writeError(c, http.StatusServiceUnavailable, byokroute.UnavailableMessage, byokroute.ErrorType)
			return true, errAnswered
		}
	}

	if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		log.Error().Err(err).Str("model", model).Msg("[responses] model resolution failed")
		writeError(c, http.StatusInternalServerError, "could not resolve the model", "internal_error")
		return true, errAnswered
	}
	if err != nil || providerModel == nil || provider == nil {
		unknownmodel.Note(c, model)
		writeError(c, http.StatusNotFound, fmt.Sprintf("model not found: %s", model), "model_not_found")
		return true, errAnswered
	}
	model = passthrough.CanonicalModelKey(model, providerModel)
	upstream := domainmodel.UpstreamModelID(providerModel)

	classification := billingroute.MustLookup("POST", "/v1/responses")
	return h.forwardPassthrough()(ctx, c, h.forwarder, provider, "/responses",
		func(status int, usage *inference.PassthroughUsage, ids passthrough.UsageIdentity) bool {
			h.remember(ctx, usage, provider, providerModel.ModelPublicID, userID, limitSubject.OrganizationID)
			return passthrough.RecordUsage(c, h.usageTrackingSvc, h.usageLimitSvc, userID, model,
				provider.DisplayName, status, usage, ids)
		},
		passthrough.Admission{
			UpstreamModel:        upstream,
			Classification:       &classification,
			Source:               "proxy",
			Gate:                 h.creditGate,
			Limits:               h.usageLimitSvc,
			UserID:               userID,
			OrganizationID:       limitSubject.OrganizationID,
			ModelKey:             model,
			ProviderModel:        providerModel,
			Provider:             provider,
			EstimatedInputTokens: passthrough.EstimateBodyTokens(c),
			AbandonOnRejection:   attempt.Abandon,
			RecordAbandoned:      attempt.Abandon != nil,
		})
}

func (h *ResponseHandler) forwardOrgKey(ctx context.Context, c *gin.Context, userID uint, model string,
	route *orgcredential.Route, subject usagelimits.Subject) (bool, error) {
	orgID := byokroute.OrgID(c, subject)
	classification := billingroute.MustLookup("POST", "/v1/responses")
	adm := byokroute.Configure(ctx, c, h.byok, route, passthrough.Admission{
		Classification:       &classification,
		Source:               "proxy",
		Gate:                 h.creditGate,
		Limits:               h.usageLimitSvc,
		UserID:               userID,
		OrganizationID:       &orgID,
		ModelKey:             model,
		EstimatedInputTokens: passthrough.EstimateBodyTokens(c),
	})
	return h.forwardPassthrough()(ctx, c, h.forwarder, adm.Provider, "/responses",
		func(status int, usage *inference.PassthroughUsage, ids passthrough.UsageIdentity) bool {
			h.rememberOrgKey(ctx, usage, route.CredentialID, model, userID, &orgID)
			return passthrough.RecordUsage(c, h.usageTrackingSvc, h.usageLimitSvc, userID, model,
				route.Alias, status, usage, ids)
		}, adm)
}

func (h *ResponseHandler) remember(ctx context.Context, usage *inference.PassthroughUsage, provider *domainmodel.Provider, modelPublicID string, userID uint, orgID *uint) {
	if h.routes == nil || usage == nil || usage.ResponseID == "" || provider == nil {
		return
	}
	if err := h.saveRoute(ctx, responseroute.Route{
		ResponseID: usage.ResponseID, ProviderID: provider.ID, UserID: userID, OrganizationID: orgID,
		ModelPublicID: modelPublicID,
	}); err != nil {
		log.Warn().Err(err).Str("response_id", usage.ResponseID).Msg("[responses] could not record the response route")
	}
}

const saveRouteTimeout = 5 * time.Second

func (h *ResponseHandler) saveRoute(ctx context.Context, route responseroute.Route) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveRouteTimeout)
	defer cancel()
	return h.routes.Save(ctx, route)
}

func (h *ResponseHandler) rememberOrgKey(ctx context.Context, usage *inference.PassthroughUsage, credentialID int64, modelPublicID string, userID uint, orgID *uint) {
	if h.routes == nil || usage == nil || usage.ResponseID == "" || credentialID == 0 {
		return
	}
	if err := h.saveRoute(ctx, responseroute.Route{
		ResponseID: usage.ResponseID, OrgCredentialID: &credentialID, UserID: userID, OrganizationID: orgID,
		ModelPublicID: modelPublicID,
	}); err != nil {
		log.Warn().Err(err).Str("response_id", usage.ResponseID).Msg("[responses] could not record the org-key response route")
	}
}

func (h *ResponseHandler) previousRoute(ctx context.Context, c *gin.Context, raw []byte, userID uint) *responseroute.Route {
	if h.routes == nil {
		return nil
	}
	var body struct {
		PreviousResponseID string `json:"previous_response_id"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || strings.TrimSpace(body.PreviousResponseID) == "" {
		return nil
	}
	route, err := h.routes.Find(ctx, strings.TrimSpace(body.PreviousResponseID), userID)
	if err != nil || route == nil || !h.ownedByRequestOrg(ctx, c, route) {
		return nil
	}
	return route
}

func (h *ResponseHandler) ownedByRequestOrg(ctx context.Context, c *gin.Context, route *responseroute.Route) bool {
	if route.OrganizationID == nil || *route.OrganizationID == 0 {
		return true
	}
	subject := usagelimitguard.ResolveSubject(ctx, c, h.usageLimitSvc, route.UserID)
	return byokroute.OrgID(c, subject) == *route.OrganizationID
}

func (h *ResponseHandler) continuationOf(ctx context.Context, c *gin.Context, raw []byte, requested string, userID uint) *modelrouter.Continuation {
	if !modelrouter.IsVirtualModel(requested) {
		return nil
	}
	route := h.previousRoute(ctx, c, raw, userID)
	if route == nil {
		return nil
	}
	return &modelrouter.Continuation{Model: route.ModelPublicID, ProviderID: route.ProviderID}
}

// GetResponse handles GET /v1/responses/:response_id.
// @Summary Retrieve a response
// @Description Forwards the retrieve to the provider that produced the response id and relays its answer unchanged.
// @Tags Responses API
// @Security BearerAuth
// @Produce json
// @Param response_id path string true "Response ID"
// @Success 200 {object} object "The provider's response object, unchanged"
// @Failure 404 {object} ErrorResponse "Unknown response id"
// @Router /v1/responses/{response_id} [get]
func (h *ResponseHandler) GetResponse(c *gin.Context) {
	h.forwardByID(c, "")
}

// DeleteResponse handles DELETE /v1/responses/:response_id.
// @Summary Delete a response
// @Description Forwards the delete to the provider that produced the response id and relays its answer unchanged.
// @Tags Responses API
// @Security BearerAuth
// @Produce json
// @Param response_id path string true "Response ID"
// @Success 200 {object} object "The provider's answer, unchanged"
// @Failure 404 {object} ErrorResponse "Unknown response id"
// @Router /v1/responses/{response_id} [delete]
func (h *ResponseHandler) DeleteResponse(c *gin.Context) {
	h.forwardByID(c, "")
}

// CancelResponse handles POST /v1/responses/:response_id/cancel.
// @Summary Cancel a response
// @Description Forwards the cancel to the provider that produced the response id and relays its answer unchanged.
// @Tags Responses API
// @Security BearerAuth
// @Produce json
// @Param response_id path string true "Response ID"
// @Success 200 {object} object "The provider's answer, unchanged"
// @Failure 404 {object} ErrorResponse "Unknown response id"
// @Router /v1/responses/{response_id}/cancel [post]
func (h *ResponseHandler) CancelResponse(c *gin.Context) {
	h.forwardByID(c, "/cancel")
}

// ListInputItems handles GET /v1/responses/:response_id/input_items (and the
// legacy /items spelling).
// @Summary List a response's input items
// @Description Forwards the list to the provider that produced the response id and relays its answer unchanged.
// @Tags Responses API
// @Security BearerAuth
// @Produce json
// @Param response_id path string true "Response ID"
// @Success 200 {object} object "The provider's list, unchanged"
// @Failure 404 {object} ErrorResponse "Unknown response id"
// @Router /v1/responses/{response_id}/input_items [get]
func (h *ResponseHandler) ListInputItems(c *gin.Context) {
	h.forwardByID(c, "/input_items")
}

func (h *ResponseHandler) forwardByID(c *gin.Context, suffix string) {
	ctx := c.Request.Context()
	user, ok := contract.AppUserFromContext(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "unauthorized", "")
		return
	}
	responseID := strings.TrimSpace(c.Param("response_id"))
	if responseID == "" || h.routes == nil || h.providers == nil {
		writeError(c, http.StatusNotFound, "response not found", "response_not_found")
		return
	}
	route, err := h.routes.Find(ctx, responseID, user.ID)
	if err != nil {
		writeError(c, http.StatusInternalServerError, "could not resolve the response", "internal_error")
		return
	}
	if route == nil || route.UserID != user.ID || !h.ownedByRequestOrg(ctx, c, route) {
		writeError(c, http.StatusNotFound, "response not found", "response_not_found")
		return
	}
	if route.OrgCredentialID != nil {
		h.forwardByIDOrgKey(c, route, suffix)
		return
	}
	provider, err := h.providers.GetByID(ctx, route.ProviderID)
	if err != nil || provider == nil {
		writeError(c, http.StatusNotFound, "response not found", "response_not_found")
		return
	}

	middlewares.CaptureRawBody(c)
	if middlewares.RawBodyTooLarge(c) {
		writeError(c, http.StatusRequestEntityTooLarge, fmt.Sprintf("request body must be at most %d bytes", middlewares.MaxRawBodyBytes), "request_too_large")
		return
	}
	if _, ok := middlewares.RawBody(c); !ok && c.Request.ContentLength != 0 {
		writeError(c, http.StatusBadRequest, "request body could not be read", "invalid_request")
		return
	}
	path := "/responses/" + responseID + suffix
	if q := c.Request.URL.RawQuery; q != "" {
		path += "?" + q
	}
	handled, err := passthrough.Forward(ctx, c, h.forwarder, provider, path, nil, passthrough.Admission{
		AllowEmptyBody: true,
		Source:         "proxy",
		UserID:         user.ID,
		ModelKey:       responseID,
		Provider:       provider,
	})
	h.finish(c, handled, err)
}

type responseKeyRouter interface {
	RouteForResponse(ctx context.Context, orgID uint, credentialID int64) (*orgcredential.Route, error)
}

func (h *ResponseHandler) forwardByIDOrgKey(c *gin.Context, route *responseroute.Route, suffix string) {
	ctx := c.Request.Context()
	var orgID uint
	if route.OrganizationID != nil {
		orgID = *route.OrganizationID
	}
	var key *orgcredential.Route
	var err error
	if r, ok := h.byok.(responseKeyRouter); ok {
		key, err = r.RouteForResponse(ctx, orgID, *route.OrgCredentialID)
	}
	if errors.Is(err, orgcredential.ErrNoServableKey) {
		writeError(c, http.StatusServiceUnavailable, byokroute.UnavailableMessage, byokroute.ErrorType)
		return
	}
	if err != nil {
		log.Warn().Err(err).Uint("org_id", orgID).Msg("[responses] org key lookup for a stored response failed")
		writeError(c, http.StatusServiceUnavailable, "the organization's provider key could not be looked up; retry", "service_unavailable")
		return
	}
	if key == nil {
		writeError(c, http.StatusNotFound, "response not found", "response_not_found")
		return
	}
	middlewares.CaptureRawBody(c)
	if middlewares.RawBodyTooLarge(c) {
		writeError(c, http.StatusRequestEntityTooLarge, fmt.Sprintf("request body must be at most %d bytes", middlewares.MaxRawBodyBytes), "request_too_large")
		return
	}
	if _, ok := middlewares.RawBody(c); !ok && c.Request.ContentLength != 0 {
		writeError(c, http.StatusBadRequest, "request body could not be read", "invalid_request")
		return
	}
	path := "/responses/" + route.ResponseID + suffix
	if q := c.Request.URL.RawQuery; q != "" {
		path += "?" + q
	}
	provider := key.Provider()
	handled, ferr := passthrough.Forward(ctx, c, h.forwarder, provider, path, nil, passthrough.Admission{
		AllowEmptyBody: true,
		Source:         "proxy",
		UserID:         route.UserID,
		ModelKey:       route.ResponseID,
		Provider:       provider,
		Credential:     key.Credential(),
	})
	h.finish(c, handled, ferr)
}

func (h *ResponseHandler) finish(c *gin.Context, handled bool, err error) {
	var routeErr *modelroute.Error
	if errors.As(err, &routeErr) {
		writeRouteError(c, err)
		return
	}
	if !handled {
		writeError(c, http.StatusInternalServerError, "request was not forwarded", "internal_error")
		return
	}
	if err == nil {
		return
	}
	if creditgate.WriteAdmissionRefusal(c, err) {
		return
	}
	var forwardErr *passthrough.ForwardError
	if errors.As(err, &forwardErr) {
		writeError(c, http.StatusBadGateway, forwardErr.ClientMessage(), "upstream_error")
		return
	}
	status := http.StatusBadRequest
	switch {
	case platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound):
		status = http.StatusNotFound
	case platformerrors.IsErrorType(err, platformerrors.ErrorTypeForbidden):
		status = http.StatusForbidden
	}
	log.Warn().Err(err).Int("status", status).Msg("[responses] request refused before it was forwarded")
	writeError(c, status, responses.ErrorText(err), "")
}
