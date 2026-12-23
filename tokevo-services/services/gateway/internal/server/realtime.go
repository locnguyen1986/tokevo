package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	pkgdelegation "tokevo/contract/authz/delegation"
)

const (
	realtimeTokenPrefix     = "tkrt_"
	realtimeEphemeralHeader = "X-Tokevo-Realtime-Ephemeral"
	subprotocolKeyPrefix    = "openai-insecure-api-key."
)

func isRealtimeTokenPath(method, path string) bool {
	return (method == http.MethodGet && path == "/v1/realtime") ||
		(method == http.MethodPost && path == "/v1/realtime/calls")
}

func liftRealtimeToken(r *http.Request) (token string, present bool, refused string) {
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(auth, "Bearer "+realtimeTokenPrefix) {
		r.Header.Del("Authorization")
		return strings.TrimPrefix(strings.TrimPrefix(auth, "Bearer "), realtimeTokenPrefix), true, ""
	}
	values := r.Header.Values("Sec-WebSocket-Protocol")
	if len(values) == 0 {
		return "", false, ""
	}
	var kept []string
	for _, v := range values {
		for _, p := range strings.Split(v, ",") {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if strings.HasPrefix(p, subprotocolKeyPrefix) {
				secret := strings.TrimPrefix(p, subprotocolKeyPrefix)
				if !strings.HasPrefix(secret, realtimeTokenPrefix) {
					return "", false, "only a Tokevo ephemeral token (tkrt_, from POST /v1/realtime/client_secrets) may be sent as a WebSocket subprotocol"
				}
				token, present = strings.TrimPrefix(secret, realtimeTokenPrefix), true
				continue
			}
			kept = append(kept, p)
		}
	}
	if present {
		r.Header.Del("Sec-WebSocket-Protocol")
		if len(kept) > 0 {
			r.Header.Set("Sec-WebSocket-Protocol", strings.Join(kept, ", "))
		}
	}
	return token, present, ""
}

func (p *coreProxy) serveRealtimeToken(c *gin.Context, class routeClass) bool {
	r := c.Request
	if !strings.HasPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer "+realtimeTokenPrefix) && !hasSubprotocolKey(r) {
		return false
	}
	token, present, refused := liftRealtimeToken(r)
	if refused != "" {
		markCredentialRejected(c)
		c.JSON(http.StatusUnauthorized, gin.H{"error": refused})
		return true
	}
	if !present {
		return false
	}
	if !isRealtimeTokenPath(r.Method, r.URL.Path) {
		markCredentialRejected(c)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "an ephemeral realtime token only opens a realtime session or call"})
		return true
	}
	if p.keys == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "ephemeral tokens are unavailable"})
		return true
	}
	claims, err := pkgdelegation.Verify(token, pkgdelegation.VerifyOptions{
		AcceptedAudience: contract.AudienceCore,
		AllowedPurposes:  []string{contract.PurposeCoreAccess},
		PublicKeys:       p.keys,
		Revocation:       revocationCheckedByCore{},
	})
	if err != nil {
		markCredentialRejected(c)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "ephemeral token is invalid or expired"})
		return true
	}
	markCredentialAccepted(c)
	identity := identityFromClaims(claims)
	if !principalRateLimit(c, p.settings, p.limiter, identity, true) {
		return true
	}
	notFound, admitted := checkNotFoundBudget(c, p.cfg, p.limiter, identity, true, class)
	if !admitted {
		return true
	}
	if !enforceKeyClass(c, identity, true) {
		return true
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set(realtimeEphemeralHeader, "1")
	r.Header.Del("X-API-Key")
	r.Header.Del("Cookie")
	stripCallerScopeHeaders(r.Header)
	c.Request = withRouteClass(r, class)
	keepUpgradeOpen(c)
	p.proxy.ServeHTTP(c.Writer, c.Request)
	notFound.settle(c.Writer.Status())
	return true
}

func identityFromClaims(cl *pkgdelegation.Claims) identityResponse {
	id := identityResponse{
		ID:               cl.Subject,
		Subject:          cl.Subject,
		Email:            cl.TokevoPrincipalEmail,
		APIKeyID:         cl.TokevoPrincipalAPIKeyID,
		KeyClass:         cl.TokevoPrincipalCredentialClass,
		OrganizationID:   cl.TokevoPrincipalOrganizationID,
		BillingSubjectID: cl.TokevoBillingSubjectID,
		AuthMethod:       "session",
	}
	switch cl.TokevoPrincipalType {
	case pkgdelegation.PrincipalAPIKey:
		id.AuthMethod = "api_key"
	case pkgdelegation.PrincipalService:
		id.AuthMethod = "service"
	case pkgdelegation.PrincipalUser:
	}
	return id
}

func hasSubprotocolKey(r *http.Request) bool {
	for _, v := range r.Header.Values("Sec-WebSocket-Protocol") {
		if strings.Contains(v, subprotocolKeyPrefix) {
			return true
		}
	}
	return false
}

func isWebSocketUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket") &&
		strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade")
}

func keepUpgradeOpen(c *gin.Context) {
	if !isWebSocketUpgrade(c.Request) {
		return
	}
	rc := http.NewResponseController(c.Writer)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
}

type revocationCheckedByCore struct{}

func (revocationCheckedByCore) IsRevoked(string) (bool, error) { return false, nil }
