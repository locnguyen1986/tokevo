package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/orgprovisioning"
	authpostgres "tokevo/auth/internal/repository/postgres"
	"tokevo/contract/billingcontract"
)

const orgBindingAudience = "tokevo-auth"

func handleOrgKeyRevocationRoutes(c *gin.Context, store *authpostgres.Store, serviceTokenSvc *application.ServiceTokenService) bool {
	rest, ok := trimInternalPrefix(c.Request.URL.Path, "/internal/organizations")
	if !ok {
		return false
	}
	orgStr, action, shaped := splitOrgAction(rest)
	if !shaped || action != orgActionRevokeKeys {
		return false
	}
	if c.Request.Method != http.MethodPost {
		return false
	}
	if _, ok := requireServiceToken(c, serviceTokenSvc, orgBindingAudience); !ok {
		return true
	}
	if store == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
		return true
	}
	orgID, err := strconv.ParseInt(strings.TrimSpace(orgStr), 10, 64)
	if err != nil || orgID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid organization id"})
		return true
	}
	revoked, err := store.RevokeAPIKeysForOrganization(c.Request.Context(), orgID)
	if err != nil {
		log.Error().Err(err).Int64("organization_id", orgID).Msg("revoke api keys for organization failed")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to revoke organization api keys"})
		return true
	}
	remaining, err := store.CountLiveAPIKeysForOrganization(c.Request.Context(), orgID)
	if err != nil {
		log.Error().Err(err).Int64("organization_id", orgID).Msg("count live api keys for organization failed")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify organization api keys"})
		return true
	}
	c.JSON(http.StatusOK, gin.H{
		"organization_id": orgID,
		"revoked":         revoked,
		"remaining_live":  remaining,
	})
	return true
}

const orgActionRevokeKeys = "revoke-keys"

