package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/orgprovisioning"
	authpostgres "tokevo/auth/internal/repository/postgres"
	"tokevo/contract/billingcontract"
)

type createAPIKeyRequest struct {
	DefaultTeamID    int64          `json:"default_team_id,omitempty"`
	Name             string         `json:"name"`
	ExpiresIn        *time.Duration `json:"expires_in,omitempty"`
	ExpiresInSeconds int64          `json:"expires_in_seconds,omitempty"`
	IsSystem         bool           `json:"is_system,omitempty"`
	Source           string         `json:"source,omitempty"`
	OrganizationID   int64          `json:"organization_id,omitempty"`
	Kind             string         `json:"kind,omitempty"`
	AgentType        string         `json:"agent_type,omitempty"`
	AgentLabel       string         `json:"agent_label,omitempty"`
	AllowedIPs       []string       `json:"allowed_ips,omitempty"`
}

type systemAPIKeyRequest struct {
	ExpiresIn        *time.Duration `json:"expires_in,omitempty"`
	ExpiresInSeconds int64          `json:"expires_in_seconds,omitempty"`
}

type internalSystemAPIKeyRequest struct {
	Name             string         `json:"name"`
	ExpiresIn        *time.Duration `json:"expires_in,omitempty"`
	ExpiresInSeconds int64          `json:"expires_in_seconds,omitempty"`
}

type apiKeyResponse struct {
	InstallationID   string     `json:"installation_id,omitempty"`
	ClientName       string     `json:"client_name,omitempty"`
	DefaultTeamID    int64      `json:"default_team_id,omitempty"`
	AttributedTeamID int64      `json:"attributed_team_id,omitempty"`
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Prefix           string     `json:"prefix"`
	Suffix           string     `json:"suffix"`
	Source           string     `json:"source"`
	Kind             string     `json:"kind"`
	IsSystem         bool       `json:"is_system"`
	OrganizationID   int64      `json:"organization_id,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	ExpiresAt        time.Time  `json:"expires_at"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	DisabledAt       *time.Time `json:"disabled_at,omitempty"`
	LastUsedAt       *time.Time `json:"last_used_at,omitempty"`
	Status           string     `json:"status"`
	Key              string     `json:"key,omitempty"`

	BillingSubjectID string `json:"billing_subject_id,omitempty"`

	BindingState string `json:"binding_state"`

	Unbound bool `json:"unbound"`

	BindingRequiredAfter *time.Time `json:"binding_required_after,omitempty"`

	ProvisioningState string `json:"provisioning_state,omitempty"`

	ProvisioningIntentID string `json:"provisioning_intent_id,omitempty"`

	AgentType       string     `json:"agent_type,omitempty"`
	AgentLabel      string     `json:"agent_label,omitempty"`
	AgentID         string     `json:"agent_id,omitempty"`
	AgentRevision   int64      `json:"agent_revision"`
	AgentAssignedAt *time.Time `json:"agent_assigned_at,omitempty"`

	AllowedIPs []string `json:"allowed_ips,omitempty"`
}

const (
	internalSystemAPIKeyAudience = "tokevo-auth" //nolint:gosec // G101: an API scope name, not a credential
	internalSystemAPIKeyScope    = "api_keys:system:issue"
)

