package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"tokevo/auth/internal/domain/sso"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/identity"
	authrbac "tokevo/auth/internal/domain/rbac"
	"tokevo/auth/internal/infrastructure/corecompat"
	authpostgres "tokevo/auth/internal/repository/postgres"
	"tokevo/contract"
	"tokevo/contract/billingcontract"
)

type orgStore interface {
	ListUserOrganizations(ctx context.Context, userID int64) ([]identity.OrganizationMembership, error)
	SetActiveOrganization(ctx context.Context, userID, orgID int64) error
}

type authorizer struct {
	core        *corecompat.Client
	store       *authpostgres.Store
	orgs        orgStore
	adminEmails map[string]struct{}
}

type identityResponse struct {
	TeamID               int64    `json:"team_id,omitempty"`
	ID                   string   `json:"id"`
	Subject              string   `json:"subject"`
	Username             string   `json:"username,omitempty"`
	Email                string   `json:"email,omitempty"`
	EmailVerified        bool     `json:"email_verified"`
	OnboardingEligible   bool     `json:"onboarding_eligible"`
	Name                 string   `json:"name,omitempty"`
	Picture              string   `json:"picture,omitempty"`
	AuthMethod           string   `json:"auth_method,omitempty"`
	APIKeyID             string   `json:"api_key_id,omitempty"`
	KeyClass             string   `json:"key_class,omitempty"`
	AgentType            string   `json:"agent_type,omitempty"`
	AgentID              string   `json:"agent_id,omitempty"`
	AgentRevision        int64    `json:"agent_revision,omitempty"`
	ServiceAccountID     string   `json:"service_account_id,omitempty"`
	CaptureCap           string   `json:"capture_cap,omitempty"`
	BillingSubjectID     string   `json:"billing_subject_id,omitempty"`
	OrganizationID       int64    `json:"organization_id"`
	OrgID                int64    `json:"org_id"`
	ActiveOrganizationID int64    `json:"active_organization_id"`
	RBACVersion          int64    `json:"rbac_version"`
	IsAdmin              bool     `json:"is_admin"`
	HasInternalAccess    bool     `json:"has_internal_access"`
	Roles                []string `json:"roles,omitempty"`
}

type permissionsResponse struct {
	Data permissionSnapshot `json:"data"`
}

type permissionSnapshot = authrbac.Snapshot

func newAuthorizer(coreURL string, coreCompat bool, adminEmails []string, store ...*authpostgres.Store) *authorizer {
	var authStore *authpostgres.Store
	if len(store) > 0 {
		authStore = store[0]
	}
	emails := make(map[string]struct{}, len(adminEmails))
	for _, raw := range adminEmails {
		email := strings.ToLower(strings.TrimSpace(raw))
		if email != "" {
			emails[email] = struct{}{}
		}
	}
	out := &authorizer{
		store:       authStore,
		adminEmails: emails,
	}
	if authStore != nil {
		out.orgs = authStore
	}
	if coreCompat {
		out.core = corecompat.NewClient(coreURL)
	}
	return out
}

