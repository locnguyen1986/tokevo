package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
)

type serviceForwarder interface {
	ResolveIdentity(c *gin.Context) (identityResponse, bool)

	Mint(c *gin.Context, identity identityResponse, authzReq contract.AuthorizationCheckRequest, authzResp contract.AuthorizationCheckResponse) bool
}

func wrapServiceProxy(defaultService contract.Service, authz *authorizationClient, inner gin.HandlerFunc, forwarder serviceForwarder) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodOptions {
			c.Status(http.StatusNoContent)
			return
		}
		policy, _ := matchRoutePolicy(c.Request.Method, c.Request.URL.Path)
		if policy.Public {
			inner(c)
			return
		}
		if !hasCallerCredential(c.Request) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
			return
		}
		var identity identityResponse
		if forwarder != nil {
			var ok bool
			if identity, ok = forwarder.ResolveIdentity(c); !ok {
				return
			}
		}
		scope := resolveRequestScope(c.Request)
		if policy.Permission == "" || policy.PurposeBased {
			authzReq := contract.AuthorizationCheckRequest{Service: defaultService, Method: c.Request.Method, Path: c.Request.URL.Path}
			authzResp := contract.AuthorizationCheckResponse{Allowed: true}
			if forwarder != nil && !forwarder.Mint(c, identity, authzReq, authzResp) {
				return
			}
			inner(c)
			return
		}
		authzReq, err := gatewayAuthorizationRequest(defaultService, c.Request.Method, c.Request.URL.Path, scope)
		if err != nil {
			if errors.Is(err, errMissingAuthorizationScope) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "authorization scope required"})
				return
			}
			log.Warn().Err(err).Str("service", string(defaultService)).Str("path", c.Request.URL.Path).Msg("authorization request build failed")
			c.JSON(http.StatusBadGateway, gin.H{"error": "authorization unavailable"})
			return
		}
		if authzReq.OrganizationID == 0 {
			authzReq.OrganizationID = identity.organizationID()
		}
		resp, err := authz.Check(c.Request.Context(), c.Request.Header, authzReq)
		if err != nil {
			var authzErr authorizationError
			if errors.As(err, &authzErr) {
				switch authzErr.StatusCode {
				case http.StatusForbidden:
					c.JSON(http.StatusForbidden, gin.H{"error": "permission denied"})
					return
				case http.StatusUnauthorized:
					c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
					return
				}
			}
			log.Warn().Err(err).Str("service", string(defaultService)).Str("path", c.Request.URL.Path).Msg("authorization check failed")
			c.JSON(http.StatusBadGateway, gin.H{"error": "authorization unavailable"})
			return
		}
		if !resp.Allowed {
			c.JSON(http.StatusForbidden, gin.H{"error": "permission denied"})
			return
		}
		if forwarder != nil && !forwarder.Mint(c, identity, authzReq, resp) {
			return
		}
		inner(c)
	}
}

var errDecisionIdentityMismatch = errors.New("authorization decision does not match the resolved identity")

func verifyDecisionBinding(
	identity identityResponse,
	authzReq contract.AuthorizationCheckRequest,
	authzResp contract.AuthorizationCheckResponse,
	mintOrgID int64,
) error {
	permissionChecked := strings.TrimSpace(authzReq.Permission) != ""

	if authzReq.Scope.Kind != contract.ScopePlatform {
		switch {
		case authzResp.OrganizationID == 0:
			if permissionChecked && mintOrgID != 0 {
				return fmt.Errorf("%w: decision reported no organization, token organization %d",
					errDecisionIdentityMismatch, mintOrgID)
			}
		case mintOrgID == 0:
			if permissionChecked {
				return fmt.Errorf("%w: authorized organization %d, token carries none",
					errDecisionIdentityMismatch, authzResp.OrganizationID)
			}
		case authzResp.OrganizationID != mintOrgID:
			return fmt.Errorf("%w: authorized organization %d, token organization %d",
				errDecisionIdentityMismatch, authzResp.OrganizationID, mintOrgID)
		}
	}

	switch {
	case authzResp.SnapshotVersion == 0:
		if permissionChecked && identity.RBACVersion != 0 {
			return fmt.Errorf("%w: decision reported no rbac snapshot, token snapshot %d",
				errDecisionIdentityMismatch, identity.RBACVersion)
		}
	case identity.RBACVersion == 0:
	case identity.RBACVersion != authzResp.SnapshotVersion:
		return fmt.Errorf("%w: identity rbac version %d, decision snapshot %d",
			errDecisionIdentityMismatch, identity.RBACVersion, authzResp.SnapshotVersion)
	}
	return nil
}
