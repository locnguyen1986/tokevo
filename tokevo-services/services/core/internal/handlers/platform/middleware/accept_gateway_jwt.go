package middleware

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"

	"tokevo/contract"
	"tokevo/contract/agentattr"
	pkgdelegation "tokevo/contract/authz/delegation"
	"tokevo/contract/insightsaccess"
	"tokevo/contract/serviceaccount"
)

type AcceptGatewayJWTConfig struct {
	AcceptedAudience string
	AllowedPurposes  []string
	PublicKeys       pkgdelegation.KeyResolver
	Revocation       pkgdelegation.RevocationChecker
}

func AcceptGatewayJWT(cfg AcceptGatewayJWTConfig, recorder func(outcome string)) gin.HandlerFunc {
	if cfg.AcceptedAudience == "" {
		cfg.AcceptedAudience = "tokevo-core"
	}
	if len(cfg.AllowedPurposes) == 0 {
		cfg.AllowedPurposes = []string{
			contract.PurposeCoreAccess,
			contract.PurposeMCPConnectorOutbound,
			contract.PurposeResponsesToolCall,
		}
	}
	return func(c *gin.Context) {
		switch {
		case c.Request.Method == http.MethodPost && c.Request.URL.Path == "/v1/integrations/github/webhook":
			c.Next()
			return
		case c.FullPath() == "" && (c.Request.URL.Path == "/healthz" ||
			c.Request.URL.Path == "/readyz" ||
			c.Request.URL.Path == "/healthcheck"):
			c.Next()
			return
		case strings.HasPrefix(c.Request.URL.Path, "/healthz"),
			strings.HasPrefix(c.Request.URL.Path, "/readyz"),
			strings.HasPrefix(c.Request.URL.Path, "/healthcheck"),
			strings.HasPrefix(c.Request.URL.Path, "/api/swagger"),
			isOTLPIngestPath(c.Request.URL.Path):
			c.Next()
			return
		}
		ctx, span := otel.Tracer("tokevo-core/accept-gateway-jwt").Start(c.Request.Context(), "AcceptGatewayJWT")
		c.Request = c.Request.WithContext(ctx)
		defer span.End()

		auth := c.GetHeader("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			record(recorder, "missing")
			span.SetAttributes(attribute.String("gateway.jwt.outcome", "missing"))
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		token := strings.TrimPrefix(auth, "Bearer ")
		token = strings.TrimSpace(token)
		if token == "" {
			record(recorder, "missing")
			span.SetAttributes(attribute.String("gateway.jwt.outcome", "missing"))
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		claims, err := pkgdelegation.Verify(token, pkgdelegation.VerifyOptions{
			AcceptedAudience: cfg.AcceptedAudience,
			AllowedPurposes:  cfg.AllowedPurposes,
			PublicKeys:       cfg.PublicKeys,
			Revocation:       cfg.Revocation,
		})
		if err != nil {
			outcome := classify(err)
			record(recorder, outcome)
			span.SetAttributes(attribute.String("gateway.jwt.outcome", outcome))
			log.Debug().Err(err).Str("outcome", outcome).Msg("[accept-gateway-jwt] reject")
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		if claims.TokevoMCPGrant != nil && c.Request.URL.Path != insightsaccess.Endpoint {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		ar := buildAR(claims)
		ar.DelegatedToken = token
		contract.SetAuthorizedRequest(c, ar)
		record(recorder, "ok")
		span.SetAttributes(
			attribute.String("gateway.jwt.outcome", "ok"),
			attribute.String("principal.type", string(ar.Principal.Type)),
			attribute.Int64("principal.organization_id", ar.Principal.OrgID),
		)
		c.Next()
	}
}

func isOTLPIngestPath(path string) bool {
	if strings.HasSuffix(path, "/v1/logs") || strings.HasSuffix(path, "/v1/metrics") || strings.HasSuffix(path, "/v1/traces") {
		if strings.HasPrefix(path, "/v1/metrics/") || strings.HasPrefix(path, "/v1/telemetry/users/") {
			return true
		}
	}
	return false
}

func record(f func(string), outcome string) {
	if f != nil {
		f(outcome)
	}
}

func classify(err error) string {
	if errors.Is(err, pkgdelegation.ErrAudienceMismatch) {
		return "audience"
	}
	if errors.Is(err, pkgdelegation.ErrPurposeNotAllowed) {
		return "purpose"
	}
	if errors.Is(err, pkgdelegation.ErrExpired) || errors.Is(err, pkgdelegation.ErrTTLTooLong) || errors.Is(err, pkgdelegation.ErrNotYetValid) {
		return "expired"
	}
	if errors.Is(err, pkgdelegation.ErrSignatureInvalid) {
		return "signature"
	}
	if errors.Is(err, pkgdelegation.ErrUnknownKey) {
		return "unknown_key"
	}
	if errors.Is(err, pkgdelegation.ErrJTIRevoked) {
		return "revoked"
	}
	if errors.Is(err, pkgdelegation.ErrRevocationUnavailable) {
		return "revocation_unavailable"
	}
	if errors.Is(err, pkgdelegation.ErrMissingClaim) || errors.Is(err, pkgdelegation.ErrMalformed) || errors.Is(err, pkgdelegation.ErrIssuerMismatch) {
		return "claims"
	}
	return "other"
}

func buildAR(claims *pkgdelegation.Claims) contract.AuthorizedRequest {
	id := int64(0)
	if claims.Subject != "" {
		if parsed, err := strconv.ParseInt(claims.Subject, 10, 64); err == nil {
			id = parsed
		}
	}
	permission := ""
	if len(claims.TokevoDelegationPermissions) > 0 {
		permission = claims.TokevoDelegationPermissions[0]
	}
	if permission == "" {
		permission = claims.TokevoDelegationPurpose
	}
	orgID := claims.PrincipalOrganizationID()
	if orgID == 0 {
		orgID = claims.TokevoScopeOrganizationID
	}
	apiKeyID := ""
	keyClass := contract.KeyClassUnset
	agentType, agentID := "", ""
	agentRevision := int64(0)
	serviceAccountID := ""
	captureCap := ""
	serviceAccountName := ""
	if contract.PrincipalType(claims.TokevoPrincipalType) == contract.PrincipalAPIKey {
		serviceAccountID = strings.TrimSpace(claims.TokevoPrincipalServiceAccountID)
		if serviceAccountID != "" {
			captureCap = strings.TrimSpace(claims.TokevoPrincipalCaptureCap)
			if name := strings.TrimSpace(claims.TokevoPrincipalServiceAccountName); serviceaccount.ValidName(name) {
				serviceAccountName = name
			}
		}
		apiKeyID = strings.TrimSpace(claims.TokevoPrincipalAPIKeyID)
		keyClass = contract.KeyClass(strings.ToLower(strings.TrimSpace(claims.TokevoPrincipalCredentialClass)))
		if id := strings.TrimSpace(claims.TokevoPrincipalAgentID); agentattr.ValidIdentity(id) && claims.TokevoPrincipalAgentRevision > 0 {
			agentID = id
			agentType = string(agentattr.TypeOfIdentity(id))
			agentRevision = claims.TokevoPrincipalAgentRevision
		}
	}
	return contract.AuthorizedRequest{
		Principal: contract.Principal{
			MCPGrant: claims.TokevoMCPGrant,
			ID:       id,
			OrgID:    orgID,
			Type:     contract.PrincipalType(claims.TokevoPrincipalType),
			Email:    claims.TokevoPrincipalEmail,
			EmailVerified: claims.TokevoEmailVerified && (claims.TokevoPrincipalType == pkgdelegation.PrincipalUser ||
				claims.TokevoPrincipalType == pkgdelegation.PrincipalAPIKey && serviceAccountID == ""),
			OnboardingEligible: claims.TokevoOnboardingEligible && claims.TokevoPrincipalType == pkgdelegation.PrincipalUser,
			Subject:            claims.Subject,
			APIKeyID:           apiKeyID,
			TeamID:             claims.TokevoPrincipalTeamID,
			KeyClass:           keyClass,
			BillingSubjectID:   strings.TrimSpace(claims.TokevoBillingSubjectID),
			AgentType:          agentType,
			AgentID:            agentID,
			AgentRevision:      agentRevision,
			ServiceAccountID:   serviceAccountID,
			CaptureCap:         captureCap,
			ServiceAccountName: serviceAccountName,
		},
		Scope: contract.ScopeRef{
			Kind: contract.ScopeKind(claims.TokevoScopeKind),
			ID:   claims.TokevoScopeID,
		},
		Permission:      permission,
		SnapshotVersion: claims.TokevoSnapshotVersion,
		RequestID:       claims.TokevoRequestID,
	}
}
