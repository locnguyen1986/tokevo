// Package internalapi exposes the cluster-private /v1/internal/* surface
// that tokevo-gateway uses to read its runtime configuration, report its
// environment and trigger maintenance jobs without ever touching the
// Postgres credentials.
//
// Every endpoint here is reachable only when AcceptGatewayJWT has populated contract.AuthorizedRequest from a delegation JWT
// whose purpose claim is "core-access". Handler-level middleware
// (RequireCoreAccessPurpose) re-asserts that constraint as defense in
// depth: a future code change that loosens AcceptGatewayJWT's purpose
// allowlist cannot accidentally expose /v1/internal/* to MCP-connector
// tokens.
package internalapi

import (
	"context"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/domain/adminconfig"
)

// RefreshTokenSweeper is the one thing /v1/internal/sessions/sweep needs from
// the refresh-token store. The implementation lives in internal/infra/auth; the
// interface is declared here so this package never imports it.
type RefreshTokenSweeper interface {
	CleanExpired(ctx context.Context) error
}

// Handler holds the dependencies used by /v1/internal/* endpoints. Wire
// constructs one at boot via NewHandler; every method takes a gin
// context, reads inputs, and returns 4xx + a typed JSON error on
// failure or 200 + a result struct on success.
type Handler struct {
	refreshTokenStore RefreshTokenSweeper
	runtimeConfig     *adminconfig.Service
}

// NewHandler builds the handler with its collaborators. All of these
// already exist in the wire graph; this constructor only collects them
// behind one struct so the route file stays terse.
func NewHandler(
	refreshTokenStore RefreshTokenSweeper,
	runtimeConfig *adminconfig.Service,
) *Handler {
	return &Handler{
		refreshTokenStore: refreshTokenStore,
		runtimeConfig:     runtimeConfig,
	}
}

// errorBody is the consistent shape this package returns on failure.
type errorBody struct {
	Error string `json:"error"`
}

func writeError(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, errorBody{Error: msg})
}

// RequireCoreAccessPurpose rejects any request whose delegation JWT
// purpose isn't "core-access". This is the per-prefix guard of
// /v1/internal/*. AcceptGatewayJWT may legitimately
// accept other purposes (mcp.connector.outbound, responses.tool-call)
// on other routes; this layer narrows the window further.
//
// The HTTPDispatcher mints core-access tokens carrying
// permissions=["core-access"] (or the route's explicit permission when
// AR.Permission is set). Either case is acceptable here as long as
// the verified purpose claim was core-access — the middleware reads
// it from the contract.AuthorizedRequest the AcceptGatewayJWT
// middleware populated upstream.
func RequireCoreAccessPurpose() gin.HandlerFunc {
	return func(c *gin.Context) {
		ar, ok := contract.AuthorizedRequestFromContext(c)
		if !ok {
			writeError(c, http.StatusUnauthorized, "authorization required")
			return
		}
		// AcceptGatewayJWT stores the verified purpose on AR.Permission
		// when the token's only permission is a recognised purpose
		// MCP / tool-call tokens use other
		// purposes; the dispatcher minted ours with core-access.
		if !slices.Contains([]string{contract.PurposeCoreAccess}, ar.Permission) {
			writeError(c, http.StatusForbidden, "purpose=core-access required for /v1/internal/* endpoints")
			return
		}
		c.Next()
	}
}

// --- POST /v1/internal/sessions/sweep ---

type sweepResponse struct {
	Status string `json:"status"`
}

// SessionsSweep deletes refresh tokens whose expires_at has passed.
// Idempotent (DELETE WHERE expired). Called by the gateway's
// refresh-token reaper job.
func (h *Handler) SessionsSweep(c *gin.Context) {
	if h.refreshTokenStore == nil {
		writeError(c, http.StatusInternalServerError, "refresh token store unavailable")
		return
	}
	if err := h.refreshTokenStore.CleanExpired(c.Request.Context()); err != nil {
		writeError(c, http.StatusInternalServerError, "sweep failed")
		return
	}
	c.JSON(http.StatusOK, sweepResponse{Status: "ok"})
}