func (a *authorizer) handle(c *gin.Context) {
	var req contract.AuthorizationCheckRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid authorization check payload"})
		return
	}
	if !hasCallerCredential(c.Request) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
		return
	}

	identity, err := a.identity(c.Request.Context(), c.Request.Header)
	if writeProvisioningRefusal(c, err) {
		return
	}
	if err != nil {
		status := http.StatusBadGateway
		if credentialRejected(err) {
			status = http.StatusUnauthorized
		}
		c.JSON(status, gin.H{"error": "identity validation failed"})
		return
	}
	identity, err = a.withDefaultActiveOrg(c.Request.Context(), identity)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "identity unavailable"})
		return
	}

	if req.Scope.Kind == contract.ScopeOrg && req.Scope.ID == 0 {
		req.OrganizationID = identity.organizationID()
	}
	if workspace := a.store.WorkspaceOrganizationID(); workspace != 0 {
		targetOrg := req.OrganizationID
		if req.Scope.Kind == contract.ScopeOrg && req.Scope.ID != 0 {
			targetOrg = req.Scope.ID
		}
		outsideWorkspace := (req.Scope.Kind == contract.ScopeOrg || req.Scope.Kind == contract.ScopeTeam) &&
			(identity.organizationID() != workspace || (targetOrg != 0 && targetOrg != workspace))
		if outsideWorkspace {
			c.JSON(http.StatusOK, contract.AuthorizationCheckResponse{Reason: "workspace access denied"})
			return
		}
	}

	permissions := authrbac.RequestedPermissions(req)
	if len(permissions) == 0 {
		c.JSON(http.StatusOK, contract.AuthorizationCheckResponse{
			Allowed:         true,
			SnapshotVersion: identity.RBACVersion,
			OrganizationID:  identity.organizationID(),
		})
		return
	}

	if a.isAllowlistedAdmin(identity) && adminEmailAllowsScope(req.Scope.Kind) {
		c.JSON(http.StatusOK, contract.AuthorizationCheckResponse{
			Allowed:         true,
			Permissions:     permissions,
			SnapshotVersion: identity.RBACVersion,
			OrganizationID:  identity.organizationID(),
		})
		return
	}

	if agentReportsOwnWork(identity, req, permissions) {
		c.JSON(http.StatusOK, contract.AuthorizationCheckResponse{
			Allowed:         true,
			Permission:      agentReportPermission,
			Permissions:     permissions,
			SnapshotVersion: identity.RBACVersion,
			OrganizationID:  identity.organizationID(),
		})
		return
	}

	snapshot, err := a.permissionSnapshot(c.Request.Context(), c.Request.Header)
	if err != nil {
		status := http.StatusBadGateway
		if credentialRejected(err) {
			status = http.StatusUnauthorized
		}
		c.JSON(status, gin.H{"error": "permission snapshot unavailable"})
		return
	}

	allowed, matched := authrbac.Allows(snapshot, req, permissions)
	response := contract.AuthorizationCheckResponse{
		Allowed:         allowed,
		Permission:      matched,
		Permissions:     permissions,
		SnapshotVersion: int64(snapshot.Version),
		OrganizationID:  identity.organizationID(),
	}
	if !allowed {
		response.Reason = "permission denied"
		c.JSON(http.StatusForbidden, response)
		return
	}
	c.JSON(http.StatusOK, response)
}

const agentReportPermission = "org.outcomes.report"

func agentReportsOwnWork(identity identityResponse, req contract.AuthorizationCheckRequest, permissions []string) bool {
	org := identity.organizationID()
	return identity.ServiceAccountID != "" && identity.APIKeyID != "" && org > 0 &&
		len(permissions) == 1 && permissions[0] == agentReportPermission &&
		req.Scope.Kind == contract.ScopeOrg &&
		(req.Scope.ID == 0 || req.Scope.ID == org) &&
		(req.OrganizationID == 0 || req.OrganizationID == org)
}

func (a *authorizer) identity(ctx context.Context, headers http.Header) (identityResponse, error) {
	if identity, ok, err := a.storeIdentity(ctx, headers); ok || fatalStoreError(err) {
		return identity, err
	}
	if a.core == nil {
		return identityResponse{}, authpostgres.ErrInvalidCredential
	}
	var out identityResponse
	err := a.core.GetJSON(ctx, headers, "/api/auth/identity", &out)
	return out, err
}

func (a *authorizer) permissionSnapshot(ctx context.Context, headers http.Header) (permissionSnapshot, error) {
	identity, ok, err := a.storeIdentity(ctx, headers)
	if err != nil && fatalStoreError(err) {
		return permissionSnapshot{}, err
	}
	if ok {
		if snapshot, ok, err := a.storePermissionSnapshot(ctx, identity.ID); ok || fatalStoreError(err) {
			return snapshot, err
		}
	}
	if a.core == nil {
		if ok {
			return permissionSnapshot{
				UserID:      identityUserID(identity),
				Permissions: map[string]map[string]bool{},
				Version:     int(identity.RBACVersion),
			}, nil
		}
		return permissionSnapshot{}, authpostgres.ErrPermissionSnapshotEmpty
	}
	var out permissionsResponse
	err = a.core.GetJSON(ctx, headers, "/v1/me/permissions", &out)
	return out.Data, err
}

func identityUserID(identity identityResponse) uint {
	id, err := strconv.ParseUint(identity.ID, 10, 64)
	if err != nil {
		return 0
	}
	return uint(id)
}

func (a *authorizer) storeIdentity(ctx context.Context, headers http.Header) (identityResponse, bool, error) {
	if a.store == nil {
		return identityResponse{}, false, authpostgres.ErrNoCredential
	}
	if raw := bearerToken(headers.Get("Authorization")); raw != "" {
		identity, ok, err := a.store.IdentityFromBearer(ctx, raw)
		if ok || err != nil {
			return identityFromStore(identity), ok, err
		}
	}
	if raw := strings.TrimSpace(headers.Get("X-API-Key")); raw != "" {
		identity, ok, err := a.store.ValidateAPIKey(ctx, raw)
		if ok || err != nil {
			return identityFromStore(identity), ok, err
		}
	}
	return identityResponse{}, false, authpostgres.ErrNoCredential
}