func handleAPIKeyRoutes(c *gin.Context, authz *authorizer, svc *application.APIKeyService, serviceTokens *application.ServiceTokenService) bool {
	if svc == nil {
		return false
	}
	path := c.Request.URL.Path
	switch {
	case strings.HasPrefix(path, "/api/auth/internal/users/") || strings.HasPrefix(path, "/auth/internal/users/"):
		if c.Request.Method == http.MethodPost {
			if userID, ok := internalSystemAPIKeyUserIDFromPath(path); ok {
				handleInternalSystemAPIKey(c, authz, svc, serviceTokens, userID)
				return true
			}
		}
	case path == "/api/auth/api-keys" || path == "/auth/api-keys":
		switch c.Request.Method {
		case http.MethodPost:
			handleCreateAPIKey(c, authz, svc)
			return true
		case http.MethodGet:
			handleListAPIKeys(c, authz, svc)
			return true
		}
	case path == "/api/auth/api-keys/agents" || path == "/auth/api-keys/agents":
		if c.Request.Method == http.MethodGet {
			handleListAgentAssignments(c, authz)
			return true
		}
	case strings.HasPrefix(path, "/api/auth/api-keys/") || strings.HasPrefix(path, "/auth/api-keys/"):
		keyID, action, shaped := splitAPIKeyAction(apiKeyIDFromPath(path))
		switch {
		case !shaped:
		case c.Request.Method == http.MethodPut && action == apiKeyActionAgent:
			handleSetAPIKeyAgent(c, authz, svc, keyID)
			return true
		case c.Request.Method == http.MethodPatch && action == "":
			handleUpdateAPIKey(c, authz, svc, keyID)
			return true
		case c.Request.Method == http.MethodDelete && action == "":
			handleDeleteAPIKey(c, authz, svc, keyID)
			return true
		case c.Request.Method == http.MethodGet && action == "":
			handleGetAPIKey(c, authz, svc, keyID)
			return true
		case c.Request.Method == http.MethodPost && action == apiKeyActionDisable:
			handleSetAPIKeyDisabled(c, authz, svc, keyID, true)
			return true
		case c.Request.Method == http.MethodPost && action == apiKeyActionEnable:
			handleSetAPIKeyDisabled(c, authz, svc, keyID, false)
			return true
		case c.Request.Method == http.MethodPost && action == apiKeyActionBind:
			handleBindAPIKey(c, authz, svc, keyID)
			return true
		}
	case path == "/api/auth/system-key" || path == "/auth/system-key":
		if c.Request.Method == http.MethodPost {
			handleSystemAPIKey(c, authz, svc)
			return true
		}
	}
	return false
}

func handleInternalSystemAPIKey(c *gin.Context, authz *authorizer, svc *application.APIKeyService, serviceTokens *application.ServiceTokenService, userID int64) {
	if _, ok := requireServiceToken(c, serviceTokens, internalSystemAPIKeyAudience, internalSystemAPIKeyScope); !ok {
		return
	}
	if userID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user id is required"})
		return
	}
	if authz == nil || authz.store == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
		return
	}
	var req internalSystemAPIKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name is required"})
		return
	}
	user, ok, err := authz.store.FindUserByID(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve user"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	created, err := svc.Create(c.Request.Context(), application.CreateAPIKeyInput{
		User:     user,
		Name:     req.Name,
		TTL:      requestedTTL(req.ExpiresIn, req.ExpiresInSeconds),
		Source:   apikey.SourceSystem,
		IsSystem: true,
		Kind:     apikey.KindInference,
	})
	if err != nil {
		writeAPIKeyError(c, err)
		return
	}
	c.JSON(http.StatusCreated, apiKeyResponseFromKey(created.Key, created.Secret, svc.BindingDeadline()))
}

func handleCreateAPIKey(c *gin.Context, authz *authorizer, svc *application.APIKeyService) {
	user, caller, ok := currentUserIdentity(c, authz)
	if !ok {
		return
	}
	var req createAPIKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return
	}
	if req.OrganizationID < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "organization_id must be positive"})
		return
	}
	kind, err := apikey.NormalizeKind(req.Kind)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if kind == apikey.KindManagement && byInferenceKey(caller) {
		c.JSON(http.StatusForbidden, gin.H{
			"error": "an inference API key cannot mint a management key; use a signed-in session or a management key",
			"code":  "inference_key_cannot_mint_management",
		})
		return
	}
	created, err := svc.Create(c.Request.Context(), application.CreateAPIKeyInput{
		User:           user,
		Name:           req.Name,
		TTL:            requestedTTL(req.ExpiresIn, req.ExpiresInSeconds),
		Source:         apikey.SourceManual,
		IsSystem:       false,
		Kind:           kind,
		OrganizationID: req.OrganizationID,
		DefaultTeamID:  req.DefaultTeamID,
		AgentType:      req.AgentType,
		AgentLabel:     req.AgentLabel,
		AllowedIPs:     req.AllowedIPs,
	})
	if err != nil {
		writeAPIKeyError(c, err)
		return
	}
	c.JSON(http.StatusCreated, apiKeyResponseFromKey(created.Key, created.Secret, svc.BindingDeadline()))
}