func splitOrgAction(rest string) (orgID, action string, ok bool) {
	parts := strings.Split(strings.Trim(strings.TrimSpace(rest), "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func trimInternalPrefix(path, suffix string) (string, bool) {
	for _, base := range []string{"/api/auth", "/auth"} {
		prefix := base + suffix
		if strings.HasPrefix(path, prefix) {
			return strings.TrimPrefix(path, prefix), true
		}
	}
	return "", false
}

type provisioningIntentResponse struct {
	ID                 string `json:"id"`
	OwnerUserID        int64  `json:"owner_user_id"`
	State              string `json:"state"`
	FailureReason      string `json:"failure_reason,omitempty"`
	OrganizationID     int64  `json:"organization_id,omitempty"`
	BillingSubjectID   string `json:"billing_subject_id,omitempty"`
	DeadlineAt         string `json:"deadline_at"`
	StateVersion       int64  `json:"state_version"`
	ActivatedAt        string `json:"activated_at,omitempty"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
	UsableForInference bool   `json:"usable_for_inference"`
}

func provisioningIntentResponseFrom(intent orgprovisioning.Intent) provisioningIntentResponse {
	out := provisioningIntentResponse{
		ID:                 intent.ID,
		OwnerUserID:        intent.OwnerUserID,
		State:              string(intent.State),
		FailureReason:      string(intent.FailureReason),
		OrganizationID:     intent.OrganizationID,
		BillingSubjectID:   intent.BillingSubjectID,
		DeadlineAt:         intent.DeadlineAt.UTC().Format(timeFormatRFC3339),
		StateVersion:       intent.StateVersion,
		CreatedAt:          intent.CreatedAt.UTC().Format(timeFormatRFC3339),
		UpdatedAt:          intent.UpdatedAt.UTC().Format(timeFormatRFC3339),
		UsableForInference: billingcontract.ProvisioningUsableForInference(intent.State),
	}
	if intent.ActivatedAt != nil {
		out.ActivatedAt = intent.ActivatedAt.UTC().Format(timeFormatRFC3339)
	}
	return out
}

const timeFormatRFC3339 = "2006-01-02T15:04:05Z07:00"

type transitionIntentRequest struct {
	State            string `json:"state"`
	Reason           string `json:"reason,omitempty"`
	ExpectedVersion  int64  `json:"expected_version,omitempty"`
	OrganizationID   int64  `json:"organization_id,omitempty"`
	BillingSubjectID string `json:"billing_subject_id,omitempty"`
}

type ensureIntentRequest struct {
	OwnerUserID int64 `json:"owner_user_id"`
}

func handleProvisioningIntentRoutes(c *gin.Context, svc *application.OrgProvisioningService, serviceTokenSvc *application.ServiceTokenService) bool {
	rest, ok := trimInternalPrefix(c.Request.URL.Path, "/internal/org-provisioning-intents")
	if !ok {
		return false
	}
	rest = strings.Trim(strings.TrimSpace(rest), "/")
	isList := rest == "" && c.Request.Method == http.MethodGet
	isEnsure := rest == "" && c.Request.Method == http.MethodPost
	intentID, action, shaped := splitOrgAction(rest)
	isTransition := shaped && action == "transition" && c.Request.Method == http.MethodPost
	isGet := rest != "" && !strings.Contains(rest, "/") && c.Request.Method == http.MethodGet
	if !isList && !isEnsure && !isTransition && !isGet {
		return false
	}
	if _, ok := requireServiceToken(c, serviceTokenSvc, orgBindingAudience); !ok {
		return true
	}
	if svc == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "org provisioning unavailable"})
		return true
	}
	switch {
	case isList:
		handleListProvisioningIntents(c, svc)
	case isEnsure:
		handleEnsureProvisioningIntent(c, svc)
	case isGet:
		handleGetProvisioningIntent(c, svc, rest)
	default:
		handleTransitionProvisioningIntent(c, svc, intentID)
	}
	return true
}

func handleEnsureProvisioningIntent(c *gin.Context, svc *application.OrgProvisioningService) {
	var req ensureIntentRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.OwnerUserID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "owner_user_id is required"})
		return
	}
	intent, err := svc.EnsureIntentForUser(c.Request.Context(), req.OwnerUserID)
	switch {
	case err == nil:
		memberships, readErr := svc.OnboardingMemberships(c.Request.Context(), req.OwnerUserID)
		if readErr != nil {
			writeProvisioningError(c, readErr)
			return
		}
		c.JSON(http.StatusOK, struct {
			provisioningIntentResponse
			Memberships []identity.OrganizationMembership `json:"memberships"`
		}{provisioningIntentResponseFrom(intent), memberships})
	case errors.Is(err, application.ErrOnboardingIneligible):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error(), "code": "onboarding_ineligible"})
	case errors.Is(err, application.ErrUserHasOrganizations):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "user_has_organizations"})
	case errors.Is(err, application.ErrOrgProvisioningNotWired):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error(), "code": "provisioning_disabled"})
	default:
		writeProvisioningError(c, err)
	}
}

func handleListProvisioningIntents(c *gin.Context, svc *application.OrgProvisioningService) {
	state := billingcontract.ProvisioningState(strings.ToUpper(strings.TrimSpace(c.Query("state"))))
	if state == billingcontract.ProvisioningUnset {
		state = billingcontract.ProvisioningRequested
	}
	if !billingcontract.ValidProvisioningState(state) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown provisioning state"})
		return
	}
	limit, _ := strconv.Atoi(strings.TrimSpace(c.Query("limit")))
	intents, err := svc.List(c.Request.Context(), state, limit)
	if err != nil {
		writeProvisioningError(c, err)
		return
	}
	items := make([]provisioningIntentResponse, 0, len(intents))
	for _, intent := range intents {
		items = append(items, provisioningIntentResponseFrom(intent))
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func handleGetProvisioningIntent(c *gin.Context, svc *application.OrgProvisioningService, id string) {
	intent, err := svc.Get(c.Request.Context(), id)
	if err != nil {
		writeProvisioningError(c, err)
		return
	}
	c.JSON(http.StatusOK, provisioningIntentResponseFrom(intent))
}

func handleTransitionProvisioningIntent(c *gin.Context, svc *application.OrgProvisioningService, id string) {
	var req transitionIntentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return
	}
	state := billingcontract.ProvisioningState(strings.ToUpper(strings.TrimSpace(req.State)))
	if !billingcontract.ValidProvisioningState(state) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown provisioning state"})
		return
	}
	reason := billingcontract.ProvisioningFailureReason(strings.ToLower(strings.TrimSpace(req.Reason)))
	intent, err := svc.Transition(c.Request.Context(), id, orgprovisioning.Transition{
		ExpectedVersion:  req.ExpectedVersion,
		State:            state,
		Reason:           reason,
		OrganizationID:   req.OrganizationID,
		BillingSubjectID: strings.TrimSpace(req.BillingSubjectID),
	})
	if err != nil {
		writeProvisioningError(c, err)
		return
	}
	c.JSON(http.StatusOK, provisioningIntentResponseFrom(intent))
}

func writeProvisioningError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, orgprovisioning.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": orgprovisioning.ErrNotFound.Error(), "code": "intent_not_found"})
	case errors.Is(err, orgprovisioning.ErrVersionConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "intent_version_conflict"})
	case errors.Is(err, orgprovisioning.ErrReadBackIncomplete):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "provisioning_readback_incomplete"})
	case errors.Is(err, orgprovisioning.ErrKeyBindingInconsistent):
		log.Error().Err(err).Str("path", c.Request.URL.Path).
			Msg("activation aborted: intent keys carry an unexpected billing subject")
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "code": "key_binding_inconsistent"})
	case errors.Is(err, orgprovisioning.ErrReasonMismatch):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "intent_reason_conflict"})
	case errors.Is(err, orgprovisioning.ErrSubjectMalformed):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "code": "subject_malformed"})
	case errors.Is(err, orgprovisioning.ErrSubjectMismatch):
		log.Error().Err(err).Str("path", c.Request.URL.Path).
			Msg("org provisioning subject divergence; investigate before retrying")
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "code": "subject_divergence"})
	case errors.Is(err, billingcontract.ErrProvisioningNotPermitted),
		errors.Is(err, billingcontract.ErrProvisioningUnknownState),
		errors.Is(err, billingcontract.ErrProvisioningReasonRequired),
		errors.Is(err, billingcontract.ErrProvisioningReasonInvalid),
		errors.Is(err, orgprovisioning.ErrSubjectRequired):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "code": "transition_not_permitted"})
	case errors.Is(err, application.ErrProvisioningUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
	default:
		log.Error().Err(err).Str("path", c.Request.URL.Path).Msg("org provisioning request failed")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to process provisioning intent"})
	}
}
