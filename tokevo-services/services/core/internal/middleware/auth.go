package middlewares

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tokevo/contract"
	"tokevo/core/internal/domain"
	"tokevo/core/internal/responses"
)

const principalContextKey = "principal"

// RequireGatewayPrincipal turns the caller AcceptGatewayJWT verified into the
// domain principal handlers read, and refuses a request that has none. Core
// checks no credential of its own: sessions, API keys and identity-provider
// tokens stop at the gateway.
func RequireGatewayPrincipal(issuer string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ar, ok := contract.AuthorizedRequestFromContext(c)
		if !ok {
			responses.HandleErrorWithStatus(c, http.StatusUnauthorized, errors.New("authentication required"), "unauthorized")
			return
		}
		setPrincipal(c, principalFromAuthorizedRequest(ar, issuer))
		c.Next()
	}
}

func principalFromAuthorizedRequest(ar contract.AuthorizedRequest, fallbackIssuer string) domain.Principal {
	id := ar.Principal.Subject
	if ar.Principal.ID > 0 {
		id = strconv.FormatInt(ar.Principal.ID, 10)
	}
	method := domain.AuthMethodJWT
	if ar.Principal.Type == contract.PrincipalAPIKey {
		method = domain.AuthMethodAPIKey
	}
	attrs := map[string]any{}
	if ar.Principal.OrgID != 0 {
		attrs["organization_id"] = ar.Principal.OrgID
		attrs["tokevo.principal.organization_id"] = ar.Principal.OrgID
	}
	if ar.Scope.Kind != "" {
		attrs["tokevo.scope.kind"] = string(ar.Scope.Kind)
	}
	if ar.Scope.ID != 0 {
		attrs["tokevo.scope.id"] = ar.Scope.ID
	}
	credentials := map[string]string{
		"auth_method":    "gateway_delegation",
		"principal_type": string(ar.Principal.Type),
		"request_id":     ar.RequestID,
	}
	// The canonical key id from the delegation JWT's
	// tokevo.principal.api_key_id claim (billing A2a). Bridging it into
	// Credentials is what makes APIKeyIDFromContext — and therefore
	// usage-row key attribution — work on the gateway-fronted path, where
	// core never sees the raw key.
	if ar.Principal.APIKeyID != "" {
		credentials["api_key_id"] = ar.Principal.APIKeyID
	}
	// The key's manual agent classification (tokevo.principal.agent_*),
	// bridged the same way so usage capture stamps what the credential
	// carried at admission. buildAR already refused it on non-key principals.
	if ar.Principal.AgentID != "" {
		credentials["agent_id"] = ar.Principal.AgentID
		credentials["agent_type"] = ar.Principal.AgentType
		credentials["agent_revision"] = strconv.FormatInt(ar.Principal.AgentRevision, 10)
	}
	return domain.Principal{
		ID:          id,
		AuthMethod:  method,
		Subject:     ar.Principal.Subject,
		Issuer:      fallbackIssuer,
		Email:       ar.Principal.Email,
		Attributes:  attrs,
		Scopes:      []string{ar.Permission},
		Credentials: credentials,
	}
}

// PrincipalFromContext returns the authenticated principal, if any.
func PrincipalFromContext(c *gin.Context) (domain.Principal, bool) {
	val, ok := c.Get(principalContextKey)
	if !ok {
		return domain.Principal{}, false
	}
	principal, ok := val.(domain.Principal)
	return principal, ok
}

// IsAPIKeyPrincipal reports whether the current request authenticated via API key.
func IsAPIKeyPrincipal(c *gin.Context) bool {
	p, ok := PrincipalFromContext(c)
	return ok && p.AuthMethod == domain.AuthMethodAPIKey
}

// APIKeyIDFromContext returns the authenticated API key's id (the auth-side
// api_keys.id UUID) when the request authenticated with an API key: validated
// directly against core/auth, or gateway-fronted, where the delegation JWT's
// tokevo.principal.api_key_id claim is bridged into Credentials by
// principalFromAuthorizedRequest. Nil for any other principal, and for a
// delegation token minted without the claim.
func APIKeyIDFromContext(c *gin.Context) *string {
	p, ok := PrincipalFromContext(c)
	if !ok || p.AuthMethod != domain.AuthMethodAPIKey {
		return nil
	}
	id := strings.TrimSpace(p.Credentials["api_key_id"])
	if id == "" {
		return nil
	}
	return &id
}

// AgentAttribution is the API key's manual agent classification as the
// delegation token carried it: the grouping identity, its type and the
// assignment revision observed at admission. Zero value = unassigned.
type AgentAttribution struct {
	ID       string
	Type     string
	Revision int64
}