func handleSystemAPIKey(c *gin.Context, authz *authorizer, svc *application.APIKeyService) {
	user, ok := currentUser(c, authz)
	if !ok {
		return
	}
	var req systemAPIKeyRequest
	_ = c.ShouldBindJSON(&req)
	created, err := svc.GetOrCreateSystem(c.Request.Context(), user, requestedTTL(req.ExpiresIn, req.ExpiresInSeconds))
	if err != nil {
		writeAPIKeyError(c, err)
		return
	}
	status := http.StatusOK
	if created.Secret != "" {
		status = http.StatusCreated
	}
	c.JSON(status, apiKeyResponseFromKey(created.Key, created.Secret, svc.BindingDeadline()))
}

const maxKeyIDsPerList = 200

var keyIDShape = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func parseKeyIDsQuery(c *gin.Context) ([]string, bool) {
	raw := strings.TrimSpace(c.Query("ids"))
	if raw == "" {
		return nil, true
	}
	seen := make(map[string]struct{}, 8)
	ids := make([]string, 0, 8)
	for _, part := range strings.Split(raw, ",") {
		id := strings.TrimSpace(part)
		if id == "" {
			continue
		}
		if !keyIDShape.MatchString(id) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "ids must be api key ids", "code": "invalid_key_ids"})
			return nil, false
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
		if len(ids) > maxKeyIDsPerList {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("at most %d ids per request", maxKeyIDsPerList), "code": "too_many_key_ids"})
			return nil, false
		}
	}
	return ids, true
}

func handleListAPIKeys(c *gin.Context, authz *authorizer, svc *application.APIKeyService) {
	user, ok := currentUser(c, authz)
	if !ok {
		return
	}
	listAPIKeysFor(c, svc, user.ID)
}

func listAPIKeysFor(c *gin.Context, svc *application.APIKeyService, userID int64) {
	ids, ok := parseKeyIDsQuery(c)
	if !ok {
		return
	}
	var (
		items []apikey.Key
		err   error
	)
	if len(ids) > 0 {
		items, err = svc.ListByIDs(c.Request.Context(), userID, ids)
	} else {
		items, err = svc.List(c.Request.Context(), userID, c.Query("include_system") == "true")
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list api keys"})
		return
	}
	deadline := svc.BindingDeadline()
	resp := make([]apiKeyResponse, 0, len(items))
	for _, item := range items {
		resp = append(resp, apiKeyResponseFromKey(item, "", deadline))
	}
	c.JSON(http.StatusOK, gin.H{"items": resp, "caller_ip": apikey.CallerIP(c.Request.Context())})
}

