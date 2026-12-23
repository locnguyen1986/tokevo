package systemone

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/handlers/inference/creditgate"
	middlewares "tokevo/core/internal/middleware"
	"tokevo/core/internal/responses"
)

type Route struct {
	handler     *Handler
	authHandler contract.AuthGate
	logger      zerolog.Logger
}

func NewRoute(handler *Handler, authHandler contract.AuthGate, logger zerolog.Logger) *Route {
	return &Route{handler: handler, authHandler: authHandler, logger: logger}
}

func (r *Route) RegisterRouter(router gin.IRouter) {
	group := router.Group("/systemone")
	group.Use(middlewares.DebugRequestResponse(r.logger))

	reg := contract.NewRegistrar(group, nil, contract.ServiceCore, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAPIKeyOrJWT,
		TargetAuthzKind: contract.AuthzAPIKeyOrJWT,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}
	reg.Register(http.MethodPost, "", policy, r.Evaluate, r.authHandler.RequireAuth())
}

// Evaluate
// @Summary Evaluate a state against typed questions (TypeSafe Jev System One)
// @Description Forwards the request byte-for-byte to the Jev provider that serves the requested model and relays its answer unchanged. Only the provider's own model id is substituted. Metered on the response's usage.input_tokens / usage.output_tokens; the generation id is returned in X-Tokevo-Execution-Id.
// @Tags System One API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param request body object true "System One request: {state, model, questions}; forwarded as sent"
// @Success 200 {object} object "The provider's answers, unchanged"
// @Failure 400 {object} object "Missing body or model, or the model is not served by a Jev provider"
// @Failure 402 {object} object "Credit admission refused"
// @Failure 404 {object} object "Unknown model"
// @Failure 502 {object} object "Upstream unreachable"
// @Router /v1/systemone [post]
func (r *Route) Evaluate(reqCtx *gin.Context) {
	user, ok := contract.AppUserFromContext(reqCtx)
	if !ok {
		responses.HandleNewError(reqCtx, platformerrors.ErrorTypeUnauthorized, "authentication required", "so-auth-001")
		return
	}
	middlewares.CaptureRawBody(reqCtx)
	if err := r.handler.Evaluate(reqCtx.Request.Context(), reqCtx, user.ID); err != nil {
		creditgate.WriteAdmissionRefusal(reqCtx, err)
	}
}