func (a *authorizer) storePermissionSnapshot(ctx context.Context, userID string) (permissionSnapshot, bool, error) {
	if a.store == nil {
		return permissionSnapshot{}, false, authpostgres.ErrNoCredential
	}
	snapshot, ok, err := a.store.PermissionSnapshot(ctx, userID)
	if !ok || err != nil {
		return permissionSnapshot{}, ok, err
	}
	return permissionSnapshot(snapshot), true, nil
}

func (i identityResponse) organizationID() int64 {
	switch {
	case i.OrganizationID != 0:
		return i.OrganizationID
	case i.ActiveOrganizationID != 0:
		return i.ActiveOrganizationID
	default:
		return i.OrgID
	}
}

func (a *authorizer) withDefaultActiveOrg(ctx context.Context, identity identityResponse) (identityResponse, error) {
	if identity.organizationID() != 0 || a.orgs == nil || identity.ID == "" {
		return identity, nil
	}
	userID, err := strconv.ParseInt(identity.ID, 10, 64)
	if err != nil || userID <= 0 {
		return identity, nil
	}
	orgs, err := a.orgs.ListUserOrganizations(ctx, userID)
	if err != nil {
		return identity, fmt.Errorf("resolve default organization: %w", err)
	}
	if len(orgs) == 0 {
		return identity, nil
	}
	identity.ActiveOrganizationID = resolveActiveOrgID(orgs)
	if (identity.AuthMethod == "jwt" || identity.AuthMethod == "oidc") && identity.BillingSubjectID == "" {
		for _, org := range orgs {
			if org.ID == identity.ActiveOrganizationID {
				identity.BillingSubjectID = org.PublicID
				break
			}
		}
	}
	return identity, nil
}

func resolveActiveOrgID(orgs []identity.OrganizationMembership) int64 {
	if len(orgs) == 0 {
		return 0
	}
	for _, o := range orgs {
		if o.Active {
			return o.ID
		}
	}
	for _, org := range orgs {
		if org.IsPersonal && org.Role == "owner" {
			return org.ID
		}
	}
	return orgs[0].ID
}

func hasCallerCredential(r *http.Request) bool {
	return strings.TrimSpace(r.Header.Get("Authorization")) != "" || strings.TrimSpace(r.Header.Get("X-API-Key")) != ""
}

func writeProvisioningRefusal(c *gin.Context, err error) bool {
	switch {
	case errors.Is(err, sso.ErrRequired):
		c.JSON(http.StatusForbidden, gin.H{"error": sso.ErrRequired.Error(), "code": "sso_required"})
		return true
	case errors.Is(err, sso.ErrDomainMismatch):
		c.JSON(http.StatusForbidden, gin.H{"error": sso.ErrDomainMismatch.Error(), "code": "sso_domain_mismatch"})
		return true
	case errors.Is(err, apikey.ErrIPNotAllowed):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error(), "code": "ip_not_allowed"})
		return true
	case errors.Is(err, apikey.ErrDefaultTeamUnavailable):
		c.JSON(http.StatusForbidden, gin.H{"error": apikey.ErrDefaultTeamUnavailable.Error(), "code": "default_team_unavailable"})
		return true
	case errors.Is(err, apikey.ErrOrgProvisioningPending):
		c.Header("Retry-After", provisioningRetryAfterSeconds)
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": apikey.ErrOrgProvisioningPending.Error(),
			"code":  billingcontract.CodeOrgProvisioningPending,
		})
		return true
	case errors.Is(err, apikey.ErrOrgProvisioningFailed):
		c.JSON(http.StatusForbidden, gin.H{
			"error": apikey.ErrOrgProvisioningFailed.Error(),
			"code":  billingcontract.CodeOrgProvisioningFailed,
		})
		return true
	default:
		return false
	}
}

func (a *authorizer) handleIdentity(c *gin.Context) bool {
	identity, ok, err := a.storeIdentity(c.Request.Context(), c.Request.Header)
	if writeProvisioningRefusal(c, err) {
		return true
	}
	if err != nil && fatalStoreError(err) {
		writeIdentityFailure(c, err, "invalid credential")
		return true
	}
	if !ok {
		return false
	}
	identity, err = a.withDefaultActiveOrg(c.Request.Context(), identity)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "identity unavailable"})
		return true
	}
	identity = a.populateAdminFlags(c.Request.Context(), identity)
	identity, err = withOnboardingEligibility(c.Request.Context(), identity, c.Query("include_onboarding") == "true", a.store.OnboardingEligible)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "onboarding eligibility unavailable"})
		return true
	}
	c.JSON(http.StatusOK, identity)
	return true
}

