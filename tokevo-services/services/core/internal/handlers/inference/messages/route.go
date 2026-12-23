package messages

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/middleware"
	"tokevo/core/internal/responses"
)

type MessagesRoute struct {
	messagesHandler *MessagesHandler
	authHandler     contract.AuthGate
	logger          zerolog.Logger
}

func NewMessagesRoute(
	messagesHandler *MessagesHandler,
	authHandler contract.AuthGate,
	logger zerolog.Logger,
) *MessagesRoute {
	return &MessagesRoute{
		messagesHandler: messagesHandler,
		authHandler:     authHandler,
		logger:          logger,
	}
}

func (r *MessagesRoute) RegisterRouter(router gin.IRouter) {
	group := router.Group("/messages")
	group.Use(middlewares.DebugRequestResponse(r.logger))

	reg := contract.NewRegistrar(group, nil, contract.ServiceCore, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAPIKeyOrJWT,
		TargetAuthzKind: contract.AuthzAPIKeyOrJWT,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
		Frozen:          true,
	}
	mw := r.authHandler.RequireAuth()
	reg.Register(http.MethodPost, "", policy, r.CreateMessage, mw)
	reg.Register(http.MethodPost, "/count_tokens", policy, r.CountTokens, mw)
}

func (r *MessagesRoute) CreateMessage(reqCtx *gin.Context) {
	user, ok := contract.AppUserFromContext(reqCtx)
	if !ok {
		responses.HandleNewError(reqCtx, platformerrors.ErrorTypeUnauthorized, "authentication required", "2f278e0b-6f19-4c38-a89f-b728964c83f1")
		return
	}
	middlewares.CaptureRawBody(reqCtx)
	if err := r.messagesHandler.CreateMessage(reqCtx.Request.Context(), reqCtx, user.ID); err != nil {
		creditgate.WriteAdmissionRefusal(reqCtx, err)
	}
}

// CountTokens
// @Summary Count tokens for a message
// @Description Forwards the count_tokens request to the provider that serves the requested model and relays its answer unchanged. Not a generation: nothing is admitted or metered.
// @Tags Anthropic Messages API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param request body object true "Anthropic count_tokens request; forwarded as sent"
// @Success 200 {object} object "The provider's count, unchanged"
// @Failure 400 {object} object "Missing body or model"
// @Failure 404 {object} object "Unknown model"
// @Router /v1/messages/count_tokens [post]
func (r *MessagesRoute) CountTokens(reqCtx *gin.Context) {
	user, ok := contract.AppUserFromContext(reqCtx)
	if !ok {
		responses.HandleNewError(reqCtx, platformerrors.ErrorTypeUnauthorized, "authentication required", "bdab2a3e-3b69-47da-85ad-d7793d763ee0")
		return
	}
	middlewares.CaptureRawBody(reqCtx)
	_ = r.messagesHandler.CountTokens(reqCtx.Request.Context(), reqCtx, user.ID)
}
