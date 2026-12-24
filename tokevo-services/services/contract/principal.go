package contract

import (
	"context"
	"tokevo/contract/insightsaccess"

	"github.com/gin-gonic/gin"
)

type PrincipalType string

const (
	PrincipalUser    PrincipalType = "user"
	PrincipalAPIKey  PrincipalType = "api_key"
	PrincipalService PrincipalType = "service"

	PrincipalUnknown PrincipalType = "unknown"
)

type KeyClass string

const (
	KeyClassUnset KeyClass = ""

	KeyClassInference KeyClass = "inference"

	KeyClassManagement KeyClass = "management"
)

type Principal struct {
	MCPGrant *insightsaccess.Grant
	ID       int64
	OrgID    int64
	Type     PrincipalType

	TeamID int64

	Email              string
	EmailVerified      bool
	OnboardingEligible bool
	Subject            string

	APIKeyID string

	KeyClass KeyClass

	BillingSubjectID string

	AgentType     string
	AgentID       string
	AgentRevision int64

	ServiceAccountID string

	CaptureCap string

	ServiceAccountName string
}

type ScopeKind string

const (
	ScopeUnset ScopeKind = ""

	ScopeNone     ScopeKind = "none"
	ScopePlatform ScopeKind = "platform"
	ScopeOrg      ScopeKind = "org"
	ScopeTeam     ScopeKind = "team"
)

type ScopeRef struct {
	Kind ScopeKind `json:"kind"`
	ID   int64     `json:"id"`
}

type AuthorizedRequest struct {
	Principal       Principal
	Scope           ScopeRef
	Permission      string
	SnapshotVersion int64
	RequestID       string
	TraceID         string

	DelegatedToken string
}

const authorizedRequestKey = "tokevo.contract.authorized_request"

type authorizedRequestRequestKeyType struct{}

var authorizedRequestRequestKey = authorizedRequestRequestKeyType{}

func SetAuthorizedRequest(c *gin.Context, ar AuthorizedRequest) {
	c.Set(authorizedRequestKey, ar)
	if c.Request != nil {
		c.Request = c.Request.WithContext(
			context.WithValue(c.Request.Context(), authorizedRequestRequestKey, ar),
		)
	}
}

func AuthorizedRequestFromContext(c *gin.Context) (AuthorizedRequest, bool) {
	if val, ok := c.Get(authorizedRequestKey); ok {
		if ar, ok := val.(AuthorizedRequest); ok {
			return ar, true
		}
	}
	if c.Request == nil {
		return AuthorizedRequest{}, false
	}
	return AuthorizedRequestFromRequestContext(c.Request.Context())
}

func ContextWithAuthorizedRequest(ctx context.Context, ar AuthorizedRequest) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, authorizedRequestRequestKey, ar)
}

func AuthorizedRequestFromRequestContext(ctx context.Context) (AuthorizedRequest, bool) {
	if ctx == nil {
		return AuthorizedRequest{}, false
	}
	val := ctx.Value(authorizedRequestRequestKey)
	if val == nil {
		return AuthorizedRequest{}, false
	}
	ar, ok := val.(AuthorizedRequest)
	return ar, ok
}