func handleDeleteAPIKey(c *gin.Context, authz *authorizer, svc *application.APIKeyService, keyID string) {
	user, ok := currentUser(c, authz)
	if !ok {
		return
	}
	if !validAPIKeyID(c, keyID) {
		return
	}
	var err error
	if c.Query("permanent") == "true" {
		err = svc.Delete(c.Request.Context(), user, keyID)
	} else {
		err = svc.Revoke(c.Request.Context(), user, keyID)
	}
	if err != nil {
		writeAPIKeyError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func handleGetAPIKey(c *gin.Context, authz *authorizer, svc *application.APIKeyService, keyID string) {
	user, ok := currentUser(c, authz)
	if !ok {
		return
	}
	if !validAPIKeyID(c, keyID) {
		return
	}
	key, err := svc.Get(c.Request.Context(), user, keyID)
	if err != nil {
		writeAPIKeyError(c, err)
		return
	}
	c.JSON(http.StatusOK, apiKeyResponseFromKey(key, "", svc.BindingDeadline()))
}

func handleSetAPIKeyDisabled(c *gin.Context, authz *authorizer, svc *application.APIKeyService, keyID string, disabled bool) {
	user, ok := currentUser(c, authz)
	if !ok {
		return
	}
	if !validAPIKeyID(c, keyID) {
		return
	}
	key, err := svc.SetDisabled(c.Request.Context(), user, keyID, disabled)
	if err != nil {
		writeAPIKeyError(c, err)
		return
	}
	c.JSON(http.StatusOK, apiKeyResponseFromKey(key, "", svc.BindingDeadline()))
}

func handleBindAPIKey(c *gin.Context, authz *authorizer, svc *application.APIKeyService, keyID string) {
	user, ok := currentUser(c, authz)
	if !ok {
		return
	}
	if !validAPIKeyID(c, keyID) {
		return
	}
	var req bindAPIKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return
	}
	if req.OrganizationID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "organization_id is required"})
		return
	}
	key, err := svc.Bind(c.Request.Context(), user, keyID, req.OrganizationID)
	if err != nil {
		writeAPIKeyError(c, err)
		return
	}
	c.JSON(http.StatusOK, apiKeyResponseFromKey(key, "", svc.BindingDeadline()))
}

type bindAPIKeyRequest struct {
	OrganizationID int64 `json:"organization_id"`
}

func validAPIKeyID(c *gin.Context, keyID string) bool {
	if keyID == "" || keyID == "null" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "api key id required"})
		return false
	}
	return true
}