// AgentAttributionFromContext returns the agent classification bridged from
// the tokevo.principal.agent_* claims, or nil when the request did not
// authenticate with an assigned API key. It is attribution metadata for the
// usage fact and never an authorization input.
func AgentAttributionFromContext(c *gin.Context) *AgentAttribution {
	p, ok := PrincipalFromContext(c)
	if !ok || p.AuthMethod != domain.AuthMethodAPIKey {
		return nil
	}
	id := strings.TrimSpace(p.Credentials["agent_id"])
	if id == "" {
		return nil
	}
	out := &AgentAttribution{ID: id, Type: strings.TrimSpace(p.Credentials["agent_type"])}
	if rev, err := strconv.ParseInt(p.Credentials["agent_revision"], 10, 64); err == nil && rev > 0 {
		out.Revision = rev
	}
	return out
}

func setPrincipal(c *gin.Context, principal domain.Principal) {
	c.Set(principalContextKey, principal)
	// expose commonly-used identity values for downstream handlers
	c.Set("user_id", principal.ID)
	c.Set("user_email", principal.Email)
	if len(principal.Roles) > 0 {
		c.Set("realm_roles", principal.Roles)
	}
	if orgID, ok := principalOrganizationID(principal.Attributes); ok {
		c.Set("organization_id", uint(orgID)) //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
		c.Request.Header.Set("X-Tokevo-Authz-Organization-ID", strconv.FormatInt(orgID, 10))
	}
	c.Request.Header.Set("X-Principal-Id", principal.ID)
	c.Request.Header.Set("X-Auth-Method", string(principal.AuthMethod))
	if principal.ID != "" {
		c.Request.Header.Set("X-User-ID", principal.ID)
	}
	if principal.Subject != "" {
		c.Request.Header.Set("X-User-Subject", principal.Subject)
	}
	if principal.Username != "" {
		c.Request.Header.Set("X-User-Username", principal.Username)
	}
	if principal.Email != "" {
		c.Request.Header.Set("X-User-Email", principal.Email)
	}
	if len(principal.Scopes) > 0 {
		c.Request.Header.Set("X-Scopes", strings.Join(principal.Scopes, " "))
	}
}

func principalOrganizationID(attrs map[string]any) (int64, bool) {
	for _, key := range []string{"tokevo.principal.organization_id", "organization_id"} {
		if id, ok := int64Attribute(attrs[key]); ok && id > 0 {
			return id, true
		}
	}
	return 0, false
}

func int64Attribute(value any) (int64, bool) {
	switch v := value.(type) {
	case int:
		return int64(v), true
	case int64:
		return v, true
	case int32:
		return int64(v), true
	case uint:
		return int64(v), true //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
	case uint64:
		if v <= uint64(^uint(0)>>1) {
			return int64(v), true
		}
	case uint32:
		return int64(v), true
	case float64:
		if v == float64(int64(v)) {
			return int64(v), true
		}
	case string:
		if parsed, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

// GetUserIDFromContext returns the authenticated user's ID as a string
func GetUserIDFromContext(c *gin.Context) string {
	principal, ok := PrincipalFromContext(c)
	if !ok {
		return ""
	}
	return principal.ID
}

// AuditUserRef returns the caller's identity for uuid audit columns
// (created_by / updated_by), or nil when no UUID-shaped identity is available.
//
// Principal.ID is the Keycloak subject (a UUID) for JWT logins but the numeric
// tokevo user id for API-key callers. Writing the numeric id into a uuid
// column fails with "invalid input syntax for type uuid", so callers must not
// pass Principal.ID directly. This helper prefers Principal.ID when it is a
// UUID, falls back to Principal.Subject (the Keycloak UUID, which API-key
// principals still carry), and otherwise returns nil so the column is stored
// NULL — matching rows created before attribution existed.
func AuditUserRef(c *gin.Context) *string {
	principal, ok := PrincipalFromContext(c)
	if !ok {
		return nil
	}
	return PrincipalUUIDRef(principal)
}

// PrincipalUUIDRef returns a pointer to the first UUID-valid identifier on the
// principal (ID, then Subject), or nil when neither is a UUID. Exposed for
// handlers that already hold a resolved principal.
func PrincipalUUIDRef(principal domain.Principal) *string {
	for _, candidate := range []string{principal.ID, principal.Subject} {
		s := strings.TrimSpace(candidate)
		if s == "" {
			continue
		}
		if _, err := uuid.Parse(s); err == nil {
			return &s
		}
	}
	return nil
}