func withOnboardingEligibility(ctx context.Context, identity identityResponse, requested bool, lookup func(context.Context, int64) (bool, error)) (identityResponse, error) {
	identity.OnboardingEligible = false
	if !requested || (identity.AuthMethod != "jwt" && identity.AuthMethod != "oidc") {
		return identity, nil
	}
	userID, err := strconv.ParseInt(identity.ID, 10, 64)
	if err != nil || userID <= 0 {
		return identity, nil
	}
	identity.OnboardingEligible, err = lookup(ctx, userID)
	return identity, err
}

func adminEmailAllowsScope(kind contract.ScopeKind) bool {
	switch kind {
	case contract.ScopePlatform, contract.ScopeNone:
		return true
	default:
		return false
	}
}

func (a *authorizer) isAdminEmail(email string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return false
	}
	_, ok := a.adminEmails[email]
	return ok
}

func (a *authorizer) isAllowlistedAdmin(identity identityResponse) bool {
	return identity.EmailVerified && a.isAdminEmail(identity.Email)
}

func (a *authorizer) populateAdminFlags(ctx context.Context, identity identityResponse) identityResponse {
	isAdmin := a.isAllowlistedAdmin(identity)
	if !isAdmin && a.store != nil && identity.ID != "" {
		userID, err := strconv.ParseInt(identity.ID, 10, 64)
		if err == nil && userID > 0 {
			rbacAdmin, lookupErr := a.store.IsPlatformAdmin(ctx, userID)
			if lookupErr != nil {
				log.Warn().Err(lookupErr).Int64("user_id", userID).
					Msg("populateAdminFlags: IsPlatformAdmin store lookup failed; treating user as non-admin")
			} else if rbacAdmin {
				isAdmin = true
			}
		}
	}
	identity.IsAdmin = isAdmin
	identity.HasInternalAccess = isAdmin || identity.EmailVerified && isInternalEmail(identity.Email)

	if !identity.HasInternalAccess && identity.EmailVerified && a.store != nil {
		if email := strings.TrimSpace(identity.Email); email != "" {
			approved, err := a.store.HasApprovedInvite(ctx, email)
			if err != nil {
				log.Warn().Err(err).Msg("populateAdminFlags: HasApprovedInvite lookup failed; treating caller as non-invited")
			} else if approved {
				identity.Roles = append(identity.Roles, "invited_users")
			}
		}
	}
	return identity
}

type organizationResponse struct {
	ID         int64  `json:"id"`
	PublicID   string `json:"public_id"`
	Name       string `json:"name"`
	Slug       string `json:"slug,omitempty"`
	Role       string `json:"role,omitempty"`
	Active     bool   `json:"active"`
	IsPersonal bool   `json:"is_personal"`
}

type setActiveOrganizationRequest struct {
	OrganizationID int64 `json:"organization_id"`
}

func (a *authorizer) callerUserID(c *gin.Context) (int64, bool) {
	if !hasCallerCredential(c.Request) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
		return 0, false
	}
	ident, err := a.identity(c.Request.Context(), c.Request.Header)
	if writeProvisioningRefusal(c, err) {
		return 0, false
	}
	if err != nil {
		writeIdentityFailure(c, err, "identity validation failed")
		return 0, false
	}
	userID, err := strconv.ParseInt(ident.ID, 10, 64)
	if err != nil || userID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credential"})
		return 0, false
	}
	return userID, true
}

func (a *authorizer) handleListOrganizations(c *gin.Context) {
	if a.orgs == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "organization store unavailable"})
		return
	}
	userID, ok := a.callerUserID(c)
	if !ok {
		return
	}
	memberships, err := a.orgs.ListUserOrganizations(c.Request.Context(), userID)
	if err != nil {
		log.Warn().Err(err).Int64("user_id", userID).Msg("list organizations failed")
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to list organizations"})
		return
	}
	activeID := resolveActiveOrgID(memberships)
	out := make([]organizationResponse, 0, len(memberships))
	for _, m := range memberships {
		out = append(out, organizationResponse{
			ID:         m.ID,
			PublicID:   m.PublicID,
			Name:       m.Name,
			Slug:       m.Slug,
			Role:       m.Role,
			Active:     m.ID == activeID,
			IsPersonal: m.IsPersonal,
		})
	}
	response := gin.H{"data": out}
	if a.store.WorkspaceOrganizationID() != 0 {
		response["workspace_only"] = true
	}
	c.JSON(http.StatusOK, response)
}