func writeAPIKeyError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, apikey.ErrInvalidRequest):
		c.JSON(http.StatusBadRequest, gin.H{"error": apikey.ErrInvalidRequest.Error()})
	case errors.Is(err, apikey.ErrInvalidAllowedIPs):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "invalid_allowed_ips"})
	case errors.Is(err, apikey.ErrDefaultTeamUnavailable):
		c.JSON(http.StatusForbidden, gin.H{"error": apikey.ErrDefaultTeamUnavailable.Error(), "code": "default_team_unavailable"})
	case errors.Is(err, apikey.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": apikey.ErrNotFound.Error()})
	case errors.Is(err, apikey.ErrNotRevoked):
		c.JSON(http.StatusBadRequest, gin.H{"error": apikey.ErrNotRevoked.Error()})
	case errors.Is(err, apikey.ErrInvalidKind):
		c.JSON(http.StatusBadRequest, gin.H{"error": apikey.ErrInvalidKind.Error()})
	case errors.Is(err, apikey.ErrDisabledByOrganization):
		c.JSON(http.StatusConflict, gin.H{"code": "api_key_disabled_by_organization", "error": err.Error()})
	case errors.Is(err, apikey.ErrRevoked):
		c.JSON(http.StatusConflict, gin.H{"error": apikey.ErrRevoked.Error()})
	case errors.Is(err, apikey.ErrKeyLimit):
		c.JSON(http.StatusConflict, gin.H{"code": "api_key_limit", "error": err.Error()})
	case errors.Is(err, apikey.ErrInstallationExists):
		c.JSON(http.StatusConflict, gin.H{"code": "cli_installation_exists", "error": err.Error()})
	case errors.Is(err, apikey.ErrIssuanceRate):
		c.Header("Retry-After", "60")
		c.JSON(http.StatusTooManyRequests, gin.H{"code": "key_creation_rate_limit", "error": err.Error()})
	case errors.Is(err, apikey.ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"error": apikey.ErrConflict.Error()})

	case errors.Is(err, apikey.ErrAgentRevisionStale):
		c.JSON(http.StatusConflict, gin.H{
			"error": apikey.ErrAgentRevisionStale.Error(),
			"code":  "agent_revision_stale",
		})
	case errors.Is(err, apikey.ErrAgentNotApplicable):
		c.JSON(http.StatusBadRequest, gin.H{
			"error": apikey.ErrAgentNotApplicable.Error(),
			"code":  "agent_not_applicable",
		})
	case errors.Is(err, application.ErrAgentUnsupported):
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": application.ErrAgentUnsupported.Error(),
			"code":  "agent_classification_unavailable",
		})

	case errors.Is(err, apikey.ErrOrganizationRequired):
		c.JSON(http.StatusBadRequest, gin.H{
			"error": apikey.ErrOrganizationRequired.Error(),
			"code":  "organization_required",
		})
	case errors.Is(err, apikey.ErrNotOrgMember):
		c.JSON(http.StatusForbidden, gin.H{
			"error": apikey.ErrNotOrgMember.Error(),
			"code":  "not_org_member",
		})
	case errors.Is(err, apikey.ErrBindingImmutable):
		c.JSON(http.StatusConflict, gin.H{
			"error": apikey.ErrBindingImmutable.Error(),
			"code":  "binding_immutable",
		})
	case errors.Is(err, apikey.ErrBindingRequired):
		c.JSON(http.StatusConflict, gin.H{
			"error": apikey.ErrBindingRequired.Error(),
			"code":  "api_key_binding_required",
		})
	case errors.Is(err, apikey.ErrOrgProvisioningPending):
		c.Header("Retry-After", provisioningRetryAfterSeconds)
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": apikey.ErrOrgProvisioningPending.Error(),
			"code":  billingcontract.CodeOrgProvisioningPending,
		})
	case errors.Is(err, apikey.ErrOrgProvisioningFailed):
		c.JSON(http.StatusForbidden, gin.H{
			"error": apikey.ErrOrgProvisioningFailed.Error(),
			"code":  billingcontract.CodeOrgProvisioningFailed,
		})
	case errors.Is(err, authpostgres.ErrOrgSubjectUnresolved):
		c.Header("Retry-After", provisioningRetryAfterSeconds)
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "organization is not yet available for billing; retry shortly",
			"code":  "org_subject_unresolved",
		})
	case errors.Is(err, authpostgres.ErrOrgSubjectMalformed):
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error": authpostgres.ErrOrgSubjectMalformed.Error(),
			"code":  "org_subject_malformed",
		})
	case errors.Is(err, orgprovisioning.ErrReadBackIncomplete):
		c.Header("Retry-After", provisioningRetryAfterSeconds)
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": err.Error(),
			"code":  "org_owner_view_unavailable",
		})
	case errors.Is(err, application.ErrOrgProvisioningNotWired):
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": application.ErrOrgProvisioningNotWired.Error(),
			"code":  "org_provisioning_not_wired",
		})
	case errors.Is(err, application.ErrOrgBindingUnsupported):
		log.Warn().Err(err).Str("path", c.Request.URL.Path).Msg("api key mint refused: org binding unavailable")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": application.ErrOrgBindingUnsupported.Error()})
	case errors.Is(err, application.ErrOnboardingIneligible):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error(), "code": "onboarding_ineligible"})

	case errors.Is(err, application.ErrAuthDisabled):
		log.Warn().Err(err).Str("path", c.Request.URL.Path).Msg("api key endpoint unavailable: auth store not configured")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "api key service unavailable"})
	default:
		log.Error().Err(err).Str("path", c.Request.URL.Path).Msg("api key request failed")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to process api key request"})
	}
}

const provisioningRetryAfterSeconds = "5"

func currentUser(c *gin.Context, authz *authorizer) (identity.User, bool) {
	user, _, ok := currentUserIdentity(c, authz)
	return user, ok
}

func currentUserIdentity(c *gin.Context, authz *authorizer) (identity.User, identityResponse, bool) {
	refuse := func(err error) {
		writeIdentityFailure(c, err, "authentication required")
	}
	if authz == nil {
		refuse(nil)
		return identity.User{}, identityResponse{}, false
	}
	resp, ok, err := authz.storeIdentity(c.Request.Context(), c.Request.Header)
	if err != nil || !ok {
		refuse(err)
		return identity.User{}, identityResponse{}, false
	}
	if resp.ServiceAccountID != "" {
		refuse(nil)
		return identity.User{}, identityResponse{}, false
	}
	id, err := strconv.ParseInt(resp.ID, 10, 64)
	if err != nil || id == 0 {
		refuse(nil)
		return identity.User{}, identityResponse{}, false
	}
	return identity.User{
		ID:                   id,
		Subject:              resp.Subject,
		ActiveOrganizationID: resp.organizationID(),
	}, resp, true
}

