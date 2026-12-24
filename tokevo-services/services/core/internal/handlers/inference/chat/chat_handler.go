package chat

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"tokevo/core/internal/domain/catalog/routingcost"

	"github.com/gin-gonic/gin"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/billing/billingroute"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/routing/orgcredential"
	"tokevo/core/internal/domain/usage/usagetracking"
	modelHandler "tokevo/core/internal/handlers/catalog/models"
	"tokevo/core/internal/handlers/inference/byokroute"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/handlers/inference/modelroute"
	"tokevo/core/internal/handlers/inference/passthrough"
	"tokevo/core/internal/handlers/inference/unknownmodel"
	usagelimitguard "tokevo/core/internal/handlers/inference/usagelimitguard"
	"tokevo/core/internal/infra/inference"
	middlewares "tokevo/core/internal/middleware"
)

type providerResolver interface {
	SelectProviderModelForModelPublicID(ctx context.Context, modelPublicID string) (*domainmodel.ProviderModel, *domainmodel.Provider, error)
}

type ChatHandler struct {
	forwarder        passthrough.Forwarder
	resolver         providerResolver
	usageTrackingSvc *usagetracking.Service
	usageLimitSvc    *usagelimits.Service

	creditGate  *creditgate.Gate
	modelRouter modelroute.Router

	byok    byokroute.Router
	virtual modelroute.VirtualModels

	forward forwardFunc
}

type forwardFunc func(context.Context, *gin.Context, passthrough.Forwarder, *domainmodel.Provider, string, passthrough.UsageRecorder, passthrough.Admission) (bool, error)

func (h *ChatHandler) forwardPassthrough() forwardFunc {
	if h.forward != nil {
		return h.forward
	}
	return passthrough.Forward
}

