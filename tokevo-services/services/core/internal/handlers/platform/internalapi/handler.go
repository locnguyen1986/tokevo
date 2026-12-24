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
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/domain/platform/adminconfig"
)

// Handler holds the dependencies used by /v1/internal/* endpoints. Wire
// constructs one at boot via NewHandler; every method takes a gin
// context, reads inputs, and returns 4xx + a typed JSON error on
// failure or 200 + a result struct on success.
type Handler struct {
	runtimeConfig *adminconfig.Service
}

// NewHandler builds the handler with its collaborators. All of these
// already exist in the wire graph; this constructor only collects them
// behind one struct so the route file stays terse.
func NewHandler(
	runtimeConfig *adminconfig.Service,
) *Handler {
	return &Handler{
		runtimeConfig: runtimeConfig,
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
// The gateway mints core-access tokens carrying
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
