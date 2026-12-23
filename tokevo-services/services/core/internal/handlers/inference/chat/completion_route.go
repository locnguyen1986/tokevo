package chat

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/handlers/inference/modelroute"
	"tokevo/core/internal/handlers/inference/passthrough"
	middlewares "tokevo/core/internal/middleware"
	"tokevo/core/internal/responses"
)

type ChatCompletionRoute struct {
	chatHandler *ChatHandler
	authHandler contract.AuthGate
}

func NewChatCompletionRoute(
	chatHandler *ChatHandler,
	authHandler contract.AuthGate,
) *ChatCompletionRoute {
	return &ChatCompletionRoute{
		chatHandler: chatHandler,
		authHandler: authHandler,
	}
}

func (chatCompletionRoute *ChatCompletionRoute) RegisterRouter(parent *gin.RouterGroup) {
	reg := contract.NewRegistrar(parent, nil, contract.ServiceCore, nil)
	reg.Register(http.MethodPost, "/completions", contract.RoutePolicy{
		AuthzKind:       contract.AuthzAPIKeyOrJWT,
		TargetAuthzKind: contract.AuthzAPIKeyOrJWT,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
		Frozen:          true,
	}, chatCompletionRoute.PostCompletion, chatCompletionRoute.authHandler.RequireAuth())
}

// PostCompletion
// @Summary Create a chat completion
// @Description Forwards an OpenAI-compatible chat completion request to the provider that serves the requested model and relays the provider's response unchanged (JSON or SSE).
// @Description
// @Description The request body is sent to the provider byte-for-byte with two exceptions: `model` is replaced by the provider's own model id, and for streaming requests `stream_options.include_usage` is set to true so usage can be metered. Nothing else is added, removed, trimmed or reordered. The settled generation id is returned in the `X-Tokevo-Execution-Id` response header.
// @Description
// @Description `model` is required. Requests whose output length cannot be bounded (no `max_tokens` in the body and no `max_completion_tokens` cap on the model catalog) are refused with 422 for billed organizations.
// @Tags Chat Completions API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Produce text/event-stream
// @Param request body object true "OpenAI chat completion request; forwarded to the provider as sent"
// @Success 200 {object} object "The provider's response, unchanged"
// @Success 200 {string} string "The provider's SSE stream, unchanged (when stream=true)"
// @Failure 400 {object} responses.ErrorResponse "Missing body or model, or a body that is not a JSON object"
// @Failure 401 {object} responses.ErrorResponse "Unauthorized - missing or invalid authentication"
// @Failure 404 {object} responses.ErrorResponse "Unknown model"
// @Failure 422 {object} responses.ErrorResponse "The request cannot be bounded for billing"
// @Failure 502 {object} responses.ErrorResponse "The provider could not be reached"
// @Router /v1/chat/completions [post]
func (chatCompletionRoute *ChatCompletionRoute) PostCompletion(reqCtx *gin.Context) {
	user, ok := contract.AppUserFromContext(reqCtx)
	if !ok {
		responses.HandleNewError(reqCtx, platformerrors.ErrorTypeUnauthorized, "authentication required", "81b47b8b-ddaa-4819-a7b4-a29042c60100")
		return
	}

	middlewares.CaptureRawBody(reqCtx)

	err := chatCompletionRoute.chatHandler.Forward(reqCtx.Request.Context(), reqCtx, user.ID)
	if err == nil {
		return
	}

	if creditgate.WriteAdmissionRefusal(reqCtx, err) {
		return
	}
	var routeErr *modelroute.Error
	if errors.As(err, &routeErr) {
		responses.HandleErrorWithStatus(reqCtx, routeErr.Status, err, routeErr.Message)
		return
	}
	var forwardErr *passthrough.ForwardError
	if errors.As(err, &forwardErr) {
		responses.HandleNewError(reqCtx, platformerrors.ErrorTypeExternal, forwardErr.ClientMessage(), "0d9a5f31-6c7e-4b02-9f14-2a7c8e5b1d46")
		return
	}
	responses.HandleError(reqCtx, err, "chat completion request rejected")
}