func NewChatHandler(
	inferenceProvider *inference.InferenceProvider,
	providerHandler *modelHandler.ProviderHandler,
	usageTrackingSvc *usagetracking.Service,
	usageLimitSvc *usagelimits.Service,
	creditGate *creditgate.Gate,
	modelRouter *modelrouter.Router,
	byok *orgcredential.Service,
	virtualModels *domainmodel.VirtualModelService,
) *ChatHandler {
	h := &ChatHandler{
		forwarder:        inferenceProvider,
		resolver:         providerHandler,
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

func (h *ChatHandler) Forward(ctx context.Context, c *gin.Context, userID uint) error {
	raw, ok := middlewares.RawBody(c)
	if !ok || len(raw) == 0 {
		return platformerrors.NewError(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeValidation,
			fmt.Sprintf("request body is required and must be at most %d bytes", middlewares.MaxRawBodyBytes),
			nil, "c9d0e1f2-a3b4-4c5d-6e7f-8a9b0c1d2e3f")
	}

	if !passthrough.IsJSONObjectRequest(c, raw) {
		return platformerrors.NewError(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeValidation,
			"request body must be a JSON object", nil, "3f6c1d2e-7a8b-4c9d-0e1f-2a3b4c5d6e7f")
	}

	ctx = routingcost.WithRequest(ctx, raw)
	c.Request = c.Request.WithContext(ctx)
	model := strings.TrimSpace(passthrough.ModelOfRequest(c, raw))
	if model == "" {
		return platformerrors.NewError(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeValidation,
			"model is required", nil, "7a2b9c4d-1e3f-4a5b-8c6d-9e0f1a2b3c4d")
	}
	resolveStart := time.Now()
	chain, err := modelroute.Plan(ctx, c, modelroute.ChainRequest{
		Requested: model, Dialect: modelrouter.DialectChat, UserID: userID, Generates: true,
		Virtual: h.virtual, Router: h.modelRouter, Resolve: h.resolver.SelectProviderModelForModelPublicID,
	})
	if err != nil {
		passthrough.ObserveModelResolution(c, resolveStart, inferencemetrics.OutcomeRejected)
		inferencemetrics.ObserveReject(inferencemetrics.StageModel, inferencemetrics.CodeModelRoutingFailed)
		return err
	}
	return chain.Run(ctx, c, func(a modelroute.Attempt) error {
		return h.serve(ctx, c, userID, a, resolveStart)
	})
}

func (h *ChatHandler) serve(ctx context.Context, c *gin.Context, userID uint, attempt modelroute.Attempt, resolveStart time.Time) error {
	model := attempt.Model
	providerModel, provider, err := h.resolver.SelectProviderModelForModelPublicID(ctx, model)
	limitSubject := usagelimitguard.ResolveSubject(ctx, c, h.usageLimitSvc, userID)

	platformRoutable := err == nil && providerModel != nil && provider != nil
	passthrough.ObserveModelResolution(c, resolveStart, passthrough.ModelResolutionOutcome(err, platformRoutable))
	byokModel := model
	if platformRoutable {
		byokModel = passthrough.CanonicalModelKey(model, providerModel)
	}
	route, keyUnavailable := byokroute.Lookup(ctx, h.byok, c, limitSubject, byokModel, orgcredential.DialectChat, platformRoutable)
	if keyUnavailable {
		writeKeyUnavailable(c)
		return nil
	}
	if route != nil {
		handled, ferr := h.forwardOrgKey(ctx, c, userID, byokModel, route, limitSubject)
		switch byokroute.After(c, route, ferr) {
		case byokroute.Served:
			if !handled {
				return platformerrors.NewError(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeInternal,
					"chat completion was not forwarded", nil, "5b1e7c2a-8d3f-4e6a-9b0c-1d2e3f4a5b6c")
			}
			return ferr
		case byokroute.FallBack:
		case byokroute.Unavailable:
			writeKeyUnavailable(c)
			return nil
		}
	}

	if err != nil {
		if platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
			unknownmodel.Note(c, model)
		}
		return platformerrors.AsError(ctx, platformerrors.LayerHandler, err, "failed to select provider model")
	}
	if providerModel == nil || provider == nil {
		unknownmodel.Note(c, model)
		return platformerrors.NewError(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeNotFound,
			fmt.Sprintf("model not found: %s", model), nil, "d0e1f2a3-b4c5-4d6e-7f8a-9b0c1d2e3f4a")
	}
	model = passthrough.CanonicalModelKey(model, providerModel)

	upstream := domainmodel.UpstreamModelID(providerModel)

	classification := billingroute.MustLookup("POST", "/v1/chat/completions")

	handled, err := h.forwardPassthrough()(ctx, c, h.forwarder, provider, "/chat/completions",
		func(status int, usage *inference.PassthroughUsage, ids passthrough.UsageIdentity) bool {
			return passthrough.RecordUsage(c, h.usageTrackingSvc, h.usageLimitSvc, userID, model,
				provider.DisplayName, status, usage, ids)
		},
		passthrough.Admission{
			UpstreamModel:     upstream,
			EnsureStreamUsage: true,
			Classification:    &classification,
			Source:            "proxy",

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
	if !handled {
		return platformerrors.NewError(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeInternal,
			"chat completion was not forwarded", nil, "e1f2a3b4-c5d6-4e7f-8a9b-0c1d2e3f4a5b")
	}
	return err
}

func (h *ChatHandler) forwardOrgKey(ctx context.Context, c *gin.Context, userID uint, model string,
	route *orgcredential.Route, subject usagelimits.Subject) (bool, error) {
	orgID := byokroute.OrgID(c, subject)
	classification := billingroute.MustLookup("POST", "/v1/chat/completions")
	adm := byokroute.Configure(ctx, c, h.byok, route, passthrough.Admission{
		EnsureStreamUsage:    true,
		Classification:       &classification,
		Source:               "proxy",
		Gate:                 h.creditGate,
		Limits:               h.usageLimitSvc,
		UserID:               userID,
		OrganizationID:       &orgID,
		ModelKey:             model,
		EstimatedInputTokens: passthrough.EstimateBodyTokens(c),
	})
	return h.forwardPassthrough()(ctx, c, h.forwarder, adm.Provider, "/chat/completions",
		func(status int, usage *inference.PassthroughUsage, ids passthrough.UsageIdentity) bool {
			return passthrough.RecordUsage(c, h.usageTrackingSvc, h.usageLimitSvc, userID, model,
				route.Alias, status, usage, ids)
		}, adm)
}

func writeKeyUnavailable(c *gin.Context) {
	c.JSON(http.StatusServiceUnavailable, gin.H{"error": gin.H{
		"message": byokroute.UnavailableMessage,
		"type":    byokroute.ErrorType,
		"code":    byokroute.ErrorType,
	}})
}
