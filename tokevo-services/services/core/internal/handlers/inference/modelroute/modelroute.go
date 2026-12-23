package modelroute

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/routingcost"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/handlers/inference/passthrough"
	usagelimitguard "tokevo/core/internal/handlers/inference/usagelimitguard"
	"tokevo/core/internal/handlers/inference/usagemeta"
	middlewares "tokevo/core/internal/middleware"
)

const HeaderRoutedModel = "X-Tokevo-Routed-Model"

const HeaderVirtualModel = "X-Tokevo-Virtual-Model"

const HeaderFallbackAttempts = "X-Tokevo-Fallback-Attempts"

type Router interface {
	Route(ctx context.Context, req modelrouter.Request) (*modelrouter.Decision, error)
}

type Options struct {
	CacheOnly    bool
	Continuation *modelrouter.Continuation
}

func Resolve(ctx context.Context, c *gin.Context, router Router, requested string, dialect modelrouter.Dialect, userID uint, opts Options) (string, error) {
	if router == nil || !modelrouter.IsVirtualModel(requested) {
		return requested, nil
	}
	middlewares.MarkAdmissionAutoRoute(c)
	raw, _ := middlewares.RawBody(c)
	subject := modelrouter.Subject{
		OrganizationID: OrganizationOf(c),
		UserID:         userID,
		TeamID:         usagetracking.PrincipalTeamID(c.Request.Context()),
	}
	if key := middlewares.APIKeyIDFromContext(c); key != nil {
		subject.APIKeyID = *key
	}
	decision, err := router.Route(routingcost.Detached(ctx), modelrouter.Request{
		Subject:              subject,
		Dialect:              dialect,
		Body:                 raw,
		EstimatedInputTokens: int(passthrough.EstimateBodyTokens(c)),
		CacheOnly:            opts.CacheOnly,
		Continuation:         opts.Continuation,
		Session:              usagemeta.ClientSession(c),
	})
	if err != nil {
		log.Warn().Err(err).Uint("organization_id", subject.OrganizationID).Str("dialect", string(dialect)).
			Msg("[model-router] tokevo/auto could not be routed")
		return "", routeError(err)
	}
	if decision == nil {
		return requested, nil
	}
	if record := routingcost.FromContext(ctx); record != nil {
		record.ModelRoute = decision.JSON()
	}
	c.Header(HeaderRoutedModel, decision.Model)
	log.Debug().Uint("organization_id", subject.OrganizationID).Str("dialect", string(dialect)).
		Str("model", decision.Model).Str("tier", decision.Tier).Str("reason", string(decision.Reason)).
		Bool("cached", decision.Cached).Bool("correction", decision.Correction).Bool("sticky", decision.Sticky).
		Int64("classifier_ms", decision.ClassifierLatencyMS).
		Msg("[model-router] routed tokevo/auto")
	return decision.Model, nil
}

func OrganizationOf(c *gin.Context) uint {
	if org := usagelimitguard.PrincipalOrgID(c); org != nil {
		return *org
	}
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok && ar.Principal.OrgID > 0 {
		return uint(ar.Principal.OrgID)
	}
	return 0
}

type Error struct {
	Status  int
	Message string
	Err     error
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Err }

func routeError(err error) *Error {
	var nc *modelrouter.NoCandidateError
	if errors.As(err, &nc) {
		status := http.StatusServiceUnavailable
		if nc.Denied {
			status = http.StatusForbidden
		}
		return &Error{Status: status, Message: nc.Error(), Err: err}
	}
	return &Error{Status: http.StatusServiceUnavailable,
		Message: modelrouter.VirtualModelID + ": model routing is temporarily unavailable", Err: err}
}

func Of(r *modelrouter.Router) Router {
	if r == nil {
		return nil
	}
	return r
}

type VirtualModels interface {
	Lookup(ctx context.Context, requested string) (*domainmodel.VirtualModel, bool)
}

type CandidateResolver interface {
	SelectProviderModelForModelPublicID(ctx context.Context, modelPublicID string) (*domainmodel.ProviderModel, *domainmodel.Provider, error)
}

func FirstVirtualCandidate(ctx context.Context, c *gin.Context, vms VirtualModels, resolver CandidateResolver, requested string) (string, bool) {
	if vms == nil || resolver == nil {
		return requested, false
	}
	vm, ok := vms.Lookup(ctx, requested)
	if !ok {
		return requested, false
	}
	for _, candidate := range vm.Candidates {
		providerModel, provider, err := resolver.SelectProviderModelForModelPublicID(ctx, candidate)
		if err != nil || providerModel == nil || provider == nil {
			continue
		}
		c.Header(HeaderVirtualModel, vm.PublicID)
		c.Header(HeaderRoutedModel, candidate)
		c.Header(HeaderFallbackAttempts, "0")
		return candidate, true
	}
	log.Info().Str("virtual_model", vm.PublicID).Msg("[virtual-model] no candidate is servable")
	return requested, true
}