func mintedByAPIKey(resp identityResponse) bool {
	return resp.AuthMethod != "jwt" && resp.AuthMethod != "oidc"
}

func apiKeyIDFromPath(path string) string {
	for _, prefix := range []string{"/api/auth/api-keys/", "/auth/api-keys/"} {
		if strings.HasPrefix(path, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(path, prefix))
		}
	}
	return ""
}

const (
	apiKeyActionEnable  = "enable"
	apiKeyActionDisable = "disable"
	apiKeyActionBind    = "bind"
	apiKeyActionAgent   = "agent"
)

func splitAPIKeyAction(remainder string) (keyID, action string, ok bool) {
	remainder = strings.Trim(strings.TrimSpace(remainder), "/")
	if remainder == "" {
		return "", "", true
	}
	parts := strings.Split(remainder, "/")
	switch len(parts) {
	case 1:
		return parts[0], "", true
	case 2:
		switch parts[1] {
		case apiKeyActionEnable, apiKeyActionDisable, apiKeyActionBind, apiKeyActionAgent:
			return parts[0], parts[1], true
		}
	}
	return "", "", false
}

func internalSystemAPIKeyUserIDFromPath(path string) (int64, bool) {
	for _, prefix := range []string{"/api/auth/internal/users/", "/auth/internal/users/"} {
		if !strings.HasPrefix(path, prefix) {
			continue
		}
		remainder := strings.Trim(strings.TrimPrefix(path, prefix), "/")
		parts := strings.Split(remainder, "/")
		if len(parts) != 2 || parts[1] != "system-key" {
			return 0, false
		}
		userID, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || userID <= 0 {
			return 0, false
		}
		return userID, true
	}
	return 0, false
}

func requestedTTL(value *time.Duration, seconds int64) time.Duration {
	if value != nil {
		return *value
	}
	if seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	return 0
}

func apiKeyResponseFromKey(key apikey.Key, secret string, deadline *time.Time) apiKeyResponse {
	kind := key.Kind
	if kind == "" {
		kind = apikey.KindInference
	}
	unbound := key.Unbound()
	out := apiKeyResponse{
		ID:                   key.ID,
		Name:                 key.Name,
		Prefix:               key.Prefix,
		Suffix:               key.Suffix,
		Source:               key.Source,
		InstallationID:       key.InstallationID,
		ClientName:           key.ClientName,
		Kind:                 string(kind),
		IsSystem:             key.IsSystem,
		CreatedAt:            key.CreatedAt,
		ExpiresAt:            key.ExpiresAt,
		RevokedAt:            key.RevokedAt,
		DisabledAt:           key.DisabledAt,
		LastUsedAt:           key.LastUsedAt,
		Status:               apikey.Status(key, time.Now()),
		Key:                  secret,
		OrganizationID:       key.OrganizationID,
		DefaultTeamID:        key.DefaultTeamID,
		AttributedTeamID:     key.AttributedTeamID,
		BillingSubjectID:     key.BillingSubjectID,
		BindingState:         string(key.BindingState()),
		Unbound:              unbound,
		ProvisioningState:    key.ProvisioningState,
		ProvisioningIntentID: key.ProvisioningIntentID,
		AgentType:            key.AgentType,
		AgentLabel:           key.AgentLabel,
		AgentID:              key.AgentID,
		AgentRevision:        key.AgentRevision,
		AgentAssignedAt:      key.AgentAssignedAt,
		AllowedIPs:           key.AllowedIPs,
	}
	if unbound && deadline != nil {
		stamp := *deadline
		out.BindingRequiredAfter = &stamp
	}
	return out
}