func (a *authorizer) handleSetActiveOrganization(c *gin.Context) {
	if a.orgs == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "organization store unavailable"})
		return
	}
	var req setActiveOrganizationRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.OrganizationID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "organization_id is required"})
		return
	}
	userID, ok := a.callerUserID(c)
	if !ok {
		return
	}
	if err := a.orgs.SetActiveOrganization(c.Request.Context(), userID, req.OrganizationID); err != nil {
		if errors.Is(err, authpostgres.ErrNotOrgMember) {
			c.JSON(http.StatusForbidden, gin.H{"error": "not a member of organization"})
			return
		}
		log.Warn().Err(err).Int64("user_id", userID).Int64("organization_id", req.OrganizationID).
			Msg("set active organization failed")
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to set active organization"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"active_organization_id": req.OrganizationID})
}

func (a *authorizer) handleValidateAPIKey(c *gin.Context) bool {
	if a.store == nil {
		return false
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return true
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	var req struct {
		APIKey string `json:"api_key"`
		Key    string `json:"key"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return true
	}
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" {
		apiKey = strings.TrimSpace(req.Key)
	}
	if apiKey == "" {
		return false
	}
	identity, ok, err := a.store.ValidateAPIKey(c.Request.Context(), apiKey)
	if writeProvisioningRefusal(c, err) {
		return true
	}
	if err != nil && fatalStoreError(err) {
		writeIdentityFailure(c, err, "invalid api key")
		return true
	}
	if !ok {
		c.Request.Body = io.NopCloser(bytes.NewReader(body))
		return false
	}
	c.JSON(http.StatusOK, identity)
	return true
}

func identityFromStore(identity authpostgres.Identity) identityResponse {
	return identityResponse{
		ID:                   identity.ID,
		Subject:              identity.Subject,
		Username:             identity.Username,
		Email:                identity.Email,
		EmailVerified:        identity.EmailVerified,
		Name:                 identity.Name,
		Picture:              identity.Picture,
		AuthMethod:           identity.AuthMethod,
		APIKeyID:             identity.APIKeyID,
		TeamID:               identity.TeamID,
		KeyClass:             identity.KeyClass,
		AgentType:            identity.AgentType,
		AgentID:              identity.AgentID,
		AgentRevision:        identity.AgentRevision,
		ServiceAccountID:     identity.ServiceAccountID,
		CaptureCap:           identity.CaptureCap,
		BillingSubjectID:     identity.BillingSubjectID,
		OrganizationID:       identity.OrganizationID,
		ActiveOrganizationID: identity.OrganizationID,
		RBACVersion:          identity.RBACVersion,
	}
}

func bearerToken(header string) string {
	header = strings.TrimSpace(header)
	if len(header) >= len("Bearer ") && strings.EqualFold(header[:len("Bearer ")], "Bearer ") {
		return strings.TrimSpace(header[len("Bearer "):])
	}
	return ""
}

func writeIdentityFailure(c *gin.Context, err error, message string) {
	if writeProvisioningRefusal(c, err) {
		return
	}
	if err == nil || credentialRejected(err) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": message})
		return
	}
	log.Error().Err(err).Str("path", c.Request.URL.Path).Msg("identity could not be checked")
	c.Header("Retry-After", identityRetryAfterSeconds)
	c.JSON(http.StatusServiceUnavailable, gin.H{"error": "identity unavailable", "code": "identity_unavailable"})
}

const identityRetryAfterSeconds = "5"

func fatalStoreError(err error) bool {
	if err == nil {
		return false
	}
	return !errors.Is(err, authpostgres.ErrNoCredential) &&
		!errors.Is(err, authpostgres.ErrUnsupportedCredential) &&
		!errors.Is(err, authpostgres.ErrInvalidCredential) &&
		!errors.Is(err, authpostgres.ErrIdentityNotFound) &&
		!errors.Is(err, authpostgres.ErrPermissionSnapshotEmpty)
}

func credentialRejected(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, corecompat.ErrUnauthorized) ||
		errors.Is(err, authpostgres.ErrNoCredential) ||
		errors.Is(err, authpostgres.ErrUnsupportedCredential) ||
		errors.Is(err, authpostgres.ErrInvalidCredential) ||
		errors.Is(err, authpostgres.ErrIdentityNotFound)
}
