package byokroute

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/credentialsource"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/routing/orgcredential"
	"tokevo/core/internal/handlers/inference/passthrough"
	middlewares "tokevo/core/internal/middleware"
)

const CredentialSourceHeader = "X-Tokevo-Credential-Source" //nolint:gosec // G101: header or context key name, not a credential

const ErrorType = "byok_key_unavailable"

const UnavailableMessage = "Your organization's provider key could not serve this request, and fallback to Tokevo is turned off. An owner or admin can check the key under Providers."

type Router interface {
	Route(ctx context.Context, req orgcredential.RouteRequest) (*orgcredential.Route, error)
	Observe(ctx context.Context, r *orgcredential.Route, status int, errorBody string)
	PinnedForKind(ctx context.Context, orgID uint, kind string) bool
}

func OrgID(c *gin.Context, subject usagelimits.Subject) uint {
	if subject.OrganizationID != nil && *subject.OrganizationID > 0 {
		return *subject.OrganizationID
	}
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok && ar.Principal.OrgID > 0 {
		return uint(ar.Principal.OrgID)
	}
	return 0
}

const preferCredentialKey = "tokevo.byok.prefer_credential" //nolint:gosec // G101: header or context key name, not a credential

func PreferCredential(c *gin.Context, credentialID int64) {
	if credentialID != 0 {
		c.Set(preferCredentialKey, credentialID)
	}
}

func CatalogID(model string, dialect orgcredential.Dialect) string {
	m := strings.TrimSpace(model)
	if (dialect == orgcredential.DialectMessages || dialect == orgcredential.DialectCountTokens) &&
		!strings.Contains(m, "/") && strings.HasPrefix(m, "claude-") {
		return "anthropic/" + m
	}
	return m
}

func Lookup(ctx context.Context, r Router, c *gin.Context, subject usagelimits.Subject, model string,
	dialect orgcredential.Dialect, platformRoutable bool) (route *orgcredential.Route, unavailable bool) {
	if r == nil {
		return nil, false
	}
	orgID := OrgID(c, subject)
	if orgID == 0 {
		return nil, false
	}
	start := time.Now()
	route, err := r.Route(ctx, orgcredential.RouteRequest{OrgID: orgID, Model: model, Dialect: dialect,
		PlatformRoutable: platformRoutable, PreferCredentialID: c.GetInt64(preferCredentialKey)})
	if errors.Is(err, orgcredential.ErrNoServableKey) {
		middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionBYOKRoute, inferencemetrics.OutcomeRejected, start)
		c.Header(CredentialSourceHeader, string(credentialsource.SourceOrgKey))
		return nil, true
	}
	if err != nil {
		middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionBYOKRoute, inferencemetrics.OutcomeError, start)
		log.Warn().Err(err).Uint("org_id", orgID).Str("model", model).Msg("[byok] org route lookup failed; serving on Tokevo")
		return nil, false
	}
	if route != nil {
		route.MayFallBack = route.Fallback && platformRoutable && !r.PinnedForKind(ctx, route.OrganizationID, route.Kind)
	}
	middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionBYOKRoute, inferencemetrics.OutcomeOK, start)
	return route, false
}

func Configure(ctx context.Context, c *gin.Context, r Router, route *orgcredential.Route, adm passthrough.Admission) passthrough.Admission {
	adm.Provider = route.Provider()
	adm.ProviderModel = route.ProviderModel()
	adm.Credential = route.Credential()
	adm.UpstreamModel = route.UpstreamModel
	adm.RetryCredential = nil
	adm.BYOK = &passthrough.BYOKMetering{
		OrgCredentialID: route.CredentialID,
		InternalPricing: route.InternalPricing,
		ListPricing:     route.ListPricing,
		PricingVersion:  route.PricingVersion,
	}
	adm.OnOutcome = func(status int, _ http.Header, errorBody string) {
		r.Observe(ctx, route, status, errorBody)
	}
	adm.AbandonOnRejection = func(status int) bool {
		if route.MayFallBack {
			return true
		}
		return status == http.StatusUnauthorized
	}
	c.Header(CredentialSourceHeader, string(credentialsource.SourceOrgKey))
	return adm
}

type Verdict int

const (
	Served Verdict = iota
	FallBack
	Unavailable
)

func After(c *gin.Context, route *orgcredential.Route, err error) Verdict {
	var abandoned *passthrough.AbandonedError
	if !errors.As(err, &abandoned) {
		return Served
	}
	if route.MayFallBack {
		passthrough.MarkOrgKeyFallback(c)
		c.Header(CredentialSourceHeader, string(credentialsource.SourceOrgKeyFallback))
		log.Info().Str("credential", route.CredentialPublicID).Int("upstream_status", abandoned.Status).
			Msg("[byok] org key could not serve; falling back to Tokevo at list price")
		return FallBack
	}
	c.Header(CredentialSourceHeader, string(credentialsource.SourceOrgKey))
	return Unavailable
}
